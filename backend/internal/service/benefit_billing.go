package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log/slog"
	"math"

	"github.com/tidwall/gjson"
)

func validBenefitUsage(raw gjson.Result, u OpenAIUsage) bool {
	for _, key := range []string{"prompt_tokens", "completion_tokens"} {
		v := raw.Get(key)
		if v.Type != gjson.Number || v.Float() != float64(v.Int()) || v.Int() < 0 || v.Int() > 1e9 {
			return false
		}
	}
	// The general gateway parser accepts several spellings and may clamp
	// invalid cache values. A grant needs consistent, exact bucket counts.
	matches := func(expected int, keys ...string) bool {
		for _, key := range keys {
			if v := raw.Get(key); v.Exists() && (v.Type != gjson.Number || v.Float() != float64(expected)) {
				return false
			}
		}
		return true
	}
	if !matches(u.InputTokens+u.OutputTokens, "total_tokens") || !matches(u.InputTokens, "input_tokens") || !matches(u.OutputTokens, "output_tokens") ||
		!matches(u.InputTokens-u.CacheReadInputTokens, "prompt_cache_miss_tokens") ||
		!matches(u.CacheReadInputTokens, "prompt_cache_hit_tokens", "prompt_tokens_details.cached_tokens", "input_tokens_details.cached_tokens", "cache_read_input_tokens", "cache_read_tokens", "cached_tokens") ||
		!matches(u.CacheCreationInputTokens, "prompt_tokens_details.cache_write_tokens", "input_tokens_details.cache_write_tokens", "prompt_tokens_details.cache_creation_tokens", "input_tokens_details.cache_creation_tokens", "cache_write_tokens", "cache_creation_input_tokens", "cache_write_input_tokens", "cache_creation_tokens") {
		return false
	}
	for _, key := range []string{"completion_tokens_details.reasoning_tokens", "output_tokens_details.reasoning_tokens"} {
		if reasoning := raw.Get(key); reasoning.Exists() && (reasoning.Type != gjson.Number || reasoning.Float() != float64(reasoning.Int()) || reasoning.Int() < 0 || reasoning.Int() > int64(u.OutputTokens)) {
			return false
		}
	}
	t := u.billingUsageTokens()
	return u.InputTokens > 0 && int64(u.InputTokens) == raw.Get("prompt_tokens").Int() && int64(u.OutputTokens) == raw.Get("completion_tokens").Int() &&
		u.CacheReadInputTokens >= 0 && u.CacheCreationInputTokens >= 0 && t.CacheCreationTokens+t.CacheReadTokens <= u.InputTokens &&
		u.ImageInputTokens == 0 && u.ImageOutputTokens == 0 && u.AudioInputTokens == 0 && u.AudioOutputTokens == 0
}

type BenefitPart struct {
	Category string
	Tokens   int64
	Saved    float64
}
type BenefitCharge struct {
	Log           *UsageLog
	Original      float64
	Covered, Loss int64
	Parts         []BenefitPart
	Exceeded      bool
	Correction    *benefitCorrection
}

// Compute the covered share of each already-priced bucket. Repricing a
// shortened prompt could incorrectly move the entire call to a lower tier.
func priceBenefit(r *BenefitReservation, log *UsageLog, cost *CostBreakdown) (*BenefitCharge, error) {
	if cost == nil || log == nil || cost.ActualCost < 0 || cost.TotalCost < 0 || (cost.BillingMode != "" && cost.BillingMode != string(BillingModeToken)) {
		return nil, errBenefitScope
	}
	b := &BenefitCharge{Log: log, Original: cost.ActualCost, Correction: r.Correction}
	input := int64(log.InputTokens + log.CacheCreationTokens + log.CacheReadTokens)
	out := int64(log.OutputTokens)
	b.Exceeded = input > r.InputLimit || out > r.OutputLimit || input+out > r.Bound
	if cost.ActualCost == 0 {
		return b, nil
	}
	total := cost.InputCost + cost.CacheCreationCost + cost.CacheReadCost + cost.OutputCost
	if total <= 0 || math.Abs(total-cost.TotalCost) > 1e-8*max(1, total) {
		return nil, errBenefitScope
	}
	// A supplier overrun is a marketing loss for either kind of key. It
	// cannot expand the amount authorized against a user's paid source.
	inputLeft := r.InputLimit
	var saved float64
	for _, part := range []BenefitPart{
		{"input", int64(log.InputTokens), cost.InputCost},
		{"cache_write", int64(log.CacheCreationTokens), cost.CacheCreationCost},
		{"cache_read", int64(log.CacheReadTokens), cost.CacheReadCost},
		{"output", out, cost.OutputCost},
	} {
		if part.Tokens <= 0 {
			continue
		}
		allowed := min(part.Tokens, inputLeft)
		if part.Category == "output" {
			allowed = min(part.Tokens, r.OutputLimit)
		} else {
			inputLeft -= allowed
		}
		unit := part.Saved / float64(part.Tokens) * b.Original / total
		b.Loss += part.Tokens - allowed
		saved += float64(part.Tokens-allowed) * unit
		take := min(allowed, r.Reserved-b.Covered)
		if take <= 0 {
			continue
		}
		part.Saved = float64(take) * unit
		part.Tokens = take
		b.Parts = append(b.Parts, part)
		saved += part.Saved
		b.Covered += take
	}
	net := max(0, b.Original-saved)
	if b.Covered+b.Loss == input+out {
		net = 0
	}
	if r.Source == "benefit" && net > 0 {
		return nil, errBenefitBudget
	}
	cost.ActualCost = net
	log.ActualCost = net
	return b, nil
}
func (s *BenefitStore) persist(ctx context.Context, cmd *UsageBillingCommand) error {
	if s == nil {
		return ErrBillingServiceUnavailable
	}
	raw, err := json.Marshal(cmd)
	if err != nil {
		return err
	}
	if cmd.Benefit.Correction != nil {
		return s.persistCorrection(ctx, cmd, string(raw))
	}
	var id string
	return s.db.QueryRowContext(ctx, `UPDATE token_reservations SET state='metered',command=$4,updated_at=now() WHERE request_id=$1 AND api_key_id=$2 AND user_id=$3 AND state='sent' RETURNING request_id`, cmd.RequestID, cmd.APIKeyID, cmd.UserID, string(raw)).Scan(&id)
}
func (m *MarketingService) replay(ctx context.Context) error {
	if _, err := m.db.ExecContext(ctx, "UPDATE token_reservations SET state='review' WHERE state='sent' AND updated_at<now()-interval '1 hour'"); err != nil {
		return err
	}
	rows, err := m.db.QueryContext(ctx, `WITH retry AS (SELECT request_id FROM token_reservations WHERE state='metered' AND updated_at<now()-interval '30 seconds' ORDER BY updated_at LIMIT 40 FOR UPDATE SKIP LOCKED)
 UPDATE token_reservations r SET updated_at=now() FROM retry WHERE r.request_id=retry.request_id RETURNING r.command,r.group_id`)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	type job struct {
		cmd   UsageBillingCommand
		group int64
	}
	var jobs []job
	for rows.Next() {
		var raw []byte
		var j job
		if err = rows.Scan(&raw, &j.group); err != nil {
			return err
		}
		if err = json.Unmarshal(raw, &j.cmd); err != nil {
			return err
		}
		jobs = append(jobs, j)
	}
	if err = rows.Err(); err != nil {
		return err
	}
	for _, j := range jobs {
		result, err := m.repo.Apply(ctx, &j.cmd)
		if err != nil {
			slog.Error("benefit settlement retry", "request", j.cmd.RequestID, "error", err)
			continue
		}
		if result != nil && result.Applied {
			_ = m.billing.InvalidateUserBalance(ctx, j.cmd.UserID)
			_ = m.billing.InvalidateSubscription(ctx, j.cmd.UserID, j.group)
			_ = m.billing.InvalidateAPIKeyRateLimit(ctx, j.cmd.APIKeyID)
		}
	}
	return nil
}

var ErrBenefitCharge = errors.New("inconsistent benefit settlement")

// SettleBenefit runs in the same transaction as billing dedup, dollar effects
// and the usage log. The original reservation, never live inventory, is final.
func SettleBenefit(ctx context.Context, tx *sql.Tx, cmd *UsageBillingCommand) error {
	b := cmd.Benefit
	if b == nil || b.Log == nil || b.Log.RequestID != cmd.RequestID || b.Log.APIKeyID != cmd.APIKeyID || b.Log.UserID != cmd.UserID {
		return ErrBenefitCharge
	}
	var raw []byte
	var n, group int64
	var source, model, platform string
	var only bool
	var sub sql.NullInt64
	err := tx.QueryRowContext(ctx, `SELECT allocations,reserved,group_id,source,model,platform,benefit_only,subscription_id FROM token_reservations WHERE request_id=$1 AND api_key_id=$2 AND user_id=$3 AND state='metered' AND command->>'RequestFingerprint'=$4 FOR UPDATE`, cmd.RequestID, cmd.APIKeyID, cmd.UserID, cmd.RequestFingerprint).Scan(&raw, &n, &group, &source, &model, &platform, &only, &sub)
	if err != nil {
		return err
	}
	if b.Covered > n || b.Covered < 0 || cmd.BalanceCost < 0 || cmd.SubscriptionCost < 0 ||
		((only || source == "benefit") && (cmd.BalanceCost != 0 || cmd.SubscriptionCost != 0 || b.Log.ActualCost != 0)) ||
		(cmd.BalanceCost > 0 && source != "balance") || (cmd.SubscriptionCost > 0 && (source != "subscription" || !sub.Valid || cmd.SubscriptionID == nil || sub.Int64 != *cmd.SubscriptionID)) {
		return ErrBenefitCharge
	}
	if err = settleAllocations(ctx, tx, cmd.RequestID, raw, b); err != nil {
		return err
	}
	if b.Exceeded {
		if _, err = tx.ExecContext(ctx, `INSERT INTO token_disabled_routes(group_id,platform,model,reason,request_id)
 VALUES($1,$2,$3,'usage exceeded verified limits',$4)
 ON CONFLICT(group_id,platform,model) DO UPDATE SET request_id=excluded.request_id`, group, platform, model, cmd.RequestID); err != nil {
			return err
		}
	}
	_, err = tx.ExecContext(ctx, `UPDATE token_reservations SET state='settled',consumed=$2,original_usd=$3,saved_usd=$4,loss=$5,updated_at=now() WHERE request_id=$1`, cmd.RequestID, b.Covered, b.Original, b.Original-b.Log.ActualCost, b.Loss)
	return err
}
func releaseBenefitReview(ctx context.Context, tx *sql.Tx, request string) error {
	var raw []byte
	err := tx.QueryRowContext(ctx, "UPDATE token_reservations SET state='released',updated_at=now() WHERE request_id=$1 AND state='review' RETURNING allocations", request).Scan(&raw)
	if err != nil {
		return err
	}
	return settleAllocations(ctx, tx, request, raw, &BenefitCharge{})
}
func settleAllocations(ctx context.Context, tx *sql.Tx, request string, raw []byte, b *BenefitCharge) error {
	var allocations []BenefitAllocation
	if err := json.Unmarshal(raw, &allocations); err != nil {
		return err
	}
	parts := append([]BenefitPart(nil), b.Parts...)
	remaining := b.Covered
	for _, p := range allocations {
		take := min(remaining, p.Amount)
		left := p.Amount - take
		remaining -= take
		var expired bool
		err := tx.QueryRowContext(ctx, `UPDATE token_packs SET held=held-$2,used=used+$3,
   available=available+CASE WHEN expires_at>now() THEN $4::bigint ELSE 0 END,
   expired=expired+CASE WHEN expires_at<=now() THEN $4::bigint ELSE 0 END
   WHERE id=$1 AND held>=$2 RETURNING expires_at<=now()`, p.Pack, p.Amount, take, left).Scan(&expired)
		if err != nil {
			return err
		}
		if left > 0 {
			action := "release"
			if expired {
				action = "expire"
			}
			if _, err = tx.ExecContext(ctx, "INSERT INTO token_ledger(pack_id,event,action,amount) VALUES($1,$2,$3,$4)", p.Pack, request, action, left); err != nil {
				return err
			}
		}
		for take > 0 {
			if len(parts) == 0 || parts[0].Tokens <= 0 {
				return ErrBenefitCharge
			}
			part := &parts[0]
			n := min(take, part.Tokens)
			saved := part.Saved * float64(n) / float64(part.Tokens)
			if _, err = tx.ExecContext(ctx, "INSERT INTO token_ledger(pack_id,event,action,category,amount,saved_usd,estimated_usd) VALUES($1,$2,'consume',$3,$4,$5,$6)", p.Pack, request, part.Category, n, saved, estimatedBenefitCost(b.Log, part.Category, n)); err != nil {
				return err
			}
			take -= n
			part.Tokens -= n
			part.Saved -= saved
			if part.Tokens == 0 {
				parts = parts[1:]
			}
		}
	}
	if remaining != 0 || len(parts) != 0 {
		return ErrBenefitCharge
	}
	return nil
}

// Use category prices before group selling adjustments. A custom procurement
// total alone cannot identify the input/output split of a partial subsidy.
func estimatedBenefitCost(log *UsageLog, category string, amount int64) *float64 {
	if log == nil || log.AccountRateMultiplier == nil {
		return nil
	}
	prices := map[string]float64{"input_cost": log.InputCost, "cache_creation_cost": log.CacheCreationCost, "cache_read_cost": log.CacheReadCost, "output_cost": log.OutputCost}
	total := log.TotalCost
	if log.GroupSellingApplied {
		if log.BaseTotalCost == nil {
			return nil
		}
		total = *log.BaseTotalCost
		prices = log.BaseCostBreakdown
	}
	if log.AccountStatsCost != nil && math.Abs(*log.AccountStatsCost-total) > 1e-10 {
		return nil
	}
	key := category + "_cost"
	count := log.InputTokens
	switch category {
	case "output":
		count = log.OutputTokens
	case "cache_read":
		count = log.CacheReadTokens
	case "cache_write":
		count = log.CacheCreationTokens
		key = "cache_creation_cost"
	}
	price, ok := prices[key]
	if !ok || count <= 0 {
		return nil
	}
	value := price * float64(amount) / float64(count) * *log.AccountRateMultiplier
	return &value
}
