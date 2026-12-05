//go:build unit

package repository

import (
	"context"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestBatchLoadGroupSellingPricingRulesLoadsAllPricingFields(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })

	now := time.Now()
	mock.ExpectQuery("SELECT id, channel_id, name, group_ids").
		WithArgs(sqlmock.AnyArg()).
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "channel_id", "name", "group_ids", "sort_order", "rate_multiplier", "created_at", "updated_at",
		}).AddRow(9, 1, "special", "{10}", 0, nil, now, now))
	mock.ExpectQuery("SELECT id, rule_id, platform, models, billing_mode").
		WithArgs(sqlmock.AnyArg()).
		WillReturnRows(sqlmock.NewRows(make([]string, 25)).AddRow(
			51, 9, "openai", []byte(`["gpt-image-2"]`), "token", 1.25,
			0.01, 0.02, 0.03, 0.04, 0.05, 0.006,
			1.5, 1.2, 2.0, []byte(`{"high":1.8}`),
			0.07, 0.08, 0.009, 0.1, 0.11,
			0.12, []byte(`{"timezone":"UTC","periods":[{"start_time":"01:00","end_time":"02:00","multiplier":1.5}]}`), now, now,
		))
	mock.ExpectQuery("SELECT id, pricing_id, min_tokens, max_tokens, tier_label").
		WithArgs(sqlmock.AnyArg()).
		WillReturnRows(sqlmock.NewRows(make([]string, 24)).AddRow(
			101, 51, 0, 1000, "small",
			0.013, 0.023, 0.033, 0.043, 0.053, 0.0063,
			0.073, 0.083, 0.0093, 0.103, 0.113,
			1.1, 1.2, 1.3, 1.4, 0.123, 0, now, now,
		))

	rules, err := (&channelRepository{db: db}).batchLoadGroupSellingPricingRules(context.Background(), []int64{1})
	require.NoError(t, err)
	require.Len(t, rules[1], 1)
	require.Len(t, rules[1][0].Pricing, 1)
	pricing := rules[1][0].Pricing[0]
	require.Equal(t, testGroupSellingPricingPtr(1.25), pricing.RateMultiplier)
	require.Equal(t, testGroupSellingPricingPtr(1.5), pricing.FastMultiplier)
	require.Equal(t, testGroupSellingPricingPtr(1.2), pricing.FlexMultiplier)
	require.Equal(t, testGroupSellingPricingPtr(2), pricing.UltrafastMultiplier)
	require.NotNil(t, pricing.TimePricing)
	require.Len(t, pricing.Intervals, 1)
	require.Equal(t, testGroupSellingPricingPtr(0.073), pricing.Intervals[0].ImageInputPrice)
	require.Equal(t, testGroupSellingPricingPtr(0.103), pricing.Intervals[0].AudioInputPrice)
	require.Equal(t, testGroupSellingPricingPtr(1.4), pricing.Intervals[0].CacheReadMultiplier)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestReplaceGroupSellingPricingRulesPersistsIntervalsAndTierMultipliers(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })

	now := time.Now()
	mock.ExpectBegin()
	tx, err := db.Begin()
	require.NoError(t, err)
	mock.ExpectExec("DELETE FROM channel_group_selling_pricing_rules WHERE channel_id = \\$1").
		WithArgs(int64(1)).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery("INSERT INTO channel_group_selling_pricing_rules").
		WithArgs(sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg()).
		WillReturnRows(sqlmock.NewRows([]string{"id", "created_at", "updated_at"}).AddRow(9, now, now))
	mock.ExpectQuery("INSERT INTO channel_group_selling_model_pricing").
		WithArgs(
			sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(),
			sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(),
			sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(),
			sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(),
		).
		WillReturnRows(sqlmock.NewRows([]string{"id", "created_at", "updated_at"}).AddRow(51, now, now))
	mock.ExpectQuery("INSERT INTO channel_group_selling_pricing_intervals").
		WithArgs(
			sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(),
			sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(),
			sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(),
			sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(),
		).
		WillReturnRows(sqlmock.NewRows([]string{"id", "created_at", "updated_at"}).AddRow(101, now, now))
	mock.ExpectCommit()

	pricing := service.ChannelModelPricing{
		Platform: "openai", Models: []string{"gpt-image-2"}, BillingMode: service.BillingModeToken,
		RateMultiplier: testGroupSellingPricingPtr(1.25),
		FastMultiplier: testGroupSellingPricingPtr(1.5), FlexMultiplier: testGroupSellingPricingPtr(1.2),
		UltrafastMultiplier: testGroupSellingPricingPtr(2),
		Intervals: []service.PricingInterval{{
			MinTokens: 0, MaxTokens: testGroupSellingPricingIntPtr(1000),
			ImageInputPrice: testGroupSellingPricingPtr(0.073), AudioInputPrice: testGroupSellingPricingPtr(0.103),
			CacheReadMultiplier: testGroupSellingPricingPtr(1.4),
		}},
	}
	rule := service.GroupSellingPricingRule{
		Name: "special", GroupIDs: []int64{10}, Pricing: []service.ChannelModelPricing{pricing},
	}
	rules := []service.GroupSellingPricingRule{rule}
	err = replaceGroupSellingPricingRulesTx(context.Background(), tx, 1, rules)
	require.NoError(t, err)
	require.Equal(t, int64(51), rules[0].Pricing[0].ID)
	require.Equal(t, int64(101), rules[0].Pricing[0].Intervals[0].ID)
	require.NoError(t, tx.Commit())
	require.NoError(t, mock.ExpectationsWereMet())
}

func testGroupSellingPricingPtr(value float64) *float64 { return &value }

func testGroupSellingPricingIntPtr(value int) *int { return &value }
