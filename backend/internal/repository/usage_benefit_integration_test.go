//go:build integration

package repository

import (
	"context"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/Wei-Shaw/sub2api/internal/pkg/usagestats"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/Wei-Shaw/sub2api/migrations"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestBenefitUsageMigration(t *testing.T) {
	ctx := context.Background()
	tx, err := integrationDB.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()
	// Exercise the real migration twice against a pre-upgrade log in a private schema.
	_, err = tx.ExecContext(ctx, `CREATE SCHEMA benefit_upgrade;
		SET LOCAL search_path TO benefit_upgrade;
		CREATE TABLE usage_logs (request_id text, user_id bigint, api_key_id bigint, benefit_settled boolean);
		CREATE TABLE token_reservations AS SELECT * FROM public.token_reservations WITH NO DATA;
		INSERT INTO token_reservations (request_id,user_id,api_key_id,source,state,consumed,original_usd,saved_usd,command)
		VALUES ('full',1,2,'subscription','settled',25,0.01,0.01,'{"BalanceCost":0,"SubscriptionCost":0}'),
		       ('wallet',1,2,'balance','settled',5000,0.023,0.011,'{"BalanceCost":0.012,"SubscriptionCost":0}'),
		       ('plan',1,2,'subscription','settled',5000,0.023,0.011,'{"BalanceCost":0,"SubscriptionCost":0.012}'),
		       ('review',1,2,'benefit','review',25,0.01,0.01,'{"BalanceCost":0,"SubscriptionCost":0}'),
		       ('empty',1,2,'balance','settled',0,0,0,'{"BalanceCost":0,"SubscriptionCost":0}'),
		       ('invalid',1,2,'balance','settled',25,0.01,0.01,'{"BalanceCost":"0","SubscriptionCost":0}'),
		       ('missing',1,2,'balance','settled',25,0.01,0.01,NULL);
		INSERT INTO usage_logs SELECT request_id,user_id,api_key_id,true FROM token_reservations;
		INSERT INTO usage_logs VALUES ('full',1,3,true),('full',2,2,true),('wallet',1,2,false),('legacy',1,2,false)`)
	require.NoError(t, err)
	migration, err := migrations.FS.ReadFile("275_usage_benefit_billing_snapshot.sql")
	require.NoError(t, err)
	for range 2 {
		_, err = tx.ExecContext(ctx, string(migration))
		require.NoError(t, err)
	}
	rows, err := tx.QueryContext(ctx, `SELECT request_id, benefit_tokens, COALESCE(benefit_funding_source,''),
		benefit_original_usd, benefit_saved_usd FROM usage_logs WHERE benefit_tokens > 0 ORDER BY request_id`)
	require.NoError(t, err)
	defer func() { _ = rows.Close() }()
	type snapshot struct {
		request         string
		tokens          int64
		source          string
		original, saved float64
	}
	var snapshots []snapshot
	for rows.Next() {
		var s snapshot
		require.NoError(t, rows.Scan(&s.request, &s.tokens, &s.source, &s.original, &s.saved))
		snapshots = append(snapshots, s)
	}
	require.NoError(t, rows.Err())
	require.Equal(t, []snapshot{
		{"full", 25, "benefit", .01, .01}, {"invalid", 25, "", .01, .01}, {"missing", 25, "", .01, .01},
		{"plan", 5000, "subscription", .023, .011}, {"wallet", 5000, "balance", .023, .011},
	}, snapshots)
}

func (s *UsageLogRepoSuite) TestBenefitUsageFiltersPaginationAndTotals() {
	user := mustCreateUser(s.T(), s.client, &service.User{Email: uuid.NewString() + "@example.com"})
	key := mustCreateApiKey(s.T(), s.client, &service.APIKey{UserID: user.ID, Key: uuid.NewString()})
	other := mustCreateApiKey(s.T(), s.client, &service.APIKey{UserID: user.ID, Key: uuid.NewString()})
	account := mustCreateAccount(s.T(), s.client, &service.Account{Name: uuid.NewString()})
	now := time.Now().UTC()
	start, end := now.Add(-time.Hour), now.Add(time.Hour)
	write := func(k *service.APIKey, raw int8, source string, tokens int64, saved, cost float64, at time.Time) int64 {
		log := s.createUsageLog(user, k, account, 3000, 5000, cost, at)
		_, err := s.tx.ExecContext(s.ctx, `UPDATE usage_logs SET billing_type=$2, benefit_tokens=$3,
			benefit_funding_source=NULLIF($4,''), benefit_original_usd=$5, benefit_saved_usd=$6,
			benefit_settled=($3::bigint>0) WHERE id=$1`, log.ID, raw, tokens, source, saved+cost, saved)
		s.Require().NoError(err)
		return log.ID
	}
	legacy := write(key, 0, "", 0, 0, 0, now)
	plan := write(key, 1, "", 0, 0, .02, now)
	full := write(key, 0, "benefit", 8000, .023, 0, now)
	fullWithPlan := write(key, 1, "benefit", 8000, .023, 0, now)
	mixed := write(key, 0, "balance", 5000, .011, .012, now)
	mixedPlan := write(key, 1, "subscription", 5000, .011, .012, now)
	write(other, 0, "benefit", 8000, .023, 0, now)
	write(key, 0, "benefit", 8000, .023, 0, start.Add(-time.Hour))
	filters := UsageLogFilters{UserID: user.ID, APIKeyID: key.ID, StartTime: &start, EndTime: &end}
	for _, tc := range []struct {
		filter int8
		ids    []int64
	}{
		{0, []int64{mixed, full, legacy}}, {1, []int64{mixedPlan, fullWithPlan, plan}},
		{filterBenefitOnly, []int64{fullWithPlan, full}}, {filterBenefitBalance, []int64{mixed}},
		{filterBenefitSubscription, []int64{mixedPlan}}, {filterBalanceOnly, []int64{legacy}},
		{filterSubscriptionOnly, []int64{plan}},
	} {
		filters.BillingType = &tc.filter
		for index, id := range tc.ids {
			params := pagination.PaginationParams{Page: index + 1, PageSize: 1, SortBy: "created_at"}
			logs, page, err := s.repo.ListWithFilters(s.ctx, params, filters)
			s.Require().NoError(err)
			s.Require().EqualValues(len(tc.ids), page.Total)
			s.Require().Len(logs, 1)
			s.Require().Equal(id, logs[0].ID)
		}
		stats, err := s.repo.GetStatsWithFilters(s.ctx, filters)
		s.Require().NoError(err)
		s.Require().EqualValues(len(tc.ids), stats.TotalRequests)
		groups, err := s.repo.GetGroupStatsWithUsageFilters(s.ctx, start, end, filters)
		s.Require().NoError(err)
		s.Require().Len(groups, 1)
		s.Require().EqualValues(len(tc.ids), groups[0].Requests)
	}
	filters.BillingType = nil
	want := &usagestats.BenefitSummary{Tokens: 26000, OriginalUSD: .092, SavedUSD: .068,
		NetUSD: .024, OnlyRequests: 2, BalanceRequests: 1, SubscriptionRequests: 1}
	stats, err := s.repo.GetStatsWithFilters(s.ctx, filters)
	s.Require().NoError(err)
	s.Require().Equal(want, stats.Benefit)
	trend, err := s.repo.GetUsageTrendWithUsageFilters(s.ctx, start, end, "day", filters)
	s.Require().NoError(err)
	s.Require().Len(trend, 1)
	s.Require().Equal(want, trend[0].Benefit)
	models, err := s.repo.GetModelStatsWithUsageFiltersBySource(s.ctx, start, end, filters, usagestats.ModelSourceRequested)
	s.Require().NoError(err)
	s.Require().Len(models, 1)
	s.Require().Equal(want, models[0].Benefit)
	batch, err := s.repo.GetBatchAPIKeyUsageStats(s.ctx, []int64{key.ID, other.ID}, start, end)
	s.Require().NoError(err)
	s.Require().Equal(want.Tokens, batch[key.ID].TotalBenefitTokens)
	s.Require().Equal(want.SavedUSD, batch[key.ID].TotalBenefitSavedUSD)
	s.Require().EqualValues(8000, batch[other.ID].TotalBenefitTokens)
	dashboard, err := s.repo.GetAPIKeyDashboardStats(s.ctx, key.ID)
	s.Require().NoError(err)
	s.Require().EqualValues(34000, dashboard.TotalBenefit.Tokens)
	userDashboard, err := s.repo.GetUserDashboardStats(s.ctx, user.ID)
	s.Require().NoError(err)
	s.Require().EqualValues(8, userDashboard.TotalRequests)
	s.Require().Equal(&usagestats.BenefitSummary{
		Tokens: 42000, OriginalUSD: .138, SavedUSD: .114, NetUSD: .024,
		OnlyRequests: 4, BalanceRequests: 1, SubscriptionRequests: 1,
	}, userDashboard.TotalBenefit)
}
