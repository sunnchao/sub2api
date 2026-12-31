package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"math"
	"slices"
	"strings"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/payment"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

type BenefitStore struct{ db *sql.DB }
type MarketingService struct {
	*BenefitStore
	keys      *APIKeyService
	billing   *BillingCacheService
	repo      UsageBillingRepository
	gateway   *OpenAIGatewayService
	timedOpen *TimedOpenRuntimeCache
}

// Only a verified PayG Chat Completions contract may be published. InputLimit
// is a provider-enforced ceiling including injected and protocol tokens.
type BenefitRoute struct {
	Group       int64    `json:"group"`
	Platform    string   `json:"platform"`
	Model       string   `json:"model"`
	Aliases     []string `json:"aliases,omitempty"`
	InputLimit  int64    `json:"input_limit"`
	OutputLimit int64    `json:"output_limit"`
}
type BenefitTemplate struct {
	Name   string         `json:"name"`
	Tokens int64          `json:"tokens"`
	Days   int            `json:"days"`
	Routes []BenefitRoute `json:"routes"`
}
type BenefitTier struct {
	Cents   int64             `json:"cents"`
	Rewards []BenefitTemplate `json:"rewards"`
}
type MarketingCampaign struct {
	ID         int64         `json:"id"`
	Version    int           `json:"version"`
	Name       string        `json:"name"`
	First      bool          `json:"first"`
	Priority   int           `json:"priority"`
	Mode       string        `json:"mode"`
	Starts     time.Time     `json:"starts"`
	Ends       time.Time     `json:"ends"`
	ChooseDays int           `json:"choose_days"`
	Budget     int64         `json:"budget"`
	Count      int64         `json:"count"`
	PerUser    int64         `json:"per_user"`
	Daily      int64         `json:"daily"`
	Tiers      []BenefitTier `json:"tiers"`
}

func invalidBenefit(msg string) error { return infraerrors.BadRequest("INVALID_BENEFIT", msg) }
func benefitConflict() error {
	return infraerrors.Conflict("BENEFIT_CHANGED", "Benefit state changed. Refresh and retry.")
}
func benefitJSON(v any) string { b, _ := json.Marshal(v); return string(b) }
func (t *BenefitTemplate) validate() error {
	if t.Days == 0 {
		t.Days = 30
	}
	if strings.TrimSpace(t.Name) == "" || t.Tokens <= 0 || t.Tokens > 1e13 || t.Days < 1 || t.Days > 3650 || len(t.Routes) == 0 || len(t.Routes) > 100 {
		return invalidBenefit("Invalid token pack, scope or validity")
	}
	for _, r := range t.Routes {
		if r.Group <= 0 || (r.Platform != PlatformKimi && r.Platform != PlatformDeepseek) || strings.TrimSpace(r.Model) == "" || strings.ContainsAny(r.Model, " *?") || r.InputLimit <= 0 || r.InputLimit > 1e8 || r.OutputLimit <= 0 || r.OutputLimit > 1e8 {
			return invalidBenefit("An exact model, group and verified input/output limits are required")
		}
	}
	return nil
}
func (c *MarketingCampaign) validate() error {
	if c.ChooseDays == 0 {
		c.ChooseDays = 7
	}
	if strings.TrimSpace(c.Name) == "" || c.Starts.IsZero() || !c.Ends.After(c.Starts) || c.ChooseDays < 1 || c.ChooseDays > 365 || len(c.Tiers) == 0 || len(c.Tiers) > 100 || min(c.Count, c.Daily, c.PerUser, c.Budget) < 0 || c.Budget > 9e15 || !slices.Contains([]string{"shared", "independent", "choice"}, c.Mode) {
		return invalidBenefit("Invalid campaign, dates, limits or mode")
	}
	var last int64
	for i := range c.Tiers {
		t := &c.Tiers[i]
		if t.Cents <= last || len(t.Rewards) == 0 || len(t.Rewards) > 50 || (c.Mode == "shared" && len(t.Rewards) != 1) || (c.Mode == "choice" && len(t.Rewards) < 2) {
			return invalidBenefit("Use ascending thresholds and rewards matching the selected mode")
		}
		last = t.Cents
		for j := range t.Rewards {
			if err := t.Rewards[j].validate(); err != nil {
				return err
			}
		}
		if c.Budget > 0 && t.budget(c.Mode) > c.Budget {
			return invalidBenefit("Reward exceeds campaign budget")
		}
	}
	return nil
}
func (t BenefitTier) budget(mode string) int64 {
	var n int64
	for _, r := range t.Rewards {
		if mode == "choice" {
			n = max(n, r.Tokens)
		} else {
			n += r.Tokens
		}
	}
	return n
}
func (c MarketingCampaign) tier(cents int64) (BenefitTier, int64) {
	var hit BenefitTier
	for _, t := range c.Tiers {
		if t.Cents > cents {
			return hit, t.Cents - cents
		}
		hit = t
	}
	return hit, 0
}
func (m *MarketingService) eligible(ctx context.Context, uid int64) (map[int64]bool, error) {
	groups, err := m.keys.GetPermanentAvailableGroups(ctx, uid)
	if err != nil {
		return nil, err
	}
	ids := map[int64]bool{}
	for _, g := range groups {
		ids[g.ID] = true
	}
	return ids, nil
}
func (t BenefitTier) accessible(groups map[int64]bool) bool {
	for _, r := range t.Rewards {
		if !slices.ContainsFunc(r.Routes, func(route BenefitRoute) bool { return groups[route.Group] }) {
			return false
		}
	}
	return true
}

type benefitQuery interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

func campaignsAt(ctx context.Context, q benefitQuery, at time.Time) ([]MarketingCampaign, error) {
	rows, err := q.QueryContext(ctx, `SELECT id,published_version,published FROM marketing_campaigns WHERE status='published'
 AND campaign_type='recharge_token_benefit'
 AND (published->>'starts')::timestamptz <= $1 AND (published->>'ends')::timestamptz > $1
 ORDER BY (published->>'first')::boolean DESC,(published->>'priority')::int DESC,id`, at)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var list []MarketingCampaign
	for rows.Next() {
		var c MarketingCampaign
		var spec []byte
		var id int64
		var v int
		if err := rows.Scan(&id, &v, &spec); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(spec, &c); err != nil {
			return nil, err
		}
		c.ID = id
		c.Version = v
		list = append(list, c)
	}
	return list, rows.Err()
}

// Inventory and first-payment eligibility are determined at fulfillment. The
// quoted credit and ordered campaign versions must still match at checkout.
func benefitRevision(credit float64, campaigns []MarketingCampaign) string {
	versions := make([][2]int64, len(campaigns))
	for i, c := range campaigns {
		versions[i] = [2]int64{c.ID, int64(c.Version)}
	}
	return HashUsageRequestPayload([]byte(benefitJSON([]any{credit, versions})))
}

func (m *MarketingService) snapshotOrder(ctx context.Context, tx *dbent.Client, o *dbent.PaymentOrder, revision string, groups map[int64]bool) error {
	list, err := campaignsAt(ctx, tx, o.CreatedAt)
	if err != nil {
		return err
	}
	if (len(list) > 0 && groups == nil) || (revision != "" && revision != benefitRevision(o.Amount, list)) {
		return infraerrors.Conflict("QUOTE_CHANGED", "Payment quote changed. Please confirm again.")
	}
	if len(list) == 0 {
		return nil
	}
	// Keep all thresholds for refund repricing. An inaccessible tier cannot
	// silently downgrade the purchase to a smaller reward.
	for i := range list {
		for j, t := range list[i].Tiers {
			if !t.accessible(groups) {
				list[i].Tiers[j].Rewards = nil
			}
		}
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO marketing_order_events(order_id,user_id,snapshot,quote_cents) VALUES($1,$2,$3,$4)`, o.ID, o.UserID, benefitJSON(list), int64(math.Round(o.PayAmount*100)))
	return err
}

type BenefitPreview struct {
	Revision   string      `json:"revision,omitempty"`
	Paid       int64       `json:"paid"`
	Credited   float64     `json:"credited"`
	Currency   string      `json:"currency"`
	Campaign   string      `json:"campaign,omitempty"`
	Mode       string      `json:"mode,omitempty"`
	Tier       BenefitTier `json:"tier"`
	Gap        int64       `json:"gap"`
	ChooseDays int         `json:"choose_days"`
	Restricted bool        `json:"restricted"`
	Limited    bool        `json:"limited"`
}

func (s *PaymentService) PreviewBenefits(ctx context.Context, uid int64, amount float64, method string) (*BenefitPreview, error) {
	if amount <= 0 || amount > 1e10 || method == "" || method == payment.TypeBalance {
		return nil, invalidBenefit("Invalid recharge")
	}
	cfg, err := s.configService.GetPaymentConfig(ctx)
	if err != nil {
		return nil, err
	}
	currency, err := s.configService.ValidateMethodCurrencyConsistency(ctx, NormalizeVisibleMethod(method))
	if err != nil {
		return nil, err
	}
	q := quoteRechargeBonus(cfg, amount, currency)
	_, pay, err := calculateCreateOrderPayAmountForOrderType(q.PayBase, cfg.RechargeFeeRate, currency, payment.OrderTypeBalance, cfg.SubscriptionUSDToCNYRate)
	if err != nil {
		return nil, err
	}
	p := &BenefitPreview{Paid: int64(math.Round(pay * 100)), Credited: q.Credited, Currency: currency}
	if currency != "CNY" || !cfg.Enabled || cfg.BalanceDisabled {
		return p, nil
	}
	m := s.Marketing
	list, err := campaignsAt(ctx, m.db, time.Now())
	if err != nil || len(list) == 0 {
		return p, err
	}
	p.Revision = benefitRevision(p.Credited, list)
	var first bool
	if err = m.db.QueryRowContext(ctx, "SELECT NOT EXISTS(SELECT FROM marketing_first_payments WHERE user_id=$1)", uid).Scan(&first); err != nil {
		return nil, err
	}
	groups, err := m.eligible(ctx, uid)
	if err != nil {
		return nil, err
	}
	for _, c := range list {
		if c.First && !first {
			continue
		}
		t, gap := c.tier(p.Paid)
		if t.Cents == 0 {
			if !c.Tiers[0].accessible(groups) {
				p.Restricted = true
				continue
			}
			if p.Gap == 0 || gap < p.Gap {
				p.Gap = gap
			}
			continue
		}
		if !t.accessible(groups) {
			p.Restricted = true
			continue
		}
		p.Limited = max(c.PerUser, c.Daily, c.Budget, c.Count) > 0
		ok, err := c.hasStock(ctx, m.db, uid, t.budget(c.Mode))
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		p.Campaign = c.Name
		p.Mode = c.Mode
		p.Tier = t
		p.ChooseDays = c.ChooseDays
		p.Gap = gap
		p.Restricted = false
		break
	}
	return p, nil
}

type benefitReader interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

// The grant rows are the authoritative counters across versions. Writers hold
// the stable campaign row while checking all limits and inserting the grant.
func (c MarketingCampaign) hasStock(ctx context.Context, q benefitReader, uid, n int64) (bool, error) {
	var total, user, daily, budget int64
	err := q.QueryRowContext(ctx, `SELECT count(*),count(*) FILTER(WHERE user_id=$2),
 count(*) FILTER(WHERE created_at>=date_trunc('day',now(),'Asia/Shanghai')),coalesce(sum(budget),0)
 FROM marketing_grants WHERE campaign_id=$1`, c.ID, uid).Scan(&total, &user, &daily, &budget)
	return (c.Count == 0 || total < c.Count) && (c.Daily == 0 || daily < c.Daily) && (c.PerUser == 0 || user < c.PerUser) && (c.Budget == 0 || budget <= c.Budget-n), err
}
func benefitTx(ctx context.Context, db *sql.DB, work func(*sql.Tx) error) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err = work(tx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return benefitConflict()
		}
		return err
	}
	return tx.Commit()
}
func (m *MarketingService) HasActiveCampaign(ctx context.Context) bool {
	var active bool
	err := m.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT FROM marketing_campaigns WHERE status='published' AND campaign_type='recharge_token_benefit' AND (published->>'starts')::timestamptz<=now() AND (published->>'ends')::timestamptz>now())`).Scan(&active)
	return err == nil && active
}
