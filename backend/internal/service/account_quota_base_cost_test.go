//go:build unit

package service

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func quotaBaseCostPtr(v float64) *float64 { return &v }

// 分组售价生效时，账号额度必须按基准价（而非分组售价后的 TotalCost）扣减。
func TestPostUsageBillingLegacyAccountQuotaUsesBasePrice(t *testing.T) {
	repo := &accountQuotaIncrementRepoStub{}
	postUsageBilling(context.Background(), &postUsageBillingParams{
		Cost:                  &CostBreakdown{TotalCost: 6, GroupSellingApplied: true},
		BaseTotalCost:         quotaBaseCostPtr(2),
		User:                  &User{ID: 7},
		APIKey:                &APIKey{ID: 13},
		Account:               &Account{ID: 9, Type: AccountTypeServiceAccount, Extra: map[string]any{"quota_limit": 100.0}},
		AccountRateMultiplier: 1.5,
	}, &billingDeps{accountRepo: repo})

	require.Len(t, repo.calls, 1)
	require.InDelta(t, 3.0, repo.calls[0], 1e-9, "account quota must use base price × account multiplier")
}

func TestBuildUsageBillingCommandAccountQuotaUsesBasePrice(t *testing.T) {
	tests := []struct {
		name         string
		baseCost     *float64
		groupSelling bool
		wantQuota    float64
	}{
		{
			name:         "group_selling_uses_base_total_cost",
			baseCost:     quotaBaseCostPtr(2),
			groupSelling: true,
			wantQuota:    2,
		},
		{
			name:      "legacy_falls_back_to_total_cost",
			wantQuota: 6,
		},
		{
			name:      "no_group_selling_keeps_total_cost",
			baseCost:  quotaBaseCostPtr(2),
			wantQuota: 6,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cmd := buildUsageBillingCommand("req-base-quota", nil, &postUsageBillingParams{
				Cost:                  &CostBreakdown{TotalCost: 6, ActualCost: 6, GroupSellingApplied: tt.groupSelling},
				BaseTotalCost:         tt.baseCost,
				User:                  &User{ID: 7},
				APIKey:                &APIKey{ID: 13},
				Account:               &Account{ID: 9, Type: AccountTypeServiceAccount, Extra: map[string]any{"quota_limit": 100.0}},
				AccountRateMultiplier: 1,
			})
			require.NotNil(t, cmd)
			require.InDelta(t, tt.wantQuota, cmd.AccountQuotaCost, 1e-9)
		})
	}
}

// 基准价为零时即使分组售价大于零，也不应产生账号额度消耗与阈值通知。
func TestAccountQuotaGuardsUseBasePrice(t *testing.T) {
	p := &postUsageBillingParams{
		Cost:          &CostBreakdown{TotalCost: 6, ActualCost: 6, GroupSellingApplied: true},
		BaseTotalCost: quotaBaseCostPtr(0),
		Account:       &Account{ID: 9, Type: AccountTypeServiceAccount, Extra: map[string]any{"quota_limit": 100.0}},
	}
	require.False(t, p.shouldUpdateAccountQuota())

	settings := &settingGetValueCounter{}
	notifyAccountQuota(context.Background(), &postUsageBillingParams{
		Cost:                  &CostBreakdown{TotalCost: 6, GroupSellingApplied: true},
		BaseTotalCost:         quotaBaseCostPtr(0),
		Account:               &Account{ID: 9, Type: AccountTypeServiceAccount, Extra: map[string]any{"quota_limit": 100.0}},
		AccountRateMultiplier: 1,
	}, &billingDeps{
		balanceNotifyService: NewBalanceNotifyService(NewEmailService(settings, nil), settings, nil),
	}, nil)
	require.Zero(t, settings.calls, "zero base cost must skip quota notification settings reads")
}

// 分组售价生效但基准价快照重算失败时，BaseTotalCost 为空。
// 此时账号额度必须按 0 处理，不能回退到已加价的 TotalCost。
func TestAccountQuotaFallsBackToZeroWhenBaseSnapshotMissing(t *testing.T) {
	p := &postUsageBillingParams{
		Cost:                  &CostBreakdown{TotalCost: 6, ActualCost: 6, GroupSellingApplied: true},
		Account:               &Account{ID: 9, Type: AccountTypeServiceAccount, Extra: map[string]any{"quota_limit": 100.0}},
		AccountRateMultiplier: 1,
	}
	require.Zero(t, p.accountQuotaBaseCost())
	require.False(t, p.shouldUpdateAccountQuota())

	cmd := buildUsageBillingCommand("req-base-quota-missing-snapshot", nil, &postUsageBillingParams{
		Cost:                  p.Cost,
		User:                  &User{ID: 7},
		APIKey:                &APIKey{ID: 13},
		Account:               p.Account,
		AccountRateMultiplier: 1,
	})
	require.NotNil(t, cmd)
	require.Zero(t, cmd.AccountQuotaCost)
	require.InDelta(t, 6.0, cmd.BalanceCost, 1e-9, "customer balance must still use the group selling price")

	settings := &settingGetValueCounter{}
	notifyAccountQuota(context.Background(), &postUsageBillingParams{
		Cost:                  p.Cost,
		Account:               p.Account,
		AccountRateMultiplier: 1,
	}, &billingDeps{
		balanceNotifyService: NewBalanceNotifyService(NewEmailService(settings, nil), settings, nil),
	}, nil)
	require.Zero(t, settings.calls, "missing base snapshot must skip quota notification settings reads")
}

// Nil params / nil cost must not panic when resolving the account quota base.
func TestAccountQuotaBaseCostHandlesNilParams(t *testing.T) {
	var p *postUsageBillingParams
	require.Zero(t, p.accountQuotaBaseCost())
	require.Zero(t, (&postUsageBillingParams{}).accountQuotaBaseCost())
}
