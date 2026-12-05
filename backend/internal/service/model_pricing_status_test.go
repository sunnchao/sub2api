//go:build unit

package service

import (
	"context"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/stretchr/testify/require"
)

func TestCheckModelPricingStatus_PrecedencePartialAndMissing(t *testing.T) {
	require.NoError(t, domain.SetDynamicPlatforms([]domain.PlatformSpec{{
		ID:          "acme_ai",
		DisplayName: "Acme AI",
	}}))
	t.Cleanup(domain.ResetDynamicPlatforms)

	pricingSvc := newStubPricingServiceFromMap(map[string]*LiteLLMModelPricing{
		"gpt-4o-mini": {
			Mode:               "chat",
			InputCostPerToken:  0.15e-6,
			OutputCostPerToken: 0.6e-6,
		},
		"acme-image-v1": {
			Mode:               "image_generation",
			TokenPricingAbsent: true,
			OutputCostPerImage: 0.04,
		},
	})
	billingSvc := NewBillingService(&config.Config{}, pricingSvc)

	groups := []Group{
		{
			ID:             10,
			Name:           "acme-main",
			Platform:       "acme_ai",
			Status:         StatusActive,
			RateMultiplier: 1,
			ModelPricing: []ChannelModelPricing{{
				Models:      []string{"acme-group-priced"},
				BillingMode: BillingModeToken,
				InputPrice:  testPtrFloat64(1e-6),
				OutputPrice: testPtrFloat64(2e-6),
			}},
		},
		{
			ID:             20,
			Name:           "acme-secondary",
			Platform:       "acme_ai",
			Status:         StatusActive,
			RateMultiplier: 1,
		},
	}

	channels := []Channel{{
		ID:                 1,
		Name:               "acme-ch",
		Status:             StatusActive,
		BillingModelSource: BillingModelSourceUpstream,
		GroupIDs:           []int64{10},
		ModelPricing: []ChannelModelPricing{
			{
				Platform:    "acme_ai",
				Models:      []string{"acme-channel-priced", "acme-group-priced"},
				BillingMode: BillingModeToken,
				InputPrice:  testPtrFloat64(3e-6),
				OutputPrice: testPtrFloat64(6e-6),
			},
			{
				// 仅添加模型名但未填写任何单价，不应误判为已配置价格参数
				Platform:    "acme_ai",
				Models:      []string{"acme-blank"},
				BillingMode: BillingModeToken,
			},
		},
	}}

	channelRepo := &mockChannelRepository{
		listAllFn: func(ctx context.Context) ([]Channel, error) { return channels, nil },
		getGroupPlatformsFn: func(ctx context.Context, groupIDs []int64) (map[int64]string, error) {
			return map[int64]string{
				10: "acme_ai",
				20: "acme_ai",
			}, nil
		},
	}
	channelSvc := NewChannelService(channelRepo, &stubGroupRepoForAvailable{activeGroups: groups}, nil, pricingSvc, nil)

	t.Run("single group resolves group -> channel -> default -> missing", func(t *testing.T) {
		items, err := channelSvc.CheckModelPricingStatus(context.Background(), billingSvc, ModelPricingStatusQuery{
			Platform: "acme_ai",
			GroupIDs: []int64{10},
			Models: []ModelPricingStatusItemQuery{
				{Model: "acme-group-priced"},
				{Model: "acme-channel-priced"},
				{Model: "acme-alias", TargetModel: "acme-channel-priced"},
				{Model: "gpt-4o-mini"},
				{Model: "acme-image-v1"},
				{Model: "acme-blank"},
				{Model: "acme-unpriced-v1"},
			},
		})
		require.NoError(t, err)
		require.Len(t, items, 7)

		byModel := make(map[string]ModelPricingStatusItem, len(items))
		for _, item := range items {
			byModel[item.Model] = item
		}

		require.True(t, byModel["acme-group-priced"].Configured)
		require.Equal(t, ModelPricingStatusSourceGroup, byModel["acme-group-priced"].Source)
		require.InDelta(t, 1e-6, *byModel["acme-group-priced"].InputPrice, 1e-12)

		require.True(t, byModel["acme-channel-priced"].Configured)
		require.Equal(t, ModelPricingStatusSourceChannel, byModel["acme-channel-priced"].Source)
		require.InDelta(t, 3e-6, *byModel["acme-channel-priced"].InputPrice, 1e-12)

		// BillingModelSource=upstream 时，账号映射目标模型命中渠道定价也视为已配价
		require.True(t, byModel["acme-alias"].Configured)
		require.Equal(t, ModelPricingStatusSourceChannel, byModel["acme-alias"].Source)

		require.True(t, byModel["gpt-4o-mini"].Configured)
		require.Equal(t, ModelPricingStatusSourceDefault, byModel["gpt-4o-mini"].Source)

		require.True(t, byModel["acme-image-v1"].Configured)
		require.Equal(t, ModelPricingStatusSourceDefault, byModel["acme-image-v1"].Source)
		require.Equal(t, string(BillingModeImage), byModel["acme-image-v1"].BillingMode)
		require.InDelta(t, 0.04, *byModel["acme-image-v1"].PerRequestPrice, 1e-12)

		require.False(t, byModel["acme-blank"].Configured)
		require.Equal(t, ModelPricingStatusSourceMissing, byModel["acme-blank"].Source)

		require.False(t, byModel["acme-unpriced-v1"].Configured)
		require.Equal(t, ModelPricingStatusSourceMissing, byModel["acme-unpriced-v1"].Source)
	})

	t.Run("multiple groups marks partial when one group lacks pricing", func(t *testing.T) {
		items, err := channelSvc.CheckModelPricingStatus(context.Background(), billingSvc, ModelPricingStatusQuery{
			Platform: "acme_ai",
			GroupIDs: []int64{10, 20},
			Models: []ModelPricingStatusItemQuery{
				{Model: "acme-channel-priced"},
				{Model: "gpt-4o-mini"},
				{Model: "acme-unpriced-v1"},
			},
		})
		require.NoError(t, err)
		require.Len(t, items, 3)

		require.False(t, items[0].Configured)
		require.Equal(t, ModelPricingStatusSourcePartial, items[0].Source)

		require.True(t, items[1].Configured)
		require.Equal(t, ModelPricingStatusSourceDefault, items[1].Source)

		require.False(t, items[2].Configured)
		require.Equal(t, ModelPricingStatusSourceMissing, items[2].Source)
	})

	t.Run("no groups selected checks default catalog only", func(t *testing.T) {
		items, err := channelSvc.CheckModelPricingStatus(context.Background(), billingSvc, ModelPricingStatusQuery{
			Platform: "acme_ai",
			Models: []ModelPricingStatusItemQuery{
				{Model: "gpt-4o-mini"},
				{Model: "acme-channel-priced"},
			},
		})
		require.NoError(t, err)
		require.Len(t, items, 2)
		require.True(t, items[0].Configured)
		require.Equal(t, ModelPricingStatusSourceDefault, items[0].Source)
		require.False(t, items[1].Configured)
		require.Equal(t, ModelPricingStatusSourceMissing, items[1].Source)
	})
}

func TestResolveSingleGroupModelPricingStatus_AppliesModelRateMultiplier(t *testing.T) {
	pricingSvc := newStubPricingServiceFromMap(map[string]*LiteLLMModelPricing{
		"gpt-4o-mini": {
			Mode:               "chat",
			InputCostPerToken:  0.15e-6,
			OutputCostPerToken: 0.6e-6,
		},
	})
	billingSvc := NewBillingService(&config.Config{}, pricingSvc)
	channelSvc := &ChannelService{}

	t.Run("rate-only token card uses base prices", func(t *testing.T) {
		group := &Group{
			ID:             10,
			Name:           "rate-only",
			Status:         StatusActive,
			RateMultiplier: 1,
			ModelPricing: []ChannelModelPricing{{
				Models:         []string{"gpt-4o-mini"},
				BillingMode:    BillingModeToken,
				RateMultiplier: testPtrFloat64(2),
			}},
		}

		item, ok := channelSvc.resolveSingleGroupModelPricingStatus(
			context.Background(), billingSvc, group, "", "", "gpt-4o-mini", "",
		)
		require.True(t, ok)
		require.True(t, item.Configured)
		require.Equal(t, ModelPricingStatusSourceGroup, item.Source)
		require.NotNil(t, item.InputPrice)
		require.NotNil(t, item.OutputPrice)
		require.InDelta(t, 0.3e-6, *item.InputPrice, 1e-12)
		require.InDelta(t, 1.2e-6, *item.OutputPrice, 1e-12)
	})

	t.Run("explicit prices are scaled", func(t *testing.T) {
		group := &Group{
			ID:             11,
			Name:           "explicit",
			Status:         StatusActive,
			RateMultiplier: 1,
			ModelPricing: []ChannelModelPricing{{
				Models:         []string{"gpt-4o-mini"},
				BillingMode:    BillingModeToken,
				InputPrice:     testPtrFloat64(1e-6),
				OutputPrice:    testPtrFloat64(2e-6),
				RateMultiplier: testPtrFloat64(1.5),
			}},
		}

		item, ok := channelSvc.resolveSingleGroupModelPricingStatus(
			context.Background(), billingSvc, group, "", "", "gpt-4o-mini", "",
		)
		require.True(t, ok)
		require.True(t, item.Configured)
		require.Equal(t, ModelPricingStatusSourceGroup, item.Source)
		require.InDelta(t, 1.5e-6, *item.InputPrice, 1e-12)
		require.InDelta(t, 3e-6, *item.OutputPrice, 1e-12)
	})
}

func TestCheckModelPricingStatus_ProviderScopedCustomPlatform(t *testing.T) {
	require.NoError(t, domain.SetDynamicPlatforms([]domain.PlatformSpec{{
		ID:              "hunyuan_test",
		DisplayName:     "Hunyuan Test",
		Gateway:         domain.PlatformGatewayOpenAI,
		LiteLLMProvider: "tencent",
	}}))
	t.Cleanup(domain.ResetDynamicPlatforms)

	t.Run("other provider catalog entry is missing", func(t *testing.T) {
		pricingSvc := newStubPricingServiceFromMap(map[string]*LiteLLMModelPricing{
			"deepseek-v4-pro": {
				LiteLLMProvider:    "deepseek",
				InputCostPerToken:  1.32e-6,
				OutputCostPerToken: 3.96e-6,
			},
		})
		billingSvc := NewBillingService(&config.Config{}, pricingSvc)
		channelSvc := &ChannelService{pricingService: pricingSvc}

		items, err := channelSvc.CheckModelPricingStatus(context.Background(), billingSvc, ModelPricingStatusQuery{
			Platform: "hunyuan_test",
			Models:   []ModelPricingStatusItemQuery{{Model: "deepseek-v4-pro"}},
		})
		require.NoError(t, err)
		require.Len(t, items, 1)
		require.False(t, items[0].Configured)
		require.Equal(t, ModelPricingStatusSourceMissing, items[0].Source)
	})

	t.Run("provider-qualified catalog entry is default pricing", func(t *testing.T) {
		pricingSvc := newStubPricingServiceFromMap(map[string]*LiteLLMModelPricing{
			"deepseek-v4-pro": {
				LiteLLMProvider:    "deepseek",
				InputCostPerToken:  1.32e-6,
				OutputCostPerToken: 3.96e-6,
			},
			"tencent/deepseek-v4-pro": {
				LiteLLMProvider:    "tencent",
				InputCostPerToken:  1.74e-6,
				OutputCostPerToken: 3.48e-6,
			},
		})
		billingSvc := NewBillingService(&config.Config{}, pricingSvc)
		channelSvc := &ChannelService{pricingService: pricingSvc}

		items, err := channelSvc.CheckModelPricingStatus(context.Background(), billingSvc, ModelPricingStatusQuery{
			Platform: "hunyuan_test",
			Models:   []ModelPricingStatusItemQuery{{Model: "deepseek-v4-pro"}},
		})
		require.NoError(t, err)
		require.Len(t, items, 1)
		require.True(t, items[0].Configured)
		require.Equal(t, ModelPricingStatusSourceDefault, items[0].Source)
		require.InDelta(t, 1.74e-6, *items[0].InputPrice, 1e-12)
		require.InDelta(t, 3.48e-6, *items[0].OutputPrice, 1e-12)
	})
}
