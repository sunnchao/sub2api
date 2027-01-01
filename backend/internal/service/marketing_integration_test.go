//go:build integration

package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"sync"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/migrations"
	"github.com/google/uuid"
	_ "github.com/lib/pq"
	"github.com/stretchr/testify/require"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
)

// Exercise the production trigger and row locks with independent PostgreSQL
// sessions. Only the pre-existing columns used by the migration are stubbed.
func TestMarketingLifecycle(t *testing.T) {
	ctx := context.Background()
	pg, err := tcpostgres.Run(ctx, "postgres:18.1-alpine3.23", tcpostgres.WithPassword(uuid.NewString()), tcpostgres.BasicWaitStrategies())
	require.NoError(t, err)
	t.Cleanup(func() { _ = pg.Terminate(ctx) })
	dsn, err := pg.ConnectionString(ctx, "sslmode=disable")
	require.NoError(t, err)
	db, err := sql.Open("postgres", dsn)
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	exec := func(q string, args ...any) { t.Helper(); _, err := db.Exec(q, args...); require.NoError(t, err) }
	number := func(q string, args ...any) int64 {
		t.Helper()
		var n int64
		require.NoError(t, db.QueryRow(q, args...).Scan(&n))
		return n
	}
	exec(`CREATE TABLE users (id bigint PRIMARY KEY,status text DEFAULT 'active',deleted_at timestamptz);
 CREATE TABLE groups (id bigint PRIMARY KEY,status text DEFAULT 'active',deleted_at timestamptz);
 CREATE TABLE usage_logs (id bigint PRIMARY KEY, request_id text, user_id bigint, api_key_id bigint, group_id bigint DEFAULT 0, input_tokens int DEFAULT 0, output_tokens int DEFAULT 0, total_cost numeric(20,10) DEFAULT 0, actual_cost numeric(20,10), created_at timestamptz DEFAULT now());
 CREATE TABLE api_keys(id bigint PRIMARY KEY,user_id bigint,group_id bigint,status text DEFAULT 'active',deleted_at timestamptz,expires_at timestamptz,quota int DEFAULT 0,quota_used int DEFAULT 0);
 CREATE TABLE api_key_groups(api_key_id bigint,group_id bigint);
 CREATE TABLE payment_orders(id bigint PRIMARY KEY,created_at timestamptz DEFAULT now(),user_id bigint,order_type text DEFAULT 'balance',status text DEFAULT 'PAID',amount numeric DEFAULT 100,pay_amount numeric DEFAULT 100,refund_amount numeric DEFAULT 0,paid_at timestamptz DEFAULT now(),completed_at timestamptz,expires_at timestamptz DEFAULT now()+interval '1 hour',payment_type text DEFAULT 'alipay',payment_trade_no text DEFAULT 'fixture',out_trade_no text DEFAULT 'local');
 INSERT INTO users(id) SELECT generate_series(1,10); INSERT INTO groups(id) VALUES(3),(4);
 INSERT INTO payment_orders(id,user_id,status,completed_at) VALUES(1,1,'REFUNDED',now());`)
	for _, name := range []string{
		"274_marketing_token_benefits.sql",
		"275_usage_benefit_billing_snapshot.sql",
		"276_usage_benefit_source_index_notx.sql",
		"277_usage_benefit_key_index_notx.sql",
		"278_marketing_group_timed_open.sql",
		"279_usage_logs_timed_open_index_notx.sql",
	} {
		migration, err := migrations.FS.ReadFile(name)
		require.NoError(t, err)
		exec(string(migration))
	}
	require.EqualValues(t, 1, number("SELECT order_id FROM marketing_first_payments WHERE user_id=1"))
	require.Zero(t, number("SELECT count(*) FROM marketing_order_events"))
	m := &MarketingService{BenefitStore: &BenefitStore{db: db}}
	route := BenefitRoute{Platform: PlatformDeepseek, Group: 3, Model: "deepseek-chat", InputLimit: 3000, OutputLimit: 5000, Aliases: []string{"alias"}}
	reward := BenefitTemplate{Name: "shared", Tokens: 5000, Routes: []BenefitRoute{route}}
	smaller := reward
	smaller.Tokens = 2000
	c := MarketingCampaign{Name: "campaign", Mode: "shared", First: true, Starts: time.Now().Add(-time.Hour), Ends: time.Now().Add(time.Hour), Tiers: []BenefitTier{{Cents: 5000, Rewards: []BenefitTemplate{smaller}}, {Cents: 10000, Rewards: []BenefitTemplate{reward}}}}
	publish := func(c MarketingCampaign) MarketingCampaign {
		t.Helper()
		edit := MarketingEdit{Campaign: c}
		_, err := m.Edit(ctx, 9, "campaigns", edit)
		require.NoError(t, err)
		edit.ID = number("SELECT max(id) FROM marketing_campaigns")
		edit.Version = 1
		_, err = m.Edit(ctx, 9, "publish", edit)
		require.NoError(t, err)
		live, err := campaignsAt(ctx, db, time.Now())
		require.NoError(t, err)
		for _, v := range live {
			if v.ID == edit.ID {
				return v
			}
		}
		t.Fatal("campaign missing")
		return c
	}
	c = publish(c)
	require.EqualValues(t, 2, number("SELECT count(*) FROM marketing_audit WHERE actor=9 AND target=$1 AND action IN ('campaigns','publish') AND reason<>'' AND after_value IS NOT NULL", c.ID))
	_, err = m.Edit(ctx, 9, "templates", MarketingEdit{Template: reward, Reason: "  "})
	require.NoError(t, err)
	_, err = m.Edit(ctx, 0, "templates", MarketingEdit{Template: reward, Reason: "legacy"})
	require.Error(t, err)
	require.Equal(t, 30, c.Tiers[0].Rewards[0].Days)
	order := func(id, uid int64, campaigns ...MarketingCampaign) {
		t.Helper()
		exec("INSERT INTO payment_orders(id,user_id) VALUES($1,$2)", id, uid)
		exec("INSERT INTO marketing_order_events(order_id,user_id,snapshot,quote_cents) VALUES($1,$2,$3,10000)", id, uid, benefitJSON(campaigns))
	}
	complete := func(id int64) error {
		_, err := db.Exec("UPDATE payment_orders SET status='COMPLETED',completed_at=now() WHERE id=$1", id)
		return err
	}
	race := func(a, b func() error) []error {
		var wg sync.WaitGroup
		out := make([]error, 2)
		for i, f := range []func() error{a, b} {
			wg.Add(1)
			go func() { defer wg.Done(); out[i] = f() }()
		}
		wg.Wait()
		return out
	}
	grant := func(id int64) int64 { return number("SELECT id FROM marketing_grants WHERE order_id=$1", id) }
	for _, id := range []int64{2, 3} {
		order(id, 2, c)
	}
	for _, err := range race(func() error { return complete(2) }, func() error { return complete(3) }) {
		require.NoError(t, err)
	}
	for _, id := range []int64{3, 2, 3} {
		require.NoError(t, complete(id))
		require.NoError(t, m.process(ctx, id))
	}
	require.EqualValues(t, 1, number("SELECT count(*) FROM marketing_grants WHERE user_id=2"))
	require.EqualValues(t, 1, number("SELECT count(*) FROM marketing_order_events WHERE is_first AND user_id=2"))
	order(4, 1, c)
	require.NoError(t, complete(4))
	require.NoError(t, m.process(ctx, 4))
	require.Zero(t, number("SELECT count(*) FROM marketing_grants WHERE user_id=1"))
	for i, assignment := range []string{"order_type='subscription'", "payment_type='balance'", "payment_trade_no=''", "pay_amount=0", "paid_at=NULL"} {
		id := int64(i + 100)
		order(id, 10, c)
		exec("UPDATE payment_orders SET "+assignment+" WHERE id=$1", id)
		require.NoError(t, complete(id))
	}
	require.Zero(t, number("SELECT count(*) FROM marketing_first_payments WHERE user_id=10"))
	require.EqualValues(t, 1, number("SELECT count(*) FROM marketing_order_events WHERE order_id=102 AND state='review' AND frozen"))
	_, err = m.Edit(ctx, 9, "resolve", MarketingEdit{ID: 102})
	require.NoError(t, err)
	require.EqualValues(t, 1, number("SELECT count(*) FROM marketing_order_events WHERE order_id=102 AND state='skipped' AND NOT frozen AND detail<>''"))
	choice := c
	choice.First = false
	choice.Mode = "choice"
	choice.Count = 1
	choice.Budget = 5000
	choice.Tiers = []BenefitTier{{Cents: 10000, Rewards: []BenefitTemplate{reward, smaller}}}
	choice = publish(choice)
	for _, id := range []int64{5, 6} {
		order(id, id, choice)
		require.NoError(t, complete(id))
	}
	for _, err := range race(func() error { return m.process(ctx, 5) }, func() error { return m.process(ctx, 6) }) {
		require.NoError(t, err)
	}
	uid := number("SELECT user_id FROM marketing_grants WHERE campaign_id=$1", choice.ID)
	gid := grant(uid)
	require.EqualValues(t, 1, number("SELECT count(*) FROM marketing_grants WHERE campaign_id=$1", choice.ID))
	require.Error(t, m.Choose(ctx, 1, gid, 0))
	outcomes := race(func() error { return m.Choose(ctx, uid, gid, 0) }, func() error { return m.Choose(ctx, uid, gid, 1) })
	require.NotEqual(t, outcomes[0] == nil, outcomes[1] == nil)
	item := int(number("SELECT choice FROM marketing_grants WHERE id=$1", gid))
	require.NoError(t, m.Choose(ctx, uid, gid, item))
	require.Equal(t, choice.Tiers[0].Rewards[item].Tokens, number("SELECT budget FROM marketing_grants WHERE id=$1", gid))
	choice = publish(choice)
	order(7, 7, choice)
	require.NoError(t, complete(7))
	require.NoError(t, m.process(ctx, 7))
	exec("UPDATE marketing_grants SET choose_by=now() WHERE order_id=7")
	require.NoError(t, m.sweep(ctx))
	require.Zero(t, number("SELECT budget FROM marketing_grants WHERE order_id=7"))
	c.First = false
	c = publish(c)
	order(8, 8, c)
	require.NoError(t, complete(8))
	require.NoError(t, m.sweep(ctx))
	exec("INSERT INTO api_keys(id,user_id,group_id,benefit_mode) VALUES(1,8,3,'benefit_only'),(2,8,3,'benefit_only'),(3,8,3,'auto')")
	group := int64(3)
	body := []byte(`{"model":"deepseek-chat","messages":[{"role":"user","content":"hello"}],"max_tokens":2000}`)
	reserve := func(key int64, requested string, body []byte) (*BenefitReservation, error) {
		mode := "benefit_only"
		if key == 3 {
			mode = "auto"
		}
		a := &benefitAdmission{store: m.BenefitStore, key: &APIKey{ID: key, UserID: 8, GroupID: &group, BenefitMode: mode}, requested: requested, requireFull: key != 3}
		return a.reserve(ctx, &Account{Platform: PlatformDeepseek, Type: AccountTypeAPIKey}, route.Model, body, true)
	}
	auto := &benefitAdmission{store: m.BenefitStore, key: &APIKey{ID: 3, UserID: 8, GroupID: &group, BenefitMode: "auto"}, requested: route.Model}
	_, err = auto.reserve(ctx, &Account{Platform: PlatformDeepseek, Type: AccountTypeAPIKey}, route.Model, body, false)
	require.ErrorIs(t, err, ErrBillingServiceUnavailable)
	require.Zero(t, number("SELECT count(*) FROM token_reservations"))
	_, err = reserve(1, "unknown", body)
	require.ErrorIs(t, err, errBenefitScope)
	tooLarge := []byte(`{"model":"deepseek-chat","messages":[{"role":"user","content":"hello"}],"max_tokens":5000}`)
	_, err = reserve(1, "alias", tooLarge)
	require.ErrorIs(t, err, errBenefitBudget)
	r, err := reserve(3, "alias", tooLarge)
	require.NoError(t, err)
	require.EqualValues(t, 5000, r.Reserved)
	require.Equal(t, "balance", r.Source)
	m.review(r.Request)
	_, err = m.Edit(ctx, 9, "meter", MarketingEdit{Request: r.Request, Receipt: "test-receipt"})
	require.ErrorContains(t, err, "provider usage object")
	_, err = m.Edit(ctx, 9, "release", MarketingEdit{Request: r.Request, Receipt: "test-receipt"})
	require.NoError(t, err)
	require.EqualValues(t, 1, number("SELECT count(*) FROM marketing_audit WHERE actor=9 AND action='release' AND reason LIKE '%test-receipt'"))
	results := make([]*BenefitReservation, 2)
	attempts := race(func() error { var e error; results[0], e = reserve(1, "alias", body); return e }, func() error { var e error; results[1], e = reserve(2, route.Model, body); return e })
	require.NotEqual(t, attempts[0] == nil, attempts[1] == nil, "%v", attempts)
	_, err = reserve(1, "alias", body)
	require.ErrorIs(t, err, errBenefitBudget)
	_, err = reserve(1, "unknown", body)
	require.ErrorIs(t, err, errBenefitScope, "exhausted packs cannot authorize unknown aliases")
	_, err = reserve(1, "alias", []byte(`{"model":"deepseek-chat","messages":[{"role":"user","content":"hi"}],"max_tokens":100,"tools":[]}`))
	require.ErrorIs(t, err, errBenefitScope)
	var key int64 = 1
	r = results[0]
	if r == nil {
		r = results[1]
		key = 2
	}
	exec("UPDATE payment_orders SET status='REFUND_REQUESTED' WHERE id=8")
	exec("UPDATE payment_orders SET status='REFUND_PENDING' WHERE id=8")
	exec("UPDATE payment_orders SET status='PARTIALLY_REFUNDED',refund_amount=30 WHERE id=8")
	require.NoError(t, m.process(ctx, 8))
	require.EqualValues(t, 1, number("SELECT count(*) FROM marketing_order_events WHERE order_id=8 AND state='refund_hold' AND frozen"))
	cmd := &UsageBillingCommand{RequestID: r.Request, APIKeyID: key, UserID: 8, BenefitOnly: true, Benefit: &BenefitCharge{Covered: 1500, Original: .01, Parts: []BenefitPart{{"input", 1500, .01}}, Log: &UsageLog{RequestID: r.Request, APIKeyID: key, UserID: 8}}}
	cmd.Normalize()
	require.NoError(t, m.persist(ctx, cmd))
	cmd.BalanceCost = 1
	apply := func() error { return benefitTx(ctx, db, func(tx *sql.Tx) error { return SettleBenefit(ctx, tx, cmd) }) }
	require.ErrorIs(t, apply(), ErrBenefitCharge)
	cmd.BalanceCost = 0
	require.NoError(t, apply())
	require.Error(t, apply())
	require.NoError(t, m.process(ctx, 8))
	require.EqualValues(t, 500, number("SELECT available FROM token_packs WHERE user_id=8"))
	require.EqualValues(t, 3000, number("SELECT revoked FROM token_packs WHERE user_id=8"))
	impact, err := m.refundPreview(ctx, 8, 10000)
	require.NoError(t, err)
	require.EqualValues(t, 500, impact["revoke"])
	exec("UPDATE payment_orders SET status='REFUNDED',refund_amount=100 WHERE id=8")
	require.NoError(t, m.process(ctx, 8))
	require.EqualValues(t, 1500, number("SELECT loss FROM marketing_grants WHERE order_id=8"))
	independent := c
	independent.Mode = "independent"
	independent.Tiers = []BenefitTier{{Cents: 10000, Rewards: []BenefitTemplate{smaller, reward}}}
	independent = publish(independent)
	order(9, 8, independent)
	require.NoError(t, complete(9))
	require.NoError(t, m.process(ctx, 9))
	require.NoError(t, m.process(ctx, 9))
	require.EqualValues(t, 2, number("SELECT count(*) FROM token_packs WHERE grant_id=$1", grant(9)))
	// A later contract may need a larger prompt bound. Reserve that bound
	// across both packs, with the earlier expiry still consumed first.
	exec("UPDATE token_packs SET scope=jsonb_set(scope,'{routes,0,input_limit}','4000') WHERE grant_id=$1 AND item=1", grant(9))
	exec("UPDATE payment_orders SET status='REFUNDING' WHERE id=9")
	_, err = reserve(1, "alias", body)
	require.Error(t, err)
	exec("UPDATE payment_orders SET status='COMPLETED' WHERE id=9")
	r, err = reserve(1, "alias", body)
	require.NoError(t, err)
	require.Len(t, r.Allocations, 2)
	require.EqualValues(t, 2000, r.Allocations[0].Amount)
	require.EqualValues(t, 4000, r.Allocations[1].Amount)
	require.EqualValues(t, 6000, r.Bound)
	exec("UPDATE token_packs SET expires_at=now() WHERE user_id=8")
	m.review(r.Request)
	_, err = m.Edit(ctx, 9, "release", MarketingEdit{Request: r.Request, Receipt: "test-receipt", Reason: "provider confirmed no usage"})
	require.NoError(t, err)
	require.NoError(t, m.sweep(ctx))
	require.EqualValues(t, 7000, number("SELECT sum(expired) FROM token_packs WHERE user_id=8"))
	// A second expiration after a documented adjustment must not collide
	// with the first ledger entry or block the rest of the recovery sweep.
	packID := number("SELECT id FROM token_packs WHERE grant_id=$1 AND item=1", grant(9))
	for range 2 {
		expires := time.Now().Add(time.Hour)
		_, err = m.Edit(ctx, 9, "adjust", MarketingEdit{ID: packID, Delta: 100, Expires: &expires})
		require.NoError(t, err)
		exec("UPDATE token_packs SET expires_at=now() WHERE id=$1", packID)
		require.NoError(t, m.sweep(ctx))
	}
	require.EqualValues(t, 5200, number("SELECT sum(amount) FROM token_ledger WHERE pack_id=$1 AND action='expire'", packID))
	require.EqualValues(t, 2, number("SELECT count(*) FROM marketing_audit WHERE action='adjust' AND target=$1", packID))
	// A delayed notification can only be corrected with documented evidence;
	// its original tier survives campaign pause and repeated completion.
	order(10, 8, c)
	exec("UPDATE payment_orders SET paid_at=now()+interval '2 hours' WHERE id=10")
	require.NoError(t, complete(10))
	require.NoError(t, m.process(ctx, 10))
	require.EqualValues(t, 1, number("SELECT count(*) FROM marketing_order_events WHERE order_id=10 AND state='review' AND frozen"))
	_, err = m.Edit(ctx, 9, "pause", MarketingEdit{ID: c.ID, Version: c.Version, Reason: "pause after payment"})
	require.NoError(t, err)
	require.EqualValues(t, 1, number("SELECT count(*) FROM marketing_audit WHERE action='pause' AND target=$1 AND reason='pause after payment'", c.ID))
	confirmed := time.Now().UTC()
	edit := MarketingEdit{ID: 10, ConfirmedAt: &confirmed}
	_, err = m.Edit(ctx, 9, "verify", edit)
	require.Error(t, err)
	edit.Receipt = "receipt-10"
	_, err = m.Edit(ctx, 9, "verify", edit)
	require.NoError(t, err)
	require.NoError(t, m.process(ctx, 10))
	require.NoError(t, complete(10))
	require.EqualValues(t, 1, number("SELECT count(*) FROM marketing_grants WHERE order_id=10"))
	// Simulate a dead process before it received usable metering.
	dead, err := reserve(1, "alias", body)
	require.NoError(t, err)
	exec("UPDATE token_reservations SET updated_at=now()-interval '2 hours' WHERE request_id=$1", dead.Request)
	require.NoError(t, m.sweep(ctx))
	require.EqualValues(t, 1, number("SELECT count(*) FROM token_reservations WHERE request_id=$1 AND state='review'", dead.Request))
	release := MarketingEdit{Request: dead.Request, Reason: "provider confirmed no usage", Receipt: "receipt-11"}
	_, err = m.Edit(ctx, 9, "release", release)
	require.NoError(t, err)
	_, err = m.Edit(ctx, 9, "release", release)
	require.Error(t, err)
	// A provider violating the agreed cap disables this exact route until
	// operators record evidence of revalidation. A replay cannot clear it.
	over, err := reserve(1, "alias", body)
	require.NoError(t, err)
	cmd = &UsageBillingCommand{RequestID: over.Request, APIKeyID: 1, UserID: 8, BenefitOnly: true,
		Benefit: &BenefitCharge{Exceeded: true, Loss: 100, Covered: 5000, Parts: []BenefitPart{{"input", 5000, .01}},
			Log: &UsageLog{RequestID: over.Request, APIKeyID: 1, UserID: 8}}}
	cmd.Normalize()
	require.NoError(t, m.persist(ctx, cmd))
	require.NoError(t, apply())
	require.EqualValues(t, 1, number("SELECT count(*) FROM token_disabled_routes WHERE request_id=$1", over.Request))
	resume := MarketingEdit{Request: over.Request}
	_, err = m.Edit(ctx, 9, "resume", resume)
	require.Error(t, err)
	resume.Receipt = "verification-1"
	_, err = m.Edit(ctx, 9, "resume", resume)
	require.NoError(t, err)
	_, err = m.Edit(ctx, 9, "resume", resume)
	require.Error(t, err)
	require.Zero(t, number("SELECT count(*) FROM token_disabled_routes"))
	stats, err := m.List(ctx, "stats", 0, 0, 0)
	require.NoError(t, err)
	var loss int64
	for _, row := range stats {
		var stat struct{ Loss int64 }
		require.NoError(t, json.Unmarshal(row, &stat))
		loss += stat.Loss
	}
	require.EqualValues(t, 1600, loss, "refund loss and provider overrun must each be counted once")
	// A partial refund switching canonical models cannot automatically move usage.
	changed := smaller
	changed.Routes = []BenefitRoute{{Platform: PlatformKimi, Group: 4, Model: "kimi", InputLimit: 3000, OutputLimit: 5000}}
	switched := c
	switched.Tiers = []BenefitTier{{Cents: 5000, Rewards: []BenefitTemplate{changed}}, {Cents: 10000, Rewards: []BenefitTemplate{reward}}}
	switched = publish(switched)
	order(11, 9, switched)
	require.NoError(t, complete(11))
	require.NoError(t, m.sweep(ctx))
	exec("UPDATE payment_orders SET status='REFUND_PENDING' WHERE id=11")
	require.EqualValues(t, 1, number("SELECT count(*) FROM marketing_order_events WHERE order_id=11 AND frozen"))
	exec("UPDATE payment_orders SET status='PARTIALLY_REFUNDED',refund_amount=20 WHERE id=11")
	require.NoError(t, m.process(ctx, 11))
	require.EqualValues(t, 1, number("SELECT count(*) FROM marketing_order_events WHERE order_id=11 AND frozen AND state='review'"))
	// A choice expiration can free the entire budget. A subsequent partial
	// refund must not grant an order that already lost the inventory race.
	choice.Count = 0
	choice = publish(choice)
	for _, id := range []int64{12, 13} {
		order(id, 9, choice)
		exec("UPDATE payment_orders SET pay_amount=120 WHERE id=$1", id)
		require.NoError(t, complete(id))
		require.NoError(t, m.process(ctx, id))
	}
	require.EqualValues(t, 1, number("SELECT count(*) FROM marketing_order_events WHERE order_id=13 AND state='skipped'"))
	exec("UPDATE marketing_grants SET choose_by=now() WHERE order_id=12")
	require.NoError(t, m.sweep(ctx))
	exec("UPDATE payment_orders SET status='PARTIALLY_REFUNDED',refund_amount=10 WHERE id=13")
	require.NoError(t, m.sweep(ctx))
	require.Zero(t, number("SELECT count(*) FROM marketing_grants WHERE order_id=13"))
	require.EqualValues(t, 1, number("SELECT count(*) FROM marketing_order_events WHERE order_id=13 AND state='skipped' AND NOT frozen AND NOT reconcile"))
	// A confirmed refund gets its own retry budget even if the original
	// grant exhausted all automatic retries.
	order(14, 9, choice)
	require.NoError(t, complete(14))
	exec("UPDATE marketing_order_events SET state='failed',attempts=10 WHERE order_id=14")
	exec("UPDATE payment_orders SET status='REFUNDED',refund_amount=100 WHERE id=14")
	require.NoError(t, m.sweep(ctx))
	require.EqualValues(t, 1, number("SELECT count(*) FROM marketing_order_events WHERE order_id=14 AND state='revoked' AND NOT reconcile"))
	require.Zero(t, number("SELECT count(*) FROM token_packs WHERE total<>available+used+held+expired+revoked"))
	for _, kind := range []string{"campaigns", "templates", "grants", "stats", "packs", "audit", "exceptions"} {
		list, err := m.List(ctx, kind, 0, 0, 0)
		require.NoError(t, err, kind)
		if kind == "stats" {
			var stat struct{ Orders, Paid int64 }
			require.NoError(t, json.Unmarshal(list[0], &stat))
			require.EqualValues(t, 1, stat.Orders)
			require.EqualValues(t, 12000, stat.Paid)
		}
	}
	for _, kind := range []string{"grants", "packs", "orders", "ledger", "usage", "summary"} {
		list, err := m.List(ctx, kind, 8, 0, 0)
		require.NoError(t, err, kind)
		require.NotEmpty(t, list, kind)
		for _, row := range list {
			var fields map[string]json.RawMessage
			require.NoError(t, json.Unmarshal(row, &fields))
			require.NotContains(t, fields, "estimated_usd")
			require.NotContains(t, fields, "loss")
			require.NotContains(t, fields, "budget")
		}
	}
	otherLedger, err := m.List(ctx, "ledger", 9, packID, 0)
	require.NoError(t, err)
	require.Empty(t, otherLedger)
	for _, action := range []string{"freeze", "unfreeze", "revoke"} {
		_, err = m.Edit(ctx, 9, action, MarketingEdit{ID: packID})
		require.NoError(t, err, action)
	}
	order(15, 9, choice)
	exec("UPDATE marketing_order_events SET state='failed',attempts=10 WHERE order_id=15")
	_, err = m.Edit(ctx, 9, "retry", MarketingEdit{ID: 15})
	require.NoError(t, err)
	require.Zero(t, number("SELECT attempts FROM marketing_order_events WHERE order_id=15"))
	_, err = m.Edit(ctx, 9, "end", MarketingEdit{ID: c.ID, Version: c.Version})
	require.NoError(t, err)
	require.Zero(t, number("SELECT count(*) FROM marketing_audit WHERE actor<>9 OR btrim(reason)='' OR after_value IS NULL"))
}
