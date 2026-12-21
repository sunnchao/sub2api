//go:build unit

package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/internal/pkg/xai"
	"github.com/stretchr/testify/require"
)

// newPlazaService 构造 ListGroups 测试用的 ModelPlazaService（不接计费服务：展示定价原样透传）。
func newPlazaService(channels []Channel, groups []Group, pricing *PricingService) *ModelPlazaService {
	svc := newPlazaServiceWithAccess(channels, groups, plazaPricingAccounts(groups), nil)
	svc.pricingService = pricing
	return svc
}

func plazaTestGroups(groups []Group) []Group {
	result := append([]Group(nil), groups...)
	for index := range result {
		if result[index].Status == "" {
			result[index].Status = StatusActive
		}
	}
	return result
}

func plazaPricingAccounts(groups []Group) []Account {
	var accounts []Account
	for _, group := range groups {
		platforms := []string{group.Platform}
		if group.Platform == PlatformComposite {
			platforms = domain.ConcretePlatformIDs()
		}
		for _, platform := range platforms {
			accounts = append(accounts, Account{
				ID: int64(len(accounts) + 1), Platform: platform, Type: AccountTypeAPIKey,
				Status: StatusActive, Schedulable: true, GroupIDs: []int64{group.ID},
				Credentials: map[string]any{"model_mapping": map[string]any{"*": "*"}},
			})
		}
	}
	return accounts
}

func plazaPricedChannel(id int64, name string, groupIDs []int64, platform string, models ...string) Channel {
	return Channel{
		ID:       id,
		Name:     name,
		Status:   StatusActive,
		GroupIDs: groupIDs,
		ModelPricing: []ChannelModelPricing{{
			Platform:    platform,
			Models:      models,
			BillingMode: BillingModeToken,
			InputPrice:  testPtrFloat64(3e-6),
			OutputPrice: testPtrFloat64(1.5e-5),
		}},
	}
}

func TestListPlazaGroups_GroupCentricAggregation(t *testing.T) {
	// 两个渠道挂同一分组:模型并入同一 PlazaGroup;无模型的分组不返回。
	channels := []Channel{
		plazaPricedChannel(1, "chA", []int64{10}, "anthropic", "claude-sonnet"),
		plazaPricedChannel(2, "chB", []int64{10}, "anthropic", "claude-opus"),
	}
	groups := []Group{
		{ID: 10, Name: "g-main", Description: "desc", Platform: "anthropic", RateMultiplier: 1},
		{ID: 20, Name: "g-empty", Platform: "anthropic", RateMultiplier: 0.5},
	}
	svc := newPlazaService(channels, groups, nil)
	out, err := svc.ListGroups(context.Background())
	require.NoError(t, err)
	require.Len(t, out, 1, "无模型的分组不应返回")
	require.Equal(t, int64(10), out[0].ID)
	require.Equal(t, "desc", out[0].Description)
	require.Len(t, out[0].Models, 2)
	// 组内模型按名称排序
	require.Equal(t, "claude-opus", out[0].Models[0].Name)
	require.Equal(t, "claude-sonnet", out[0].Models[1].Name)
}

func TestListPlazaGroups_PropagatesShowInModelPlaza(t *testing.T) {
	ch := plazaPricedChannel(1, "chA", []int64{10, 11}, "anthropic", "claude-sonnet")
	groups := []Group{
		{ID: 10, Name: "sub-shown", Platform: "anthropic", SubscriptionType: SubscriptionTypeSubscription, IsExclusive: true, ShowInModelPlaza: true, RateMultiplier: 1},
		{ID: 11, Name: "sub-hidden", Platform: "anthropic", SubscriptionType: SubscriptionTypeSubscription, IsExclusive: true, ShowInModelPlaza: false, RateMultiplier: 1},
	}
	svc := newPlazaService([]Channel{ch}, groups, nil)
	out, err := svc.ListGroups(context.Background())
	require.NoError(t, err)
	require.Len(t, out, 2)

	byID := map[int64]PlazaGroup{}
	for _, g := range out {
		byID[g.ID] = g
	}
	require.True(t, byID[10].ShowInModelPlaza)
	require.False(t, byID[11].ShowInModelPlaza)
}

func TestListPlazaGroups_Fable51HasNoImplicitReasoningMultiplier(t *testing.T) {
	ch := plazaPricedChannel(1, "ch", []int64{10}, "anthropic", "claude-fable-5-1")
	svc := newPlazaService([]Channel{ch}, []Group{{ID: 10, Platform: "anthropic"}}, nil)
	groups, err := svc.ListGroups(context.Background())
	require.NoError(t, err)
	require.Len(t, groups, 1)
	require.Len(t, groups[0].Models, 1)
	require.Empty(t, groups[0].Models[0].Pricing.ReasoningEffortMultipliers)
}

func TestListPlazaGroups_DedupFirstWinsWithPricingUpgrade(t *testing.T) {
	// 同名模型:先见者胜;仅当已存条目无定价而新条目有定价时升级替换。
	unpriced := Channel{
		ID: 1, Name: "alpha", Status: StatusActive, GroupIDs: []int64{10},
		// mapping-only → SupportedModels 产出无定价条目
		ModelMapping: map[string]map[string]string{
			"anthropic": {"claude-sonnet": "claude-sonnet"},
		},
	}
	priced := plazaPricedChannel(2, "beta", []int64{10}, "anthropic", "claude-sonnet")
	groups := []Group{{ID: 10, Name: "g", Platform: "anthropic", RateMultiplier: 1}}

	// alpha(无价)按名称序先于 beta(有价):先见者无价,应被有价条目升级。
	svc := newPlazaService([]Channel{priced, unpriced}, groups, nil)
	out, err := svc.ListGroups(context.Background())
	require.NoError(t, err)
	require.Len(t, out, 1)
	require.Len(t, out[0].Models, 1)
	require.NotNil(t, out[0].Models[0].Pricing, "无价条目应被有价条目升级")
	require.NotNil(t, out[0].Models[0].Pricing.InputPrice)
}

func TestListPlazaGroups_PlatformIsolation(t *testing.T) {
	// 渠道同时有 anthropic/openai 定价,anthropic 分组只应看到 anthropic 模型。
	ch := Channel{
		ID: 1, Name: "multi", Status: StatusActive, GroupIDs: []int64{10, 20},
		ModelPricing: []ChannelModelPricing{
			{Platform: "anthropic", Models: []string{"claude-sonnet"}, InputPrice: testPtrFloat64(3e-6)},
			{Platform: "openai", Models: []string{"gpt-5"}, InputPrice: testPtrFloat64(2e-6)},
		},
	}
	groups := []Group{
		{ID: 10, Name: "g-claude", Platform: "anthropic", RateMultiplier: 1},
		{ID: 20, Name: "g-gpt", Platform: "openai", RateMultiplier: 1},
	}
	svc := newPlazaService([]Channel{ch}, groups, nil)
	out, err := svc.ListGroups(context.Background())
	require.NoError(t, err)
	require.Len(t, out, 2)
	byName := map[string][]PlazaModel{}
	for _, g := range out {
		byName[g.Name] = g.Models
	}
	require.Len(t, byName["g-claude"], 1)
	require.Equal(t, "claude-sonnet", byName["g-claude"][0].Name)
	require.Len(t, byName["g-gpt"], 1)
	require.Equal(t, "gpt-5", byName["g-gpt"][0].Name)
}

func TestListPlazaGroups_CompositeIncludesConfiguredConcretePlatforms(t *testing.T) {
	anthropicPrice := 3e-6
	openAIPrice := 2e-6
	ch := Channel{
		ID: 1, Name: "multi", Status: StatusActive, GroupIDs: []int64{10},
		ModelPricing: []ChannelModelPricing{
			{Platform: PlatformAnthropic, Models: []string{"shared-model"}, InputPrice: &anthropicPrice},
			{Platform: PlatformOpenAI, Models: []string{"shared-model"}, InputPrice: &openAIPrice},
			{Platform: "", Models: []string{"empty-platform"}},
			{Platform: PlatformComposite, Models: []string{"nested-composite"}},
			{Platform: "unknown-platform", Models: []string{"unknown-platform"}},
		},
	}
	groups := []Group{{ID: 10, Name: "composite", Platform: PlatformComposite, RateMultiplier: 1}}

	out, err := newPlazaService([]Channel{ch}, groups, nil).ListGroups(context.Background())

	require.NoError(t, err)
	require.Len(t, out, 1)
	require.Len(t, out[0].Models, 2, "only concrete platforms are included and same-named models remain distinct")
	require.Equal(t, PlatformAnthropic, out[0].Models[0].Platform)
	require.Equal(t, PlatformOpenAI, out[0].Models[1].Platform)
	require.InDelta(t, anthropicPrice, *out[0].Models[0].Pricing.InputPrice, 1e-12)
	require.InDelta(t, openAIPrice, *out[0].Models[1].Pricing.InputPrice, 1e-12)
}

func TestListPlazaGroups_CompositeAndOrdinaryGroupsDoNotLeakPlatforms(t *testing.T) {
	ch := Channel{
		ID: 1, Name: "multi", Status: StatusActive, GroupIDs: []int64{10, 20},
		ModelPricing: []ChannelModelPricing{
			{Platform: PlatformAnthropic, Models: []string{"claude-sonnet"}, InputPrice: testPtrFloat64(3e-6)},
			{Platform: PlatformOpenAI, Models: []string{"gpt-5"}, InputPrice: testPtrFloat64(2e-6)},
		},
	}
	groups := []Group{
		{ID: 10, Name: "anthropic-only", Platform: PlatformAnthropic, RateMultiplier: 1},
		{ID: 20, Name: "composite", Platform: PlatformComposite, RateMultiplier: 1},
	}

	out, err := newPlazaService([]Channel{ch}, groups, nil).ListGroups(context.Background())

	require.NoError(t, err)
	require.Len(t, out, 2)
	byName := map[string]PlazaGroup{}
	for _, group := range out {
		byName[group.Name] = group
	}
	require.Len(t, byName["anthropic-only"].Models, 1)
	require.Equal(t, []PlazaModel{{
		Name: "claude-sonnet", Platform: PlatformAnthropic, Pricing: byName["anthropic-only"].Models[0].Pricing,
	}}, byName["anthropic-only"].Models)
	require.Len(t, byName["composite"].Models, 2)
	require.Equal(t, []string{"claude-sonnet", "gpt-5"}, []string{
		byName["composite"].Models[0].Name,
		byName["composite"].Models[1].Name,
	})
	require.Equal(t, []string{PlatformAnthropic, PlatformOpenAI}, []string{
		byName["composite"].Models[0].Platform,
		byName["composite"].Models[1].Platform,
	})
}

func TestListPlazaGroups_InactiveChannelSkipped(t *testing.T) {
	inactive := plazaPricedChannel(1, "off", []int64{10}, "anthropic", "claude-sonnet")
	inactive.Status = "inactive"
	groups := []Group{{ID: 10, Name: "g", Platform: "anthropic", RateMultiplier: 1}}
	svc := newPlazaService([]Channel{inactive}, groups, nil)
	out, err := svc.ListGroups(context.Background())
	require.NoError(t, err)
	require.Empty(t, out)
}

func TestListPlazaGroups_SortedByRateMultiplierAsc(t *testing.T) {
	channels := []Channel{
		plazaPricedChannel(1, "ch", []int64{10, 20, 30}, "anthropic", "claude-sonnet"),
	}
	groups := []Group{
		{ID: 10, Name: "b-standard", Platform: "anthropic", RateMultiplier: 1},
		{ID: 20, Name: "a-standard", Platform: "anthropic", RateMultiplier: 1},
		{ID: 30, Name: "cheap", Platform: "anthropic", RateMultiplier: 0.5},
	}
	svc := newPlazaService(channels, groups, nil)
	out, err := svc.ListGroups(context.Background())
	require.NoError(t, err)
	require.Len(t, out, 3)
	require.Equal(t, "cheap", out[0].Name, "倍率低者在前")
	require.Equal(t, "a-standard", out[1].Name, "同倍率按名称")
	require.Equal(t, "b-standard", out[2].Name)
}

func TestListPlazaGroups_OfficialPricingFill(t *testing.T) {
	pricingSvc := newStubPricingServiceFromMap(map[string]*LiteLLMModelPricing{
		"claude-sonnet": {
			Mode:                                "chat",
			InputCostPerToken:                   3e-6,
			OutputCostPerToken:                  1.5e-5,
			CacheCreationInputTokenCost:         3.75e-6,
			CacheCreationInputTokenCostAbove1hr: 6e-6,
			CacheReadInputTokenCost:             3e-7,
		},
		"token-absent": {Mode: "image_generation", TokenPricingAbsent: true, OutputCostPerImage: 0.04},
	})
	channels := []Channel{
		plazaPricedChannel(1, "ch", []int64{10}, "anthropic", "claude-sonnet", "unknown-model", "token-absent"),
	}
	groups := []Group{{ID: 10, Name: "g", Platform: "anthropic", RateMultiplier: 1}}
	svc := newPlazaService(channels, groups, pricingSvc)
	// 官方价与计费同源：需要计费服务与解析器（官方参考不查渠道，解析器无需渠道服务）。
	svc.billingService = NewBillingService(&config.Config{}, pricingSvc)
	svc.resolver = NewModelPricingResolver(nil, svc.billingService)
	out, err := svc.ListGroups(context.Background())
	require.NoError(t, err)
	require.Len(t, out, 1)
	require.Len(t, out[0].Models, 3)

	byName := map[string]PlazaModel{}
	for _, m := range out[0].Models {
		byName[m.Name] = m
	}
	// 命中:填充完整官方价(含 1h 缓存写入)
	official := byName["claude-sonnet"].OfficialPricing
	require.NotNil(t, official)
	require.InDelta(t, 3e-6, *official.InputPrice, 1e-12)
	require.InDelta(t, 6e-6, *official.CacheWrite1hPrice, 1e-12)
	require.InDelta(t, 3e-7, *official.CacheReadPrice, 1e-12)
	// 未命中:nil(GetModelPricing 的 claude 系列模糊匹配对非 claude 名不生效)
	require.Nil(t, byName["unknown-model"].OfficialPricing)
	// TokenPricingAbsent 条目不作为官方 token 价展示
	require.Nil(t, byName["token-absent"].OfficialPricing)
}

func TestListPlazaGroups_GroupImagePriceOverridesChannelPricing(t *testing.T) {
	// 图片计费模型:档位价按实收口径合成(分组图片价 > 渠道档位价 > 渠道默认按次价),
	// 分组独立倍率字段透传;未配图片价的分组保持渠道定价原样。
	perReq := 0.2
	tier4K := 0.3
	imgPrice := 0.02
	imgPrice8K := 0.5
	channels := []Channel{{
		ID: 1, Name: "img-ch", Status: StatusActive, GroupIDs: []int64{10, 20},
		ModelPricing: []ChannelModelPricing{{
			Platform:        "openai",
			Models:          []string{"gpt-image-2"},
			BillingMode:     BillingModeImage,
			PerRequestPrice: &perReq,
			Intervals:       []PricingInterval{{TierLabel: "4K", PerRequestPrice: &tier4K}},
		}},
	}}
	groups := []Group{
		{ID: 10, Name: "g-media", Platform: "openai", RateMultiplier: 1,
			ImagePrice1K: &imgPrice, ImagePrice8K: &imgPrice8K, ImageRateIndependent: true, ImageRateMultiplier: 1,
			VideoRateIndependent: true, VideoRateMultiplier: 0.7},
		{ID: 20, Name: "g-plain", Platform: "openai", RateMultiplier: 0.1},
	}
	svc := newPlazaService(channels, groups, nil)
	out, err := svc.ListGroups(context.Background())
	require.NoError(t, err)
	require.Len(t, out, 2)
	byName := map[string]PlazaGroup{}
	for _, g := range out {
		byName[g.Name] = g
	}

	media := byName["g-media"]
	require.True(t, media.ImageRateIndependent)
	require.True(t, media.VideoRateIndependent)
	require.InDelta(t, 0.7, media.VideoRateMultiplier, 1e-9)
	require.InDelta(t, 1.0, media.ImageRateMultiplier, 1e-9)
	require.Len(t, media.Models, 1)
	p := media.Models[0].Pricing
	require.NotNil(t, p)
	require.Len(t, p.Intervals, 4)
	tierPrices := map[string]float64{}
	for _, iv := range p.Intervals {
		require.NotNil(t, iv.PerRequestPrice)
		tierPrices[iv.TierLabel] = *iv.PerRequestPrice
	}
	require.InDelta(t, 0.02, tierPrices["1K"], 1e-9, "1K 用分组图片价")
	require.InDelta(t, 0.2, tierPrices["2K"], 1e-9, "2K 分组未配,回落渠道默认按次价")
	require.InDelta(t, 0.3, tierPrices["4K"], 1e-9, "4K 分组未配,回落渠道档位价")
	require.InDelta(t, 0.5, tierPrices["8K"], 1e-9, "8K 用分组图片价")

	plain := byName["g-plain"]
	require.False(t, plain.ImageRateIndependent)
	require.False(t, plain.VideoRateIndependent)
	require.Len(t, plain.Models, 1)
	pp := plain.Models[0].Pricing
	require.NotNil(t, pp)
	require.Len(t, pp.Intervals, 1, "未配分组图片价:渠道定价原样")
	require.InDelta(t, 0.2, *pp.PerRequestPrice, 1e-9)

	// 合成为克隆,渠道原始定价不被修改
	require.Len(t, channels[0].ModelPricing[0].Intervals, 1)
}

func TestListPlazaGroups_GroupModelImagePricingWinsOverGroupImageTiers(t *testing.T) {
	groupImage1K, groupImage2K, groupImage4K := 0.05, 0.055, 0.06
	model1K, model2K, model4K := 0.05, 0.075, 0.1
	channels := []Channel{{
		ID: 1, Name: "img-ch", Status: StatusActive, GroupIDs: []int64{10},
		ModelPricing: []ChannelModelPricing{{
			Platform:        "openai",
			Models:          []string{"yeahzi-image"},
			BillingMode:     BillingModeImage,
			PerRequestPrice: testPtrFloat64(0.2),
		}},
	}}
	groups := []Group{{
		ID: 10, Name: "g", Platform: "openai", RateMultiplier: 1,
		ImagePrice1K: &groupImage1K, ImagePrice2K: &groupImage2K, ImagePrice4K: &groupImage4K,
		ModelPricing: []ChannelModelPricing{{
			Platform:        "openai",
			Models:          []string{"yeahzi-image"},
			BillingMode:     BillingModeImage,
			PerRequestPrice: testPtrFloat64(0.1),
			Intervals: []PricingInterval{
				{TierLabel: "1K", PerRequestPrice: &model1K},
				{TierLabel: "2K", PerRequestPrice: &model2K},
				{TierLabel: "4K", PerRequestPrice: &model4K},
			},
		}},
	}}

	out, err := newPlazaService(channels, groups, nil).ListGroups(context.Background())
	require.NoError(t, err)
	require.Len(t, out, 1)
	require.Len(t, out[0].Models, 1)
	p := out[0].Models[0].Pricing
	require.Equal(t, BillingModeImage, p.BillingMode)
	require.Len(t, p.Intervals, 3)
	tierPrices := map[string]float64{}
	for _, iv := range p.Intervals {
		require.NotNil(t, iv.PerRequestPrice)
		tierPrices[iv.TierLabel] = *iv.PerRequestPrice
	}
	require.InDelta(t, 0.05, tierPrices["1K"], 1e-9)
	require.InDelta(t, 0.075, tierPrices["2K"], 1e-9)
	require.InDelta(t, 0.1, tierPrices["4K"], 1e-9)
}

func TestListPlazaGroups_GroupModelFlatImagePriceWinsOverGroupImageTiers(t *testing.T) {
	groupPrice := 0.2
	channels := []Channel{{
		ID: 1, Name: "img-ch", Status: StatusActive, GroupIDs: []int64{10},
		ModelPricing: []ChannelModelPricing{{
			Platform: "openai", Models: []string{"gemini-3.1-flash-lite-image"},
			BillingMode: BillingModeImage, PerRequestPrice: testPtrFloat64(0.2),
		}},
	}}
	groups := []Group{{
		ID: 10, Name: "g", Platform: "openai", RateMultiplier: 1,
		ImagePrice1K: &groupPrice,
		ModelPricing: []ChannelModelPricing{{
			Platform: "openai", Models: []string{"gemini-3.1-flash-lite-image"},
			BillingMode: BillingModeImage, PerRequestPrice: testPtrFloat64(0.1),
		}},
	}}

	out, err := newPlazaService(channels, groups, nil).ListGroups(context.Background())
	require.NoError(t, err)
	require.Len(t, out, 1)
	p := out[0].Models[0].Pricing
	require.Equal(t, BillingModeImage, p.BillingMode)
	require.NotNil(t, p.PerRequestPrice)
	require.InDelta(t, 0.1, *p.PerRequestPrice, 1e-9)
	require.Empty(t, p.Intervals, "模型级固定价不应被分组图片档位覆盖")
}

func TestListGroups_GroupSellingRequestPriceIsDisplayed(t *testing.T) {
	const model = "gpt-image-2"
	channels := []Channel{{
		ID: 1, Name: "ch", Status: StatusActive, GroupIDs: []int64{10},
		ModelPricing: []ChannelModelPricing{{
			Platform: PlatformOpenAI, Models: []string{model}, BillingMode: BillingModeImage,
			PerRequestPrice: testPtrFloat64(0.2),
		}},
		GroupSellingPricingRules: []GroupSellingPricingRule{{
			GroupIDs: []int64{10},
			Pricing: []ChannelModelPricing{{
				Platform: PlatformOpenAI, Models: []string{model}, BillingMode: BillingModeImage,
				PerRequestPrice: testPtrFloat64(0.1),
			}},
		}},
	}}
	groups := []Group{{ID: 10, Name: "g", Platform: PlatformOpenAI, RateMultiplier: 1}}
	svc := newPlazaServiceWithBilling(channels, groups, map[int64]string{10: PlatformOpenAI}, nil)

	out, err := svc.ListGroups(context.Background())
	require.NoError(t, err)
	require.Len(t, out, 1)
	require.Len(t, out[0].Models, 1)
	require.NotNil(t, out[0].Models[0].Pricing)
	require.Equal(t, BillingModeImage, out[0].Models[0].Pricing.BillingMode)
	require.NotNil(t, out[0].Models[0].Pricing.PerRequestPrice)
	require.InDelta(t, 0.1, *out[0].Models[0].Pricing.PerRequestPrice, 1e-12)
	require.Nil(t, out[0].Models[0].BasePricing, "fixed rule prices are not displayed as a struck-through base")
	require.NotNil(t, out[0].Models[0].GroupSellingPricing)
	require.Equal(t, "model", out[0].Models[0].GroupSellingPricing.Scope)
	require.Equal(t, "pricing", out[0].Models[0].GroupSellingPricing.Mode)
}

func TestListGroups_GroupSellingMultiplierRequestPriceIsDisplayed(t *testing.T) {
	const model = "gpt-image-2"
	groupID := int64(11)
	channels := []Channel{{
		ID: 1, Name: "ch", Status: StatusActive, GroupIDs: []int64{groupID},
		ModelPricing: []ChannelModelPricing{{
			Platform: PlatformOpenAI, Models: []string{model}, BillingMode: BillingModeImage,
			PerRequestPrice: testPtrFloat64(0.2),
		}},
		GroupSellingPricingRules: []GroupSellingPricingRule{{
			GroupIDs: []int64{groupID}, RateMultiplier: testPtrFloat64(0.5),
		}},
	}}
	groups := []Group{{ID: groupID, Name: "g", Platform: PlatformOpenAI, RateMultiplier: 1}}
	svc := newPlazaServiceWithBilling(channels, groups, map[int64]string{groupID: PlatformOpenAI}, nil)

	out, err := svc.ListGroups(context.Background())
	require.NoError(t, err)
	require.Len(t, out, 1)
	require.Len(t, out[0].Models, 1)
	require.NotNil(t, out[0].Models[0].Pricing)
	require.Equal(t, BillingModeImage, out[0].Models[0].Pricing.BillingMode)
	require.NotNil(t, out[0].Models[0].Pricing.PerRequestPrice)
	require.InDelta(t, 0.1, *out[0].Models[0].Pricing.PerRequestPrice, 1e-12)
	require.NotNil(t, out[0].Models[0].BasePricing)
	require.NotNil(t, out[0].Models[0].BasePricing.PerRequestPrice)
	require.InDelta(t, 0.2, *out[0].Models[0].BasePricing.PerRequestPrice, 1e-12)
	require.NotNil(t, out[0].Models[0].GroupSellingPricing)
	require.Equal(t, "rule", out[0].Models[0].GroupSellingPricing.Scope)
	require.Equal(t, "multiplier", out[0].Models[0].GroupSellingPricing.Mode)
	require.InDelta(t, 0.5, out[0].Models[0].GroupSellingPricing.RateMultiplier, 1e-12)
}

func TestListGroups_GroupSellingPerModelMultiplierUsesChannelBase(t *testing.T) {
	const model = "claude-sonnet-4"
	groupID := int64(12)
	channels := []Channel{{
		ID: 1, Name: "ch", Status: StatusActive, GroupIDs: []int64{groupID},
		ModelPricing: []ChannelModelPricing{{
			Platform: PlatformAnthropic, Models: []string{model}, BillingMode: BillingModeToken,
			InputPrice: testPtrFloat64(2e-6), OutputPrice: testPtrFloat64(10e-6),
		}},
		GroupSellingPricingRules: []GroupSellingPricingRule{{
			GroupIDs: []int64{groupID},
			Pricing: []ChannelModelPricing{{
				Platform: PlatformAnthropic, Models: []string{model}, BillingMode: BillingModeToken,
				RateMultiplier: testPtrFloat64(1.5),
			}},
		}},
	}}
	groups := []Group{{ID: groupID, Name: "g", Platform: PlatformAnthropic, RateMultiplier: 1}}
	svc := newPlazaServiceWithBilling(channels, groups, map[int64]string{groupID: PlatformAnthropic}, nil)

	out, err := svc.ListGroups(context.Background())
	require.NoError(t, err)
	require.Len(t, out, 1)
	require.Len(t, out[0].Models, 1)
	plazaModel := out[0].Models[0]
	require.NotNil(t, plazaModel.BasePricing)
	require.InDelta(t, 2e-6, *plazaModel.BasePricing.InputPrice, 1e-12)
	require.InDelta(t, 10e-6, *plazaModel.BasePricing.OutputPrice, 1e-12)
	require.NotNil(t, plazaModel.Pricing)
	require.InDelta(t, 3e-6, *plazaModel.Pricing.InputPrice, 1e-12)
	require.InDelta(t, 15e-6, *plazaModel.Pricing.OutputPrice, 1e-12)
	require.NotNil(t, plazaModel.GroupSellingPricing)
	require.Equal(t, "model", plazaModel.GroupSellingPricing.Scope)
	require.Equal(t, "multiplier", plazaModel.GroupSellingPricing.Mode)
	require.InDelta(t, 1.5, plazaModel.GroupSellingPricing.RateMultiplier, 1e-12)
}

func TestListPlazaGroups_GroupImagePriceIgnoredForNonImageModes(t *testing.T) {
	// token 模式定价不受分组图片价影响。
	imgPrice := 0.02
	channels := []Channel{plazaPricedChannel(1, "ch", []int64{10}, "openai", "gpt-5")}
	groups := []Group{{ID: 10, Name: "g", Platform: "openai", RateMultiplier: 1, ImagePrice1K: &imgPrice}}
	svc := newPlazaService(channels, groups, nil)
	out, err := svc.ListGroups(context.Background())
	require.NoError(t, err)
	require.Len(t, out, 1)
	p := out[0].Models[0].Pricing
	require.NotNil(t, p)
	require.Empty(t, p.Intervals)
	require.NotNil(t, p.InputPrice)
	require.Nil(t, p.PerRequestPrice)
}

func TestListPlazaGroups_Image8KTierShownOnlyWhenExplicitlyPriced(t *testing.T) {
	p1K, p2K, p4K, p8K := 0.03, 0.05, 0.11, 0.34
	ch8K := 0.35

	t.Run("hides 8K when neither group nor channel configures 8K", func(t *testing.T) {
		channels := []Channel{{
			ID: 1, Name: "img-ch", Status: StatusActive, GroupIDs: []int64{10},
			ModelPricing: []ChannelModelPricing{{
				Platform:        PlatformGemini,
				Models:          []string{"gemini-3-pro-image"},
				BillingMode:     BillingModeImage,
				PerRequestPrice: testPtrFloat64(0.134),
			}},
		}}
		groups := []Group{{
			ID: 10, Name: "g", Platform: PlatformGemini, RateMultiplier: 1,
			ImagePrice1K: &p1K, ImagePrice2K: &p2K, ImagePrice4K: &p4K,
		}}

		out, err := newPlazaService(channels, groups, nil).ListGroups(context.Background())
		require.NoError(t, err)
		require.Len(t, out, 1)
		p := out[0].Models[0].Pricing
		require.Len(t, p.Intervals, 3)
		labels := []string{p.Intervals[0].TierLabel, p.Intervals[1].TierLabel, p.Intervals[2].TierLabel}
		require.Equal(t, []string{"1K", "2K", "4K"}, labels)
	})

	t.Run("shows 8K when group configures ImagePrice8K", func(t *testing.T) {
		channels := []Channel{{
			ID: 1, Name: "img-ch", Status: StatusActive, GroupIDs: []int64{10},
			ModelPricing: []ChannelModelPricing{{
				Platform:        PlatformGemini,
				Models:          []string{"gemini-nano-banana-3"},
				BillingMode:     BillingModeImage,
				PerRequestPrice: testPtrFloat64(0.05),
			}},
		}}
		groups := []Group{{
			ID: 10, Name: "g", Platform: PlatformGemini, RateMultiplier: 1,
			ImagePrice1K: &p1K, ImagePrice2K: &p2K, ImagePrice4K: &p4K, ImagePrice8K: &p8K,
		}}

		out, err := newPlazaService(channels, groups, nil).ListGroups(context.Background())
		require.NoError(t, err)
		p := out[0].Models[0].Pricing
		require.Len(t, p.Intervals, 4)
		require.Equal(t, "8K", p.Intervals[3].TierLabel)
		require.InDelta(t, 0.34, *p.Intervals[3].PerRequestPrice, 1e-9)
	})

	t.Run("shows channel 8K when channel interval configures 8K and group overrides it when set", func(t *testing.T) {
		channels := []Channel{{
			ID: 1, Name: "img-ch", Status: StatusActive, GroupIDs: []int64{10, 11},
			ModelPricing: []ChannelModelPricing{{
				Platform:        PlatformGemini,
				Models:          []string{"gemini-nano-banana-3"},
				BillingMode:     BillingModeImage,
				PerRequestPrice: testPtrFloat64(0.05),
				Intervals: []PricingInterval{
					{TierLabel: "8K", PerRequestPrice: &ch8K},
				},
			}},
		}}
		groups := []Group{
			{ID: 10, Name: "g-channel-8k", Platform: PlatformGemini, RateMultiplier: 1, ImagePrice1K: &p1K},
			{ID: 11, Name: "g-group-8k", Platform: PlatformGemini, RateMultiplier: 1, ImagePrice1K: &p1K, ImagePrice8K: &p8K},
		}

		out, err := newPlazaService(channels, groups, nil).ListGroups(context.Background())
		require.NoError(t, err)
		require.Len(t, out, 2)
		byName := map[string]*ChannelModelPricing{}
		for _, g := range out {
			byName[g.Name] = g.Models[0].Pricing
		}
		require.Len(t, byName["g-channel-8k"].Intervals, 4)
		require.Equal(t, "8K", byName["g-channel-8k"].Intervals[3].TierLabel)
		require.InDelta(t, 0.35, *byName["g-channel-8k"].Intervals[3].PerRequestPrice, 1e-9)

		require.Len(t, byName["g-group-8k"].Intervals, 4)
		require.Equal(t, "8K", byName["g-group-8k"].Intervals[3].TierLabel)
		require.InDelta(t, 0.34, *byName["g-group-8k"].Intervals[3].PerRequestPrice, 1e-9)
	})
}

func TestListPlazaGroups_RepoErrorsPropagate(t *testing.T) {
	sentinel := errors.New("boom")
	repo := &mockChannelRepository{
		listAllFn: func(ctx context.Context) ([]Channel, error) { return nil, sentinel },
	}
	svc := NewModelPlazaService(repo, &stubGroupRepoForAvailable{}, nil, nil, nil, nil, nil)
	out, err := svc.ListGroups(context.Background())
	require.Nil(t, out)
	require.ErrorIs(t, err, sentinel)

	svc2 := NewModelPlazaService(
		&mockChannelRepository{listAllFn: func(ctx context.Context) ([]Channel, error) { return nil, nil }},
		&stubGroupRepoForAvailable{listActiveErr: sentinel},
		nil, nil, nil, nil, nil,
	)
	out2, err2 := svc2.ListGroups(context.Background())
	require.Nil(t, out2)
	require.ErrorIs(t, err2, sentinel)

	ch := plazaPricedChannel(1, "ch", []int64{10}, PlatformAnthropic, "claude-sonnet")
	grp := []Group{{ID: 10, Name: "g", Status: StatusActive, Platform: PlatformAnthropic, RateMultiplier: 1}}
	svc3 := NewModelPlazaService(
		&mockChannelRepository{listAllFn: func(ctx context.Context) ([]Channel, error) { return []Channel{ch}, nil }},
		&stubGroupRepoForAvailable{activeGroups: grp},
		&plazaAccountRepoStub{err: sentinel},
		nil, nil, nil, nil,
	)
	out3, err3 := svc3.ListGroups(context.Background())
	require.Nil(t, out3)
	require.ErrorIs(t, err3, sentinel)

	compGrp := []Group{{ID: 10, Name: "comp", Status: StatusActive, Platform: PlatformComposite, RateMultiplier: 1}}
	svc4 := NewModelPlazaService(
		&mockChannelRepository{listAllFn: func(ctx context.Context) ([]Channel, error) { return []Channel{ch}, nil }},
		&stubGroupRepoForAvailable{activeGroups: compGrp},
		&plazaAccountRepoStub{accounts: plazaPricingAccounts(grp)},
		&plazaCompositeRouteRepoStub{err: sentinel},
		nil, nil, nil,
	)
	out4, err4 := svc4.ListGroups(context.Background())
	require.Nil(t, out4)
	require.ErrorIs(t, err4, sentinel)
}

// newPlazaServiceWithBilling 构造接入计费服务与解析器的广场服务：解析器的渠道服务与广场共用同一份渠道数据。
func newPlazaServiceWithBilling(channels []Channel, groups []Group, groupPlatforms map[int64]string, catalog *PricingService) *ModelPlazaService {
	repo := &mockChannelRepository{
		listAllFn: func(ctx context.Context) ([]Channel, error) { return channels, nil },
		getGroupPlatformsFn: func(ctx context.Context, _ []int64) (map[int64]string, error) {
			return groupPlatforms, nil
		},
	}
	cs := NewChannelService(repo, nil, nil, nil, nil)
	bs := NewBillingService(&config.Config{}, catalog)
	return NewModelPlazaService(repo, &stubGroupRepoForAvailable{activeGroups: plazaTestGroups(groups)},
		&plazaAccountRepoStub{accounts: plazaPricingAccounts(groups)}, nil, catalog, bs, NewModelPricingResolver(cs, bs))
}

func plazaModelsByName(models []PlazaModel) map[string]PlazaModel {
	out := make(map[string]PlazaModel, len(models))
	for _, m := range models {
		out[m.Name] = m
	}
	return out
}

func TestListGroups_TokenLadderFollowsGroupToggle(t *testing.T) {
	// 同一渠道挂开启/关闭阶梯的两个分组：实付档位随分组开关，官方阶梯不受影响。
	channels := []Channel{{
		ID: 1, Name: "ch", Status: StatusActive, GroupIDs: []int64{10, 20},
		ModelPricing: []ChannelModelPricing{{Platform: PlatformOpenAI, Models: []string{"gpt-5.4"}, BillingMode: BillingModeToken}},
	}}
	groups := []Group{
		{ID: 10, Name: "on", Platform: PlatformOpenAI, RateMultiplier: 1, LongContextPricingEnabled: true},
		{ID: 20, Name: "off", Platform: PlatformOpenAI, RateMultiplier: 2, LongContextPricingEnabled: false},
	}
	svc := newPlazaServiceWithBilling(channels, groups, map[int64]string{10: PlatformOpenAI, 20: PlatformOpenAI},
		newStubPricingServiceFromJSON(t, openAILadderCatalogJSON))
	out, err := svc.ListGroups(context.Background())
	require.NoError(t, err)
	require.Len(t, out, 2)

	on, off := out[0], out[1]
	require.True(t, on.LongContextPricingEnabled)
	require.False(t, off.LongContextPricingEnabled)

	onModel := on.Models[0]
	require.Equal(t, ContextPricingBasisWholeRequest, onModel.LongContextBasis)
	require.Len(t, onModel.Pricing.Intervals, 2)
	require.Equal(t, "≤272K", onModel.Pricing.Intervals[0].TierLabel)
	require.Equal(t, ">272K", onModel.Pricing.Intervals[1].TierLabel)
	require.InDelta(t, 2.5e-6, *onModel.Pricing.InputPrice, 1e-15)
	require.InDelta(t, 5e-6, *onModel.Pricing.Intervals[1].InputPrice, 1e-15)
	require.InDelta(t, 22.5e-6, *onModel.Pricing.Intervals[1].OutputPrice, 1e-15)
	require.InDelta(t, 5e-6, *onModel.Pricing.Intervals[1].CacheWritePrice, 1e-15)
	require.InDelta(t, 0.5e-6, *onModel.Pricing.Intervals[1].CacheReadPrice, 1e-15)

	offModel := off.Models[0]
	require.Empty(t, offModel.LongContextBasis)
	require.Empty(t, offModel.Pricing.Intervals)
	require.InDelta(t, 2.5e-6, *offModel.Pricing.InputPrice, 1e-15)

	for _, m := range []PlazaModel{onModel, offModel} {
		require.NotNil(t, m.OfficialPricing)
		require.Len(t, m.OfficialPricing.Intervals, 2, "官方阶梯不受分组开关影响")
		require.InDelta(t, 5e-6, *m.OfficialPricing.Intervals[1].InputPrice, 1e-15)
		require.InDelta(t, 2.5e-6, *m.OfficialPricing.InputPrice, 1e-15)
	}
}

func TestListGroups_GeminiCatalogLadderShownWholeRequest(t *testing.T) {
	channels := []Channel{{
		ID: 1, Name: "ch", Status: StatusActive, GroupIDs: []int64{10},
		ModelMapping: map[string]map[string]string{PlatformGemini: {"gemini-2.5-pro": "gemini-2.5-pro"}},
	}}
	groups := []Group{{ID: 10, Name: "g", Platform: PlatformGemini, RateMultiplier: 1, LongContextPricingEnabled: true}}
	svc := newPlazaServiceWithBilling(channels, groups, map[int64]string{10: PlatformGemini},
		newStubPricingServiceFromJSON(t, geminiLadderCatalogJSON))
	out, err := svc.ListGroups(context.Background())
	require.NoError(t, err)
	require.Len(t, out, 1)
	m := out[0].Models[0]
	require.Equal(t, ContextPricingBasisWholeRequest, m.LongContextBasis)
	require.Len(t, m.Pricing.Intervals, 2)
	require.Equal(t, "≤200K", m.Pricing.Intervals[0].TierLabel)
	require.Equal(t, ">200K", m.Pricing.Intervals[1].TierLabel)
	require.InDelta(t, 2.5e-6, *m.Pricing.Intervals[1].InputPrice, 1e-15)
	require.InDelta(t, 15e-6, *m.Pricing.Intervals[1].OutputPrice, 1e-15)
	// 官方参考价与实付同源：都来自目录数据的阶梯字段
	require.NotNil(t, m.OfficialPricing)
	require.Len(t, m.OfficialPricing.Intervals, 2)
}

func TestListGroups_GroupTokenCardOverridesChannelPricing(t *testing.T) {
	channels := []Channel{plazaPricedChannel(1, "ch", []int64{10}, PlatformAnthropic, "claude-sonnet-4")}
	groups := []Group{{
		ID: 10, Name: "g", Platform: PlatformAnthropic, RateMultiplier: 1, LongContextPricingEnabled: true,
		ModelPricing: []ChannelModelPricing{{Models: []string{"claude-sonnet-*"}, BillingMode: BillingModeToken, InputPrice: testPtrFloat64(1e-6)}},
	}}
	svc := newPlazaServiceWithBilling(channels, groups, map[int64]string{10: PlatformAnthropic}, nil)
	out, err := svc.ListGroups(context.Background())
	require.NoError(t, err)
	m := out[0].Models[0]
	require.InDelta(t, 1e-6, *m.Pricing.InputPrice, 1e-15, "分组价卡优先于渠道平价")
	require.InDelta(t, 15e-6, *m.Pricing.OutputPrice, 1e-15, "卡未配置的项回落目录价")
	require.Empty(t, m.Pricing.Intervals)
}

func TestListGroups_ImageModelKeepsTierSynthesisWithBilling(t *testing.T) {
	channels := []Channel{{
		ID: 1, Name: "ch", Status: StatusActive, GroupIDs: []int64{10},
		ModelPricing: []ChannelModelPricing{{
			Platform: PlatformOpenAI, Models: []string{"gpt-image-2"}, BillingMode: BillingModeImage,
			PerRequestPrice: testPtrFloat64(0.04),
		}},
	}}
	groups := []Group{{
		ID: 10, Name: "g", Platform: PlatformOpenAI, RateMultiplier: 1, LongContextPricingEnabled: true,
		ImagePrice1K: testPtrFloat64(0.02),
	}}
	svc := newPlazaServiceWithBilling(channels, groups, map[int64]string{10: PlatformOpenAI}, nil)
	out, err := svc.ListGroups(context.Background())
	require.NoError(t, err)
	m := out[0].Models[0]
	require.Equal(t, BillingModeImage, m.Pricing.BillingMode)
	require.Empty(t, m.LongContextBasis)
	require.Len(t, m.Pricing.Intervals, 4)
	require.InDelta(t, 0.02, *m.Pricing.Intervals[0].PerRequestPrice, 1e-12)
	require.InDelta(t, 0.04, *m.Pricing.Intervals[1].PerRequestPrice, 1e-12)
	require.InDelta(t, 0.04, *m.Pricing.Intervals[2].PerRequestPrice, 1e-12)
	require.InDelta(t, 0.04, *m.Pricing.Intervals[3].PerRequestPrice, 1e-12)
}

func TestListGroups_CatalogMissingStillShowsChannelFlatPricing(t *testing.T) {
	// 目录查不到的模型：计费按渠道平价（未配置项 $0），广场单档展示渠道平价，官方价为空。
	channels := []Channel{plazaPricedChannel(1, "ch", []int64{10}, PlatformAnthropic, "unknown-model-xyz")}
	groups := []Group{{ID: 10, Name: "g", Platform: PlatformAnthropic, RateMultiplier: 1, LongContextPricingEnabled: true}}
	svc := newPlazaServiceWithBilling(channels, groups, map[int64]string{10: PlatformAnthropic}, nil)
	out, err := svc.ListGroups(context.Background())
	require.NoError(t, err)
	m := out[0].Models[0]
	require.NotNil(t, m.Pricing)
	require.InDelta(t, 3e-6, *m.Pricing.InputPrice, 1e-15)
	require.Empty(t, m.Pricing.Intervals)
	require.Nil(t, m.Pricing.CacheWritePrice, "目录无价且渠道未配置 → 无价")
	require.Nil(t, m.OfficialPricing)
}

func TestListGroups_UnpricedConfiguredModelIsListed(t *testing.T) {
	const model = "provider-custom-chat"
	channels := []Channel{{
		ID: 1, Name: "ch", Status: StatusActive, GroupIDs: []int64{10},
		ModelPricing: []ChannelModelPricing{{
			Platform: PlatformGemini, Models: []string{model}, BillingMode: BillingModeToken,
		}},
	}}
	groups := []Group{{ID: 10, Name: "g", Platform: PlatformComposite, RateMultiplier: 1}}
	svc := newPlazaServiceWithBilling(channels, groups, map[int64]string{10: PlatformComposite}, nil)

	result, err := svc.ListGroups(context.Background())
	require.NoError(t, err)
	require.Len(t, result, 1)
	require.Len(t, result[0].Models, 1)
	listed := result[0].Models[0]
	require.Equal(t, model, listed.Name)
	require.Equal(t, PlatformGemini, listed.Platform)
	require.True(t, pricingNeedsFallback(listed.Pricing))
	require.Nil(t, listed.OfficialPricing)
}

func TestListGroups_GroupModelRateMultiplierScalesFinalDisplayPrice(t *testing.T) {
	const model = "gpt-5.4"
	channels := []Channel{{
		ID: 1, Name: "ch", Status: StatusActive, GroupIDs: []int64{10},
		ModelPricing: []ChannelModelPricing{{
			Platform: PlatformOpenAI, Models: []string{model}, BillingMode: BillingModeToken,
		}},
	}}
	groups := []Group{{
		ID: 10, Name: "g", Platform: PlatformOpenAI, RateMultiplier: 1, LongContextPricingEnabled: true,
		ModelPricing: []ChannelModelPricing{{
			Models: []string{model}, BillingMode: BillingModeToken, RateMultiplier: testPtrFloat64(1.5),
		}},
	}}
	pricingSvc := newStubPricingServiceFromMap(map[string]*LiteLLMModelPricing{
		model: {
			Mode:               "chat",
			InputCostPerToken:  2e-6,
			OutputCostPerToken: 6e-6,
		},
	})
	svc := newPlazaServiceWithBilling(
		channels, groups, map[int64]string{10: PlatformOpenAI}, pricingSvc,
	)

	out, err := svc.ListGroups(context.Background())
	require.NoError(t, err)
	require.Len(t, out, 1)
	require.Len(t, out[0].Models, 1)
	display := out[0].Models[0].Pricing
	require.NotNil(t, display)
	require.NotNil(t, display.InputPrice)
	require.NotNil(t, display.OutputPrice)
	require.InDelta(t, 3e-6, *display.InputPrice, 1e-12)
	require.InDelta(t, 9e-6, *display.OutputPrice, 1e-12)
}

func TestListGroups_TimePricingPassthrough(t *testing.T) {
	channels := []Channel{{
		ID: 1, Name: "ch", Status: StatusActive, GroupIDs: []int64{10},
		ModelPricing: []ChannelModelPricing{{
			Platform: PlatformDeepseek, Models: []string{"deepseek-chat"}, BillingMode: BillingModeToken,
			InputPrice: testPtrFloat64(0.28e-6), OutputPrice: testPtrFloat64(0.42e-6),
			TimePricing: &ChannelTimePricing{Timezone: "Asia/Shanghai", Periods: []ChannelTimePricingPeriod{
				{StartTime: "00:30", EndTime: "08:30", Multiplier: 0.5},
			}},
		}},
	}}
	groups := []Group{{ID: 10, Name: "cn", Platform: PlatformDeepseek, RateMultiplier: 1, LongContextPricingEnabled: true}}
	svc := newPlazaServiceWithBilling(channels, groups, map[int64]string{10: PlatformDeepseek}, nil)
	out, err := svc.ListGroups(context.Background())
	require.NoError(t, err)
	m := out[0].Models[0]
	require.NotNil(t, m.TimePricing)
	require.Equal(t, "Asia/Shanghai", m.TimePricing.Timezone)
	require.Len(t, m.TimePricing.Periods, 1)
	require.InDelta(t, 0.5, m.TimePricing.Periods[0].Multiplier, 1e-12)
	// 展示单价为标准时段价
	require.InDelta(t, 0.28e-6, *m.Pricing.InputPrice, 1e-15)
}

type plazaAccountRepoStub struct {
	AccountRepository
	accounts []Account
	err      error
}

func (s *plazaAccountRepoStub) ListModelAvailabilityCandidates(
	_ context.Context,
	_ *int64,
	_ []string,
	_ bool,
) ([]Account, error) {
	if s.err != nil {
		return nil, s.err
	}
	return s.accounts, nil
}

type plazaCompositeRouteRepoStub struct {
	CompositeModelRouteRepository
	byGroup map[int64][]CompositeModelRoute
	err     error
}

func (s *plazaCompositeRouteRepoStub) ListByGroup(
	_ context.Context,
	groupID int64,
	includeDisabled bool,
) ([]CompositeModelRoute, error) {
	if s.err != nil {
		return nil, s.err
	}
	routes := s.byGroup[groupID]
	if includeDisabled {
		return routes, nil
	}
	out := make([]CompositeModelRoute, 0, len(routes))
	for _, r := range routes {
		if r.Enabled {
			out = append(out, r)
		}
	}
	return out, nil
}

func newPlazaServiceWithAccess(
	channels []Channel,
	groups []Group,
	accounts []Account,
	routes map[int64][]CompositeModelRoute,
) *ModelPlazaService {
	repo := &mockChannelRepository{
		listAllFn: func(ctx context.Context) ([]Channel, error) { return channels, nil },
	}
	var routeRepo CompositeModelRouteRepository
	if routes != nil {
		routeRepo = &plazaCompositeRouteRepoStub{byGroup: routes}
	}
	return NewModelPlazaService(
		repo,
		&stubGroupRepoForAvailable{activeGroups: plazaTestGroups(groups)},
		&plazaAccountRepoStub{accounts: accounts},
		routeRepo,
		nil, nil, nil,
	)
}

func plazaModelNames(models []PlazaModel) []string {
	names := make([]string, 0, len(models))
	for _, m := range models {
		names = append(names, m.Name)
	}
	return names
}

func TestListPlazaGroups_GroupModelAllowlistFiltersModels(t *testing.T) {
	channels := []Channel{{
		ID: 1, Name: "ch", Status: StatusActive, GroupIDs: []int64{10, 20, 30},
		ModelPricing: []ChannelModelPricing{
			{
				Platform: PlatformOpenAI,
				Models:   []string{"gpt-5.4", "gpt-5.3-codex", "gpt-5.2-codex", "o3"},
			},
		},
	}}
	groups := []Group{
		{
			ID: 10, Name: "allowlisted", Platform: PlatformOpenAI, RateMultiplier: 1,
			ModelAllowlist: GroupModelAllowlist{Enabled: true, Models: []string{"gpt-*-codex", "o3"}},
		},
		{
			ID: 20, Name: "disabled-with-stale-list", Platform: PlatformOpenAI, RateMultiplier: 2,
			ModelAllowlist: GroupModelAllowlist{Enabled: false, Models: []string{"o3"}},
		},
		{
			ID: 30, Name: "enabled-empty", Platform: PlatformOpenAI, RateMultiplier: 3,
			ModelAllowlist: GroupModelAllowlist{Enabled: true, Models: nil},
		},
	}

	out, err := newPlazaService(channels, groups, nil).ListGroups(context.Background())
	require.NoError(t, err)
	require.Len(t, out, 2, "启用空白名单的分组过滤后无模型，应被省略")
	require.Equal(t, "allowlisted", out[0].Name)
	require.Equal(t, []string{"gpt-5.2-codex", "gpt-5.3-codex", "o3"}, plazaModelNames(out[0].Models))
	require.Equal(t, "disabled-with-stale-list", out[1].Name)
	require.Equal(t, []string{"gpt-5.2-codex", "gpt-5.3-codex", "gpt-5.4", "o3"}, plazaModelNames(out[1].Models))
}

func TestListPlazaGroups_FiltersByGroupAccountSupportedModelsAndAllowlistIntersection(t *testing.T) {
	channels := []Channel{
		plazaPricedChannel(1, "ch", []int64{10, 20}, PlatformAnthropic, "claude-opus-4-6", "claude-sonnet-4-6", "claude-haiku-4-5"),
	}
	groups := []Group{
		{
			ID: 10, Name: "g-accounts-only", Platform: PlatformAnthropic, RateMultiplier: 1,
		},
		{
			ID: 20, Name: "g-allowlist-and-accounts", Platform: PlatformAnthropic, RateMultiplier: 2,
			ModelAllowlist: GroupModelAllowlist{Enabled: true, Models: []string{"claude-sonnet-4-6", "claude-opus-4-6"}},
		},
	}
	accounts := []Account{
		{
			ID: 1, Platform: PlatformAnthropic, Type: AccountTypeAPIKey, Status: StatusActive, Schedulable: true,
			GroupIDs:    []int64{10, 20},
			Credentials: map[string]any{"model_mapping": map[string]any{"claude-sonnet-4-6": "claude-sonnet-4-6"}},
		},
		{
			ID: 2, Platform: PlatformAnthropic, Type: AccountTypeAPIKey, Status: StatusActive, Schedulable: true,
			GroupIDs:    []int64{10},
			Credentials: map[string]any{"model_mapping": map[string]any{"claude-haiku-4-5": "claude-haiku-4-5"}},
		},
	}

	out, err := newPlazaServiceWithAccess(channels, groups, accounts, nil).ListGroups(context.Background())
	require.NoError(t, err)
	require.Len(t, out, 2)
	// 分组 10：账号 1 + 账号 2 并集，排除 claude-opus-4-6
	require.Equal(t, []string{"claude-haiku-4-5", "claude-sonnet-4-6"}, plazaModelNames(out[0].Models))
	// 分组 20：白名单允许 sonnet/opus，但账号 1 只支持 sonnet，交集仅剩 sonnet
	require.Equal(t, []string{"claude-sonnet-4-6"}, plazaModelNames(out[1].Models))
}

func TestListPlazaGroups_HidesGroupsWithoutActiveSchedulableAccounts(t *testing.T) {
	channels := []Channel{
		plazaPricedChannel(1, "ch", []int64{10, 20}, PlatformOpenAI, "gpt-5.4", "gpt-5.3"),
	}
	groups := []Group{
		{
			ID: 10, Name: "no-accounts-plain", Platform: PlatformOpenAI, RateMultiplier: 1,
		},
		{
			ID: 20, Name: "paused-account-with-allowlist", Platform: PlatformOpenAI, RateMultiplier: 2,
			ModelAllowlist: GroupModelAllowlist{Enabled: true, Models: []string{"gpt-5.4"}},
		},
		{
			ID: 30, Name: "group-pricing-only", Platform: PlatformOpenAI,
			ModelPricing: []ChannelModelPricing{{Models: []string{"gpt-5.4"}}},
		},
	}
	accounts := []Account{
		{
			ID: 1, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Status: StatusDisabled, Schedulable: true,
			GroupIDs:    []int64{20},
			Credentials: map[string]any{"model_mapping": map[string]any{"gpt-5.4": "gpt-5.4"}},
		},
		{
			ID: 2, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Status: StatusActive, Schedulable: false,
			GroupIDs:    []int64{20},
			Credentials: map[string]any{"model_mapping": map[string]any{"gpt-5.4": "gpt-5.4"}},
		},
	}

	svc := newPlazaServiceWithAccess(channels, groups, accounts, nil)
	out, err := svc.ListGroups(context.Background())
	require.NoError(t, err)
	require.Empty(t, out)

	svc.accountRepo = nil
	out, err = svc.ListGroups(context.Background())
	require.NoError(t, err)
	require.Empty(t, out)
}

func TestListPlazaGroups_RequiresConfiguredModelInActiveGroup(t *testing.T) {
	channels := []Channel{
		plazaPricedChannel(1, "shared", []int64{10, 20, 30, 40}, PlatformOpenAI, "gpt-5.4", "gpt-5.3", "gpt-5.2", "gpt-5.1"),
	}
	groups := []Group{
		{ID: 10, Status: StatusActive, Platform: PlatformOpenAI, RateMultiplier: 1},
		{ID: 20, Status: StatusActive, Platform: PlatformOpenAI, RateMultiplier: 2},
		{ID: 30, Status: StatusDisabled, Platform: PlatformOpenAI},
		{ID: 40, Status: StatusActive, Platform: PlatformOpenAI},
	}
	accounts := []Account{
		{
			ID: 1, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Status: StatusActive, Schedulable: true,
			GroupIDs:    []int64{10, 30},
			Credentials: map[string]any{"model_mapping": map[string]any{"gpt-5.4": "upstream", "gpt-5.1": " "}},
		},
		{
			ID: 2, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Status: StatusActive, Schedulable: true,
			AccountGroups: []AccountGroup{{GroupID: 20}},
			Credentials:   map[string]any{"model_mapping": map[string]any{"gpt-5.3*": "upstream"}},
		},
		{
			ID: 3, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Status: StatusDisabled, Schedulable: true,
			GroupIDs:    []int64{10, 20},
			Credentials: map[string]any{"model_mapping": map[string]any{"gpt-5.2": "gpt-5.2"}},
		},
		{
			ID: 4, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Status: StatusActive, Schedulable: true,
			GroupIDs: []int64{10, 40},
		},
	}

	out, err := newPlazaServiceWithAccess(channels, groups, accounts, nil).ListGroups(context.Background())
	require.NoError(t, err)
	require.Len(t, out, 2)
	require.Equal(t, int64(10), out[0].ID)
	require.Equal(t, []string{"gpt-5.4"}, plazaModelNames(out[0].Models))
	require.Equal(t, int64(20), out[1].ID)
	require.Equal(t, []string{"gpt-5.3"}, plazaModelNames(out[1].Models))
}

func TestListPlazaGroups_TransientRateLimitedAccountStillParticipatesInAvailability(t *testing.T) {
	future := time.Now().Add(10 * time.Minute)
	channels := []Channel{
		plazaPricedChannel(1, "ch", []int64{10}, PlatformAnthropic, "claude-opus-4-6", "claude-sonnet-4-6"),
	}
	groups := []Group{{ID: 10, Name: "g", Platform: PlatformAnthropic, RateMultiplier: 1}}
	accounts := []Account{{
		ID: 1, Platform: PlatformAnthropic, Type: AccountTypeAPIKey, Status: StatusActive, Schedulable: true,
		RateLimitResetAt: &future,
		GroupIDs:         []int64{10},
		Credentials:      map[string]any{"model_mapping": map[string]any{"claude-sonnet-4-6": "claude-sonnet-4-6"}},
	}}

	out, err := newPlazaServiceWithAccess(channels, groups, accounts, nil).ListGroups(context.Background())
	require.NoError(t, err)
	require.Len(t, out, 1)
	require.Equal(t, []string{"claude-sonnet-4-6"}, plazaModelNames(out[0].Models), "短暂限流不应触发回退把不支持的模型放出来")
}

func TestListPlazaGroups_CompositeGroupFiltersByAccountPlatformsAndModels(t *testing.T) {
	channels := []Channel{{
		ID: 1, Name: "multi", Status: StatusActive, GroupIDs: []int64{10, 20},
		ModelPricing: []ChannelModelPricing{
			{Platform: PlatformAnthropic, Models: []string{"claude-sonnet-4-6", "claude-opus-4-6"}, InputPrice: testPtrFloat64(3e-6)},
			{Platform: PlatformOpenAI, Models: []string{"gpt-5.4", "gpt-5.3"}, InputPrice: testPtrFloat64(2e-6)},
			{Platform: PlatformGemini, Models: []string{"gemini-2.5-pro"}, InputPrice: testPtrFloat64(1.25e-6)},
			{Platform: PlatformGrok, Models: []string{"grok-4"}, InputPrice: testPtrFloat64(3e-6)},
		},
	}}
	groups := []Group{
		{ID: 10, Name: "comp-partial", Platform: PlatformComposite, Status: StatusActive, RateMultiplier: 1},
		{
			ID: 20, Name: "comp-empty", Platform: PlatformComposite, Status: StatusActive, RateMultiplier: 2,
			ModelAllowlist: GroupModelAllowlist{Enabled: true, Models: []string{"gpt-5.4", "gemini-2.5-pro"}},
		},
	}
	accounts := []Account{
		{
			ID: 1, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Status: StatusActive, Schedulable: true,
			GroupIDs:    []int64{10},
			Credentials: map[string]any{"model_mapping": map[string]any{"gpt-5.4": "gpt-5.4"}},
		},
		{
			ID: 2, Platform: PlatformAnthropic, Type: AccountTypeAPIKey, Status: StatusActive, Schedulable: true,
			GroupIDs:    []int64{10},
			Credentials: map[string]any{"model_mapping": map[string]any{"claude-*": "claude-sonnet-4-6"}},
		},
	}

	svc := newPlazaServiceWithAccess(channels, groups, accounts, nil)
	out, err := svc.ListGroups(context.Background())
	require.NoError(t, err)
	require.Len(t, out, 1)

	require.Equal(t, "comp-partial", out[0].Name)
	require.Equal(t, []string{"claude-opus-4-6", "claude-sonnet-4-6", "gpt-5.4"}, plazaModelNames(out[0].Models))

	platforms, err := svc.ResolveCompositeGroupPlatforms(context.Background(), groups)
	require.NoError(t, err)
	require.ElementsMatch(t, []string{PlatformAnthropic, PlatformOpenAI}, platforms[10])
	require.NotContains(t, platforms, int64(20))
}

func TestListPlazaGroups_CompositeRoutesHonorTargetPlatformAndUpstreamModel(t *testing.T) {
	channels := []Channel{{
		ID: 1, Name: "multi", Status: StatusActive, GroupIDs: []int64{10},
		ModelPricing: []ChannelModelPricing{
			{Platform: PlatformOpenAI, Models: []string{"my-fast", "gpt-5.4"}, InputPrice: testPtrFloat64(2e-6)},
			{Platform: PlatformAnthropic, Models: []string{"my-fast", "claude-sonnet-4-6"}, InputPrice: testPtrFloat64(3e-6)},
		},
	}}
	groups := []Group{{ID: 10, Name: "comp", Platform: PlatformComposite, RateMultiplier: 1}}
	accounts := []Account{
		{
			ID: 1, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Status: StatusActive, Schedulable: true,
			GroupIDs:    []int64{10},
			Credentials: map[string]any{"model_mapping": map[string]any{"gpt-5.4": "gpt-5.4"}},
		},
		{
			ID: 2, Platform: PlatformAnthropic, Type: AccountTypeAPIKey, Status: StatusActive, Schedulable: true,
			GroupIDs:    []int64{10},
			Credentials: map[string]any{"model_mapping": map[string]any{"my-fast": "claude-sonnet-4-6", "claude-sonnet-4-6": "claude-sonnet-4-6"}},
		},
	}
	routes := map[int64][]CompositeModelRoute{
		10: {
			{
				ID: 1, GroupID: 10, PublicModel: "my-fast", MatchType: CompositeRouteMatchExact,
				TargetPlatform: PlatformOpenAI, UpstreamModel: "gpt-5.4", Endpoint: CompositeRouteEndpointAny, Enabled: true,
			},
			{
				ID: 2, GroupID: 10, PublicModel: "claude-sonnet-4-6", MatchType: CompositeRouteMatchExact,
				TargetPlatform: PlatformOpenAI, UpstreamModel: "gpt-5.3", Endpoint: CompositeRouteEndpointAny, Enabled: false,
			},
			{
				ID: 3, GroupID: 10, PublicModel: "unavailable", MatchType: CompositeRouteMatchExact,
				TargetPlatform: PlatformOpenAI, UpstreamModel: "gpt-5.3", Endpoint: CompositeRouteEndpointAny, Enabled: true,
			},
		},
	}

	out, err := newPlazaServiceWithAccess(channels, groups, accounts, routes).ListGroups(context.Background())
	require.NoError(t, err)
	require.Len(t, out, 1)

	got := make([]string, 0, len(out[0].Models))
	for _, m := range out[0].Models {
		got = append(got, m.Platform+":"+m.Name)
	}
	// my-fast 被 any 端点路由固定指向 openai(gpt-5.4)，应仅以 openai 展示，不再保留不可达的 anthropic:my-fast；
	// 禁用的 route #2 不应生效，anthropic:claude-sonnet-4-6 正常保留。
	require.Equal(t, []string{
		"anthropic:claude-sonnet-4-6",
		"openai:gpt-5.4",
		"openai:my-fast",
	}, got)
}

func TestListPlazaGroups_MixedAntigravityAccountServesAnthropicAndGemini(t *testing.T) {
	channels := []Channel{{
		ID: 1, Name: "ch", Status: StatusActive, GroupIDs: []int64{10, 20},
		ModelPricing: []ChannelModelPricing{
			{Platform: PlatformAnthropic, Models: []string{"claude-sonnet-4-6", "claude-opus-4-6"}, InputPrice: testPtrFloat64(3e-6)},
			{Platform: PlatformGemini, Models: []string{"gemini-2.5-pro", "gemini-2.5-flash"}, InputPrice: testPtrFloat64(1.25e-6)},
		},
	}}
	groups := []Group{
		{ID: 10, Name: "g-anthropic", Platform: PlatformAnthropic, RateMultiplier: 1},
		{ID: 20, Name: "g-gemini-unmixed", Platform: PlatformGemini, RateMultiplier: 2},
	}
	accounts := []Account{
		{
			ID: 1, Platform: PlatformAntigravity, Type: AccountTypeOAuth, Status: StatusActive, Schedulable: true,
			GroupIDs:    []int64{10},
			Extra:       map[string]any{"mixed_scheduling": true},
			Credentials: map[string]any{"model_mapping": map[string]any{"claude-sonnet-4-6": "claude-sonnet-4-6"}},
		},
		{
			ID: 2, Platform: PlatformAntigravity, Type: AccountTypeOAuth, Status: StatusActive, Schedulable: true,
			GroupIDs:    []int64{20},
			Extra:       map[string]any{"mixed_scheduling": false},
			Credentials: map[string]any{"model_mapping": map[string]any{"gemini-2.5-pro": "gemini-2.5-pro"}},
		},
	}

	out, err := newPlazaServiceWithAccess(channels, groups, accounts, nil).ListGroups(context.Background())
	require.NoError(t, err)
	require.Len(t, out, 1)
	require.Equal(t, int64(10), out[0].ID)
	require.Equal(t, []string{"claude-sonnet-4-6"}, plazaModelNames(out[0].Models))
}

func TestListPlazaGroups_ChannelMappingCheckedBeforeOpenAIAccountSupport(t *testing.T) {
	channels := []Channel{{
		ID: 1, Name: "ch", Status: StatusActive, GroupIDs: []int64{10},
		ModelMapping: map[string]map[string]string{
			PlatformOpenAI: {
				"alias-ok":   "gpt-5.4",
				"alias-miss": "gpt-5.3",
			},
		},
		ModelPricing: []ChannelModelPricing{
			{Platform: PlatformOpenAI, Models: []string{"gpt-5.4", "gpt-5.3"}, InputPrice: testPtrFloat64(2e-6)},
		},
	}}
	groups := []Group{{ID: 10, Name: "g-openai", Platform: PlatformOpenAI, RateMultiplier: 1}}
	accounts := []Account{{
		ID: 1, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Status: StatusActive, Schedulable: true,
		GroupIDs:    []int64{10},
		Credentials: map[string]any{"model_mapping": map[string]any{"gpt-5.4": "gpt-5.4"}},
	}}

	out, err := newPlazaServiceWithAccess(channels, groups, accounts, nil).ListGroups(context.Background())
	require.NoError(t, err)
	require.Len(t, out, 1)
	require.Equal(t, []string{"alias-ok", "gpt-5.4"}, plazaModelNames(out[0].Models))
}

func TestListPlazaGroups_OpenAIOAuthRetiredAndPassthroughFilter(t *testing.T) {
	channels := []Channel{
		plazaPricedChannel(1, "ch", []int64{10, 20, 30}, PlatformOpenAI, "gpt-5.4", "gpt-5.5", "deepseek-chat", "gpt-not-configured"),
	}
	groups := []Group{
		{ID: 10, Name: "g-oauth", Platform: PlatformOpenAI, RateMultiplier: 1},
		{ID: 20, Name: "g-passthrough-unfiltered", Platform: PlatformOpenAI, RateMultiplier: 2},
		{ID: 30, Name: "g-passthrough-filtered", Platform: PlatformOpenAI, RateMultiplier: 3},
	}
	accounts := []Account{
		{
			ID: 1, Platform: PlatformOpenAI, Type: AccountTypeOAuth, Status: StatusActive, Schedulable: true,
			GroupIDs: []int64{10},
		},
		{
			ID: 2, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Status: StatusActive, Schedulable: true,
			GroupIDs:    []int64{20},
			Extra:       map[string]any{"openai_passthrough": true},
			Credentials: map[string]any{"model_mapping": map[string]any{"gpt-5.4": "gpt-5.4"}},
		},
		{
			ID: 3, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Status: StatusActive, Schedulable: true,
			GroupIDs:    []int64{30},
			Extra:       map[string]any{"openai_passthrough": true, "openai_passthrough_model_filter": true},
			Credentials: map[string]any{"model_mapping": map[string]any{"gpt-5.4": "gpt-5.4"}},
		},
	}

	out, err := newPlazaServiceWithAccess(channels, groups, accounts, nil).ListGroups(context.Background())
	require.NoError(t, err)
	require.Len(t, out, 2)
	require.Equal(t, int64(10), out[0].ID)
	require.Equal(t, []string{"gpt-5.4"}, plazaModelNames(out[0].Models))
	require.Equal(t, int64(30), out[1].ID)
	require.Equal(t, []string{"gpt-5.4"}, plazaModelNames(out[1].Models))
}

func TestListPlazaGroups_AnthropicBedrockFiltersUnsupportedModels(t *testing.T) {
	channels := []Channel{
		plazaPricedChannel(1, "ch", []int64{10}, PlatformAnthropic, "claude-sonnet-4-5", "claude-3-5-sonnet-20241022"),
	}
	groups := []Group{{ID: 10, Name: "g-bedrock", Platform: PlatformAnthropic, RateMultiplier: 1}}
	accounts := []Account{{
		ID: 1, Platform: PlatformAnthropic, Type: AccountTypeBedrock, Status: StatusActive, Schedulable: true,
		GroupIDs:    []int64{10},
		Credentials: map[string]any{"aws_region": "us-east-1"},
	}}

	out, err := newPlazaServiceWithAccess(channels, groups, accounts, nil).ListGroups(context.Background())
	require.NoError(t, err)
	require.Len(t, out, 1)
	require.Equal(t, []string{"claude-sonnet-4-5"}, plazaModelNames(out[0].Models))
}

func TestListPlazaGroups_AccountModelDeclarations(t *testing.T) {
	previous := xai.RuntimeModelMappingOptions()
	xai.SetRuntimeModelMappingOptions(xai.ModelMappingOptions{EnableCrossClientMap: true})
	t.Cleanup(func() { xai.SetRuntimeModelMappingOptions(previous) })

	channels := []Channel{
		plazaPricedChannel(1, "gemini", []int64{10}, PlatformGemini, "gemini-2.5-pro", "gemini-3.8-flash"),
		plazaPricedChannel(2, "grok", []int64{20}, PlatformGrok, "grok-4.6", "gpt-5.4"),
		plazaPricedChannel(3, "ollama", []int64{30}, PlatformOllamaCloud, "unconfigured"),
		plazaPricedChannel(4, "claude", []int64{40}, PlatformAnthropic, "claude-sonnet-4-5", "claude-unknown"),
	}
	groups := []Group{
		{ID: 10, Platform: PlatformGemini, RateMultiplier: 1},
		{ID: 20, Platform: PlatformGrok, RateMultiplier: 2},
		{ID: 30, Platform: PlatformOllamaCloud, RateMultiplier: 3},
		{ID: 40, Platform: PlatformAnthropic, RateMultiplier: 4},
	}
	accounts := []Account{
		{
			ID: 1, Platform: PlatformAntigravity, Type: AccountTypeOAuth, Status: StatusActive, Schedulable: true,
			GroupIDs:    []int64{10},
			Extra:       map[string]any{"mixed_scheduling": true},
			Credentials: map[string]any{"model_mapping": map[string]any{"gemini-2.5-pro": "gemini-2.5-pro"}},
		},
		{
			ID: 2, Platform: PlatformGrok, Type: AccountTypeAPIKey, Status: StatusActive, Schedulable: true,
			GroupIDs: []int64{20},
		},
		{
			ID: 3, Platform: PlatformOllamaCloud, Type: AccountTypeAPIKey, Status: StatusActive, Schedulable: true,
			GroupIDs: []int64{30}, Extra: map[string]any{OllamaCloudAllowedModelsExtraKey: []any{"qwen3.5:397b"}},
		},
		{
			ID: 4, Platform: PlatformAnthropic, Type: AccountTypeOAuth, Status: StatusActive, Schedulable: true,
			GroupIDs:    []int64{40},
			Credentials: map[string]any{"model_mapping": map[string]any{"claude-sonnet-4-5-20250929": "claude-sonnet-4-5-20250929"}},
		},
	}

	out, err := newPlazaServiceWithAccess(channels, groups, accounts, nil).ListGroups(context.Background())
	require.NoError(t, err)
	byGroup := make(map[int64][]string)
	for _, group := range out {
		byGroup[group.ID] = plazaModelNames(group.Models)
	}
	require.Equal(t, map[int64][]string{
		10: {"gemini-2.5-pro"},
		20: {"grok-4.6"},
		30: {"qwen3.5:397b"},
		40: {"claude-sonnet-4-5", "claude-sonnet-4-5-20250929"},
	}, byGroup)
}

func TestListPlazaGroups_CustomPlatformAccountModelsWithoutChannel(t *testing.T) {
	require.NoError(t, domain.SetDynamicPlatforms([]domain.PlatformSpec{{
		ID:          "acme_ai",
		DisplayName: "Acme AI",
		Gateway:     domain.PlatformGatewayOpenAI,
	}}))
	t.Cleanup(domain.ResetDynamicPlatforms)

	pricingSvc := newStubPricingServiceFromMap(map[string]*LiteLLMModelPricing{
		"gpt-4o-mini": {
			Mode:               "chat",
			InputCostPerToken:  0.15e-6,
			OutputCostPerToken: 0.6e-6,
		},
	})
	groups := []Group{{
		ID:             10,
		Name:           "acme-group",
		Platform:       "acme_ai",
		RateMultiplier: 2,
		ModelPricing: []ChannelModelPricing{{
			Models:      []string{"acme-pro"},
			BillingMode: BillingModeToken,
			InputPrice:  testPtrFloat64(2e-6),
			OutputPrice: testPtrFloat64(8e-6),
		}},
	}}
	accounts := []Account{{
		ID:          1,
		Platform:    "acme_ai",
		Type:        AccountTypeAPIKey,
		Status:      StatusActive,
		Schedulable: true,
		GroupIDs:    []int64{10},
		Credentials: map[string]any{
			"model_mapping": map[string]any{
				"acme-pro":      "acme-pro",
				"acme-unpriced": "acme-unpriced",
				"gpt-4o-mini":   "gpt-4o-mini",
			},
		},
	}}

	svc := newPlazaServiceWithAccess(nil, groups, accounts, nil)
	svc.pricingService = pricingSvc
	svc.billingService = NewBillingService(&config.Config{}, pricingSvc)
	svc.resolver = NewModelPricingResolver(nil, svc.billingService)

	out, err := svc.ListGroups(context.Background())
	require.NoError(t, err)
	require.Len(t, out, 1)
	require.Equal(t, "acme-group", out[0].Name)
	require.Equal(t, []string{"acme-pro", "acme-unpriced", "gpt-4o-mini"}, plazaModelNames(out[0].Models))

	byModel := make(map[string]PlazaModel, len(out[0].Models))
	for _, m := range out[0].Models {
		byModel[m.Name] = m
	}

	require.NotNil(t, byModel["acme-pro"].Pricing, "分组逐模型定价应正常返回")
	require.InDelta(t, 2e-6, *byModel["acme-pro"].Pricing.InputPrice, 1e-12)

	require.Nil(t, byModel["acme-unpriced"].Pricing, "未配价且无默认目录价的自定义模型仍应展示在模型广场（价格为空）")

	require.NotNil(t, byModel["gpt-4o-mini"].Pricing, "命中默认目录价的模型应自动回填展示价格")
	require.InDelta(t, 0.15e-6, *byModel["gpt-4o-mini"].Pricing.InputPrice, 1e-12)
}

func TestListPlazaGroups_CustomPlatformChannelWildcardRestrictAndInactive(t *testing.T) {
	require.NoError(t, domain.SetDynamicPlatforms([]domain.PlatformSpec{{
		ID:          "acme_ai",
		DisplayName: "Acme AI",
		Gateway:     domain.PlatformGatewayOpenAI,
	}}))
	t.Cleanup(domain.ResetDynamicPlatforms)

	channels := []Channel{
		{
			ID:             1,
			Name:           "acme-wildcard",
			Status:         StatusActive,
			RestrictModels: false,
			GroupIDs:       []int64{10},
			ModelPricing: []ChannelModelPricing{{
				Platform:    "acme_ai",
				Models:      []string{"*"},
				BillingMode: BillingModeToken,
				InputPrice:  testPtrFloat64(5e-6),
				OutputPrice: testPtrFloat64(15e-6),
			}},
		},
		{
			ID:                 2,
			Name:               "acme-restricted",
			Status:             StatusActive,
			RestrictModels:     true,
			BillingModelSource: BillingModelSourceRequested,
			GroupIDs:           []int64{20},
			ModelMapping:       map[string]map[string]string{"acme_ai": {"acme-alias": "acme-extra"}},
			ModelPricing: []ChannelModelPricing{{
				Platform:    "acme_ai",
				Models:      []string{"acme-allowed"},
				BillingMode: BillingModeToken,
				InputPrice:  testPtrFloat64(4e-6),
				OutputPrice: testPtrFloat64(12e-6),
			}},
		},
		{
			ID:       3,
			Name:     "acme-inactive",
			Status:   StatusDisabled,
			GroupIDs: []int64{30},
		},
		plazaPricedChannel(4, "acme-unrestricted", []int64{20}, "acme_ai", "acme-extra"),
	}
	groups := []Group{
		{ID: 10, Name: "g-wildcard", Platform: "acme_ai", RateMultiplier: 1},
		{ID: 20, Name: "g-restricted", Platform: "acme_ai", RateMultiplier: 2},
		{ID: 30, Name: "g-inactive", Platform: "acme_ai", RateMultiplier: 3},
	}
	accounts := []Account{{
		ID:          1,
		Platform:    "acme_ai",
		Type:        AccountTypeAPIKey,
		Status:      StatusActive,
		Schedulable: true,
		GroupIDs:    []int64{10, 20, 30},
		Credentials: map[string]any{
			"model_mapping": map[string]any{
				"acme-allowed": "acme-allowed",
				"acme-extra":   "acme-extra",
			},
		},
	}}

	out, err := newPlazaServiceWithAccess(channels, groups, accounts, nil).ListGroups(context.Background())
	require.NoError(t, err)
	require.Len(t, out, 2, "仅绑定停用渠道的分组不应展示")

	require.Equal(t, "g-wildcard", out[0].Name)
	require.Equal(t, []string{"acme-allowed", "acme-extra"}, plazaModelNames(out[0].Models))
	for _, model := range out[0].Models {
		require.NotNil(t, model.Pricing, model.Name)
		require.NotNil(t, model.Pricing.InputPrice, model.Name)
		require.InDelta(t, 5e-6, *model.Pricing.InputPrice, 1e-12, model.Name)
	}

	require.Equal(t, "g-restricted", out[1].Name)
	require.Equal(t, []string{"acme-allowed"}, plazaModelNames(out[1].Models), "RestrictModels=true 时不得把渠道未配置的账号侧模型暴露出来")
}

func TestListPlazaGroups_UpstreamAccountMappingUsesEffectivePrice(t *testing.T) {
	require.NoError(t, domain.SetDynamicPlatforms([]domain.PlatformSpec{{
		ID:          "acme_ai",
		DisplayName: "Acme AI",
		Gateway:     domain.PlatformGatewayOpenAI,
	}}))
	t.Cleanup(domain.ResetDynamicPlatforms)

	group := Group{ID: 10, Name: "acme-group", Platform: "acme_ai", RateMultiplier: 1}
	channel := plazaPricedChannel(1, "acme-channel", []int64{group.ID}, group.Platform, "acme-upstream")
	channel.ModelMapping = map[string]map[string]string{group.Platform: {"acme-route-alias": "acme-channel-mapped"}}
	accounts := []Account{{
		ID:          1,
		Platform:    group.Platform,
		Type:        AccountTypeAPIKey,
		Status:      StatusActive,
		Schedulable: true,
		GroupIDs:    []int64{group.ID},
		Credentials: map[string]any{"model_mapping": map[string]any{
			"acme-account-alias":  "acme-upstream",
			"acme-channel-mapped": "acme-upstream",
			"gpt-4o-mini":         "acme-upstream",
		}},
	}}
	catalog := newStubPricingServiceFromMap(map[string]*LiteLLMModelPricing{
		"gpt-4o-mini": {Mode: "chat", InputCostPerToken: 0.15e-6, OutputCostPerToken: 0.6e-6},
	})

	for _, source := range []string{BillingModelSourceUpstream, BillingModelSourceResponse} {
		t.Run(source, func(t *testing.T) {
			channel.BillingModelSource = source
			svc := newPlazaServiceWithBilling([]Channel{channel}, []Group{group}, map[int64]string{group.ID: group.Platform}, catalog)
			svc.accountRepo = &plazaAccountRepoStub{accounts: accounts}
			out, err := svc.ListGroups(context.Background())
			require.NoError(t, err)
			require.Len(t, out, 1)
			models := plazaModelsByName(out[0].Models)
			for _, name := range []string{"acme-account-alias", "acme-route-alias", "gpt-4o-mini"} {
				require.Contains(t, models, name)
				require.NotNil(t, models[name].Pricing, name)
				require.NotNil(t, models[name].Pricing.InputPrice, name)
				require.InDelta(t, 3e-6, *models[name].Pricing.InputPrice, 1e-12, name)
			}
		})
	}

	channel.BillingModelSource = BillingModelSourceUpstream
	channel.RestrictModels = true
	svc := newPlazaServiceWithAccess([]Channel{channel}, []Group{group}, accounts, nil)
	out, err := svc.ListGroups(context.Background())
	require.NoError(t, err)
	require.Len(t, out, 1)
	require.Equal(t, []string{"acme-route-alias"}, plazaModelNames(out[0].Models))
	require.NotNil(t, out[0].Models[0].Pricing)
	require.InDelta(t, 3e-6, *out[0].Models[0].Pricing.InputPrice, 1e-12)
}

func TestListPlazaGroups_CompositeGroupIncludesCustomPlatformAccountModels(t *testing.T) {
	require.NoError(t, domain.SetDynamicPlatforms([]domain.PlatformSpec{{
		ID:          "acme_ai",
		DisplayName: "Acme AI",
		Gateway:     domain.PlatformGatewayOpenAI,
	}}))
	t.Cleanup(domain.ResetDynamicPlatforms)

	groups := []Group{{ID: 10, Name: "comp-custom", Platform: PlatformComposite, RateMultiplier: 1}}
	accounts := []Account{{
		ID:          1,
		Platform:    "acme_ai",
		Type:        AccountTypeAPIKey,
		Status:      StatusActive,
		Schedulable: true,
		GroupIDs:    []int64{10},
		Credentials: map[string]any{
			"model_mapping": map[string]any{"acme-v1": "acme-v1"},
		},
	}}

	out, err := newPlazaServiceWithAccess(nil, groups, accounts, nil).ListGroups(context.Background())
	require.NoError(t, err)
	require.Len(t, out, 1)
	require.Len(t, out[0].Models, 1)
	require.Equal(t, "acme_ai", out[0].Models[0].Platform)
	require.Equal(t, "acme-v1", out[0].Models[0].Name)
}

func TestResolveCompositeGroupPlatforms_SkipsRepoWhenNoCompositeGroups(t *testing.T) {
	called := false
	repo := &mockChannelRepository{
		listAllFn: func(context.Context) ([]Channel, error) {
			called = true
			return nil, errors.New("should not be called")
		},
	}
	svc := NewModelPlazaService(repo, nil, nil, nil, nil, nil, nil)
	got, err := svc.ResolveCompositeGroupPlatforms(context.Background(), []Group{
		{ID: 1, Name: "anthropic-only", Platform: PlatformAnthropic},
		{ID: 2, Name: "openai-only", Platform: PlatformOpenAI},
		{ID: 3, Status: StatusDisabled, Platform: PlatformComposite},
	})
	require.NoError(t, err)
	require.Nil(t, got)
	require.False(t, called, "非 composite 分组不应触发渠道仓储查询")
}

func TestResolveCompositeGroupPlatforms_MatchesListGroupsAndCatalogOrder(t *testing.T) {
	require.NoError(t, domain.SetDynamicPlatforms([]domain.PlatformSpec{{
		ID:          "acme_ai",
		DisplayName: "Acme AI",
		Gateway:     domain.PlatformGatewayOpenAI,
	}}))
	t.Cleanup(domain.ResetDynamicPlatforms)

	channels := []Channel{
		{
			ID:       1,
			Name:     "ch-main",
			Status:   StatusActive,
			GroupIDs: []int64{10, 20},
			ModelPricing: []ChannelModelPricing{
				{Platform: PlatformDeepseek, Models: []string{"deepseek-flash"}, InputPrice: testPtrFloat64(1e-6)},
				{Platform: PlatformOpenAI, Models: []string{"gpt-5.4", "gpt-5.3"}, InputPrice: testPtrFloat64(2e-6)},
				{Platform: PlatformGemini, Models: []string{"gemini-2.5-pro"}, InputPrice: testPtrFloat64(1e-6)},
			},
		},
		{
			ID:             2,
			Name:           "ch-restricted",
			Status:         StatusActive,
			GroupIDs:       []int64{30},
			RestrictModels: true,
			ModelPricing: []ChannelModelPricing{
				{Platform: PlatformKimi, Models: []string{"kimi-k2"}, InputPrice: testPtrFloat64(1e-6)},
			},
			ModelMapping: map[string]map[string]string{
				PlatformOpenAI: {"gpt-unlisted": "gpt-unlisted"},
			},
		},
	}
	groups := []Group{
		{
			ID:             10,
			Name:           "comp-main",
			Status:         StatusActive,
			Platform:       PlatformComposite,
			RateMultiplier: 1,
			ModelAllowlist: GroupModelAllowlist{Enabled: true, Models: []string{"deepseek-flash", "gpt-5.4", "my-route", "acme-v1"}},
		},
		{
			ID:             20,
			Name:           "ordinary-openai",
			Platform:       PlatformOpenAI,
			RateMultiplier: 1,
		},
		{
			ID:             30,
			Name:           "comp-restricted",
			Status:         StatusActive,
			Platform:       PlatformComposite,
			RateMultiplier: 1,
		},
	}
	accounts := []Account{
		{
			ID: 1, Platform: PlatformDeepseek, Type: AccountTypeAPIKey, Status: StatusActive, Schedulable: true,
			GroupIDs: []int64{10},
		},
		{
			ID: 2, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Status: StatusActive, Schedulable: true,
			GroupIDs:    []int64{10, 20},
			Credentials: map[string]any{"model_mapping": map[string]any{"gpt-5.4": "gpt-5.4"}},
		},
		{
			ID: 3, Platform: "acme_ai", Type: AccountTypeAPIKey, Status: StatusActive, Schedulable: true,
			GroupIDs:    []int64{10},
			Credentials: map[string]any{"model_mapping": map[string]any{"acme-v1": "acme-v1"}},
		},
		{
			ID: 4, Platform: PlatformKimi, Type: AccountTypeAPIKey, Status: StatusActive, Schedulable: true,
			GroupIDs:    []int64{30},
			Credentials: map[string]any{"model_mapping": map[string]any{"kimi-k2": "kimi-k2"}},
		},
	}
	routes := map[int64][]CompositeModelRoute{
		10: {{
			ID: 1, GroupID: 10, PublicModel: "my-route", MatchType: CompositeRouteMatchExact,
			TargetPlatform: PlatformOpenAI, UpstreamModel: "gpt-5.4", Endpoint: CompositeRouteEndpointAny, Enabled: true,
		}},
	}

	svc := newPlazaServiceWithAccess(channels, groups, accounts, routes)
	plazaGroups, err := svc.ListGroups(context.Background())
	require.NoError(t, err)
	resolved, err := svc.ResolveCompositeGroupPlatforms(context.Background(), groups)
	require.NoError(t, err)

	// 验证与 ListGroups 实际产出的模型平台集合完全一致，且按 domain.Platforms() 顺序排列。
	plazaPlatformsByGroup := make(map[int64]map[string]struct{})
	for _, pg := range plazaGroups {
		if pg.Platform != PlatformComposite {
			continue
		}
		set := make(map[string]struct{})
		for _, m := range pg.Models {
			set[m.Platform] = struct{}{}
		}
		plazaPlatformsByGroup[pg.ID] = set
	}

	require.Equal(t, []string{PlatformOpenAI, PlatformDeepseek, "acme_ai"}, resolved[10])
	require.Equal(t, []string{PlatformKimi}, resolved[30])
	require.NotContains(t, resolved, int64(20), "普通非 composite 分组不返回在结果中")
	for _, gid := range []int64{10, 30} {
		require.Equal(t, sortPlatformsByCatalogOrder(plazaPlatformsByGroup[gid]), resolved[gid])
	}
}

func TestListGroups_GPTImage26MultimodalAndGroupSellingMultiplier(t *testing.T) {
	const model = "gpt-image-2.6-sunburst"
	catalog := newStubPricingServiceFromMap(map[string]*LiteLLMModelPricing{
		model: openAIGPTImage25FallbackPricing,
	})

	// 分组 10：渠道显式配置了图文单价 + 分组售价逐模型倍率 ×2（复现用户截图场景）
	// 分组 20：渠道仅配文本输入（图片价留空继承官方目录 $8/$30/$2）+ 分组售价逐模型倍率 ×2
	channels := []Channel{
		{
			ID: 1, Name: "ch-explicit", Status: StatusActive, GroupIDs: []int64{10},
			ModelPricing: []ChannelModelPricing{{
				Platform: PlatformOpenAI, Models: []string{model}, BillingMode: BillingModeToken,
				InputPrice: testPtrFloat64(5e-6), OutputPrice: testPtrFloat64(3e-5),
				CacheWritePrice: testPtrFloat64(1.25e-6), CacheReadPrice: testPtrFloat64(1.25e-6),
				ImageInputPrice: testPtrFloat64(8e-6), ImageOutputPrice: testPtrFloat64(3e-5), ImageCacheReadPrice: testPtrFloat64(2e-6),
			}},
			GroupSellingPricingRules: []GroupSellingPricingRule{{
				GroupIDs: []int64{10},
				Pricing: []ChannelModelPricing{{
					Platform: PlatformOpenAI, Models: []string{model}, BillingMode: BillingModeToken,
					RateMultiplier: testPtrFloat64(2),
				}},
			}},
		},
		{
			ID: 2, Name: "ch-sparse", Status: StatusActive, GroupIDs: []int64{20},
			ModelPricing: []ChannelModelPricing{{
				Platform: PlatformOpenAI, Models: []string{model}, BillingMode: BillingModeToken,
				InputPrice: testPtrFloat64(5e-6),
			}},
			GroupSellingPricingRules: []GroupSellingPricingRule{{
				GroupIDs: []int64{20},
				Pricing: []ChannelModelPricing{{
					Platform: PlatformOpenAI, Models: []string{model}, BillingMode: BillingModeToken,
					RateMultiplier: testPtrFloat64(2),
				}},
			}},
		},
	}
	groups := []Group{
		{ID: 10, Name: "g-explicit", Platform: PlatformOpenAI, RateMultiplier: 1},
		{ID: 20, Name: "g-sparse", Platform: PlatformOpenAI, RateMultiplier: 1},
	}
	svc := newPlazaServiceWithBilling(channels, groups, map[int64]string{10: PlatformOpenAI, 20: PlatformOpenAI}, catalog)

	out, err := svc.ListGroups(context.Background())
	require.NoError(t, err)
	require.Len(t, out, 2)

	byGroupID := make(map[int64]PlazaGroup, len(out))
	for _, g := range out {
		byGroupID[g.ID] = g
	}

	// 1. 显式渠道价 + ×2 分组售价：pricing 与实际扣费完全一致，base_pricing 保留原基准价
	explicitModel := byGroupID[10].Models[0]
	require.NotNil(t, explicitModel.Pricing)
	require.InDelta(t, 1e-5, *explicitModel.Pricing.InputPrice, 1e-12)
	require.InDelta(t, 6e-5, *explicitModel.Pricing.OutputPrice, 1e-12)
	require.InDelta(t, 2.5e-6, *explicitModel.Pricing.CacheReadPrice, 1e-12)
	require.NotNil(t, explicitModel.Pricing.ImageInputPrice)
	require.InDelta(t, 1.6e-5, *explicitModel.Pricing.ImageInputPrice, 1e-12)
	require.NotNil(t, explicitModel.Pricing.ImageOutputPrice)
	require.InDelta(t, 6e-5, *explicitModel.Pricing.ImageOutputPrice, 1e-12)
	require.NotNil(t, explicitModel.Pricing.ImageCacheReadPrice)
	require.InDelta(t, 4e-6, *explicitModel.Pricing.ImageCacheReadPrice, 1e-12)

	require.NotNil(t, explicitModel.BasePricing)
	require.InDelta(t, 8e-6, *explicitModel.BasePricing.ImageInputPrice, 1e-12)
	require.InDelta(t, 3e-5, *explicitModel.BasePricing.ImageOutputPrice, 1e-12)
	require.InDelta(t, 2e-6, *explicitModel.BasePricing.ImageCacheReadPrice, 1e-12)

	// 官方参考价包含图像输入/输出/缓存读取
	require.NotNil(t, explicitModel.OfficialPricing)
	require.InDelta(t, 5e-6, *explicitModel.OfficialPricing.InputPrice, 1e-12)
	require.Nil(t, explicitModel.OfficialPricing.OutputPrice)
	require.InDelta(t, 1.25e-6, *explicitModel.OfficialPricing.CacheReadPrice, 1e-12)
	require.NotNil(t, explicitModel.OfficialPricing.ImageInputPrice)
	require.InDelta(t, 8e-6, *explicitModel.OfficialPricing.ImageInputPrice, 1e-12)
	require.NotNil(t, explicitModel.OfficialPricing.ImageOutputPrice)
	require.InDelta(t, 3e-5, *explicitModel.OfficialPricing.ImageOutputPrice, 1e-12)
	require.NotNil(t, explicitModel.OfficialPricing.ImageCacheReadPrice)
	require.InDelta(t, 2e-6, *explicitModel.OfficialPricing.ImageCacheReadPrice, 1e-12)

	// 与真实计费口径核对：1000 image input + 1000 image output + 1000 image cache read
	cost, err := svc.billingService.CalculateTokenCostForRequest(TokenCostRequest{
		Ctx:   context.Background(),
		Model: model, Group: &groups[0], RateMultiplier: 1, Resolver: svc.resolver,
		Tokens: UsageTokens{
			InputTokens: 1000, ImageInputTokens: 1000,
			OutputTokens: 1000, ImageOutputTokens: 1000,
			CacheReadTokens: 1000, ImageCacheReadTokens: 1000,
		},
	})
	require.NoError(t, err)
	expectedCost := 1000 * (*explicitModel.Pricing.ImageInputPrice + *explicitModel.Pricing.ImageOutputPrice + *explicitModel.Pricing.ImageCacheReadPrice)
	require.InDelta(t, expectedCost, cost.ActualCost, 1e-12)

	// 2. 稀疏渠道价（继承目录）+ ×2 分组售价：pricing 与 base_pricing 均补全图片价
	sparseModel := byGroupID[20].Models[0]
	require.NotNil(t, sparseModel.Pricing)
	require.Nil(t, sparseModel.Pricing.OutputPrice)
	require.InDelta(t, 1.6e-5, *sparseModel.Pricing.ImageInputPrice, 1e-12)
	require.InDelta(t, 6e-5, *sparseModel.Pricing.ImageOutputPrice, 1e-12)
	require.InDelta(t, 4e-6, *sparseModel.Pricing.ImageCacheReadPrice, 1e-12)
	require.NotNil(t, sparseModel.BasePricing)
	require.InDelta(t, 8e-6, *sparseModel.BasePricing.ImageInputPrice, 1e-12)
	require.InDelta(t, 3e-5, *sparseModel.BasePricing.ImageOutputPrice, 1e-12)
	require.InDelta(t, 2e-6, *sparseModel.BasePricing.ImageCacheReadPrice, 1e-12)
}

func TestListGroups_CompositeGroupMultipleSellingRulesAllDisplayed(t *testing.T) {
	groupID := int64(106)
	channels := []Channel{{
		ID: 3, Name: "all", Status: StatusActive, GroupIDs: []int64{groupID},
		ModelPricing: []ChannelModelPricing{
			{
				Platform: PlatformOpenAI, Models: []string{"gpt-image-2.6-sunburst"}, BillingMode: BillingModeToken,
				InputPrice: testPtrFloat64(5e-6), ImageInputPrice: testPtrFloat64(8e-6),
				ImageOutputPrice: testPtrFloat64(3e-5), ImageCacheReadPrice: testPtrFloat64(2e-6),
			},
			{
				Platform: PlatformGemini, Models: []string{"gemini-3.8-flash-c"}, BillingMode: BillingModePerRequest,
				PerRequestPrice: testPtrFloat64(0.08),
			},
			{
				Platform: PlatformGemini, Models: []string{"gemini-4-neon-c"}, BillingMode: BillingModePerRequest,
				PerRequestPrice: testPtrFloat64(0.15),
			},
			{
				Platform: PlatformGemini, Models: []string{"gemini-4-neon"}, BillingMode: BillingModeToken,
				InputPrice: testPtrFloat64(3e-6), OutputPrice: testPtrFloat64(15e-6),
			},
			{
				Platform: PlatformMiniMax, Models: []string{"minimax-m4"}, BillingMode: BillingModeToken,
				InputPrice: testPtrFloat64(5e-6), OutputPrice: testPtrFloat64(20e-6),
			},
		},
		GroupSellingPricingRules: []GroupSellingPricingRule{
			{
				ID: 81, Name: "openai-img", GroupIDs: []int64{groupID},
				Pricing: []ChannelModelPricing{{
					Platform: PlatformOpenAI, Models: []string{"gpt-image-2.6-sunburst"}, BillingMode: BillingModeToken,
					RateMultiplier: testPtrFloat64(2),
				}},
			},
			{
				ID: 82, Name: "gemini-mix", GroupIDs: []int64{groupID},
				Pricing: []ChannelModelPricing{
					{
						Platform: PlatformGemini, Models: []string{"gemini-3.8-flash-c"}, BillingMode: BillingModePerRequest,
						PerRequestPrice: testPtrFloat64(0.32),
					},
					{
						Platform: PlatformGemini, Models: []string{"gemini-4-neon-c"}, BillingMode: BillingModePerRequest,
						RateMultiplier: testPtrFloat64(4),
					},
					{
						Platform: PlatformGemini, Models: []string{"gemini-4-neon"}, BillingMode: BillingModeToken,
						RateMultiplier: testPtrFloat64(2),
					},
				},
			},
			{
				ID: 83, Name: "minimax-x2", GroupIDs: []int64{groupID},
				Pricing: []ChannelModelPricing{{
					Platform: PlatformMiniMax, Models: []string{"minimax-m4"}, BillingMode: BillingModeToken,
					RateMultiplier: testPtrFloat64(2),
				}},
			},
		},
	}}
	groups := []Group{{ID: groupID, Name: "token-plan", Platform: PlatformComposite, RateMultiplier: 1}}
	accounts := []Account{
		{ID: 1, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Status: StatusActive, Schedulable: true, GroupIDs: []int64{groupID}, Credentials: map[string]any{"model_mapping": map[string]any{"gpt-image-2.6-sunburst": "gpt-image-2.6-sunburst"}}},
		{ID: 2, Platform: PlatformGemini, Type: AccountTypeAPIKey, Status: StatusActive, Schedulable: true, GroupIDs: []int64{groupID}, Credentials: map[string]any{"model_mapping": map[string]any{"gemini-3.8-flash-c": "gemini-3.8-flash-c", "gemini-4-neon-c": "gemini-4-neon-c", "gemini-4-neon": "gemini-4-neon"}}},
		{ID: 3, Platform: PlatformMiniMax, Type: AccountTypeAPIKey, Status: StatusActive, Schedulable: true, GroupIDs: []int64{groupID}, Credentials: map[string]any{"model_mapping": map[string]any{"minimax-m4": "minimax-m4"}}},
	}
	repo := &mockChannelRepository{
		listAllFn: func(ctx context.Context) ([]Channel, error) { return channels, nil },
		getGroupPlatformsFn: func(ctx context.Context, _ []int64) (map[int64]string, error) {
			return map[int64]string{groupID: PlatformComposite}, nil
		},
	}
	cs := NewChannelService(repo, nil, nil, nil, nil)
	bs := NewBillingService(&config.Config{}, newStubPricingServiceFromMap(map[string]*LiteLLMModelPricing{
		"gpt-image-2.6-sunburst": openAIGPTImage25FallbackPricing,
	}))
	svc := NewModelPlazaService(repo, &stubGroupRepoForAvailable{activeGroups: plazaTestGroups(groups)}, &plazaAccountRepoStub{accounts: accounts}, nil, nil, bs, NewModelPricingResolver(cs, bs))

	out, err := svc.ListGroups(context.Background())
	require.NoError(t, err)
	require.Len(t, out, 1)
	byName := plazaModelsByName(out[0].Models)
	require.Len(t, byName, 5)

	// Rule 81 (OpenAI)
	gptImg := byName["gpt-image-2.6-sunburst"]
	require.NotNil(t, gptImg.GroupSellingPricing)
	require.Equal(t, "openai-img", gptImg.GroupSellingPricing.RuleName)
	require.InDelta(t, 1.6e-5, *gptImg.Pricing.ImageInputPrice, 1e-12)

	// Rule 82 (Gemini per_request fixed price $0.32)
	flashC := byName["gemini-3.8-flash-c"]
	require.NotNil(t, flashC.GroupSellingPricing)
	require.Equal(t, "gemini-mix", flashC.GroupSellingPricing.RuleName)
	require.Equal(t, "pricing", flashC.GroupSellingPricing.Mode)
	require.Equal(t, BillingModePerRequest, flashC.Pricing.BillingMode)
	require.InDelta(t, 0.32, *flashC.Pricing.PerRequestPrice, 1e-12)

	// Rule 82 (Gemini per_request multiplier ×4 on base $0.15 -> $0.60)
	neonC := byName["gemini-4-neon-c"]
	require.NotNil(t, neonC.GroupSellingPricing)
	require.Equal(t, "multiplier", neonC.GroupSellingPricing.Mode)
	require.InDelta(t, 4.0, neonC.GroupSellingPricing.RateMultiplier, 1e-12)
	require.NotNil(t, neonC.BasePricing)
	require.InDelta(t, 0.15, *neonC.BasePricing.PerRequestPrice, 1e-12)
	require.InDelta(t, 0.60, *neonC.Pricing.PerRequestPrice, 1e-12)

	// Rule 82 (Gemini token multiplier ×2 -> $6 / $30)
	neon := byName["gemini-4-neon"]
	require.NotNil(t, neon.GroupSellingPricing)
	require.InDelta(t, 2.0, neon.GroupSellingPricing.RateMultiplier, 1e-12)
	require.InDelta(t, 6e-6, *neon.Pricing.InputPrice, 1e-12)
	require.InDelta(t, 3e-5, *neon.Pricing.OutputPrice, 1e-12)
	require.InDelta(t, 3e-6, *neon.BasePricing.InputPrice, 1e-12)

	// Rule 83 (MiniMax token multiplier ×2 -> $10 / $40)
	minimax := byName["minimax-m4"]
	require.NotNil(t, minimax.GroupSellingPricing)
	require.Equal(t, "minimax-x2", minimax.GroupSellingPricing.RuleName)
	require.InDelta(t, 2.0, minimax.GroupSellingPricing.RateMultiplier, 1e-12)
	require.InDelta(t, 1e-5, *minimax.Pricing.InputPrice, 1e-12)
	require.InDelta(t, 4e-5, *minimax.Pricing.OutputPrice, 1e-12)
	require.InDelta(t, 5e-6, *minimax.BasePricing.InputPrice, 1e-12)
}

func TestListGroups_GroupSellingPerRequestMultiplierIgnoresStaleTokenPrices(t *testing.T) {
	const groupID = int64(106)
	channels := []Channel{{
		ID: 3, Name: "all", Status: StatusActive, GroupIDs: []int64{groupID},
		ModelPricing: []ChannelModelPricing{
			{
				Platform: PlatformGemini, Models: []string{"gemini-3.8-flash-c"}, BillingMode: BillingModePerRequest,
				InputPrice: testPtrFloat64(7.5e-7), OutputPrice: testPtrFloat64(3.75e-6),
				CacheWritePrice: testPtrFloat64(0), CacheReadPrice: testPtrFloat64(7.5e-8),
				PerRequestPrice: testPtrFloat64(0.08),
			},
			{
				Platform: PlatformGemini, Models: []string{"gemini-4-hydrogen-c"}, BillingMode: BillingModePerRequest,
				InputPrice: testPtrFloat64(1.5e-6), OutputPrice: testPtrFloat64(7.5e-6),
				PerRequestPrice: testPtrFloat64(0.16),
			},
		},
		GroupSellingPricingRules: []GroupSellingPricingRule{{
			ID: 82, Name: "", GroupIDs: []int64{groupID},
			Pricing: []ChannelModelPricing{
				{
					Platform: PlatformGemini, Models: []string{"gemini-3.8-flash-c"}, BillingMode: BillingModePerRequest,
					RateMultiplier:  testPtrFloat64(4),
					InputPrice:      testPtrFloat64(7.5e-7),
					OutputPrice:     testPtrFloat64(3.75e-6),
					CacheWritePrice: testPtrFloat64(0),
					CacheReadPrice:  testPtrFloat64(7.5e-8),
					ImageInputPrice: testPtrFloat64(0),
				},
				{
					Platform: PlatformGemini, Models: []string{"gemini-4-hydrogen-c"}, BillingMode: BillingModePerRequest,
					RateMultiplier: testPtrFloat64(4),
					InputPrice:     testPtrFloat64(1.5e-6),
					OutputPrice:    testPtrFloat64(7.5e-6),
				},
			},
		}},
	}}
	groups := []Group{{ID: groupID, Name: "token-plan", Platform: PlatformComposite, RateMultiplier: 1}}
	accounts := []Account{{
		ID: 2, Platform: PlatformGemini, Type: AccountTypeAPIKey, Status: StatusActive, Schedulable: true,
		GroupIDs: []int64{groupID},
		Credentials: map[string]any{"model_mapping": map[string]any{
			"gemini-3.8-flash-c":  "gemini-3.8-flash-c",
			"gemini-4-hydrogen-c": "gemini-4-hydrogen-c",
		}},
	}}
	repo := &mockChannelRepository{
		listAllFn: func(ctx context.Context) ([]Channel, error) { return channels, nil },
		getGroupPlatformsFn: func(ctx context.Context, _ []int64) (map[int64]string, error) {
			return map[int64]string{groupID: PlatformComposite}, nil
		},
	}
	cs := NewChannelService(repo, nil, nil, nil, nil)
	bs := NewBillingService(&config.Config{}, newStubPricingServiceFromMap(nil))
	svc := NewModelPlazaService(repo, &stubGroupRepoForAvailable{activeGroups: plazaTestGroups(groups)}, &plazaAccountRepoStub{accounts: accounts}, nil, nil, bs, NewModelPricingResolver(cs, bs))

	out, err := svc.ListGroups(context.Background())
	require.NoError(t, err)
	require.Len(t, out, 1)
	byName := plazaModelsByName(out[0].Models)

	flashC := byName["gemini-3.8-flash-c"]
	require.NotNil(t, flashC.GroupSellingPricing)
	require.Equal(t, "multiplier", flashC.GroupSellingPricing.Mode)
	require.InDelta(t, 4.0, flashC.GroupSellingPricing.RateMultiplier, 1e-12)
	require.NotNil(t, flashC.BasePricing)
	require.NotNil(t, flashC.BasePricing.PerRequestPrice)
	require.InDelta(t, 0.08, *flashC.BasePricing.PerRequestPrice, 1e-12)
	require.NotNil(t, flashC.Pricing)
	require.NotNil(t, flashC.Pricing.PerRequestPrice)
	require.InDelta(t, 0.32, *flashC.Pricing.PerRequestPrice, 1e-12)

	hydrogenC := byName["gemini-4-hydrogen-c"]
	require.NotNil(t, hydrogenC.GroupSellingPricing)
	require.Equal(t, "multiplier", hydrogenC.GroupSellingPricing.Mode)
	require.InDelta(t, 4.0, hydrogenC.GroupSellingPricing.RateMultiplier, 1e-12)
	require.NotNil(t, hydrogenC.BasePricing)
	require.NotNil(t, hydrogenC.BasePricing.PerRequestPrice)
	require.InDelta(t, 0.16, *hydrogenC.BasePricing.PerRequestPrice, 1e-12)
	require.NotNil(t, hydrogenC.Pricing)
	require.NotNil(t, hydrogenC.Pricing.PerRequestPrice)
	require.InDelta(t, 0.64, *hydrogenC.Pricing.PerRequestPrice, 1e-12)
}
