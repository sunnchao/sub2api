package service

import (
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/stretchr/testify/require"
)

func TestPricingServiceProviderScopedLookup(t *testing.T) {
	deepseekPricing := &LiteLLMModelPricing{
		LiteLLMProvider:    "deepseek",
		InputCostPerToken:  1.32e-6,
		OutputCostPerToken: 3.96e-6,
	}
	tencentPricing := &LiteLLMModelPricing{
		LiteLLMProvider:    "tencent",
		InputCostPerToken:  1.74e-6,
		OutputCostPerToken: 3.48e-6,
	}
	hunyuanPricing := &LiteLLMModelPricing{
		LiteLLMProvider:    "hunyuan",
		InputCostPerToken:  4.17e-7,
		OutputCostPerToken: 0.000001,
	}
	svc := &PricingService{pricingData: map[string]*LiteLLMModelPricing{
		"deepseek-v4-pro":         deepseekPricing,
		"tencent/deepseek-v4-pro": tencentPricing,
		"hunyuan/hy4":             hunyuanPricing,
		"tencent/key-only":        {InputCostPerToken: 1e-6, OutputCostPerToken: 2e-6},
	}}

	require.Same(t, tencentPricing, svc.GetModelPricingForProvider("deepseek-v4-pro", "tencent"))
	require.Same(t, deepseekPricing, svc.GetModelPricingForProvider("deepseek-v4-pro", "deepseek"))
	require.Same(t, tencentPricing, svc.GetModelPricingForProvider("tencent/deepseek-v4-pro", "tencent"))
	require.Same(t, hunyuanPricing, svc.GetModelPricingForProvider("hy4", "tencent"))
	require.NotNil(t, svc.GetModelPricingForProvider("key-only", "tencent"))
	require.Nil(t, svc.GetModelPricingForProvider("deepseek-v4-pro", "anthropic"))

	onlyDeepseek := &PricingService{pricingData: map[string]*LiteLLMModelPricing{
		"deepseek-v4-pro": deepseekPricing,
	}}
	require.Nil(t, onlyDeepseek.GetModelPricingForProvider("deepseek-v4-pro", "tencent"))
	require.True(t, onlyDeepseek.HasConflictingModelProvider("deepseek-v4-pro", "tencent"))
	require.Nil(t, onlyDeepseek.GetModelPricingForProvider("claude-opus-5", "tencent"))
	require.Nil(t, onlyDeepseek.GetModelPricingForProvider("gpt-5.4", "tencent"))

	bareEntry := &PricingService{pricingData: map[string]*LiteLLMModelPricing{
		"deepseek-v4-pro": {InputCostPerToken: 1e-6, OutputCostPerToken: 2e-6},
	}}
	require.Nil(t, bareEntry.GetModelPricingForProvider("deepseek-v4-pro", "tencent"))
	require.Nil(t, bareEntry.GetIdentifiedModelPricingForProvider("deepseek-v4-pro", "tencent"))
	require.True(t, bareEntry.HasConflictingModelProvider("deepseek-v4-pro", "tencent"))

	names := svc.ListModelNamesForPlatform(domain.PlatformSpec{LiteLLMProvider: "tencent"})
	require.ElementsMatch(t, []string{"tencent/deepseek-v4-pro", "hunyuan/hy4", "tencent/key-only"}, names)
	require.Equal(t, []string{"deepseek-v4-pro"}, svc.ListModelNamesForPlatform(domain.PlatformSpec{LiteLLMProvider: "deepseek"}))
}

func TestPricingProviderForPlatformOnlyScopesCustomPlatforms(t *testing.T) {
	require.Empty(t, PricingProviderForPlatform(PlatformGemini))
	require.Empty(t, PricingProviderForPlatform(PlatformOpenAI))
	require.Empty(t, PricingProviderForPlatform(PlatformAntigravity))

	require.NoError(t, domain.SetDynamicPlatforms([]domain.PlatformSpec{{
		ID:              "hunyuan_test",
		DisplayName:     "Hunyuan Test",
		Gateway:         domain.PlatformGatewayOpenAI,
		LiteLLMProvider: "tencent",
	}}))
	t.Cleanup(domain.ResetDynamicPlatforms)

	require.Equal(t, "tencent", PricingProviderForPlatform("hunyuan_test"))
}

func TestBillingServiceProviderScopedPricingDoesNotCrossProvider(t *testing.T) {
	onlyDeepseek := &PricingService{pricingData: map[string]*LiteLLMModelPricing{
		"deepseek-v4-pro": {
			LiteLLMProvider:    "deepseek",
			InputCostPerToken:  1.32e-6,
			OutputCostPerToken: 3.96e-6,
		},
	}}
	billing := NewBillingService(&config.Config{}, onlyDeepseek)

	_, err := billing.GetModelPricingForProvider("deepseek-v4-pro", "tencent")
	require.ErrorIs(t, err, ErrModelPricingUnavailable)

	_, err = billing.GetModelPricingForProvider("claude-opus-5", "tencent")
	require.ErrorIs(t, err, ErrModelPricingUnavailable)

	// 同系列内置兜底仍可使用；provider 只阻止跨系列误命中。
	pricing, err := billing.GetModelPricingForProvider("gpt-5.4", "openai")
	require.NoError(t, err)
	require.NotNil(t, pricing)
}

func TestBillingServiceProviderScopedPricingUsesTencentEntry(t *testing.T) {
	svc := &PricingService{pricingData: map[string]*LiteLLMModelPricing{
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
	}}
	billing := NewBillingService(&config.Config{}, svc)

	pricing, err := billing.GetModelPricingForProvider("deepseek-v4-pro", "tencent")
	require.NoError(t, err)
	require.InDelta(t, 1.74e-6, pricing.InputPricePerToken, 1e-12)
	require.InDelta(t, 3.48e-6, pricing.OutputPricePerToken, 1e-12)

	deepseekPricing, err := billing.GetModelPricingForProvider("deepseek-v4-pro", "deepseek")
	require.NoError(t, err)
	require.InDelta(t, 6.6e-7, deepseekPricing.InputPricePerToken, 1e-12)
}
