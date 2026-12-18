//go:build unit

package service

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// newGroupSellingBaseCostChannelServiceForTest 构造一个同时命中渠道定价与
// 渠道级分组售价规则的缓存。渠道定价为基准价，分组售价规则在其上乘倍率。
func newGroupSellingBaseCostChannelServiceForTest(
	groupID int64,
	platform string,
	model string,
	inputPrice float64,
	outputPrice float64,
	sellingMultiplier float64,
) *ChannelService {
	cache := newEmptyChannelCache()
	cache.pricingByGroupModel[channelModelKey{
		groupID: groupID, platform: platform, model: model,
	}] = &ChannelModelPricing{
		Platform:    platform,
		Models:      []string{model},
		BillingMode: BillingModeToken,
		InputPrice:  &inputPrice,
		OutputPrice: &outputPrice,
	}
	cache.channelByGroupID[groupID] = &Channel{
		ID:                         1,
		Status:                     StatusActive,
		ApplyPricingToAccountStats: true,
	}
	cache.groupPlatform[groupID] = platform
	cache.groupSellingByGroupID[groupID] = []*GroupSellingPricingRule{{
		GroupIDs:       []int64{groupID},
		RateMultiplier: &sellingMultiplier,
	}}
	cache.loadedAt = time.Now()

	cs := &ChannelService{}
	cs.cache.Store(cache)
	return cs
}

// newGroupSellingExplicitPricingChannelServiceForTest 构造基准价显式为 0、
// 分组售价使用逐模型显式定价（非倍率）的缓存。用于验证零基准价不会被
// 账号统计或账号额度误判为"未定价"而回退到目录价。
func newGroupSellingExplicitPricingChannelServiceForTest(
	groupID int64,
	platform string,
	model string,
	sellingInputPrice float64,
	sellingOutputPrice float64,
) *ChannelService {
	baseInput, baseOutput := 0.0, 0.0
	cache := newEmptyChannelCache()
	cache.pricingByGroupModel[channelModelKey{
		groupID: groupID, platform: platform, model: model,
	}] = &ChannelModelPricing{
		Platform:    platform,
		Models:      []string{model},
		BillingMode: BillingModeToken,
		InputPrice:  &baseInput,
		OutputPrice: &baseOutput,
	}
	cache.channelByGroupID[groupID] = &Channel{
		ID:                         1,
		Status:                     StatusActive,
		ApplyPricingToAccountStats: true,
	}
	cache.groupPlatform[groupID] = platform
	cache.groupSellingByGroupID[groupID] = []*GroupSellingPricingRule{{
		GroupIDs: []int64{groupID},
		Pricing: []ChannelModelPricing{{
			Models:      []string{model},
			BillingMode: BillingModeToken,
			InputPrice:  &sellingInputPrice,
			OutputPrice: &sellingOutputPrice,
		}},
	}}
	cache.loadedAt = time.Now()

	cs := &ChannelService{}
	cs.cache.Store(cache)
	return cs
}

func TestGatewayRecordUsage_GroupSellingKeepsBasePriceSnapshot(t *testing.T) {
	var (
		groupID    = int64(123)
		model      = "claude-sonnet-4"
		baseInput  = 2e-6
		baseOutput = 10e-6
		selling    = 2.0
	)
	pricingAt := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

	usageRepo := &openAIRecordUsageLogRepoStub{inserted: true}
	userRepo := &openAIRecordUsageUserRepoStub{}
	svc := newGatewayRecordUsageServiceForTest(usageRepo, userRepo, &openAIRecordUsageSubRepoStub{})
	svc.channelService = newGroupSellingBaseCostChannelServiceForTest(
		groupID, PlatformAnthropic, model, baseInput, baseOutput, selling,
	)
	svc.resolver = NewModelPricingResolver(svc.channelService, svc.billingService)

	err := svc.RecordUsage(context.Background(), &RecordUsageInput{
		Result: &ForwardResult{
			RequestID: "gateway_group_selling_base_snapshot",
			Usage:     ClaudeUsage{InputTokens: 1_000_000},
			Model:     model,
			Duration:  time.Second,
		},
		APIKey: &APIKey{
			ID:      1001,
			GroupID: &groupID,
			Group:   &Group{ID: groupID, Platform: PlatformAnthropic, RateMultiplier: 1},
		},
		User:      &User{ID: 2001},
		Account:   &Account{ID: 3001, Platform: PlatformAnthropic},
		PricingAt: pricingAt,
	})
	require.NoError(t, err)
	require.NotNil(t, usageRepo.lastLog)

	log := usageRepo.lastLog
	require.InDelta(t, 4.0, log.TotalCost, 1e-9, "customer total must include group selling")
	require.InDelta(t, 4.0, log.ActualCost, 1e-9)
	require.NotNil(t, log.BaseTotalCost)
	require.InDelta(t, 2.0, *log.BaseTotalCost, 1e-9, "base snapshot must exclude group selling")
	require.InDelta(t, 2.0, log.BaseCostBreakdown["input_cost"], 1e-9)
	require.True(t, log.GroupSellingApplied)
	require.NotNil(t, log.AccountStatsCost)
	require.InDelta(t, 2.0, *log.AccountStatsCost, 1e-9, "account stats must use base price")
}

func TestOpenAIRecordUsage_GroupSellingKeepsBasePriceSnapshot(t *testing.T) {
	var (
		groupID    = int64(124)
		model      = "gpt-5.1"
		baseInput  = 2e-6
		baseOutput = 10e-6
		selling    = 2.0
	)
	pricingAt := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

	usageRepo := &openAIRecordUsageLogRepoStub{inserted: true}
	userRepo := &openAIRecordUsageUserRepoStub{}
	svc := newOpenAIRecordUsageServiceForTest(usageRepo, userRepo, &openAIRecordUsageSubRepoStub{}, nil)
	svc.channelService = newGroupSellingBaseCostChannelServiceForTest(
		groupID, PlatformOpenAI, model, baseInput, baseOutput, selling,
	)
	svc.resolver = NewModelPricingResolver(svc.channelService, svc.billingService)

	err := svc.RecordUsage(context.Background(), &OpenAIRecordUsageInput{
		Result: &OpenAIForwardResult{
			RequestID: "openai_group_selling_base_snapshot",
			Usage:     OpenAIUsage{InputTokens: 1_000_000},
			Model:     model,
			Duration:  time.Second,
		},
		APIKey: &APIKey{
			ID:      1002,
			GroupID: &groupID,
			Group:   &Group{ID: groupID, Platform: PlatformOpenAI, RateMultiplier: 1},
		},
		User:      &User{ID: 2002},
		Account:   &Account{ID: 3002, Platform: PlatformOpenAI},
		PricingAt: pricingAt,
	})
	require.NoError(t, err)
	require.NotNil(t, usageRepo.lastLog)

	log := usageRepo.lastLog
	require.InDelta(t, 4.0, log.TotalCost, 1e-9, "customer total must include group selling")
	require.InDelta(t, 4.0, log.ActualCost, 1e-9)
	require.NotNil(t, log.BaseTotalCost)
	require.InDelta(t, 2.0, *log.BaseTotalCost, 1e-9, "base snapshot must exclude group selling")
	require.InDelta(t, 2.0, log.BaseCostBreakdown["input_cost"], 1e-9)
	require.True(t, log.GroupSellingApplied)
	require.NotNil(t, log.AccountStatsCost)
	require.InDelta(t, 2.0, *log.AccountStatsCost, 1e-9, "account stats must use base price")
}

func TestGatewayRecordUsage_ChannelPricingWithoutGroupSellingHasNoSnapshot(t *testing.T) {
	var (
		groupID    = int64(125)
		model      = "claude-sonnet-4"
		baseInput  = 2e-6
		baseOutput = 10e-6
	)
	pricingAt := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

	usageRepo := &openAIRecordUsageLogRepoStub{inserted: true}
	svc := newGatewayRecordUsageServiceForTest(usageRepo, &openAIRecordUsageUserRepoStub{}, &openAIRecordUsageSubRepoStub{})
	cache := newEmptyChannelCache()
	cache.pricingByGroupModel[channelModelKey{
		groupID: groupID, platform: PlatformAnthropic, model: model,
	}] = &ChannelModelPricing{
		Platform:    PlatformAnthropic,
		Models:      []string{model},
		BillingMode: BillingModeToken,
		InputPrice:  &baseInput,
		OutputPrice: &baseOutput,
	}
	cache.channelByGroupID[groupID] = &Channel{ID: 1, Status: StatusActive, ApplyPricingToAccountStats: true}
	cache.groupPlatform[groupID] = PlatformAnthropic
	cache.loadedAt = time.Now()
	svc.channelService = &ChannelService{}
	svc.channelService.cache.Store(cache)
	svc.resolver = NewModelPricingResolver(svc.channelService, svc.billingService)

	err := svc.RecordUsage(context.Background(), &RecordUsageInput{
		Result: &ForwardResult{
			RequestID: "gateway_channel_price_no_snapshot",
			Usage:     ClaudeUsage{InputTokens: 1_000_000},
			Model:     model,
			Duration:  time.Second,
		},
		APIKey: &APIKey{
			ID:      1003,
			GroupID: &groupID,
			Group:   &Group{ID: groupID, Platform: PlatformAnthropic, RateMultiplier: 1},
		},
		User:      &User{ID: 2003},
		Account:   &Account{ID: 3003, Platform: PlatformAnthropic},
		PricingAt: pricingAt,
	})
	require.NoError(t, err)
	require.NotNil(t, usageRepo.lastLog)

	log := usageRepo.lastLog
	require.InDelta(t, 2.0, log.TotalCost, 1e-9)
	require.Nil(t, log.BaseTotalCost)
	require.Nil(t, log.BaseCostBreakdown)
	require.False(t, log.GroupSellingApplied)
	require.NotNil(t, log.AccountStatsCost)
	require.InDelta(t, 2.0, *log.AccountStatsCost, 1e-9)
}

// 渠道未开启 ApplyPricingToAccountStats 且账号统计规则未命中时，统计成本走
// 模型定价文件（基准价规则），不能带渠道级分组售价。
func TestGatewayRecordUsage_GroupSellingAccountStatsUsesBasePriceRule(t *testing.T) {
	var (
		groupID    = int64(126)
		model      = "claude-sonnet-4"
		baseInput  = 2e-6
		baseOutput = 10e-6
		selling    = 3.0
	)
	pricingAt := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

	usageRepo := &openAIRecordUsageLogRepoStub{inserted: true}
	svc := newGatewayRecordUsageServiceForTest(usageRepo, &openAIRecordUsageUserRepoStub{}, &openAIRecordUsageSubRepoStub{})
	cache := newEmptyChannelCache()
	cache.pricingByGroupModel[channelModelKey{
		groupID: groupID, platform: PlatformAnthropic, model: model,
	}] = &ChannelModelPricing{
		Platform:    PlatformAnthropic,
		Models:      []string{model},
		BillingMode: BillingModeToken,
		InputPrice:  &baseInput,
		OutputPrice: &baseOutput,
	}
	cache.channelByGroupID[groupID] = &Channel{ID: 1, Status: StatusActive}
	cache.groupPlatform[groupID] = PlatformAnthropic
	cache.groupSellingByGroupID[groupID] = []*GroupSellingPricingRule{{
		GroupIDs:       []int64{groupID},
		RateMultiplier: &selling,
	}}
	cache.loadedAt = time.Now()
	svc.channelService = &ChannelService{}
	svc.channelService.cache.Store(cache)
	svc.resolver = NewModelPricingResolver(svc.channelService, svc.billingService)

	err := svc.RecordUsage(context.Background(), &RecordUsageInput{
		Result: &ForwardResult{
			RequestID: "gateway_group_selling_stats_base_fallback",
			Usage:     ClaudeUsage{InputTokens: 1_000_000},
			Model:     model,
			Duration:  time.Second,
		},
		APIKey: &APIKey{
			ID:      1004,
			GroupID: &groupID,
			Group:   &Group{ID: groupID, Platform: PlatformAnthropic, RateMultiplier: 1},
		},
		User:      &User{ID: 2004},
		Account:   &Account{ID: 3004, Platform: PlatformAnthropic},
		PricingAt: pricingAt,
	})
	require.NoError(t, err)
	require.NotNil(t, usageRepo.lastLog)

	log := usageRepo.lastLog
	require.InDelta(t, 6.0, log.TotalCost, 1e-9, "customer total must include group selling")
	require.NotNil(t, log.BaseTotalCost)
	require.InDelta(t, 2.0, *log.BaseTotalCost, 1e-9)
	require.NotNil(t, log.AccountStatsCost)
	// 优先级 3 的模型定价文件对 claude-sonnet-4 为 $3/MTok，而非分组售价后的 $6。
	require.InDelta(t, 3.0, *log.AccountStatsCost, 1e-9, "account stats must not use the group selling total")
}

// 账号统计规则与模型定价文件都未命中时，AccountStatsCost 必须显式回退基准价，
// 否则 SQL 的 COALESCE(account_stats_cost, base_total_cost, total_cost) 仍可兜底，
// 但内存中的 usageLog 会带出分组售价口径，调用方无法区分。
func TestGatewayRecordUsage_GroupSellingAccountStatsFallsBackToBasePrice(t *testing.T) {
	var (
		groupID    = int64(127)
		model      = "custom-group-selling-model"
		baseInput  = 2e-6
		baseOutput = 10e-6
		selling    = 3.0
	)
	pricingAt := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

	usageRepo := &openAIRecordUsageLogRepoStub{inserted: true}
	svc := newGatewayRecordUsageServiceForTest(usageRepo, &openAIRecordUsageUserRepoStub{}, &openAIRecordUsageSubRepoStub{})
	cache := newEmptyChannelCache()
	cache.pricingByGroupModel[channelModelKey{
		groupID: groupID, platform: PlatformAnthropic, model: model,
	}] = &ChannelModelPricing{
		Platform:    PlatformAnthropic,
		Models:      []string{model},
		BillingMode: BillingModeToken,
		InputPrice:  &baseInput,
		OutputPrice: &baseOutput,
	}
	cache.channelByGroupID[groupID] = &Channel{ID: 1, Status: StatusActive}
	cache.groupPlatform[groupID] = PlatformAnthropic
	cache.groupSellingByGroupID[groupID] = []*GroupSellingPricingRule{{
		GroupIDs:       []int64{groupID},
		RateMultiplier: &selling,
	}}
	cache.loadedAt = time.Now()
	svc.channelService = &ChannelService{}
	svc.channelService.cache.Store(cache)
	svc.resolver = NewModelPricingResolver(svc.channelService, svc.billingService)

	err := svc.RecordUsage(context.Background(), &RecordUsageInput{
		Result: &ForwardResult{
			RequestID: "gateway_group_selling_stats_base_fallback",
			Usage:     ClaudeUsage{InputTokens: 1_000_000},
			Model:     model,
			Duration:  time.Second,
		},
		APIKey: &APIKey{
			ID:      1004,
			GroupID: &groupID,
			Group:   &Group{ID: groupID, Platform: PlatformAnthropic, RateMultiplier: 1},
		},
		User:      &User{ID: 2004},
		Account:   &Account{ID: 3004, Platform: PlatformAnthropic},
		PricingAt: pricingAt,
	})
	require.NoError(t, err)
	require.NotNil(t, usageRepo.lastLog)

	log := usageRepo.lastLog
	require.InDelta(t, 6.0, log.TotalCost, 1e-9, "customer total must include group selling")
	require.NotNil(t, log.BaseTotalCost)
	require.InDelta(t, 2.0, *log.BaseTotalCost, 1e-9)
	require.NotNil(t, log.AccountStatsCost)
	require.InDelta(t, 2.0, *log.AccountStatsCost, 1e-9, "account stats must fall back to base price")
}

// 账号额度扣减必须与账号计费统计同口径：分组售价只影响客户实收，
// 账号额度按基准价 × 账号倍率累加。
func TestGatewayRecordUsage_GroupSellingAccountQuotaUsesBasePrice(t *testing.T) {
	var (
		groupID    = int64(128)
		model      = "claude-sonnet-4"
		baseInput  = 2e-6
		baseOutput = 10e-6
		selling    = 3.0
	)
	pricingAt := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

	usageRepo := &openAIRecordUsageLogRepoStub{inserted: true}
	billingRepo := &openAIRecordUsageBillingRepoStub{result: &UsageBillingApplyResult{Applied: true}}
	svc := newGatewayRecordUsageServiceWithBillingRepoForTest(
		usageRepo, billingRepo, &openAIRecordUsageUserRepoStub{}, &openAIRecordUsageSubRepoStub{},
	)
	svc.channelService = newGroupSellingBaseCostChannelServiceForTest(
		groupID, PlatformAnthropic, model, baseInput, baseOutput, selling,
	)
	svc.resolver = NewModelPricingResolver(svc.channelService, svc.billingService)

	err := svc.RecordUsage(context.Background(), &RecordUsageInput{
		Result: &ForwardResult{
			RequestID: "gateway_group_selling_account_quota",
			Usage:     ClaudeUsage{InputTokens: 1_000_000},
			Model:     model,
			Duration:  time.Second,
		},
		APIKey: &APIKey{
			ID:      1005,
			GroupID: &groupID,
			Group:   &Group{ID: groupID, Platform: PlatformAnthropic, RateMultiplier: 1},
		},
		User: &User{ID: 2005},
		Account: &Account{
			ID:       3005,
			Platform: PlatformAnthropic,
			Type:     AccountTypeServiceAccount,
			Extra:    map[string]any{"quota_limit": 100.0},
		},
		PricingAt: pricingAt,
	})
	require.NoError(t, err)
	require.NotNil(t, usageRepo.lastLog)
	require.InDelta(t, 6.0, usageRepo.lastLog.TotalCost, 1e-9, "customer total must include group selling")
	require.NotNil(t, billingRepo.lastCmd)
	require.InDelta(t, 2.0, billingRepo.lastCmd.AccountQuotaCost, 1e-9,
		"account quota must be charged at base price, not group selling price")
	require.InDelta(t, 6.0, billingRepo.lastCmd.BalanceCost, 1e-9,
		"customer balance must still be charged at group selling price")
}

// 基准价显式为 0、分组售价大于 0 时，账号统计与账号额度都必须保持 0，
// 不能把"基准价为 0"当成未定价而回退到目录价。
func TestGatewayRecordUsage_ZeroBasePriceKeepsAccountStatsZero(t *testing.T) {
	var (
		groupID = int64(129)
		model   = "zero-base-group-selling-model"
	)
	pricingAt := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

	usageRepo := &openAIRecordUsageLogRepoStub{inserted: true}
	billingRepo := &openAIRecordUsageBillingRepoStub{result: &UsageBillingApplyResult{Applied: true}}
	svc := newGatewayRecordUsageServiceWithBillingRepoForTest(
		usageRepo, billingRepo, &openAIRecordUsageUserRepoStub{}, &openAIRecordUsageSubRepoStub{},
	)
	svc.channelService = newGroupSellingExplicitPricingChannelServiceForTest(
		groupID, PlatformAnthropic, model, 1e-6, 0,
	)
	svc.resolver = NewModelPricingResolver(svc.channelService, svc.billingService)

	err := svc.RecordUsage(context.Background(), &RecordUsageInput{
		Result: &ForwardResult{
			RequestID: "gateway_zero_base_group_selling",
			Usage:     ClaudeUsage{InputTokens: 1_000_000},
			Model:     model,
			Duration:  time.Second,
		},
		APIKey: &APIKey{
			ID:      1006,
			GroupID: &groupID,
			Group:   &Group{ID: groupID, Platform: PlatformAnthropic, RateMultiplier: 1},
		},
		User: &User{ID: 2006},
		Account: &Account{
			ID:       3006,
			Platform: PlatformAnthropic,
			Type:     AccountTypeServiceAccount,
			Extra:    map[string]any{"quota_limit": 100.0},
		},
		PricingAt: pricingAt,
	})
	require.NoError(t, err)
	require.NotNil(t, usageRepo.lastLog)

	log := usageRepo.lastLog
	require.InDelta(t, 1.0, log.TotalCost, 1e-9, "customer total must use group selling price")
	require.NotNil(t, log.BaseTotalCost)
	require.Zero(t, *log.BaseTotalCost, "base snapshot must keep the explicit zero price")
	require.True(t, log.GroupSellingApplied)
	require.NotNil(t, log.AccountStatsCost)
	require.Zero(t, *log.AccountStatsCost, "zero base price must not fall back to catalog price")
	require.NotNil(t, billingRepo.lastCmd)
	require.Zero(t, billingRepo.lastCmd.AccountQuotaCost, "zero base price must not consume account quota")
	require.InDelta(t, 1.0, billingRepo.lastCmd.BalanceCost, 1e-9,
		"customer balance must still be charged at group selling price")
}

func TestOpenAIRecordUsage_ZeroBasePriceKeepsAccountStatsZero(t *testing.T) {
	var (
		groupID = int64(130)
		model   = "gpt-5.1"
	)
	pricingAt := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

	usageRepo := &openAIRecordUsageLogRepoStub{inserted: true}
	billingRepo := &openAIRecordUsageBillingRepoStub{result: &UsageBillingApplyResult{Applied: true}}
	svc := newOpenAIRecordUsageServiceWithBillingRepoForTest(
		usageRepo, billingRepo, &openAIRecordUsageUserRepoStub{}, &openAIRecordUsageSubRepoStub{}, nil,
	)
	svc.channelService = newGroupSellingExplicitPricingChannelServiceForTest(
		groupID, PlatformOpenAI, model, 1e-6, 0,
	)
	svc.resolver = NewModelPricingResolver(svc.channelService, svc.billingService)

	err := svc.RecordUsage(context.Background(), &OpenAIRecordUsageInput{
		Result: &OpenAIForwardResult{
			RequestID: "openai_zero_base_group_selling",
			Usage:     OpenAIUsage{InputTokens: 1_000_000},
			Model:     model,
			Duration:  time.Second,
		},
		APIKey: &APIKey{
			ID:      1007,
			GroupID: &groupID,
			Group:   &Group{ID: groupID, Platform: PlatformOpenAI, RateMultiplier: 1},
		},
		User: &User{ID: 2007},
		Account: &Account{
			ID:       3007,
			Platform: PlatformOpenAI,
			Type:     AccountTypeServiceAccount,
			Extra:    map[string]any{"quota_limit": 100.0},
		},
		PricingAt: pricingAt,
	})
	require.NoError(t, err)
	require.NotNil(t, usageRepo.lastLog)

	log := usageRepo.lastLog
	require.InDelta(t, 1.0, log.TotalCost, 1e-9, "customer total must use group selling price")
	require.NotNil(t, log.BaseTotalCost)
	require.Zero(t, *log.BaseTotalCost, "base snapshot must keep the explicit zero price")
	require.True(t, log.GroupSellingApplied)
	require.NotNil(t, log.AccountStatsCost)
	require.Zero(t, *log.AccountStatsCost, "zero base price must not fall back to catalog price")
	require.NotNil(t, billingRepo.lastCmd)
	require.Zero(t, billingRepo.lastCmd.AccountQuotaCost, "zero base price must not consume account quota")
	require.InDelta(t, 1.0, billingRepo.lastCmd.BalanceCost, 1e-9,
		"customer balance must still be charged at group selling price")
}
