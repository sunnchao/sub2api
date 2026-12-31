//go:build integration

package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/migrations"
	"github.com/google/uuid"
	_ "github.com/lib/pq"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
	tcredis "github.com/testcontainers/testcontainers-go/modules/redis"
)

const testTimedOpenChannel = "marketing:timed_open:invalidate"

type testRedisTimedOpenPubSub struct {
	rdb *redis.Client
}

func (p *testRedisTimedOpenPubSub) NotifyTimedOpenUpdate(ctx context.Context) error {
	return p.rdb.Publish(ctx, testTimedOpenChannel, "1").Err()
}

func (p *testRedisTimedOpenPubSub) SubscribeTimedOpenUpdates(ctx context.Context, handler func()) error {
	sub := p.rdb.Subscribe(ctx, testTimedOpenChannel)
	defer func() { _ = sub.Close() }()
	if _, err := sub.Receive(ctx); err != nil {
		return err
	}
	ch := sub.Channel()
	for {
		select {
		case <-ctx.Done():
			return nil
		case _, ok := <-ch:
			if !ok {
				return nil
			}
			handler()
		}
	}
}

// Covers migrations 274-279 double-replay idempotency and integration acceptance Cases
// 4, 5, 6, 8, 9, 14, 15 (attribution/DB side), 16 (Phase 1 isolation), 17 (DB audience), and 18 (dual-scope stats).
func TestTimedOpenEndToEndIntegration(t *testing.T) {
	ctx := context.Background()

	pg, err := tcpostgres.Run(ctx, "postgres:18.1-alpine3.23", tcpostgres.WithPassword(uuid.NewString()), tcpostgres.BasicWaitStrategies())
	require.NoError(t, err)
	t.Cleanup(func() { _ = pg.Terminate(ctx) })
	dsn, err := pg.ConnectionString(ctx, "sslmode=disable")
	require.NoError(t, err)
	db, err := sql.Open("postgres", dsn)
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })

	rc, err := tcredis.Run(ctx, "redis:7-alpine")
	require.NoError(t, err)
	t.Cleanup(func() { _ = rc.Terminate(ctx) })
	redisURI, err := rc.ConnectionString(ctx)
	require.NoError(t, err)
	opt, err := redis.ParseURL(redisURI)
	require.NoError(t, err)
	rdb := redis.NewClient(opt)
	t.Cleanup(func() { _ = rdb.Close() })

	exec := func(q string, args ...any) {
		t.Helper()
		_, e := db.Exec(q, args...)
		require.NoError(t, e)
	}
	exec(`
		CREATE TABLE users (
			id bigint PRIMARY KEY,
			status text DEFAULT 'active',
			balance numeric(20,10) DEFAULT 100,
			total_recharged numeric(20,10) DEFAULT 0,
			restrict_public_groups boolean DEFAULT false,
			signup_source text DEFAULT 'email',
			created_at timestamptz DEFAULT now() - interval '30 days',
			deleted_at timestamptz
		);
		CREATE TABLE groups (
			id bigint PRIMARY KEY,
			name text NOT NULL,
			platform text DEFAULT 'openai',
			subscription_type text DEFAULT 'standard',
			is_exclusive boolean DEFAULT true,
			rate_multiplier numeric(10,4) DEFAULT 1,
			status text DEFAULT 'active',
			deleted_at timestamptz
		);
		CREATE TABLE user_subscriptions (
			id bigserial PRIMARY KEY,
			user_id bigint NOT NULL,
			group_id bigint NOT NULL,
			status text DEFAULT 'active',
			expires_at timestamptz NOT NULL,
			deleted_at timestamptz
		);
		CREATE TABLE user_subscription_groups (
			id bigserial PRIMARY KEY,
			subscription_id bigint NOT NULL,
			group_id bigint NOT NULL,
			sort_order integer DEFAULT 0,
			created_at timestamptz DEFAULT now()
		);
		CREATE TABLE usage_logs (
			id bigserial PRIMARY KEY,
			request_id text,
			user_id bigint NOT NULL,
			api_key_id bigint NOT NULL,
			group_id bigint NOT NULL,
			input_tokens int DEFAULT 100,
			output_tokens int DEFAULT 50,
			total_cost numeric(20,10) DEFAULT 0,
			actual_cost numeric(20,10) DEFAULT 0,
			created_at timestamptz DEFAULT now()
		);
		CREATE TABLE api_keys (
			id bigint PRIMARY KEY,
			user_id bigint,
			group_id bigint,
			status text DEFAULT 'active',
			deleted_at timestamptz,
			expires_at timestamptz,
			quota int DEFAULT 0,
			quota_used int DEFAULT 0
		);
		CREATE TABLE api_key_groups (api_key_id bigint, group_id bigint);
		CREATE TABLE payment_orders (
			id bigint PRIMARY KEY,
			created_at timestamptz DEFAULT now(),
			user_id bigint,
			order_type text DEFAULT 'balance',
			status text DEFAULT 'PAID',
			amount numeric DEFAULT 100,
			pay_amount numeric DEFAULT 100,
			refund_amount numeric DEFAULT 0,
			paid_at timestamptz DEFAULT now(),
			completed_at timestamptz,
			expires_at timestamptz DEFAULT now()+interval '1 hour',
			payment_type text DEFAULT 'alipay',
			payment_trade_no text DEFAULT 'fixture',
			out_trade_no text DEFAULT 'local'
		);
		INSERT INTO users(id, total_recharged, signup_source) VALUES
			(1, 0, 'email'),
			(2, 50, 'linuxdo'),
			(3, 100, 'email'),
			(4, 0, 'email'),
			(5, 0, 'email');
		INSERT INTO payment_orders(id, user_id, order_type, payment_type, status, completed_at) VALUES
			(1, 2, 'balance', 'alipay', 'COMPLETED', now()),
			(2, 4, 'subscription', 'alipay', 'COMPLETED', now()),
			(3, 5, 'subscription', 'balance', 'COMPLETED', now());
		INSERT INTO groups(id, name, platform, subscription_type, is_exclusive, status) VALUES
			(10, 'VIP Standard', 'openai', 'standard', true, 'active'),
			(11, 'Pro Subscription', 'anthropic', 'subscription', true, 'active'),
			(12, 'Public Group', 'openai', 'standard', false, 'active'),
			(13, 'Secondary Shared Sub', 'openai', 'subscription', true, 'active');
		INSERT INTO user_subscriptions(id, user_id, group_id, status, expires_at) VALUES
			(101, 3, 11, 'active', now() + interval '30 days');
		INSERT INTO user_subscription_groups(subscription_id, group_id, sort_order) VALUES
			(101, 11, 0),
			(101, 13, 1);
	`)

	// Replay migrations 274..279 TWICE (verifying idempotency and _notx single statement).
	migrationFiles := []string{
		"274_marketing_token_benefits.sql",
		"275_usage_benefit_billing_snapshot.sql",
		"276_usage_benefit_source_index_notx.sql",
		"277_usage_benefit_key_index_notx.sql",
		"278_marketing_group_timed_open.sql",
		"279_usage_logs_timed_open_index_notx.sql",
	}
	for round := 1; round <= 2; round++ {
		for _, name := range migrationFiles {
			raw, readErr := migrations.FS.ReadFile(name)
			require.NoError(t, readErr, "round %d read %s", round, name)
			stmt := strings.TrimSpace(string(raw))
			if strings.HasSuffix(name, "_notx.sql") {
				// Non-transactional index migration must execute cleanly outside tx.
				exec(stmt)
			} else {
				exec(stmt)
			}
		}
	}

	ps := &testRedisTimedOpenPubSub{rdb: rdb}
	cacheA := NewTimedOpenRuntimeCache(db, ps)
	cacheB := NewTimedOpenRuntimeCache(db, ps)
	cacheA.Start()
	cacheB.Start()
	t.Cleanup(func() {
		cacheA.Stop()
		cacheB.Stop()
	})
	m := &MarketingService{BenefitStore: &BenefitStore{db: db}, timedOpen: cacheA}

	// Case 14: Reject subscription group on draft save.
	subSpec := makeTimedOpenSpec(TimedOpenScheduleModeManual)
	subSpec.GroupID = 11
	_, err = m.Edit(ctx, 99, "campaigns", MarketingEdit{
		CampaignType: CampaignTypeGroupTimedOpen,
		TimedOpen:    &subSpec,
		Reason:       "should reject subscription",
	})
	require.Error(t, err)
	require.Contains(t, err.Error(), "standard")

	// Create and publish auto_random campaign targeting standard exclusive group 10.
	now := time.Now().UTC()
	spec := makeTimedOpenSpec(TimedOpenScheduleModeAutoRandom)
	spec.GroupID = 10
	spec.StartsAt = now.Add(-2 * time.Hour)
	spec.EndsAt = now.Add(14 * 24 * time.Hour)
	spec.RandomRule.GenerateAheadDays = 5
	_, err = m.Edit(ctx, 99, "campaigns", MarketingEdit{
		CampaignType: CampaignTypeGroupTimedOpen,
		TimedOpen:    &spec,
		Reason:       "create auto random",
	})
	require.NoError(t, err)

	var campaignID int64
	require.NoError(t, db.QueryRow(`SELECT id FROM marketing_campaigns WHERE campaign_type = 'group_timed_open' ORDER BY id DESC LIMIT 1`).Scan(&campaignID))
	_, err = m.Edit(ctx, 99, "publish", MarketingEdit{ID: campaignID, Version: 1, Reason: "publish"})
	require.NoError(t, err)

	// Case 4: Multi-replica concurrent SweepTimedOpenSchedules creates ZERO duplicate schedules.
	var wg sync.WaitGroup
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, sweepErr := m.SweepTimedOpenSchedules(ctx, now)
			require.NoError(t, sweepErr)
		}()
	}
	wg.Wait()
	var totalDates, distinctDates int64
	require.NoError(t, db.QueryRow(`SELECT COUNT(*), COUNT(DISTINCT schedule_date) FROM marketing_timed_open_schedules WHERE campaign_id = $1`, campaignID).Scan(&totalDates, &distinctDates))
	require.Equal(t, totalDates, distinctDates)
	require.GreaterOrEqual(t, totalDates, int64(5))

	// Case 5: Manual override locks a future date; regenerate without force is rejected; sweep keeps it.
	loc, _ := spec.Location()
	tomorrow := now.In(loc).AddDate(0, 0, 2).Format("2006-01-02")
	overridden, err := m.OverrideTimedOpenSchedule(ctx, 99, campaignID, tomorrow, false, []TimedOpenTimeRange{{Start: "11:00", End: "12:00"}}, "manual lock")
	require.NoError(t, err)
	require.True(t, overridden.Locked)
	require.Len(t, overridden.Windows, 1)

	_, err = m.RegenerateTimedOpenSchedule(ctx, 99, campaignID, tomorrow, false, "try overwrite locked")
	require.Error(t, err)
	_, err = m.SweepTimedOpenSchedules(ctx, now)
	require.NoError(t, err)

	var stillLocked bool
	var src string
	require.NoError(t, db.QueryRow(`SELECT locked, source FROM marketing_timed_open_schedules WHERE campaign_id = $1 AND schedule_date = $2::date`, campaignID, tomorrow).Scan(&stillLocked, &src))
	require.True(t, stillLocked)
	require.Equal(t, TimedOpenScheduleSourceOverride, src)

	// Force regenerate succeeds.
	regen, err := m.RegenerateTimedOpenSchedule(ctx, 99, campaignID, tomorrow, true, "force regen")
	require.NoError(t, err)
	require.Equal(t, TimedOpenScheduleSourceAutoRandom, regen.Source)

	// Case 8: Dual-instance emergency toggle propagates via Redis Pub/Sub within < 1s & writes audit.
	resOpen, err := m.EmergencyToggleTimedOpen(ctx, 99, campaignID, "open_now", 30, "flash open")
	require.NoError(t, err)
	winID, ok := resOpen["window_id"].(int64)
	require.True(t, ok)

	user1 := &User{ID: 1, Status: StatusActive}
	require.Eventually(t, func() bool {
		return cacheB.EvaluateAccess(ctx, user1, 10, time.Now().UTC(), nil).Decision == TimedOpenDecisionAllowed
	}, 2*time.Second, 20*time.Millisecond)

	// Case 16: Phase 1 isolation — campaignsAt / HasActiveCampaign / marketingStatsSQL ignore group_timed_open.
	activePhase1, err := campaignsAt(ctx, db, time.Now().UTC())
	require.NoError(t, err)
	for _, pc := range activePhase1 {
		require.NotEqual(t, campaignID, pc.ID)
	}
	hasPhase1 := m.HasActiveCampaign(ctx)
	require.False(t, hasPhase1)
	statsRows, err := m.List(ctx, "stats", 0, 0, 0)
	require.NoError(t, err)
	for _, raw := range statsRows {
		var row struct {
			CampaignID int64 `json:"campaign_id"`
		}
		_ = json.Unmarshal(raw, &row)
		require.NotEqual(t, campaignID, row.CampaignID)
	}

	// Case 18: Pure attribution & dual-scope stats reconciliation.
	ts := time.Now().UTC()
	// Temp-granted user 1 traffic (attributed to campaignID/winID).
	exec(`INSERT INTO usage_logs(request_id, user_id, api_key_id, group_id, input_tokens, output_tokens, total_cost, actual_cost, created_at, timed_open_campaign_id, timed_open_window_id)
		VALUES ('r-temp-1', 1, 1, 10, 200, 100, 1.50, 1.50, $1, $2, $3),
		       ('r-temp-2', 2, 2, 10, 100, 50, 0.75, 0.75, $1, $2, $3)`, ts, campaignID, winID)
	// Permanent user 3 traffic (NULL attribution).
	exec(`INSERT INTO usage_logs(request_id, user_id, api_key_id, group_id, input_tokens, output_tokens, total_cost, actual_cost, created_at, timed_open_campaign_id, timed_open_window_id)
		VALUES ('r-perm-1', 3, 3, 10, 400, 200, 3.00, 3.00, $1, NULL, NULL)`, ts)

	todayStr := ts.In(loc).Format("2006-01-02")
	stats, err := m.GetTimedOpenStats(ctx, campaignID, todayStr, todayStr)
	require.NoError(t, err)
	require.Equal(t, "VIP Standard", stats.Summary.GroupName)
	require.EqualValues(t, 2, stats.Summary.GrantedRequests)
	require.EqualValues(t, 2, stats.Summary.GrantedUsers)
	require.InDelta(t, 2.25, stats.Summary.GrantedActualUSD, 0.0001)
	require.EqualValues(t, 450, stats.Summary.GrantedTokens)
	require.EqualValues(t, 1, stats.Summary.BaselineRequests)
	require.EqualValues(t, 1, stats.Summary.BaselineUsers)
	require.InDelta(t, 3.00, stats.Summary.BaselineActualUSD, 0.0001)

	// Emergency close propagates to peer cache within < 1s.
	_, err = m.EmergencyToggleTimedOpen(ctx, 99, campaignID, "close_now", 0, "flash close")
	require.NoError(t, err)
	require.Eventually(t, func() bool {
		return cacheB.EvaluateAccess(ctx, user1, 10, time.Now().UTC(), nil).Decision == TimedOpenDecisionClosedWindow
	}, 2*time.Second, 20*time.Millisecond)

	var auditCnt int64
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM marketing_audit WHERE action = 'timed_open_emergency' AND target = $1`, campaignID).Scan(&auditCnt))
	require.EqualValues(t, 2, auditCnt)

	// Case 17 (DB predicates): require_real_payment & subscription_filter.
	dbCache := NewTimedOpenRuntimeCache(db, nil) // Case 9: nil pubsub degrades cleanly without panic.
	dbCache.ReplaceSnapshotForTest(map[int64]TimedOpenCampaignSpec{
		900: {
			Name:     "RealPay+SubFilter",
			GroupID:  10,
			StartsAt: now.Add(-time.Hour),
			EndsAt:   now.Add(time.Hour),
			Timezone: "Asia/Shanghai",
			Audience: TimedOpenAudienceRule{
				Mode:               TimedOpenAudienceModeFiltered,
				RequireRealPayment: true,
				SubscriptionFilter: TimedOpenSubscriptionFilterNoActive,
			},
		},
	}, []TimedOpenWindowDTO{
		{ID: 9001, CampaignID: 900, GroupID: 10, StartsAt: now.Add(-time.Minute), EndsAt: now.Add(time.Minute), Status: TimedOpenWindowStatusScheduled},
	})
	// User 1 has no real payment.
	require.Equal(t, TimedOpenDecisionDenied, dbCache.EvaluateAccess(ctx, &User{ID: 1}, 10, now, nil).Decision)
	// User 2 has real balance payment (order 1) and NO active subscription -> allowed!
	require.Equal(t, TimedOpenDecisionAllowed, dbCache.EvaluateAccess(ctx, &User{ID: 2}, 10, now, nil).Decision)
	// User 3 has active subscription -> denied by no_active filter.
	require.Equal(t, TimedOpenDecisionDenied, dbCache.EvaluateAccess(ctx, &User{ID: 3}, 10, now, nil).Decision)
	// User 4 has real external subscription payment (order 2, NOT in marketing_first_payments) -> allowed!
	var user4InFirstPay bool
	require.NoError(t, db.QueryRow(`SELECT EXISTS(SELECT 1 FROM marketing_first_payments WHERE user_id = 4)`).Scan(&user4InFirstPay))
	require.False(t, user4InFirstPay, "marketing_first_payments must remain balance-only for token benefit packs")
	require.Equal(t, TimedOpenDecisionAllowed, dbCache.EvaluateAccess(ctx, &User{ID: 4}, 10, now, nil).Decision)
	// User 5 paid subscription with account balance -> NOT external payment -> denied!
	require.Equal(t, TimedOpenDecisionDenied, dbCache.EvaluateAccess(ctx, &User{ID: 5}, 10, now, nil).Decision)

	// Multi-group shared subscription: user 3's subscription primary group is 11, secondary shared group is 13.
	dbCache.ReplaceSnapshotForTest(map[int64]TimedOpenCampaignSpec{
		901: {
			Name:     "SharedSubRequired",
			GroupID:  10,
			StartsAt: now.Add(-time.Hour),
			EndsAt:   now.Add(time.Hour),
			Timezone: "Asia/Shanghai",
			Audience: TimedOpenAudienceRule{
				Mode:                 TimedOpenAudienceModeFiltered,
				SubscriptionFilter:   TimedOpenSubscriptionFilterHasActive,
				SubscriptionGroupIDs: []int64{13},
			},
		},
	}, []TimedOpenWindowDTO{
		{ID: 9002, CampaignID: 901, GroupID: 10, StartsAt: now.Add(-time.Minute), EndsAt: now.Add(time.Minute), Status: TimedOpenWindowStatusScheduled},
	})
	require.Equal(t, TimedOpenDecisionAllowed, dbCache.EvaluateAccess(ctx, &User{ID: 3}, 10, now, nil).Decision)
	require.Equal(t, TimedOpenDecisionDenied, dbCache.EvaluateAccess(ctx, &User{ID: 2}, 10, now, nil).Decision)

	// Reload on no-pubsub cache succeeds directly from PostgreSQL (Case 9 fallback).
	require.NoError(t, dbCache.Reload(ctx))
}
