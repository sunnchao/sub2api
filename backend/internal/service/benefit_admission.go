package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/tidwall/gjson"
)

type benefitGroupsKey struct{}
type benefitAdmissionKey struct{}
type benefitAdmission struct {
	store        *BenefitStore
	key          *APIKey
	requested    string
	subscription *int64
	requireFull  bool
	dispatched   bool
}

func (k *APIKey) BenefitOnly() bool { return k != nil && k.BenefitMode == "benefit_only" }
func (s *APIKeyService) WithBenefitGroups(ctx context.Context, k *APIKey) (context.Context, error) {
	if s.benefits == nil {
		if k.BenefitOnly() {
			return ctx, ErrBillingServiceUnavailable
		}
		return ctx, nil
	}
	rows, err := s.benefits.db.QueryContext(ctx, `SELECT DISTINCT (route->>'group')::bigint FROM token_packs p JOIN marketing_grants g ON g.id=p.grant_id JOIN marketing_order_events e USING(order_id),jsonb_array_elements(p.scope->'routes') route
 WHERE p.user_id=$1 AND p.available>0 AND p.expires_at>now() AND NOT p.frozen AND NOT e.frozen AND g.status='issued'`, k.UserID)
	if err != nil {
		return ctx, err
	}
	defer func() { _ = rows.Close() }()
	groups := map[int64]bool{}
	for rows.Next() {
		var id int64
		if err = rows.Scan(&id); err != nil {
			return ctx, err
		}
		groups[id] = true
	}
	return context.WithValue(ctx, benefitGroupsKey{}, groups), rows.Err()
}
func HasBenefitGroup(ctx context.Context, id int64) bool {
	groups, _ := ctx.Value(benefitGroupsKey{}).(map[int64]bool)
	return groups[id]
}
func (s *BillingCacheService) WithChatBenefits(ctx context.Context, k *APIKey, sub *UserSubscription, requested string) context.Context {
	if !k.BenefitOnly() && (k.GroupID == nil || !HasBenefitGroup(ctx, *k.GroupID)) {
		return ctx
	}
	a := &benefitAdmission{store: s.benefits, key: k, requested: requested, requireFull: k.BenefitOnly()}
	if IsSubscriptionBillingActive(k.Group, sub) && sub != nil && !k.BenefitOnly() {
		a.subscription = &sub.ID
	}
	return context.WithValue(ctx, benefitAdmissionKey{}, a)
}
func admission(ctx context.Context) *benefitAdmission {
	a, _ := ctx.Value(benefitAdmissionKey{}).(*benefitAdmission)
	return a
}
func RequireFullBenefit(ctx context.Context) bool {
	a := admission(ctx)
	return a != nil && a.requireFull
}

// A sent attempt with uncertain usage must not fail over to a second
// account or billing group, which could charge the same request again.
func BenefitDispatched(ctx context.Context) bool {
	a := admission(ctx)
	return a != nil && a.dispatched
}
func TryFullBenefit(ctx context.Context, err error) bool {
	if a := admission(ctx); a != nil && errors.Is(err, ErrInsufficientBalance) {
		a.requireFull = true
		return true
	}
	return false
}
func verifiedBenefitAccount(account *Account) bool {
	return account != nil && account.Type == AccountTypeAPIKey && (account.Platform == PlatformDeepseek || account.Platform == PlatformKimi) && !account.IsCodingPlan()
}
func benefitTextRequest(body []byte, model string, route BenefitRoute) (int64, bool) {
	// A narrow allowlist keeps tools, additional generations, multimodal and
	// unsupported output caps out of the verified contract. Duplicate fields
	// can be decoded differently by the gateway and upstream.
	if !gjson.ValidBytes(body) || int64(len(body)) > route.InputLimit {
		return 0, false
	}
	fields := map[string]bool{}
	valid := true
	gjson.ParseBytes(body).ForEach(func(k, v gjson.Result) bool {
		key := k.String()
		if fields[key] {
			valid = false
			return false
		}
		fields[key] = true
		switch key {
		case "model", "messages", "max_tokens", "temperature", "top_p", "frequency_penalty", "presence_penalty", "stop", "seed", "reasoning_effort", "thinking", "user":
		case "stream":
			valid = v.Type == gjson.True || v.Type == gjson.False
		case "stream_options":
			valid = v.IsObject() && v.Get("include_usage").Type == gjson.True && len(v.Map()) == 1
		case "n":
			valid = v.Raw == "1"
		default:
			valid = false
		}
		return valid
	})
	if !valid || gjson.GetBytes(body, "model").String() != model {
		return 0, false
	}
	messages := gjson.GetBytes(body, "messages")
	if !messages.IsArray() || len(messages.Array()) == 0 {
		return 0, false
	}
	for _, msg := range messages.Array() {
		if !msg.IsObject() || !slices.Contains([]string{"user", "assistant", "system", "developer"}, msg.Get("role").String()) || msg.Get("content").Type != gjson.String {
			return 0, false
		}
		count := 0
		msg.ForEach(func(k, v gjson.Result) bool { count++; return true })
		expected := 2
		if route.Platform == PlatformDeepseek && msg.Get("role").String() == "assistant" && msg.Get("reasoning_content").String() == deepSeekChatReasoningPlaceholderText {
			expected++
		}
		if count != expected {
			return 0, false
		}
	}
	cap := gjson.GetBytes(body, "max_tokens")
	output, err := strconv.ParseInt(cap.Raw, 10, 64)
	if err != nil || cap.Type != gjson.Number || output <= 0 || output > route.OutputLimit {
		return 0, false
	}
	return route.InputLimit + output, true
}

type BenefitAllocation struct {
	Pack   int64
	Amount int64
}
type BenefitReservation struct {
	Request                 string
	Bound, Reserved         int64
	InputLimit, OutputLimit int64
	Allocations             []BenefitAllocation
	Source                  string
	Group                   int64
	Platform, Model         string
	Correction              *benefitCorrection
}

var errBenefitScope = errors.New("verified text Chat Completions, matching model, group and max_tokens required")
var errBenefitBudget = errors.New("insufficient benefit tokens")

func (a *benefitAdmission) reserve(ctx context.Context, account *Account, model string, body []byte, priced bool) (*BenefitReservation, error) {
	if a == nil {
		return nil, nil
	}
	if !verifiedBenefitAccount(account) || a.key.GroupID == nil {
		if a.requireFull {
			return nil, errBenefitScope
		}
		return nil, nil
	}
	if a.store == nil {
		return nil, ErrBillingServiceUnavailable
	}
	k := a.key
	group := *k.GroupID
	r := &BenefitReservation{Request: "benefit-" + uuid.NewString(), Group: group, Platform: account.Platform, Model: model, Source: "balance"}
	if a.subscription != nil {
		r.Source = "subscription"
	}
	if a.requireFull {
		r.Source = "benefit"
	}
	err := benefitTx(ctx, a.store.db, func(tx *sql.Tx) error {
		var ok bool
		err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT FROM api_keys k JOIN users u ON u.id=k.user_id JOIN groups g ON g.id=$3
   WHERE k.id=$1 AND k.user_id=$2 AND k.benefit_mode=$4 AND k.status='active' AND u.status='active' AND g.status='active'
   AND k.deleted_at IS NULL AND u.deleted_at IS NULL AND g.deleted_at IS NULL AND (k.quota<=0 OR k.quota_used<k.quota)
   AND (k.expires_at IS NULL OR k.expires_at>now()) AND (k.group_id=$3 OR EXISTS(SELECT FROM api_key_groups WHERE api_key_id=k.id AND group_id=$3)))
   AND NOT EXISTS(SELECT FROM token_disabled_routes WHERE group_id=$3 AND platform=$5 AND model=$6)`, k.ID, k.UserID, group, k.BenefitMode, account.Platform, model).Scan(&ok)
		if err != nil {
			return err
		}
		if !ok {
			return ErrBillingServiceUnavailable
		}
		// Serialize with refund acceptance first, then lock the shared user packs
		// in FEFO order. No transaction or row lock spans an upstream call.
		if _, err = tx.ExecContext(ctx, `SELECT e.order_id FROM marketing_order_events e JOIN marketing_grants g USING(order_id)
   WHERE g.user_id=$1 AND EXISTS(SELECT FROM token_packs p WHERE p.grant_id=g.id AND p.available>0 AND p.expires_at>now()) ORDER BY e.order_id FOR UPDATE OF e`, k.UserID); err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, `SELECT p.id,p.available,p.scope FROM token_packs p JOIN marketing_grants g ON g.id=p.grant_id JOIN marketing_order_events e USING(order_id)
   WHERE p.user_id=$1 AND NOT p.frozen AND NOT e.frozen AND g.status='issued' AND (p.available>0 OR $2) AND p.expires_at>clock_timestamp()
   ORDER BY p.expires_at,p.created_at,p.id FOR UPDATE OF p`, k.UserID, a.requireFull)
		if err != nil {
			return err
		}
		defer func() { _ = rows.Close() }()
		exhausted := false
		for rows.Next() {
			var id, n int64
			var raw []byte
			var pack BenefitTemplate
			if err = rows.Scan(&id, &n, &raw); err != nil {
				return err
			}
			if err = json.Unmarshal(raw, &pack); err != nil {
				return err
			}
			for _, route := range pack.Routes {
				if route.Group != group || route.Platform != account.Platform || route.Model != model || (a.requested != model && !slices.Contains(route.Aliases, a.requested)) {
					continue
				}
				bound, valid := benefitTextRequest(body, model, route)
				if !valid {
					continue
				}
				if n == 0 {
					exhausted = true
					break
				}
				// Losing the price for a matching pack must never silently
				// change an automatic request into a fully paid request.
				if !priced {
					return ErrBillingServiceUnavailable
				}
				// Packs issued under different versions may have different caps.
				r.Bound = max(r.Bound, bound)
				r.InputLimit = max(r.InputLimit, route.InputLimit)
				r.OutputLimit = r.Bound - r.InputLimit
				r.Allocations = append(r.Allocations, BenefitAllocation{id, n})
				break
			}
		}
		if err = rows.Err(); err != nil {
			return err
		}
		for i, allocation := range r.Allocations {
			take := min(allocation.Amount, r.Bound-r.Reserved)
			if take == 0 {
				r.Allocations = r.Allocations[:i]
				break
			}
			r.Allocations[i].Amount = take
			r.Reserved += take
		}
		if r.Reserved == 0 {
			if a.requireFull {
				if exhausted {
					return errBenefitBudget
				}
				return errBenefitScope
			}
			return nil
		}
		if a.requireFull && r.Reserved < r.Bound {
			return fmt.Errorf("%w: %d available, %d required", errBenefitBudget, r.Reserved, r.Bound)
		}
		for _, p := range r.Allocations {
			_, err = tx.ExecContext(ctx, `WITH changed AS (UPDATE token_packs SET available=available-$2,held=held+$2 WHERE id=$1 RETURNING id)
    INSERT INTO token_ledger(pack_id,event,action,amount) SELECT id,$3,'reserve',$2 FROM changed`, p.Pack, p.Amount, r.Request)
			if err != nil {
				return err
			}
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO token_reservations(request_id,api_key_id,user_id,benefit_only,group_id,platform,model,fingerprint,bound,reserved,allocations,source,subscription_id,account_id,requested_model,input_limit)
   VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16)`, r.Request, k.ID, k.UserID, k.BenefitOnly(), group, account.Platform, model, HashUsageRequestPayload(body), r.Bound, r.Reserved, benefitJSON(r.Allocations), r.Source, a.subscription, account.ID, a.requested, r.InputLimit)
		return err
	})
	if err != nil || r.Reserved == 0 {
		return nil, err
	}
	return r, nil
}
func (s *BenefitStore) review(request string) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, _ = s.db.ExecContext(ctx, "UPDATE token_reservations SET state='review',updated_at=now() WHERE request_id=$1 AND state='sent'", request)
}
