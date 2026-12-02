//go:build unit

package service

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestPricingService_AudioAndImageCacheCatalogAndOverrides(t *testing.T) {
	catalogJSON := `{
		"multimodal-test": {
			"litellm_provider": "openai",
			"mode": "chat",
			"input_cost_per_token": 5e-6,
			"input_cost_per_token_priority": 10e-6,
			"output_cost_per_token": 20e-6,
			"output_cost_per_token_priority": 40e-6,
			"cache_read_input_token_cost": 1.25e-6,
			"cache_read_input_token_cost_priority": 2.5e-6,
			"input_cost_per_image_token": 8e-6,
			"cache_read_input_image_token_cost": 2e-6,
			"input_cost_per_audio_token": 30e-6,
			"input_cost_per_audio_token_priority": 60e-6,
			"output_cost_per_audio_token": 90e-6,
			"output_cost_per_audio_token_priority": 180e-6,
			"cache_read_input_token_cost_per_audio_token": 6e-6,
			"cache_read_input_audio_token_cost_priority": 12e-6
		},
		"audio-cache-alias": {
			"litellm_provider": "gemini",
			"mode": "chat",
			"input_cost_per_token": 1e-6,
			"output_cost_per_token": 2e-6,
			"cache_read_input_token_cost": 0.2e-6,
			"input_cost_per_audio_token": 4e-6,
			"output_cost_per_audio_token": 8e-6,
			"cache_read_input_token_cost_per_audio_token": 0.5e-6
		}
	}`

	svc := newPricingServiceWithOverride(t, `{
		"audio-cache-alias": {
			"input_cost_per_token": 3e-6,
			"input_cost_per_audio_token": 0,
			"output_cost_per_audio_token": 11e-6,
			"cache_read_input_audio_token_cost": 0.9e-6,
			"cache_read_input_image_token_cost": 0.4e-6
		}
	}`)
	data, err := svc.parsePricingData([]byte(catalogJSON))
	require.NoError(t, err)

	base := data["multimodal-test"]
	require.NotNil(t, base)
	require.NotNil(t, base.InputCostPerAudioToken)
	require.InDelta(t, 30e-6, *base.InputCostPerAudioToken, 1e-12)
	require.NotNil(t, base.InputCostPerAudioTokenPriority)
	require.InDelta(t, 60e-6, *base.InputCostPerAudioTokenPriority, 1e-12)
	require.NotNil(t, base.OutputCostPerAudioToken)
	require.InDelta(t, 90e-6, *base.OutputCostPerAudioToken, 1e-12)
	require.NotNil(t, base.OutputCostPerAudioTokenPriority)
	require.InDelta(t, 180e-6, *base.OutputCostPerAudioTokenPriority, 1e-12)
	require.NotNil(t, base.CacheReadInputAudioTokenCost)
	require.InDelta(t, 6e-6, *base.CacheReadInputAudioTokenCost, 1e-12)
	require.NotNil(t, base.CacheReadInputAudioTokenCostPriority)
	require.InDelta(t, 12e-6, *base.CacheReadInputAudioTokenCostPriority, 1e-12)
	require.InDelta(t, 2e-6, base.CacheReadInputImageTokenCost, 1e-12)

	patched := data["audio-cache-alias"]
	require.NotNil(t, patched)
	require.NotNil(t, patched.InputCostPerAudioToken)
	require.Zero(t, *patched.InputCostPerAudioToken, "explicit override 0 must remain explicit 0")
	require.NotNil(t, patched.OutputCostPerAudioToken)
	require.InDelta(t, 11e-6, *patched.OutputCostPerAudioToken, 1e-12)
	require.NotNil(t, patched.CacheReadInputAudioTokenCost)
	require.InDelta(t, 0.9e-6, *patched.CacheReadInputAudioTokenCost, 1e-12)
	require.InDelta(t, 0.4e-6, patched.CacheReadInputImageTokenCost, 1e-12)

	// Operator flat override clears dedicated audio rate unless audio rate is also specified.
	flatSvc := newPricingServiceWithOverride(t, `{"multimodal-test": {"input_cost_per_token": 7e-6, "cache_read_input_token_cost": 1e-6}}`)
	flatData, err := flatSvc.parsePricingData([]byte(catalogJSON))
	require.NoError(t, err)
	require.Nil(t, flatData["multimodal-test"].InputCostPerAudioToken)
	require.Nil(t, flatData["multimodal-test"].CacheReadInputAudioTokenCost)
	require.NotNil(t, flatData["multimodal-test"].OutputCostPerAudioToken)

	// Bundled catalog check for gemini-3-flash & gemini-3-flash-preview audio cache rates.
	body, err := os.ReadFile(filepath.Join("..", "..", "resources", "model-pricing", "model_prices_and_context_window.json"))
	require.NoError(t, err)
	defaultSvc := &PricingService{cfg: &config.Config{}}
	defaultData, err := defaultSvc.parsePricingData(body)
	require.NoError(t, err)
	for _, model := range []string{"gemini-3-flash", "gemini-3-flash-preview"} {
		entry := defaultData[model]
		require.NotNil(t, entry, model)
		require.NotNil(t, entry.CacheReadInputAudioTokenCost, model)
		require.InDelta(t, 1e-7, *entry.CacheReadInputAudioTokenCost, 1e-12, model)
		require.NotNil(t, entry.CacheReadInputAudioTokenCostPriority, model)
		require.InDelta(t, 1.8e-7, *entry.CacheReadInputAudioTokenCostPriority, 1e-12, model)
	}
}

func newResolverWithMultimodalCatalog(t *testing.T, platform string, channelPricing []ChannelModelPricing) *ModelPricingResolver {
	t.Helper()
	const groupID = 100
	var cs *ChannelService
	if len(channelPricing) > 0 {
		repo := &mockChannelRepository{
			listAllFn: func(_ context.Context) ([]Channel, error) {
				return []Channel{{
					ID:           1,
					Name:         "test-multimodal-channel",
					Status:       StatusActive,
					GroupIDs:     []int64{groupID},
					ModelPricing: channelPricing,
				}}, nil
			},
			getGroupPlatformsFn: func(_ context.Context, _ []int64) (map[int64]string, error) {
				return map[int64]string{groupID: platform}, nil
			},
		}
		cs = NewChannelService(repo, nil, nil, nil, nil)
	}
	pricingSvc := &PricingService{
		pricingData: map[string]*LiteLLMModelPricing{
			"multimodal-catalog": {
				Mode:                                 "chat",
				LiteLLMProvider:                      "openai",
				SupportsServiceTier:                  true,
				InputCostPerToken:                    5e-6,
				InputCostPerTokenPriority:            10e-6,
				OutputCostPerToken:                   20e-6,
				OutputCostPerTokenPriority:           40e-6,
				CacheCreationInputTokenCost:          6e-6,
				CacheReadInputTokenCost:              1e-6,
				CacheReadInputTokenCostPriority:      2e-6,
				InputCostPerImageToken:               8e-6,
				OutputCostPerImageToken:              30e-6,
				CacheReadInputImageTokenCost:         2.5e-6,
				InputCostPerAudioToken:               testPtrFloat64(40e-6),
				InputCostPerAudioTokenPriority:       testPtrFloat64(80e-6),
				OutputCostPerAudioToken:              testPtrFloat64(100e-6),
				OutputCostPerAudioTokenPriority:      testPtrFloat64(200e-6),
				CacheReadInputAudioTokenCost:         testPtrFloat64(4e-6),
				CacheReadInputAudioTokenCostPriority: testPtrFloat64(8e-6),
				LongContextInputTokenThreshold:       100000,
				LongContextInputCostMultiplier:       2.0,
				LongContextOutputCostMultiplier:      1.5,
			},
		},
	}
	bs := NewBillingService(&config.Config{}, pricingSvc)
	return NewModelPricingResolver(cs, bs)
}

func TestModelPricingResolver_MultimodalUnsetZeroExplicitPriorityIntervalsAndLongContext(t *testing.T) {
	t.Run("unset inherits catalog modality rates and explicit zero means free without fallback", func(t *testing.T) {
		r := newResolverWithMultimodalCatalog(t, PlatformOpenAI, []ChannelModelPricing{{
			Platform:            "openai",
			Models:              []string{"multimodal-catalog"},
			BillingMode:         BillingModeToken,
			InputPrice:          testPtrFloat64(6e-6),
			OutputPrice:         testPtrFloat64(24e-6),
			ImageCacheReadPrice: testPtrFloat64(0), // explicit free
			AudioOutputPrice:    testPtrFloat64(150e-6),
			// AudioInputPrice is nil -> inherit catalog 40e-6
		}})

		resolved := r.Resolve(context.Background(), PricingInput{Model: "multimodal-catalog", GroupID: groupIDPtr()})
		require.NotNil(t, resolved)
		require.True(t, resolved.BasePricing.ImageCacheReadPriceExplicit)
		require.Zero(t, resolved.BasePricing.ImageCacheReadPricePerToken)
		require.NotNil(t, resolved.BasePricing.AudioInputPricePerToken)
		require.InDelta(t, 40e-6, *resolved.BasePricing.AudioInputPricePerToken, 1e-12)
		require.NotNil(t, resolved.BasePricing.AudioOutputPricePerToken)
		require.InDelta(t, 150e-6, *resolved.BasePricing.AudioOutputPricePerToken, 1e-12)

		tokens := UsageTokens{
			InputTokens:          1000, // 500 text + 300 image + 200 audio
			ImageInputTokens:     300,
			AudioInputTokens:     200,
			OutputTokens:         600, // 300 text + 200 image + 100 audio
			ImageOutputTokens:    200,
			AudioOutputTokens:    100,
			CacheReadTokens:      500, // 200 text + 200 image + 100 audio
			ImageCacheReadTokens: 200,
			AudioCacheReadTokens: 100,
		}
		bd := r.billingService.computeTokenBreakdown(resolved.BasePricing, tokens, 1.0, "", false)
		require.InDelta(t, 500*6e-6, bd.InputCost, 1e-12)
		require.InDelta(t, 300*8e-6, bd.ImageInputCost, 1e-12)
		require.InDelta(t, 200*40e-6, bd.AudioInputCost, 1e-12)
		require.InDelta(t, 300*24e-6, bd.OutputCost, 1e-12)
		require.InDelta(t, 200*30e-6, bd.ImageOutputCost, 1e-12)
		require.InDelta(t, 100*150e-6, bd.AudioOutputCost, 1e-12)
		require.Zero(t, bd.ImageCacheReadCost, "explicit 0 image cache read price must bill $0 without fallback")
		require.InDelta(t, 200*1e-6+100*4e-6, bd.CacheReadCost, 1e-12)
		require.InDelta(t,
			bd.InputCost+bd.ImageInputCost+bd.AudioInputCost+bd.OutputCost+bd.ImageOutputCost+bd.AudioOutputCost+bd.CacheCreationCost+bd.CacheReadCost+bd.ImageCacheReadCost,
			bd.TotalCost, 1e-12)
	})

	t.Run("explicit channel cache_read_price clears catalog audio cache rate and explicit zero audio rates do not fall back", func(t *testing.T) {
		r := newResolverWithMultimodalCatalog(t, PlatformOpenAI, []ChannelModelPricing{{
			Platform:         "openai",
			Models:           []string{"multimodal-catalog"},
			BillingMode:      BillingModeToken,
			InputPrice:       testPtrFloat64(6e-6),
			OutputPrice:      testPtrFloat64(24e-6),
			CacheReadPrice:   testPtrFloat64(1.5e-6),
			AudioInputPrice:  testPtrFloat64(0),
			AudioOutputPrice: testPtrFloat64(0),
		}})
		resolved := r.Resolve(context.Background(), PricingInput{Model: "multimodal-catalog", GroupID: groupIDPtr()})
		require.Nil(t, resolved.BasePricing.AudioCacheReadPricePerToken, "explicit cache_read_price must clear catalog audio cache rate")
		require.NotNil(t, resolved.BasePricing.AudioInputPricePerToken)
		require.Zero(t, *resolved.BasePricing.AudioInputPricePerToken)
		require.NotNil(t, resolved.BasePricing.AudioOutputPricePerToken)
		require.Zero(t, *resolved.BasePricing.AudioOutputPricePerToken)

		bd := r.billingService.computeTokenBreakdown(resolved.BasePricing, UsageTokens{
			InputTokens:          200,
			AudioInputTokens:     100,
			OutputTokens:         200,
			AudioOutputTokens:    100,
			CacheReadTokens:      300,
			ImageCacheReadTokens: 100,
			AudioCacheReadTokens: 100,
		}, 1.0, "", false)
		require.InDelta(t, 100*6e-6, bd.InputCost, 1e-12)
		require.Zero(t, bd.AudioInputCost)
		require.InDelta(t, 100*24e-6, bd.OutputCost, 1e-12)
		require.Zero(t, bd.AudioOutputCost)
		require.InDelta(t, 100*2.5e-6, bd.ImageCacheReadCost, 1e-12)
		require.InDelta(t, 200*1.5e-6, bd.CacheReadCost, 1e-12, "audio cache read must use explicit cache_read_price")
	})

	t.Run("priority tier, fast multiplier, interval inheritance, and long context multipliers", func(t *testing.T) {
		r := newResolverWithMultimodalCatalog(t, PlatformOpenAI, []ChannelModelPricing{{
			Platform:            "openai",
			Models:              []string{"multimodal-catalog"},
			BillingMode:         BillingModeToken,
			FastMultiplier:      testPtrFloat64(2.5),
			ImageCacheReadPrice: testPtrFloat64(3e-6),
			AudioInputPrice:     testPtrFloat64(50e-6),
			AudioOutputPrice:    testPtrFloat64(120e-6),
			Intervals: []PricingInterval{{
				MinTokens:   0,
				MaxTokens:   testPtrInt(200000),
				InputPrice:  testPtrFloat64(7e-6),
				OutputPrice: testPtrFloat64(25e-6),
			}},
		}})
		resolved := r.Resolve(context.Background(), PricingInput{Model: "multimodal-catalog", GroupID: groupIDPtr()})

		// Interval inherits top-level modality overrides + priority catalog rates.
		ivPricing := r.GetIntervalPricing(resolved, 50000)
		require.NotNil(t, ivPricing)
		require.True(t, ivPricing.ImageCacheReadPriceExplicit)
		require.InDelta(t, 3e-6, ivPricing.ImageCacheReadPricePerToken, 1e-12)
		require.InDelta(t, 50e-6, *ivPricing.AudioInputPricePerToken, 1e-12)
		require.InDelta(t, 120e-6, *ivPricing.AudioOutputPricePerToken, 1e-12)

		// Channel fast multiplier scales explicit modality overrides cleanly end-to-end.
		fastCost, err := r.billingService.CalculateCostUnified(CostInput{
			Ctx:     context.Background(),
			Model:   "multimodal-catalog",
			GroupID: groupIDPtr(),
			Tokens: UsageTokens{
				InputTokens:          400,
				AudioInputTokens:     200,
				OutputTokens:         200,
				AudioOutputTokens:    100,
				CacheReadTokens:      300,
				ImageCacheReadTokens: 200,
				AudioCacheReadTokens: 100,
			},
			RateMultiplier: 1.0,
			ServiceTier:    "priority",
			Resolver:       r,
		})
		require.NoError(t, err)
		require.InDelta(t, 200*(7e-6*2.5), fastCost.InputCost, 1e-12)
		require.InDelta(t, 200*(50e-6*2.5), fastCost.AudioInputCost, 1e-12)
		require.InDelta(t, 100*(25e-6*2.5), fastCost.OutputCost, 1e-12)
		require.InDelta(t, 100*(120e-6*2.5), fastCost.AudioOutputCost, 1e-12)
		require.InDelta(t, 200*(3e-6*2.5), fastCost.ImageCacheReadCost, 1e-12)
		require.InDelta(t, 100*(4e-6*2.5), fastCost.CacheReadCost, 1e-12)

		// Native catalog priority tier without channel multiplier uses *_Priority rates.
		rCatalog := newResolverWithMultimodalCatalog(t, PlatformOpenAI, nil)
		catalogResolved := rCatalog.Resolve(context.Background(), PricingInput{Model: "multimodal-catalog"})
		prioBD := rCatalog.billingService.computeTokenBreakdown(catalogResolved.BasePricing, UsageTokens{
			InputTokens:          200,
			AudioInputTokens:     100,
			OutputTokens:         200,
			AudioOutputTokens:    100,
			CacheReadTokens:      300,
			AudioCacheReadTokens: 100,
		}, 1.0, "priority", false)
		require.InDelta(t, 100*10e-6, prioBD.InputCost, 1e-12)
		require.InDelta(t, 100*80e-6, prioBD.AudioInputCost, 1e-12)
		require.InDelta(t, 100*40e-6, prioBD.OutputCost, 1e-12)
		require.InDelta(t, 100*200e-6, prioBD.AudioOutputCost, 1e-12)
		require.InDelta(t, 200*2e-6+100*8e-6, prioBD.CacheReadCost, 1e-12)

		// Long-context triggers >100k and scales image cache + audio input (2.0x) and audio output (1.5x).
		longBD := rCatalog.billingService.computeTokenBreakdown(catalogResolved.BasePricing, UsageTokens{
			InputTokens:          150000, // 50k text + 100k audio
			AudioInputTokens:     100000,
			OutputTokens:         300, // 200 text + 100 audio
			AudioOutputTokens:    100,
			CacheReadTokens:      2000, // 500 text + 500 image + 1000 audio
			ImageCacheReadTokens: 500,
			AudioCacheReadTokens: 1000,
		}, 1.0, "", true)
		require.True(t, longBD.LongContextBillingApplied)
		require.InDelta(t, 50000*(5e-6*2.0), longBD.InputCost, 1e-9)
		require.InDelta(t, 100000*(40e-6*2.0), longBD.AudioInputCost, 1e-9)
		require.InDelta(t, 200*(20e-6*1.5), longBD.OutputCost, 1e-9)
		require.InDelta(t, 100*(100e-6*1.5), longBD.AudioOutputCost, 1e-9)
		require.InDelta(t, 500*(2.5e-6*2.0), longBD.ImageCacheReadCost, 1e-9)
		require.InDelta(t, 500*(1e-6*2.0)+1000*(4e-6*2.0), longBD.CacheReadCost, 1e-9)
	})
}

func TestUsageExtractionAndRecordUsage_MultimodalAudioAndCache(t *testing.T) {
	t.Run("OpenAI GJSON + Direct Images + billingUsageTokens + RecordUsage", func(t *testing.T) {
		usage, ok := openAIUsageFromGJSON(gjson.Parse(`{
			"input_tokens": 1000,
			"output_tokens": 500,
			"input_tokens_details": {
				"image_tokens": 300,
				"audio_tokens": 200,
				"cached_tokens": 450,
				"cached_tokens_details": {
					"text_tokens": 200,
					"image_tokens": 150,
					"audio_tokens": 100
				}
			},
			"output_tokens_details": {
				"image_tokens": 120,
				"audio_tokens": 80
			}
		}`))
		require.True(t, ok)
		require.Equal(t, 1000, usage.InputTokens)
		require.Equal(t, 300, usage.ImageInputTokens)
		require.Equal(t, 150, usage.ImageCacheReadTokens)
		require.Equal(t, 200, usage.AudioInputTokens)
		require.Equal(t, 100, usage.AudioCacheReadTokens)
		require.Equal(t, 500, usage.OutputTokens)
		require.Equal(t, 120, usage.ImageOutputTokens)
		require.Equal(t, 80, usage.AudioOutputTokens)
		require.Equal(t, 450, usage.CacheReadInputTokens)

		directUsage, ok := codexDirectImagesUsage([]byte(`{"usage":{"input_tokens":400,"input_tokens_details":{"image_tokens":100,"audio_tokens":150,"cached_tokens":200,"cached_tokens_details":{"image_tokens":40,"audio_tokens":90}},"output_tokens":100,"output_tokens_details":{"audio_tokens":30}}}`))
		require.True(t, ok)
		require.Equal(t, 40, directUsage.ImageCacheReadTokens)
		require.Equal(t, 150, directUsage.AudioInputTokens)
		require.Equal(t, 90, directUsage.AudioCacheReadTokens)
		require.Equal(t, 30, directUsage.AudioOutputTokens)

		usageRepo := &openAIRecordUsageLogRepoStub{inserted: true}
		userRepo := &openAIRecordUsageUserRepoStub{}
		subRepo := &openAIRecordUsageSubRepoStub{}
		svc := newOpenAIRecordUsageServiceForTest(usageRepo, userRepo, subRepo, nil)
		groupID := int64(77)
		svc.resolver = newResolverWithMultimodalCatalog(t, PlatformOpenAI, []ChannelModelPricing{{
			Platform:    PlatformOpenAI,
			Models:      []string{"multimodal-catalog"},
			BillingMode: BillingModeToken,
		}})

		err := svc.RecordUsage(context.Background(), &OpenAIRecordUsageInput{
			Result: &OpenAIForwardResult{
				RequestID: "openai_multimodal_audio_cache",
				Model:     "multimodal-catalog",
				Usage:     usage,
				Duration:  time.Second,
			},
			APIKey:  &APIKey{ID: 1, GroupID: i64p(groupID), Group: &Group{ID: groupID, RateMultiplier: 1.0, SubscriptionType: SubscriptionTypeSubscription}},
			User:    &User{ID: 2},
			Account: &Account{ID: 3, Platform: PlatformOpenAI},
		})
		require.NoError(t, err)
		require.NotNil(t, usageRepo.lastLog)
		require.Equal(t, 550, usageRepo.lastLog.InputTokens) // 1000 - 450 cached
		require.Equal(t, 150, usageRepo.lastLog.ImageInputTokens)
		require.Equal(t, 150, usageRepo.lastLog.ImageCacheReadTokens)
		require.Equal(t, 100, usageRepo.lastLog.AudioInputTokens)
		require.Equal(t, 80, usageRepo.lastLog.AudioOutputTokens)
		require.InDelta(t, 300*5e-6, usageRepo.lastLog.InputCost, 1e-12)
		require.InDelta(t, 150*8e-6, usageRepo.lastLog.ImageInputCost, 1e-12)
		require.InDelta(t, 100*40e-6, usageRepo.lastLog.AudioInputCost, 1e-12)
		require.InDelta(t, 150*2.5e-6, usageRepo.lastLog.ImageCacheReadCost, 1e-12)
		require.InDelta(t, 200*1e-6+100*4e-6, usageRepo.lastLog.CacheReadCost, 1e-12)
		require.InDelta(t, 300*20e-6, usageRepo.lastLog.OutputCost, 1e-12)
		require.InDelta(t, 120*30e-6, usageRepo.lastLog.ImageOutputCost, 1e-12)
		require.InDelta(t, 80*100e-6, usageRepo.lastLog.AudioOutputCost, 1e-12)
	})

	t.Run("Gemini extractGeminiUsage strict validation and GatewayService RecordUsage", func(t *testing.T) {
		valid := extractGeminiUsage([]byte(`{
			"usageMetadata":{
				"promptTokenCount":1000,
				"cachedContentTokenCount":450,
				"candidatesTokenCount":500,
				"thoughtsTokenCount":100,
				"promptTokensDetails":[
					{"modality":"TEXT","tokenCount":500},
					{"modality":"IMAGE","tokenCount":300},
					{"modality":"AUDIO","tokenCount":200}
				],
				"cacheTokensDetails":[
					{"modality":"TEXT","tokenCount":200},
					{"modality":"IMAGE","tokenCount":150},
					{"modality":"AUDIO","tokenCount":100}
				],
				"candidatesTokensDetails":[
					{"modality":"TEXT","tokenCount":300},
					{"modality":"IMAGE","tokenCount":120},
					{"modality":"AUDIO","tokenCount":80}
				]
			}
		}`))
		require.NotNil(t, valid)
		require.Equal(t, &ClaudeUsage{
			InputTokens:          550,
			ImageInputTokens:     150,
			ImageCacheReadTokens: 150,
			AudioInputTokens:     100,
			AudioCacheReadTokens: 100,
			OutputTokens:         600,
			CacheReadInputTokens: 450,
			ImageOutputTokens:    120,
			AudioOutputTokens:    80,
		}, valid)

		// Absent promptTokensDetails keeps valid cacheTokensDetails.
		cacheOnly := extractGeminiUsage([]byte(`{
			"usageMetadata":{
				"promptTokenCount":500,
				"cachedContentTokenCount":300,
				"candidatesTokenCount":50,
				"cacheTokensDetails":[
					{"modality":"TEXT","tokenCount":100},
					{"modality":"IMAGE","tokenCount":120},
					{"modality":"AUDIO","tokenCount":80}
				]
			}
		}`))
		require.NotNil(t, cacheOnly)
		require.Zero(t, cacheOnly.ImageInputTokens)
		require.Zero(t, cacheOnly.AudioInputTokens)
		require.Equal(t, 120, cacheOnly.ImageCacheReadTokens)
		require.Equal(t, 80, cacheOnly.AudioCacheReadTokens)

		// Contradicted breakdowns (otherPrompt < otherCached or negative imgIn) zero modality input/cache.
		contradicted := extractGeminiUsage([]byte(`{
			"usageMetadata":{
				"promptTokenCount":500,
				"cachedContentTokenCount":300,
				"candidatesTokenCount":50,
				"promptTokensDetails":[
					{"modality":"TEXT","tokenCount":50},
					{"modality":"AUDIO","tokenCount":450}
				],
				"cacheTokensDetails":[
					{"modality":"TEXT","tokenCount":200},
					{"modality":"AUDIO","tokenCount":100}
				]
			}
		}`))
		require.NotNil(t, contradicted)
		require.Zero(t, contradicted.ImageInputTokens)
		require.Zero(t, contradicted.AudioInputTokens)
		require.Zero(t, contradicted.ImageCacheReadTokens)
		require.Zero(t, contradicted.AudioCacheReadTokens)

		// GatewayService.RecordUsage persists full modality tokens and costs.
		usageRepo := &openAIRecordUsageLogRepoStub{inserted: true}
		userRepo := &openAIRecordUsageUserRepoStub{}
		svc := newGatewayRecordUsageServiceForTest(usageRepo, userRepo, &openAIRecordUsageSubRepoStub{})
		groupID := int64(88)
		svc.resolver = newResolverWithMultimodalCatalog(t, PlatformGemini, []ChannelModelPricing{{
			Platform:    PlatformGemini,
			Models:      []string{"multimodal-catalog"},
			BillingMode: BillingModeToken,
		}})

		err := svc.RecordUsage(context.Background(), &RecordUsageInput{
			Result: &ForwardResult{
				RequestID: "gemini_multimodal_audio_cache",
				Model:     "multimodal-catalog",
				Usage:     *valid,
				Duration:  time.Second,
			},
			APIKey:  &APIKey{ID: 11, GroupID: i64p(groupID), Group: &Group{ID: groupID, RateMultiplier: 1.0, SubscriptionType: SubscriptionTypeSubscription}},
			User:    &User{ID: 12},
			Account: &Account{ID: 13, Platform: PlatformGemini},
		})
		require.NoError(t, err)
		require.NotNil(t, usageRepo.lastLog)
		require.Equal(t, 150, usageRepo.lastLog.ImageInputTokens)
		require.Equal(t, 150, usageRepo.lastLog.ImageCacheReadTokens)
		require.Equal(t, 100, usageRepo.lastLog.AudioInputTokens)
		require.Equal(t, 80, usageRepo.lastLog.AudioOutputTokens)
		require.InDelta(t, 100*40e-6, usageRepo.lastLog.AudioInputCost, 1e-12)
		require.InDelta(t, 150*2.5e-6, usageRepo.lastLog.ImageCacheReadCost, 1e-12)
		require.InDelta(t, 80*100e-6, usageRepo.lastLog.AudioOutputCost, 1e-12)
	})
}

func TestCalculateStatsCost_MultimodalAudioAndImageCacheRules(t *testing.T) {
	tokens := UsageTokens{
		InputTokens:          1000, // 400 text + 350 image + 250 audio
		ImageInputTokens:     350,
		AudioInputTokens:     250,
		OutputTokens:         500, // 200 text + 150 image + 150 audio
		ImageOutputTokens:    150,
		AudioOutputTokens:    150,
		CacheReadTokens:      300, // 100 text + 200 image
		ImageCacheReadTokens: 200,
	}

	t.Run("explicit prices apply disjoint modality rates", func(t *testing.T) {
		pricing := &ChannelModelPricing{
			BillingMode:         BillingModeToken,
			InputPrice:          testPtrFloat64(5e-6),
			OutputPrice:         testPtrFloat64(20e-6),
			CacheReadPrice:      testPtrFloat64(1e-6),
			ImageInputPrice:     testPtrFloat64(8e-6),
			ImageCacheReadPrice: testPtrFloat64(2e-6),
			ImageOutputPrice:    testPtrFloat64(30e-6),
			AudioInputPrice:     testPtrFloat64(40e-6),
			AudioOutputPrice:    testPtrFloat64(80e-6),
		}
		got := calculateStatsCost(pricing, tokens, 1)
		require.NotNil(t, got)
		want := 400*5e-6 + 350*8e-6 + 250*40e-6 + 200*20e-6 + 150*30e-6 + 150*80e-6 + 100*1e-6 + 200*2e-6
		require.InDelta(t, want, *got, 1e-12)
	})

	t.Run("explicit zero prices stay free while unset modalities fall back", func(t *testing.T) {
		pricing := &ChannelModelPricing{
			BillingMode:         BillingModeToken,
			InputPrice:          testPtrFloat64(5e-6),
			OutputPrice:         testPtrFloat64(20e-6),
			CacheReadPrice:      testPtrFloat64(1e-6),
			ImageCacheReadPrice: testPtrFloat64(0), // explicit free
			AudioInputPrice:     testPtrFloat64(0), // explicit free
			// ImageInputPrice, ImageOutputPrice, AudioOutputPrice nil -> fall back
		}
		got := calculateStatsCost(pricing, tokens, 1)
		require.NotNil(t, got)
		want := 400*5e-6 + 350*5e-6 + 0 + 200*20e-6 + 150*20e-6 + 150*20e-6 + 100*1e-6 + 0
		require.InDelta(t, want, *got, 1e-12)
	})
}
