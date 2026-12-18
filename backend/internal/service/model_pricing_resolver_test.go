//go:build unit

package service

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
)

func newTestBillingServiceForResolver() *BillingService {
	bs := &BillingService{
		fallbackPrices: make(map[string]*ModelPricing),
	}
	bs.fallbackPrices["claude-sonnet-4"] = &ModelPricing{
		InputPricePerToken:         3e-6,
		OutputPricePerToken:        15e-6,
		CacheCreationPricePerToken: 3.75e-6,
		CacheReadPricePerToken:     0.3e-6,
		SupportsCacheBreakdown:     false,
	}
	return bs
}

func TestResolve_NoGroupID(t *testing.T) {
	bs := newTestBillingServiceForResolver()
	r := NewModelPricingResolver(&ChannelService{}, bs)

	resolved := r.Resolve(context.Background(), PricingInput{
		Model:   "claude-sonnet-4",
		GroupID: nil,
	})

	require.NotNil(t, resolved)
	require.Equal(t, BillingModeToken, resolved.Mode)
	require.NotNil(t, resolved.BasePricing)
	require.InDelta(t, 3e-6, resolved.BasePricing.InputPricePerToken, 1e-12)
	// BillingService.GetModelPricing uses fallback internally, but resolveBasePricing
	// reports "litellm" when GetModelPricing succeeds (regardless of internal source)
	require.Equal(t, "litellm", resolved.Source)
}

func TestResolve_UnknownModel(t *testing.T) {
	bs := newTestBillingServiceForResolver()
	r := NewModelPricingResolver(&ChannelService{}, bs)

	resolved := r.Resolve(context.Background(), PricingInput{
		Model:   "unknown-model-xyz",
		GroupID: nil,
	})

	require.NotNil(t, resolved)
	require.Nil(t, resolved.BasePricing)
	// Unknown model: GetModelPricing returns error, source is "fallback"
	require.Equal(t, "fallback", resolved.Source)
}

func TestGetIntervalPricing_NoIntervals(t *testing.T) {
	bs := newTestBillingServiceForResolver()
	r := NewModelPricingResolver(&ChannelService{}, bs)

	basePricing := &ModelPricing{InputPricePerToken: 5e-6}
	resolved := &ResolvedPricing{
		Mode:        BillingModeToken,
		BasePricing: basePricing,
		Intervals:   nil,
	}

	result := r.GetIntervalPricing(resolved, 50000)
	require.Equal(t, basePricing, result)
}

func TestGetIntervalPricing_MatchesInterval(t *testing.T) {
	bs := newTestBillingServiceForResolver()
	r := NewModelPricingResolver(&ChannelService{}, bs)

	resolved := &ResolvedPricing{
		Mode:                   BillingModeToken,
		BasePricing:            &ModelPricing{InputPricePerToken: 5e-6},
		SupportsCacheBreakdown: true,
		Intervals: []PricingInterval{
			{MinTokens: 0, MaxTokens: testPtrInt(128000), InputPrice: testPtrFloat64(1e-6), OutputPrice: testPtrFloat64(2e-6)},
			{MinTokens: 128000, MaxTokens: nil, InputPrice: testPtrFloat64(3e-6), OutputPrice: testPtrFloat64(6e-6)},
		},
	}

	result := r.GetIntervalPricing(resolved, 50000)
	require.NotNil(t, result)
	require.InDelta(t, 1e-6, result.InputPricePerToken, 1e-12)
	require.InDelta(t, 2e-6, result.OutputPricePerToken, 1e-12)
	require.True(t, result.SupportsCacheBreakdown)

	result2 := r.GetIntervalPricing(resolved, 200000)
	require.NotNil(t, result2)
	require.InDelta(t, 3e-6, result2.InputPricePerToken, 1e-12)
}

func TestGetIntervalPricing_NoMatch_FallsBackToBase(t *testing.T) {
	bs := newTestBillingServiceForResolver()
	r := NewModelPricingResolver(&ChannelService{}, bs)

	basePricing := &ModelPricing{InputPricePerToken: 99e-6}
	resolved := &ResolvedPricing{
		Mode:        BillingModeToken,
		BasePricing: basePricing,
		Intervals: []PricingInterval{
			{MinTokens: 10000, MaxTokens: testPtrInt(50000), InputPrice: testPtrFloat64(1e-6)},
		},
	}

	result := r.GetIntervalPricing(resolved, 5000)
	require.Equal(t, basePricing, result)
}

func TestGPT56ExplicitZeroCacheWritePriceIsPreserved(t *testing.T) {
	bs := &BillingService{}
	resolver := NewModelPricingResolver(nil, bs)
	zero := 0.0

	t.Run("flat channel price", func(t *testing.T) {
		resolved := &ResolvedPricing{
			Mode: BillingModeToken,
			BasePricing: &ModelPricing{
				InputPricePerToken:  5e-6,
				OutputPricePerToken: 30e-6,
			},
		}
		resolver.applyTokenOverrides(&ChannelModelPricing{CacheWritePrice: &zero}, resolved)

		require.True(t, resolved.BasePricing.CacheCreationPriceExplicit)
		cost, err := bs.CalculateCostUnified(CostInput{
			Model:          "gpt-5.6-sol",
			Tokens:         UsageTokens{CacheCreationTokens: 100},
			RateMultiplier: 1,
			Resolver:       resolver,
			Resolved:       resolved,
		})
		require.NoError(t, err)
		require.Zero(t, cost.CacheCreationCost)
	})

	t.Run("interval price", func(t *testing.T) {
		pricing := intervalToModelPricing(&PricingInterval{CacheWritePrice: &zero}, &ModelPricing{}, nil)
		require.True(t, pricing.CacheCreationPriceExplicit)

		cost, err := bs.CalculateCostUnified(CostInput{
			Model:          "gpt-5.6-sol",
			Tokens:         UsageTokens{CacheCreationTokens: 100},
			RateMultiplier: 1,
			Resolver:       resolver,
			Resolved: &ResolvedPricing{
				Mode:        BillingModeToken,
				BasePricing: pricing,
			},
		})
		require.NoError(t, err)
		require.Zero(t, cost.CacheCreationCost)
	})
}

func TestGetRequestTierPrice(t *testing.T) {
	bs := newTestBillingServiceForResolver()
	r := NewModelPricingResolver(&ChannelService{}, bs)

	resolved := &ResolvedPricing{
		Mode: BillingModePerRequest,
		RequestTiers: []PricingInterval{
			{TierLabel: "1K", PerRequestPrice: testPtrFloat64(0.04)},
			{TierLabel: "2K", PerRequestPrice: testPtrFloat64(0.08)},
		},
	}

	require.InDelta(t, 0.04, r.GetRequestTierPrice(resolved, "1K"), 1e-12)
	require.InDelta(t, 0.08, r.GetRequestTierPrice(resolved, "2K"), 1e-12)
	require.InDelta(t, 0.0, r.GetRequestTierPrice(resolved, "4K"), 1e-12)
}

func TestGetRequestTierPriceByContext(t *testing.T) {
	bs := newTestBillingServiceForResolver()
	r := NewModelPricingResolver(&ChannelService{}, bs)

	resolved := &ResolvedPricing{
		Mode: BillingModePerRequest,
		RequestTiers: []PricingInterval{
			{MinTokens: 0, MaxTokens: testPtrInt(128000), PerRequestPrice: testPtrFloat64(0.05)},
			{MinTokens: 128000, MaxTokens: nil, PerRequestPrice: testPtrFloat64(0.10)},
		},
	}

	require.InDelta(t, 0.05, r.GetRequestTierPriceByContext(resolved, 50000), 1e-12)
	require.InDelta(t, 0.10, r.GetRequestTierPriceByContext(resolved, 200000), 1e-12)
}

func TestGetRequestTierPrice_NilPerRequestPrice(t *testing.T) {
	bs := newTestBillingServiceForResolver()
	r := NewModelPricingResolver(&ChannelService{}, bs)

	resolved := &ResolvedPricing{
		Mode: BillingModePerRequest,
		RequestTiers: []PricingInterval{
			{TierLabel: "1K", PerRequestPrice: nil},
		},
	}

	require.InDelta(t, 0.0, r.GetRequestTierPrice(resolved, "1K"), 1e-12)
}

// ===========================================================================
// Channel override tests — exercises applyChannelOverrides via Resolve
// ===========================================================================

// helper: creates a resolver wired to a ChannelService that returns the given
// channel (active, groupID=100, platform=anthropic) with the specified pricing.
func newResolverWithChannel(t *testing.T, pricing []ChannelModelPricing) *ModelPricingResolver {
	t.Helper()
	const groupID = 100
	repo := &mockChannelRepository{
		listAllFn: func(_ context.Context) ([]Channel, error) {
			return []Channel{{
				ID:           1,
				Name:         "test-channel",
				Status:       StatusActive,
				GroupIDs:     []int64{groupID},
				ModelPricing: pricing,
			}}, nil
		},
		getGroupPlatformsFn: func(_ context.Context, _ []int64) (map[int64]string, error) {
			return map[int64]string{groupID: "anthropic"}, nil
		},
	}
	cs := NewChannelService(repo, nil, nil, nil, nil)
	bs := newTestBillingServiceForResolver()
	return NewModelPricingResolver(cs, bs)
}

// groupIDPtr returns a pointer to groupID 100 (the test constant).
func groupIDPtr() *int64 { v := int64(100); return &v }

// ---------------------------------------------------------------------------
// 1. Token mode overrides
// ---------------------------------------------------------------------------

func TestResolve_WithChannelOverride_TokenFlat(t *testing.T) {
	r := newResolverWithChannel(t, []ChannelModelPricing{{
		Platform:    "anthropic",
		Models:      []string{"claude-sonnet-4"},
		BillingMode: BillingModeToken,
		InputPrice:  testPtrFloat64(10e-6),
		OutputPrice: testPtrFloat64(50e-6),
	}})

	resolved := r.Resolve(context.Background(), PricingInput{
		Model:   "claude-sonnet-4",
		GroupID: groupIDPtr(),
	})

	require.NotNil(t, resolved)
	require.Equal(t, BillingModeToken, resolved.Mode)
	require.Equal(t, "channel", resolved.Source)
	require.NotNil(t, resolved.BasePricing)
	require.InDelta(t, 10e-6, resolved.BasePricing.InputPricePerToken, 1e-12)
	require.Zero(t, resolved.BasePricing.InputPricePerTokenPriority)
	require.InDelta(t, 50e-6, resolved.BasePricing.OutputPricePerToken, 1e-12)
	require.Zero(t, resolved.BasePricing.OutputPricePerTokenPriority)
}

func TestResolve_WithChannelOverride_TokenPartialOverride(t *testing.T) {
	// Channel only sets InputPrice; OutputPrice should remain from the base (LiteLLM/fallback).
	r := newResolverWithChannel(t, []ChannelModelPricing{{
		Platform:    "anthropic",
		Models:      []string{"claude-sonnet-4"},
		BillingMode: BillingModeToken,
		InputPrice:  testPtrFloat64(20e-6),
		// OutputPrice intentionally nil
	}})

	resolved := r.Resolve(context.Background(), PricingInput{
		Model:   "claude-sonnet-4",
		GroupID: groupIDPtr(),
	})

	require.NotNil(t, resolved)
	require.Equal(t, "channel", resolved.Source)
	require.NotNil(t, resolved.BasePricing)
	// InputPrice overridden by channel
	require.InDelta(t, 20e-6, resolved.BasePricing.InputPricePerToken, 1e-12)
	// OutputPrice kept from base (fallback: 15e-6)
	require.InDelta(t, 15e-6, resolved.BasePricing.OutputPricePerToken, 1e-12)
}

func TestResolve_WithChannelOverride_TokenWithIntervals(t *testing.T) {
	r := newResolverWithChannel(t, []ChannelModelPricing{{
		Platform:    "anthropic",
		Models:      []string{"claude-sonnet-4"},
		BillingMode: BillingModeToken,
		Intervals: []PricingInterval{
			{MinTokens: 0, MaxTokens: testPtrInt(128000), InputPrice: testPtrFloat64(2e-6), OutputPrice: testPtrFloat64(8e-6)},
			{MinTokens: 128000, MaxTokens: nil, InputPrice: testPtrFloat64(4e-6), OutputPrice: testPtrFloat64(16e-6)},
		},
	}})

	resolved := r.Resolve(context.Background(), PricingInput{
		Model:   "claude-sonnet-4",
		GroupID: groupIDPtr(),
		Group:   &Group{LongContextPricingEnabled: false},
	})

	require.NotNil(t, resolved)
	require.Equal(t, "channel", resolved.Source)
	require.False(t, resolved.longContextPricingEnabled)
	require.Len(t, resolved.Intervals, 2)

	// GetIntervalPricing should use channel intervals
	iv := r.GetIntervalPricing(resolved, 50000)
	require.NotNil(t, iv)
	require.InDelta(t, 2e-6, iv.InputPricePerToken, 1e-12)
	require.InDelta(t, 8e-6, iv.OutputPricePerToken, 1e-12)

	iv2 := r.GetIntervalPricing(resolved, 200000)
	require.NotNil(t, iv2)
	require.InDelta(t, 4e-6, iv2.InputPricePerToken, 1e-12)
	require.InDelta(t, 16e-6, iv2.OutputPricePerToken, 1e-12)
}

func TestResolve_WithChannelOverride_TokenNilBasePricing(t *testing.T) {
	// Base pricing is nil (unknown model), channel has flat prices → creates new BasePricing.
	r := newResolverWithChannel(t, []ChannelModelPricing{{
		Platform:    "anthropic",
		Models:      []string{"unknown-model-xyz"},
		BillingMode: BillingModeToken,
		InputPrice:  testPtrFloat64(7e-6),
		OutputPrice: testPtrFloat64(21e-6),
	}})

	resolved := r.Resolve(context.Background(), PricingInput{
		Model:   "unknown-model-xyz",
		GroupID: groupIDPtr(),
	})

	require.NotNil(t, resolved)
	require.Equal(t, "channel", resolved.Source)
	// BasePricing was nil from resolveBasePricing but applyTokenOverrides creates a new one
	require.NotNil(t, resolved.BasePricing)
	require.InDelta(t, 7e-6, resolved.BasePricing.InputPricePerToken, 1e-12)
	require.InDelta(t, 21e-6, resolved.BasePricing.OutputPricePerToken, 1e-12)
}

// ---------------------------------------------------------------------------
// 2. Per-request mode overrides
// ---------------------------------------------------------------------------

func TestResolve_WithChannelOverride_PerRequest(t *testing.T) {
	r := newResolverWithChannel(t, []ChannelModelPricing{{
		Platform:        "anthropic",
		Models:          []string{"claude-sonnet-4"},
		BillingMode:     BillingModePerRequest,
		PerRequestPrice: testPtrFloat64(0.05),
		Intervals: []PricingInterval{
			{MinTokens: 0, MaxTokens: testPtrInt(128000), PerRequestPrice: testPtrFloat64(0.03)},
			{MinTokens: 128000, MaxTokens: nil, PerRequestPrice: testPtrFloat64(0.10)},
		},
	}})

	resolved := r.Resolve(context.Background(), PricingInput{
		Model:   "claude-sonnet-4",
		GroupID: groupIDPtr(),
	})

	require.NotNil(t, resolved)
	require.Equal(t, BillingModePerRequest, resolved.Mode)
	require.Equal(t, "channel", resolved.Source)
	require.InDelta(t, 0.05, resolved.DefaultPerRequestPrice, 1e-12)
	require.Len(t, resolved.RequestTiers, 2)

	// Verify tier lookups
	require.InDelta(t, 0.03, r.GetRequestTierPriceByContext(resolved, 50000), 1e-12)
	require.InDelta(t, 0.10, r.GetRequestTierPriceByContext(resolved, 200000), 1e-12)
}

func TestResolve_WithChannelOverride_PerRequestNilPrice(t *testing.T) {
	// PerRequestPrice nil → DefaultPerRequestPrice stays 0.
	r := newResolverWithChannel(t, []ChannelModelPricing{{
		Platform:    "anthropic",
		Models:      []string{"claude-sonnet-4"},
		BillingMode: BillingModePerRequest,
		// PerRequestPrice intentionally nil
		Intervals: []PricingInterval{
			{MinTokens: 0, MaxTokens: testPtrInt(128000), PerRequestPrice: testPtrFloat64(0.02)},
		},
	}})

	resolved := r.Resolve(context.Background(), PricingInput{
		Model:   "claude-sonnet-4",
		GroupID: groupIDPtr(),
	})

	require.NotNil(t, resolved)
	require.Equal(t, BillingModePerRequest, resolved.Mode)
	require.InDelta(t, 0.0, resolved.DefaultPerRequestPrice, 1e-12)
	require.Len(t, resolved.RequestTiers, 1)
}

// ---------------------------------------------------------------------------
// 3. Image mode overrides
// ---------------------------------------------------------------------------

func TestResolve_WithChannelOverride_Image(t *testing.T) {
	r := newResolverWithChannel(t, []ChannelModelPricing{{
		Platform:        "anthropic",
		Models:          []string{"claude-sonnet-4"},
		BillingMode:     BillingModeImage,
		PerRequestPrice: testPtrFloat64(0.08),
		Intervals: []PricingInterval{
			{TierLabel: "1K", PerRequestPrice: testPtrFloat64(0.04)},
			{TierLabel: "2K", PerRequestPrice: testPtrFloat64(0.08)},
			{TierLabel: "4K", PerRequestPrice: testPtrFloat64(0.16)},
		},
	}})

	resolved := r.Resolve(context.Background(), PricingInput{
		Model:   "claude-sonnet-4",
		GroupID: groupIDPtr(),
	})

	require.NotNil(t, resolved)
	require.Equal(t, BillingModeImage, resolved.Mode)
	require.Equal(t, "channel", resolved.Source)
	require.InDelta(t, 0.08, resolved.DefaultPerRequestPrice, 1e-12)
	require.Len(t, resolved.RequestTiers, 3)
}

func TestResolve_WithChannelOverride_ImageTierLabels(t *testing.T) {
	r := newResolverWithChannel(t, []ChannelModelPricing{{
		Platform:    "anthropic",
		Models:      []string{"claude-sonnet-4"},
		BillingMode: BillingModeImage,
		Intervals: []PricingInterval{
			{TierLabel: "1K", PerRequestPrice: testPtrFloat64(0.04)},
			{TierLabel: "2K", PerRequestPrice: testPtrFloat64(0.08)},
			{TierLabel: "4K", PerRequestPrice: testPtrFloat64(0.16)},
		},
	}})

	resolved := r.Resolve(context.Background(), PricingInput{
		Model:   "claude-sonnet-4",
		GroupID: groupIDPtr(),
	})

	require.InDelta(t, 0.04, r.GetRequestTierPrice(resolved, "1K"), 1e-12)
	require.InDelta(t, 0.08, r.GetRequestTierPrice(resolved, "2K"), 1e-12)
	require.InDelta(t, 0.16, r.GetRequestTierPrice(resolved, "4K"), 1e-12)
	require.InDelta(t, 0.0, r.GetRequestTierPrice(resolved, "8K"), 1e-12) // not found
}

// ---------------------------------------------------------------------------
// 4. Source tracking & default mode
// ---------------------------------------------------------------------------

func TestResolve_WithChannelOverride_SourceIsChannel(t *testing.T) {
	r := newResolverWithChannel(t, []ChannelModelPricing{{
		Platform:    "anthropic",
		Models:      []string{"claude-sonnet-4"},
		BillingMode: BillingModeToken,
		InputPrice:  testPtrFloat64(1e-6),
	}})

	resolved := r.Resolve(context.Background(), PricingInput{
		Model:   "claude-sonnet-4",
		GroupID: groupIDPtr(),
	})

	require.Equal(t, "channel", resolved.Source)
}

func TestResolve_WithChannelOverride_DefaultMode(t *testing.T) {
	// Channel pricing with empty BillingMode → defaults to BillingModeToken.
	r := newResolverWithChannel(t, []ChannelModelPricing{{
		Platform:    "anthropic",
		Models:      []string{"claude-sonnet-4"},
		BillingMode: "", // intentionally empty
		InputPrice:  testPtrFloat64(5e-6),
	}})

	resolved := r.Resolve(context.Background(), PricingInput{
		Model:   "claude-sonnet-4",
		GroupID: groupIDPtr(),
	})

	require.Equal(t, "channel", resolved.Source)
	require.Equal(t, BillingModeToken, resolved.Mode)
	require.NotNil(t, resolved.BasePricing)
	require.InDelta(t, 5e-6, resolved.BasePricing.InputPricePerToken, 1e-12)
}

// ---------------------------------------------------------------------------
// 5. GetIntervalPricing integration after channel override
// ---------------------------------------------------------------------------

func TestGetIntervalPricing_WithChannelIntervals(t *testing.T) {
	// Channel provides intervals that override the base pricing path.
	r := newResolverWithChannel(t, []ChannelModelPricing{{
		Platform:    "anthropic",
		Models:      []string{"claude-sonnet-4"},
		BillingMode: BillingModeToken,
		Intervals: []PricingInterval{
			{MinTokens: 0, MaxTokens: testPtrInt(100000), InputPrice: testPtrFloat64(1e-6), OutputPrice: testPtrFloat64(5e-6)},
			{MinTokens: 100000, MaxTokens: nil, InputPrice: testPtrFloat64(2e-6), OutputPrice: testPtrFloat64(10e-6)},
		},
	}})

	resolved := r.Resolve(context.Background(), PricingInput{
		Model:   "claude-sonnet-4",
		GroupID: groupIDPtr(),
	})

	// Token count 50000 matches first interval
	pricing := r.GetIntervalPricing(resolved, 50000)
	require.NotNil(t, pricing)
	require.InDelta(t, 1e-6, pricing.InputPricePerToken, 1e-12)
	require.InDelta(t, 5e-6, pricing.OutputPricePerToken, 1e-12)

	// Token count 150000 matches second interval
	pricing2 := r.GetIntervalPricing(resolved, 150000)
	require.NotNil(t, pricing2)
	require.InDelta(t, 2e-6, pricing2.InputPricePerToken, 1e-12)
	require.InDelta(t, 10e-6, pricing2.OutputPricePerToken, 1e-12)
}

func TestGetIntervalPricing_ChannelIntervalsNoMatch(t *testing.T) {
	// Channel intervals don't match token count → falls back to BasePricing.
	r := newResolverWithChannel(t, []ChannelModelPricing{{
		Platform:    "anthropic",
		Models:      []string{"claude-sonnet-4"},
		BillingMode: BillingModeToken,
		InputPrice:  testPtrFloat64(4e-6),
		Intervals: []PricingInterval{
			// Only covers tokens > 50000
			{MinTokens: 50000, MaxTokens: testPtrInt(200000), InputPrice: testPtrFloat64(9e-6)},
		},
	}})

	resolved := r.Resolve(context.Background(), PricingInput{
		Model:   "claude-sonnet-4",
		GroupID: groupIDPtr(),
	})

	// Token count 1000 doesn't match any interval (1000 <= 50000 minTokens)
	pricing := r.GetIntervalPricing(resolved, 1000)
	// Should fall back to BasePricing after applying the channel default.
	require.NotNil(t, pricing)
	require.Equal(t, resolved.BasePricing, pricing)
	require.InDelta(t, 4e-6, pricing.InputPricePerToken, 1e-12)
}

// ===========================================================================
// 6. Error path tests
// ===========================================================================

func TestResolve_WithChannelOverride_CacheError(t *testing.T) {
	// When ListAll returns an error, the ChannelService cache build fails.
	// Resolve should gracefully fall back to base pricing without panicking.
	repo := &mockChannelRepository{
		listAllFn: func(_ context.Context) ([]Channel, error) {
			return nil, errors.New("database unavailable")
		},
	}
	cs := NewChannelService(repo, nil, nil, nil, nil)
	bs := newTestBillingServiceForResolver()
	r := NewModelPricingResolver(cs, bs)

	gid := int64(100)
	resolved := r.Resolve(context.Background(), PricingInput{
		Model:   "claude-sonnet-4",
		GroupID: &gid,
	})

	require.NotNil(t, resolved)
	// Should NOT panic, should NOT have source "channel"
	require.NotEqual(t, "channel", resolved.Source)
	// Base pricing should still be present (from BillingService fallback)
	require.NotNil(t, resolved.BasePricing)
	require.InDelta(t, 3e-6, resolved.BasePricing.InputPricePerToken, 1e-12)
}

// ===========================================================================
// 7. GetRequestTierPriceByContext boundary tests
// ===========================================================================

func TestGetRequestTierPriceByContext_EmptyTiers(t *testing.T) {
	bs := newTestBillingServiceForResolver()
	r := NewModelPricingResolver(&ChannelService{}, bs)

	resolved := &ResolvedPricing{
		Mode:         BillingModePerRequest,
		RequestTiers: nil, // empty
	}

	price := r.GetRequestTierPriceByContext(resolved, 50000)
	require.InDelta(t, 0.0, price, 1e-12)

	// Also test with explicit empty slice
	resolved2 := &ResolvedPricing{
		Mode:         BillingModePerRequest,
		RequestTiers: []PricingInterval{},
	}

	price2 := r.GetRequestTierPriceByContext(resolved2, 50000)
	require.InDelta(t, 0.0, price2, 1e-12)
}

func TestGetRequestTierPriceByContext_ExactBoundary(t *testing.T) {
	bs := newTestBillingServiceForResolver()
	r := NewModelPricingResolver(&ChannelService{}, bs)

	resolved := &ResolvedPricing{
		Mode: BillingModePerRequest,
		RequestTiers: []PricingInterval{
			{MinTokens: 0, MaxTokens: testPtrInt(128000), PerRequestPrice: testPtrFloat64(0.05)},
			{MinTokens: 128000, MaxTokens: nil, PerRequestPrice: testPtrFloat64(0.10)},
		},
	}

	// totalContextTokens = 128000 exactly:
	// FindMatchingInterval checks: totalTokens > MinTokens && totalTokens <= MaxTokens
	// For first interval: 128000 > 0 (true) && 128000 <= 128000 (true) → matches first interval
	price := r.GetRequestTierPriceByContext(resolved, 128000)
	require.InDelta(t, 0.05, price, 1e-12)

	// totalContextTokens = 128001 should match second interval
	// For first interval: 128001 > 0 (true) && 128001 <= 128000 (false) → no match
	// For second interval: 128001 > 128000 (true) && MaxTokens == nil → matches
	price2 := r.GetRequestTierPriceByContext(resolved, 128001)
	require.InDelta(t, 0.10, price2, 1e-12)
}

// ===========================================================================
// 8. filterValidIntervals
// ===========================================================================

func TestFilterValidIntervals(t *testing.T) {
	tests := []struct {
		name      string
		intervals []PricingInterval
		wantLen   int
	}{
		{
			name:      "empty list",
			intervals: nil,
			wantLen:   0,
		},
		{
			name: "all-nil interval filtered out",
			intervals: []PricingInterval{
				{MinTokens: 0, MaxTokens: testPtrInt(128000)},
			},
			wantLen: 0,
		},
		{
			name: "interval with only InputPrice kept",
			intervals: []PricingInterval{
				{MinTokens: 0, MaxTokens: testPtrInt(128000), InputPrice: testPtrFloat64(1e-6)},
			},
			wantLen: 1,
		},
		{
			name: "interval with only OutputPrice kept",
			intervals: []PricingInterval{
				{MinTokens: 0, MaxTokens: testPtrInt(128000), OutputPrice: testPtrFloat64(2e-6)},
			},
			wantLen: 1,
		},
		{
			name: "interval with only CacheWritePrice kept",
			intervals: []PricingInterval{
				{MinTokens: 0, CacheWritePrice: testPtrFloat64(3e-6)},
			},
			wantLen: 1,
		},
		{
			name: "interval with only CacheReadPrice kept",
			intervals: []PricingInterval{
				{MinTokens: 0, CacheReadPrice: testPtrFloat64(0.5e-6)},
			},
			wantLen: 1,
		},
		{
			name: "interval with only PerRequestPrice kept",
			intervals: []PricingInterval{
				{TierLabel: "1K", PerRequestPrice: testPtrFloat64(0.04)},
			},
			wantLen: 1,
		},
		{
			name: "interval with only multiplier kept",
			intervals: []PricingInterval{
				{MinTokens: 272000, InputMultiplier: testPtrFloat64(2)},
			},
			wantLen: 1,
		},
		{
			name: "mixed valid and invalid",
			intervals: []PricingInterval{
				{MinTokens: 0, MaxTokens: testPtrInt(128000), InputPrice: testPtrFloat64(1e-6)},
				{MinTokens: 128000, MaxTokens: nil}, // all-nil → filtered out
				{MinTokens: 256000, OutputPrice: testPtrFloat64(5e-6)},
			},
			wantLen: 2,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := filterValidIntervals(tt.intervals)
			require.Len(t, result, tt.wantLen)
		})
	}
}

// ===========================================================================
// 9. ImageOutputPriceExplicit tests
// ===========================================================================

// withCatalogImagePrices 给测试基础价补上目录图片价（$8 输入 / $30 输出 per MTok）。
func withCatalogImagePrices(r *ModelPricingResolver) *ModelPricingResolver {
	base := r.billingService.fallbackPrices["claude-sonnet-4"]
	base.ImageInputPricePerToken = 8e-6
	base.ImageOutputPricePerToken = 30e-6
	return r
}

func TestApplyTokenOverrides_FlatUnsetImagePricesInheritCatalog(t *testing.T) {
	r := withCatalogImagePrices(newResolverWithChannel(t, []ChannelModelPricing{{
		Platform:    "anthropic",
		Models:      []string{"claude-sonnet-4"},
		BillingMode: BillingModeToken,
		InputPrice:  testPtrFloat64(3e-6),
		OutputPrice: testPtrFloat64(15e-6),
		// ImageInputPrice / ImageOutputPrice intentionally nil
	}}))
	resolved := r.Resolve(context.Background(), PricingInput{
		Model:   "claude-sonnet-4",
		GroupID: groupIDPtr(),
	})

	require.Equal(t, PricingSourceChannel, resolved.Source)
	require.False(t, resolved.BasePricing.ImageOutputPriceExplicit, "留空不应标记显式")
	require.InDelta(t, 30e-6, resolved.BasePricing.ImageOutputPricePerToken, 1e-12)
	require.InDelta(t, 8e-6, resolved.BasePricing.ImageInputPricePerToken, 1e-12)
}

func TestApplyTokenOverrides_ExplicitZeroImageOutputPriceStaysZero(t *testing.T) {
	// 渠道显式填 0 仍表示图片输出免费，不回退目录价，也不回退文本输出价。
	r := withCatalogImagePrices(newResolverWithChannel(t, []ChannelModelPricing{{
		Platform:         "anthropic",
		Models:           []string{"claude-sonnet-4"},
		BillingMode:      BillingModeToken,
		ImageOutputPrice: testPtrFloat64(0),
	}}))
	resolved := r.Resolve(context.Background(), PricingInput{
		Model:   "claude-sonnet-4",
		GroupID: groupIDPtr(),
	})

	require.True(t, resolved.BasePricing.ImageOutputPriceExplicit)
	require.Equal(t, 0.0, resolved.BasePricing.ImageOutputPricePerToken)
	require.InDelta(t, 8e-6, resolved.BasePricing.ImageInputPricePerToken, 1e-12, "图片输入留空仍沿用目录价")
}

func TestApplyTokenOverrides_FlatWithImageOutputPriceSetsExplicit(t *testing.T) {
	r := newResolverWithChannel(t, []ChannelModelPricing{{
		Platform:         "anthropic",
		Models:           []string{"claude-sonnet-4"},
		BillingMode:      BillingModeToken,
		InputPrice:       testPtrFloat64(3e-6),
		OutputPrice:      testPtrFloat64(15e-6),
		ImageOutputPrice: testPtrFloat64(50e-6),
	}})
	resolved := r.Resolve(context.Background(), PricingInput{
		Model:   "claude-sonnet-4",
		GroupID: groupIDPtr(),
	})

	require.True(t, resolved.BasePricing.ImageOutputPriceExplicit)
	require.InDelta(t, 50e-6, resolved.BasePricing.ImageOutputPricePerToken, 1e-12)
}

func TestApplyTokenOverrides_IntervalUnsetImagePricesInheritCatalog(t *testing.T) {
	r := withCatalogImagePrices(newResolverWithChannel(t, []ChannelModelPricing{{
		Platform:    "anthropic",
		Models:      []string{"claude-sonnet-4"},
		BillingMode: BillingModeToken,
		// No ImageInputPrice / ImageOutputPrice
		Intervals: []PricingInterval{
			{MinTokens: 0, MaxTokens: testPtrInt(100000), InputPrice: testPtrFloat64(3e-6), OutputPrice: testPtrFloat64(15e-6)},
		},
	}}))
	resolved := r.Resolve(context.Background(), PricingInput{
		Model:   "claude-sonnet-4",
		GroupID: groupIDPtr(),
	})

	require.False(t, resolved.BasePricing.ImageOutputPriceExplicit)
	require.InDelta(t, 30e-6, resolved.BasePricing.ImageOutputPricePerToken, 1e-12)

	// 区间命中时同样沿用目录图片价
	pricing := r.GetIntervalPricing(resolved, 50000)
	require.False(t, pricing.ImageOutputPriceExplicit)
	require.InDelta(t, 30e-6, pricing.ImageOutputPricePerToken, 1e-12)
	require.InDelta(t, 8e-6, pricing.ImageInputPricePerToken, 1e-12)
}

func TestApplyTokenOverrides_IntervalExplicitImageOutputPrice(t *testing.T) {
	r := withCatalogImagePrices(newResolverWithChannel(t, []ChannelModelPricing{{
		Platform:         "anthropic",
		Models:           []string{"claude-sonnet-4"},
		BillingMode:      BillingModeToken,
		ImageOutputPrice: testPtrFloat64(50e-6),
		Intervals: []PricingInterval{
			{MinTokens: 0, MaxTokens: testPtrInt(100000), InputPrice: testPtrFloat64(3e-6), OutputPrice: testPtrFloat64(15e-6)},
		},
	}}))
	resolved := r.Resolve(context.Background(), PricingInput{
		Model:   "claude-sonnet-4",
		GroupID: groupIDPtr(),
	})

	pricing := r.GetIntervalPricing(resolved, 50000)
	require.True(t, pricing.ImageOutputPriceExplicit)
	require.InDelta(t, 50e-6, pricing.ImageOutputPricePerToken, 1e-12)
}

func TestApplyTokenOverrides_IntervalMultimodalPricesOverrideChannel(t *testing.T) {
	r := withCatalogImagePrices(newResolverWithChannel(t, []ChannelModelPricing{{
		Platform:         "anthropic",
		Models:           []string{"claude-sonnet-4"},
		BillingMode:      BillingModeToken,
		ImageInputPrice:  testPtrFloat64(9e-6),
		ImageOutputPrice: testPtrFloat64(31e-6),
		AudioInputPrice:  testPtrFloat64(41e-6),
		AudioOutputPrice: testPtrFloat64(42e-6),
		Intervals: []PricingInterval{{
			MinTokens: 0, MaxTokens: testPtrInt(100000),
			InputPrice:          testPtrFloat64(3e-6),
			OutputPrice:         testPtrFloat64(15e-6),
			ImageInputPrice:     testPtrFloat64(11e-6),
			ImageOutputPrice:    testPtrFloat64(33e-6),
			ImageCacheReadPrice: testPtrFloat64(12e-6),
			AudioInputPrice:     testPtrFloat64(44e-6),
			AudioOutputPrice:    testPtrFloat64(45e-6),
		}},
	}}))
	resolved := r.Resolve(context.Background(), PricingInput{
		Model:   "claude-sonnet-4",
		GroupID: groupIDPtr(),
	})

	pricing := r.GetIntervalPricing(resolved, 50000)
	require.True(t, pricing.ImageInputPriceExplicit)
	require.True(t, pricing.ImageOutputPriceExplicit)
	require.True(t, pricing.ImageCacheReadPriceExplicit)
	require.InDelta(t, 11e-6, pricing.ImageInputPricePerToken, 1e-12)
	require.InDelta(t, 33e-6, pricing.ImageOutputPricePerToken, 1e-12)
	require.InDelta(t, 12e-6, pricing.ImageCacheReadPricePerToken, 1e-12)
	require.NotNil(t, pricing.AudioInputPricePerToken)
	require.NotNil(t, pricing.AudioOutputPricePerToken)
	require.InDelta(t, 44e-6, *pricing.AudioInputPricePerToken, 1e-12)
	require.InDelta(t, 45e-6, *pricing.AudioOutputPricePerToken, 1e-12)
}

func TestCalculateCostUnified_EmptyChannelEntryBillsCatalogImagePrices(t *testing.T) {
	// 常见配置：图片模型只建了空价卡（token 模式、价格全留空）。图片输出此前按 0 计费。
	r := withCatalogImagePrices(newResolverWithChannel(t, []ChannelModelPricing{{
		Platform:    "anthropic",
		Models:      []string{"claude-sonnet-4"},
		BillingMode: BillingModeToken,
	}}))
	tokens := UsageTokens{InputTokens: 1000, ImageInputTokens: 600, OutputTokens: 500, ImageOutputTokens: 500}
	cost, err := r.billingService.CalculateCostUnified(CostInput{
		Ctx:            context.Background(),
		Model:          "claude-sonnet-4",
		GroupID:        groupIDPtr(),
		Tokens:         tokens,
		RateMultiplier: 1,
		Resolver:       r,
	})
	require.NoError(t, err)
	require.InDelta(t, 500*30e-6, cost.ImageOutputCost, 1e-12)
	require.InDelta(t, 600*8e-6, cost.ImageInputCost, 1e-12)
	require.InDelta(t, 400*3e-6, cost.InputCost, 1e-12)
	require.InDelta(t, 0, cost.OutputCost, 1e-12, "输出全部是图片 token")
}

// ===========================================================================
// 10. Regression: channel overrides must not pollute fallbackPrices
// ===========================================================================

// TestApplyTokenOverrides_FlatDoesNotPolluteFallbackPrices verifies that the
// flat-override path in applyTokenOverrides clones the BasePricing struct
// before mutation, so the shared fallbackPrices map entry is not written through.
func TestApplyTokenOverrides_FlatDoesNotPolluteFallbackPrices(t *testing.T) {
	r := newResolverWithChannel(t, []ChannelModelPricing{{
		Platform:    "anthropic",
		Models:      []string{"claude-sonnet-4"},
		BillingMode: BillingModeToken,
		InputPrice:  testPtrFloat64(10e-6), // base is 3e-6
		OutputPrice: testPtrFloat64(50e-6), // base is 15e-6
	}})

	resolved := r.Resolve(context.Background(), PricingInput{
		Model:   "claude-sonnet-4",
		GroupID: groupIDPtr(),
	})

	// Resolved pricing should reflect the channel override
	require.NotNil(t, resolved)
	require.InDelta(t, 10e-6, resolved.BasePricing.InputPricePerToken, 1e-12)
	require.InDelta(t, 50e-6, resolved.BasePricing.OutputPricePerToken, 1e-12)

	// Global fallbackPrices must NOT be polluted
	fp := r.billingService.fallbackPrices["claude-sonnet-4"]
	require.InDelta(t, 3e-6, fp.InputPricePerToken, 1e-12, "fallback InputPricePerToken polluted")
	require.InDelta(t, 15e-6, fp.OutputPricePerToken, 1e-12, "fallback OutputPricePerToken polluted")
	require.False(t, fp.ImageOutputPriceExplicit, "fallback ImageOutputPriceExplicit polluted")
}

// TestApplyTokenOverrides_IntervalDoesNotPolluteFallbackPrices verifies that
// the interval-override path also clones before mutation.
func TestApplyTokenOverrides_IntervalDoesNotPolluteFallbackPrices(t *testing.T) {
	r := newResolverWithChannel(t, []ChannelModelPricing{{
		Platform:    "anthropic",
		Models:      []string{"claude-sonnet-4"},
		BillingMode: BillingModeToken,
		Intervals: []PricingInterval{
			{MinTokens: 0, MaxTokens: testPtrInt(100000), InputPrice: testPtrFloat64(2e-6), OutputPrice: testPtrFloat64(8e-6)},
		},
	}})

	resolved := r.Resolve(context.Background(), PricingInput{
		Model:   "claude-sonnet-4",
		GroupID: groupIDPtr(),
	})

	require.NotNil(t, resolved)
	require.False(t, resolved.BasePricing.ImageOutputPriceExplicit, "渠道未填图片价，不应标记显式")

	// Global fallbackPrices must NOT be polluted
	fp := r.billingService.fallbackPrices["claude-sonnet-4"]
	require.InDelta(t, 3e-6, fp.InputPricePerToken, 1e-12, "fallback InputPricePerToken polluted")
	require.InDelta(t, 15e-6, fp.OutputPricePerToken, 1e-12, "fallback OutputPricePerToken polluted")
	require.False(t, fp.ImageOutputPriceExplicit, "fallback ImageOutputPriceExplicit polluted")
}

func TestResolve_GroupPricingOverridesChannel(t *testing.T) {
	r := newResolverWithChannel(t, []ChannelModelPricing{{
		Platform: "anthropic", Models: []string{"claude-sonnet-4"}, BillingMode: BillingModeToken,
		InputPrice: testPtrFloat64(10e-6), OutputPrice: testPtrFloat64(20e-6),
	}})
	group := &Group{ID: 100, ModelPricing: []ChannelModelPricing{{
		Models: []string{"claude-sonnet-*"}, BillingMode: BillingModeToken,
		InputPrice: testPtrFloat64(1e-6), OutputPrice: testPtrFloat64(2e-6),
	}}}
	resolved := r.Resolve(context.Background(), PricingInput{Model: "claude-sonnet-4", GroupID: groupIDPtr(), Group: group})

	require.Equal(t, PricingSourceGroup, resolved.Source)
	require.InDelta(t, 1e-6, resolved.BasePricing.InputPricePerToken, 1e-12)
	require.InDelta(t, 2e-6, resolved.BasePricing.OutputPricePerToken, 1e-12)
}

func TestResolve_GroupPricingRateMultiplier(t *testing.T) {
	bs := newTestBillingServiceForResolver()
	r := NewModelPricingResolver(nil, bs)
	group := &Group{ID: 100, ModelPricing: []ChannelModelPricing{{
		Models: []string{"claude-sonnet-4"}, BillingMode: BillingModeToken,
		InputPrice: testPtrFloat64(1e-6), OutputPrice: testPtrFloat64(2e-6),
		RateMultiplier: testPtrFloat64(1.5),
	}}}

	resolved := r.Resolve(context.Background(), PricingInput{Model: "claude-sonnet-4", Group: group})

	require.Equal(t, PricingSourceGroup, resolved.Source)
	require.InDelta(t, 1.5, resolved.PriceMultiplier, 1e-12)
	require.InDelta(t, 1e-6, resolved.BasePricing.InputPricePerToken, 1e-12)
	require.InDelta(t, 2e-6, resolved.BasePricing.OutputPricePerToken, 1e-12)
}

func TestCalculateCostUnified_AppliesGroupPricingRateMultiplierToToken(t *testing.T) {
	bs := newTestBillingServiceForResolver()
	r := NewModelPricingResolver(nil, bs)
	group := &Group{ID: 100, ModelPricing: []ChannelModelPricing{{
		Models: []string{"claude-sonnet-4"}, BillingMode: BillingModeToken,
		RateMultiplier: testPtrFloat64(1.5),
	}}}

	cost, err := bs.CalculateCostUnified(CostInput{
		Ctx:            context.Background(),
		Model:          "claude-sonnet-4",
		Group:          group,
		Tokens:         UsageTokens{InputTokens: 1_000_000, OutputTokens: 1_000_000},
		RateMultiplier: 2,
		Resolver:       r,
	})

	require.NoError(t, err)
	require.InDelta(t, 27, cost.TotalCost, 1e-9)
	require.InDelta(t, 54, cost.ActualCost, 1e-9)
	require.InDelta(t, 4.5, cost.InputCost, 1e-9)
	require.InDelta(t, 22.5, cost.OutputCost, 1e-9)
}

func TestCalculateCostUnified_AppliesGroupPricingRateMultiplierToPerRequest(t *testing.T) {
	bs := newTestBillingServiceForResolver()
	r := NewModelPricingResolver(nil, bs)
	group := &Group{ID: 100, ModelPricing: []ChannelModelPricing{{
		Models: []string{"grok-voice-think-fast-2.0"}, BillingMode: BillingModePerRequest,
		PerRequestPrice: testPtrFloat64(0.1),
		RateMultiplier:  testPtrFloat64(1.5),
	}}}

	cost, err := bs.CalculateCostUnified(CostInput{
		Ctx:            context.Background(),
		Model:          "grok-voice-think-fast-2.0",
		Group:          group,
		RequestCount:   2,
		RateMultiplier: 2,
		Resolver:       r,
	})

	require.NoError(t, err)
	require.InDelta(t, 0.3, cost.TotalCost, 1e-12)
	require.InDelta(t, 0.6, cost.ActualCost, 1e-12)
}

func TestResolve_ChannelPricingIgnoresRateMultiplier(t *testing.T) {
	r := newResolverWithChannel(t, []ChannelModelPricing{{
		Platform:       "anthropic",
		Models:         []string{"claude-sonnet-4"},
		BillingMode:    BillingModeToken,
		RateMultiplier: testPtrFloat64(3),
		InputPrice:     testPtrFloat64(10e-6),
		OutputPrice:    testPtrFloat64(50e-6),
	}})

	resolved := r.Resolve(context.Background(), PricingInput{
		Model:   "claude-sonnet-4",
		GroupID: groupIDPtr(),
	})

	require.Equal(t, PricingSourceChannel, resolved.Source)
	require.Zero(t, resolved.PriceMultiplier)

	cost, err := r.billingService.CalculateCostUnified(CostInput{
		Ctx:            context.Background(),
		Model:          "claude-sonnet-4",
		GroupID:        groupIDPtr(),
		Tokens:         UsageTokens{InputTokens: 1_000_000},
		RateMultiplier: 2,
		Resolver:       r,
		Resolved:       resolved,
	})
	require.NoError(t, err)
	require.InDelta(t, 10, cost.TotalCost, 1e-12)
	require.InDelta(t, 20, cost.ActualCost, 1e-12)
}

func TestGroupModelPricingNeedsFallback_RateMultiplierOnly(t *testing.T) {
	require.False(t, groupModelPricingNeedsFallback(&ChannelModelPricing{
		BillingMode:    BillingModeToken,
		RateMultiplier: testPtrFloat64(1.5),
	}))
	require.False(t, groupModelPricingNeedsFallback(&ChannelModelPricing{
		BillingMode:    BillingModeToken,
		RateMultiplier: testPtrFloat64(1),
	}))
	require.True(t, groupModelPricingNeedsFallback(&ChannelModelPricing{
		BillingMode: BillingModeToken,
	}))
	require.True(t, groupModelPricingNeedsFallback(&ChannelModelPricing{
		BillingMode:    BillingModePerRequest,
		RateMultiplier: testPtrFloat64(1.5),
	}))
	require.True(t, groupModelPricingNeedsFallback(&ChannelModelPricing{
		BillingMode:    BillingModeToken,
		RateMultiplier: testPtrFloat64(0),
	}))
}

func TestResolve_GroupSellingMultiplierScalesCatalogFallback(t *testing.T) {
	for _, withEmptyChannelEntry := range []bool{true, false} {
		name := "without channel price entry"
		if withEmptyChannelEntry {
			name = "with empty channel price entry"
		}
		t.Run(name, func(t *testing.T) {
			groupID := int64(100)
			var modelPricing []ChannelModelPricing
			if withEmptyChannelEntry {
				modelPricing = []ChannelModelPricing{{
					Platform: PlatformAnthropic, Models: []string{"claude-sonnet-4"}, BillingMode: BillingModeToken,
				}}
			}
			repo := &mockChannelRepository{
				listAllFn: func(context.Context) ([]Channel, error) {
					return []Channel{{
						ID: 1, Status: StatusActive, GroupIDs: []int64{groupID},
						ModelPricing: modelPricing,
						GroupSellingPricingRules: []GroupSellingPricingRule{{
							GroupIDs: []int64{groupID}, RateMultiplier: testPtrFloat64(2),
						}},
					}}, nil
				},
				getGroupPlatformsFn: func(context.Context, []int64) (map[int64]string, error) {
					return map[int64]string{groupID: PlatformAnthropic}, nil
				},
			}
			channelService := NewChannelService(repo, nil, nil, nil, nil)
			billingService := newTestBillingServiceForResolver()
			resolver := NewModelPricingResolver(channelService, billingService)

			resolved := resolver.Resolve(context.Background(), PricingInput{
				Model: "claude-sonnet-4", GroupID: &groupID,
			})

			require.NotNil(t, resolved.BasePricing)
			require.InDelta(t, 6e-6, resolved.BasePricing.InputPricePerToken, 1e-12)
			require.InDelta(t, 30e-6, resolved.BasePricing.OutputPricePerToken, 1e-12)
		})
	}
}

func TestResolve_GroupSellingMultiplierScalesConfiguredPricesOnce(t *testing.T) {
	groupID := int64(101)
	repo := &mockChannelRepository{
		listAllFn: func(context.Context) ([]Channel, error) {
			return []Channel{{
				ID: 1, Status: StatusActive, GroupIDs: []int64{groupID},
				ModelPricing: []ChannelModelPricing{{
					Platform: PlatformAnthropic, Models: []string{"claude-sonnet-4"}, BillingMode: BillingModeToken,
					InputPrice: testPtrFloat64(3e-6), OutputPrice: testPtrFloat64(15e-6),
					ImageInputPrice: testPtrFloat64(5e-6),
					Intervals: []PricingInterval{{
						MinTokens: 0, MaxTokens: testPtrInt(100000),
						InputMultiplier: testPtrFloat64(2), ImageInputPrice: testPtrFloat64(9e-6),
					}},
				}},
				GroupSellingPricingRules: []GroupSellingPricingRule{{
					GroupIDs: []int64{groupID}, RateMultiplier: testPtrFloat64(2),
				}},
			}}, nil
		},
		getGroupPlatformsFn: func(context.Context, []int64) (map[int64]string, error) {
			return map[int64]string{groupID: PlatformAnthropic}, nil
		},
	}
	channelService := NewChannelService(repo, nil, nil, nil, nil)
	billingService := newTestBillingServiceForResolver()
	resolver := NewModelPricingResolver(channelService, billingService)
	resolved := resolver.Resolve(context.Background(), PricingInput{Model: "claude-sonnet-4", GroupID: &groupID})

	require.InDelta(t, 6e-6, resolved.BasePricing.InputPricePerToken, 1e-12)
	require.InDelta(t, 30e-6, resolved.BasePricing.OutputPricePerToken, 1e-12)
	require.InDelta(t, 10e-6, resolved.BasePricing.ImageInputPricePerToken, 1e-12)
	interval := resolver.GetIntervalPricing(resolved, 50000)
	require.InDelta(t, 12e-6, interval.InputPricePerToken, 1e-12)
	require.InDelta(t, 18e-6, interval.ImageInputPricePerToken, 1e-12)
}

func TestResolve_GroupSellingPricingCardRateMultiplier(t *testing.T) {
	groupID := int64(102)
	repo := &mockChannelRepository{
		listAllFn: func(context.Context) ([]Channel, error) {
			return []Channel{{
				ID: 1, Status: StatusActive, GroupIDs: []int64{groupID},
				GroupSellingPricingRules: []GroupSellingPricingRule{{
					GroupIDs: []int64{groupID},
					Pricing: []ChannelModelPricing{{
						Platform: PlatformAnthropic, Models: []string{"claude-sonnet-4"}, BillingMode: BillingModeToken,
						RateMultiplier: testPtrFloat64(1.5),
					}},
				}},
			}}, nil
		},
		getGroupPlatformsFn: func(context.Context, []int64) (map[int64]string, error) {
			return map[int64]string{groupID: PlatformAnthropic}, nil
		},
	}
	channelService := NewChannelService(repo, nil, nil, nil, nil)
	billingService := newTestBillingServiceForResolver()
	resolver := NewModelPricingResolver(channelService, billingService)

	resolved := resolver.Resolve(context.Background(), PricingInput{Model: "claude-sonnet-4", GroupID: &groupID})
	require.InDelta(t, 1.5, resolved.PriceMultiplier, 1e-12)
	require.InDelta(t, 3e-6, resolved.BasePricing.InputPricePerToken, 1e-12)

	cost, err := billingService.CalculateCostUnified(CostInput{
		Ctx:            context.Background(),
		Model:          "claude-sonnet-4",
		GroupID:        &groupID,
		Tokens:         UsageTokens{InputTokens: 1_000_000, OutputTokens: 1_000_000},
		RateMultiplier: 2,
		Resolver:       resolver,
	})
	require.NoError(t, err)
	require.InDelta(t, 27, cost.TotalCost, 1e-9)
	require.InDelta(t, 54, cost.ActualCost, 1e-9)
}

func TestResolve_GroupSellingPricingCardRateMultiplierUsesChannelBase(t *testing.T) {
	groupID := int64(104)
	repo := &mockChannelRepository{
		listAllFn: func(context.Context) ([]Channel, error) {
			return []Channel{{
				ID: 1, Status: StatusActive, GroupIDs: []int64{groupID},
				ModelPricing: []ChannelModelPricing{{
					Platform: PlatformAnthropic, Models: []string{"claude-sonnet-4"}, BillingMode: BillingModeToken,
					InputPrice: testPtrFloat64(2e-6), OutputPrice: testPtrFloat64(10e-6),
				}},
				GroupSellingPricingRules: []GroupSellingPricingRule{{
					GroupIDs: []int64{groupID},
					Pricing: []ChannelModelPricing{{
						Platform: PlatformAnthropic, Models: []string{"claude-sonnet-4"}, BillingMode: BillingModeToken,
						RateMultiplier: testPtrFloat64(1.5),
					}},
				}},
			}}, nil
		},
		getGroupPlatformsFn: func(context.Context, []int64) (map[int64]string, error) {
			return map[int64]string{groupID: PlatformAnthropic}, nil
		},
	}
	channelService := NewChannelService(repo, nil, nil, nil, nil)
	resolver := NewModelPricingResolver(channelService, newTestBillingServiceForResolver())

	resolved := resolver.Resolve(context.Background(), PricingInput{Model: "claude-sonnet-4", GroupID: &groupID})
	require.InDelta(t, 1.5, resolved.PriceMultiplier, 1e-12)
	require.InDelta(t, 2e-6, resolved.BasePricing.InputPricePerToken, 1e-12)
	require.InDelta(t, 10e-6, resolved.BasePricing.OutputPricePerToken, 1e-12)
}

// 分组售价卡只填倍率、且计费模式为按次时，基准价取渠道原「模型定价」的按次价，
// 倍率在最终费用上叠乘。
func TestResolve_GroupSellingPricingCardMultiplierUsesChannelPerRequestBase(t *testing.T) {
	groupID := int64(106)
	repo := &mockChannelRepository{
		listAllFn: func(context.Context) ([]Channel, error) {
			return []Channel{{
				ID: 1, Status: StatusActive, GroupIDs: []int64{groupID},
				ModelPricing: []ChannelModelPricing{{
					Platform: PlatformGemini, Models: []string{"gemini-3.8-flash-c"}, BillingMode: BillingModePerRequest,
					PerRequestPrice: testPtrFloat64(0.02),
				}},
				GroupSellingPricingRules: []GroupSellingPricingRule{{
					GroupIDs: []int64{groupID},
					Pricing: []ChannelModelPricing{{
						Platform: PlatformGemini, Models: []string{"gemini-3.8-flash-c"}, BillingMode: BillingModePerRequest,
						RateMultiplier: testPtrFloat64(1.5),
					}},
				}},
			}}, nil
		},
		getGroupPlatformsFn: func(context.Context, []int64) (map[int64]string, error) {
			return map[int64]string{groupID: PlatformGemini}, nil
		},
	}
	channelService := NewChannelService(repo, nil, nil, nil, nil)
	billingService := newTestBillingServiceForResolver()
	resolver := NewModelPricingResolver(channelService, billingService)

	resolved := resolver.Resolve(context.Background(), PricingInput{Model: "gemini-3.8-flash-c", GroupID: &groupID})
	require.Equal(t, BillingModePerRequest, resolved.Mode)
	require.InDelta(t, 0.02, resolved.DefaultPerRequestPrice, 1e-12)
	require.InDelta(t, 1.5, resolved.PriceMultiplier, 1e-12)
	require.True(t, resolved.GroupSellingApplied)

	cost, err := billingService.CalculateCostUnified(CostInput{
		Ctx:            context.Background(),
		Model:          "gemini-3.8-flash-c",
		GroupID:        &groupID,
		RequestCount:   10,
		RateMultiplier: 1,
		Resolver:       resolver,
	})
	require.NoError(t, err)
	require.Equal(t, string(BillingModePerRequest), cost.BillingMode)
	require.InDelta(t, 0.3, cost.TotalCost, 1e-12)
	require.InDelta(t, 0.3, cost.ActualCost, 1e-12)
}

// 售价卡与基准价卡计费模式不一致时不得借用基准价，避免把 token 价当按次价结算。
func TestResolve_GroupSellingPricingCardMultiplierRequiresMatchingBillingMode(t *testing.T) {
	groupID := int64(107)
	repo := &mockChannelRepository{
		listAllFn: func(context.Context) ([]Channel, error) {
			return []Channel{{
				ID: 1, Status: StatusActive, GroupIDs: []int64{groupID},
				ModelPricing: []ChannelModelPricing{{
					Platform: PlatformAnthropic, Models: []string{"claude-sonnet-4"}, BillingMode: BillingModeToken,
					InputPrice: testPtrFloat64(2e-6), OutputPrice: testPtrFloat64(10e-6),
				}},
				GroupSellingPricingRules: []GroupSellingPricingRule{{
					GroupIDs: []int64{groupID},
					Pricing: []ChannelModelPricing{{
						Platform: PlatformAnthropic, Models: []string{"claude-sonnet-4"}, BillingMode: BillingModePerRequest,
						RateMultiplier: testPtrFloat64(1.5),
					}},
				}},
			}}, nil
		},
		getGroupPlatformsFn: func(context.Context, []int64) (map[int64]string, error) {
			return map[int64]string{groupID: PlatformAnthropic}, nil
		},
	}
	channelService := NewChannelService(repo, nil, nil, nil, nil)
	resolver := NewModelPricingResolver(channelService, newTestBillingServiceForResolver())

	resolved := resolver.Resolve(context.Background(), PricingInput{Model: "claude-sonnet-4", GroupID: &groupID})
	require.Equal(t, BillingModePerRequest, resolved.Mode)
	require.Zero(t, resolved.DefaultPerRequestPrice)
	require.InDelta(t, 1.5, resolved.PriceMultiplier, 1e-12)
}

func TestResolve_GroupSellingPricingCardRateMultiplierScalesExplicitPrice(t *testing.T) {
	groupID := int64(103)
	repo := &mockChannelRepository{
		listAllFn: func(context.Context) ([]Channel, error) {
			return []Channel{{
				ID: 1, Status: StatusActive, GroupIDs: []int64{groupID},
				GroupSellingPricingRules: []GroupSellingPricingRule{{
					GroupIDs: []int64{groupID},
					Pricing: []ChannelModelPricing{{
						Platform: PlatformAnthropic, Models: []string{"claude-sonnet-4"}, BillingMode: BillingModeToken,
						InputPrice: testPtrFloat64(1e-6), OutputPrice: testPtrFloat64(2e-6),
						RateMultiplier: testPtrFloat64(1.5),
					}},
				}},
			}}, nil
		},
		getGroupPlatformsFn: func(context.Context, []int64) (map[int64]string, error) {
			return map[int64]string{groupID: PlatformAnthropic}, nil
		},
	}
	channelService := NewChannelService(repo, nil, nil, nil, nil)
	resolver := NewModelPricingResolver(channelService, newTestBillingServiceForResolver())

	resolved := resolver.Resolve(context.Background(), PricingInput{Model: "claude-sonnet-4", GroupID: &groupID})
	require.InDelta(t, 1.5, resolved.PriceMultiplier, 1e-12)
	require.InDelta(t, 1e-6, resolved.BasePricing.InputPricePerToken, 1e-12)
	require.InDelta(t, 2e-6, resolved.BasePricing.OutputPricePerToken, 1e-12)
}

func TestResolve_GroupSellingAppliedFlagAndIgnoreContext(t *testing.T) {
	groupID := int64(105)
	repo := &mockChannelRepository{
		listAllFn: func(context.Context) ([]Channel, error) {
			return []Channel{{
				ID: 1, Status: StatusActive, GroupIDs: []int64{groupID},
				ModelPricing: []ChannelModelPricing{{
					Platform: PlatformAnthropic, Models: []string{"claude-sonnet-4"}, BillingMode: BillingModeToken,
					InputPrice: testPtrFloat64(2e-6), OutputPrice: testPtrFloat64(10e-6),
				}},
				GroupSellingPricingRules: []GroupSellingPricingRule{{
					GroupIDs: []int64{groupID}, RateMultiplier: testPtrFloat64(2),
				}},
			}}, nil
		},
		getGroupPlatformsFn: func(context.Context, []int64) (map[int64]string, error) {
			return map[int64]string{groupID: PlatformAnthropic}, nil
		},
	}
	channelService := NewChannelService(repo, nil, nil, nil, nil)
	billingService := newTestBillingServiceForResolver()
	resolver := NewModelPricingResolver(channelService, billingService)

	resolved := resolver.Resolve(context.Background(), PricingInput{Model: "claude-sonnet-4", GroupID: &groupID})
	require.True(t, resolved.GroupSellingApplied)
	require.InDelta(t, 4e-6, resolved.BasePricing.InputPricePerToken, 1e-12)

	baseResolved := resolver.Resolve(withIgnoreGroupSellingPricing(context.Background()), PricingInput{
		Model: "claude-sonnet-4", GroupID: &groupID,
	})
	require.False(t, baseResolved.GroupSellingApplied)
	require.InDelta(t, 2e-6, baseResolved.BasePricing.InputPricePerToken, 1e-12)
	require.InDelta(t, 10e-6, baseResolved.BasePricing.OutputPricePerToken, 1e-12)

	groupSellingCost, err := billingService.CalculateCostUnified(CostInput{
		Ctx:            context.Background(),
		Model:          "claude-sonnet-4",
		GroupID:        &groupID,
		Tokens:         UsageTokens{InputTokens: 1_000_000},
		RateMultiplier: 1,
		Resolver:       resolver,
	})
	require.NoError(t, err)
	require.True(t, groupSellingCost.GroupSellingApplied)
	require.InDelta(t, 4, groupSellingCost.TotalCost, 1e-9)

	baseCost, err := billingService.CalculateCostUnified(CostInput{
		Ctx:            withIgnoreGroupSellingPricing(context.Background()),
		Model:          "claude-sonnet-4",
		GroupID:        &groupID,
		Tokens:         UsageTokens{InputTokens: 1_000_000},
		RateMultiplier: 1,
		Resolver:       resolver,
	})
	require.NoError(t, err)
	require.False(t, baseCost.GroupSellingApplied)
	require.InDelta(t, 2, baseCost.TotalCost, 1e-9)
}

func TestResolve_GroupModelPricingIsNotGroupSelling(t *testing.T) {
	billingService := newTestBillingServiceForResolver()
	resolver := NewModelPricingResolver(nil, billingService)
	group := &Group{ID: 106, ModelPricing: []ChannelModelPricing{{
		Models: []string{"claude-sonnet-4"}, BillingMode: BillingModeToken,
		InputPrice: testPtrFloat64(4e-6), OutputPrice: testPtrFloat64(20e-6),
	}}}

	resolved := resolver.Resolve(context.Background(), PricingInput{
		Model: "claude-sonnet-4", GroupID: &group.ID, Group: group,
	})
	require.False(t, resolved.GroupSellingApplied)
	require.InDelta(t, 4e-6, resolved.BasePricing.InputPricePerToken, 1e-12)
}

func TestResolve_GroupLongContextUsesPresetNotCustomIntervals(t *testing.T) {
	bs := newTestBillingServiceForResolver()
	bs.fallbackPrices["claude-sonnet-4"].LongContextInputThreshold = 200000
	bs.fallbackPrices["claude-sonnet-4"].LongContextThresholdInclusive = true
	bs.fallbackPrices["claude-sonnet-4"].LongContextInputMultiplier = 2
	bs.fallbackPrices["claude-sonnet-4"].LongContextOutputMultiplier = 2
	r := NewModelPricingResolver(nil, bs)
	group := &Group{ID: 100, ModelPricing: []ChannelModelPricing{{
		Models: []string{"claude-sonnet-4"}, BillingMode: BillingModeToken,
		InputPrice: testPtrFloat64(1e-6), OutputPrice: testPtrFloat64(2e-6),
		Intervals: []PricingInterval{
			{MinTokens: 0, MaxTokens: testPtrInt(200000), InputPrice: testPtrFloat64(9e-6)},
			{MinTokens: 200000, InputPrice: testPtrFloat64(18e-6)},
		},
	}}}

	resolved := r.Resolve(context.Background(), PricingInput{Model: "claude-sonnet-4", Group: group})
	require.False(t, resolved.longContextPricingEnabled)
	require.Empty(t, resolved.Intervals, "group token intervals are not a user-facing long-context ladder")
	require.InDelta(t, 1e-6, r.GetIntervalPricing(resolved, 300000).InputPricePerToken, 1e-12)
	require.Equal(t, 200000, resolved.BasePricing.LongContextInputThreshold)

	group.LongContextPricingEnabled = true
	resolved = r.Resolve(context.Background(), PricingInput{Model: "claude-sonnet-4", Group: group})
	require.True(t, resolved.longContextPricingEnabled)
	require.Empty(t, resolved.Intervals)
	require.InDelta(t, 1e-6, r.GetIntervalPricing(resolved, 300000).InputPricePerToken, 1e-12)
	require.Equal(t, 200000, resolved.BasePricing.LongContextInputThreshold)
	require.InDelta(t, 2.0, resolved.BasePricing.LongContextInputMultiplier, 1e-12)
}

func TestCalculateCostUnified_UsesContinuousMediaUnits(t *testing.T) {
	bs := newTestBillingServiceForResolver()
	r := NewModelPricingResolver(nil, bs)
	price := 0.08
	group := &Group{ModelPricing: []ChannelModelPricing{{
		Models: []string{"grok-voice-think-fast-2.0"}, BillingMode: BillingModePerRequest,
		PerRequestPrice: &price,
	}}}
	cost, err := bs.CalculateCostUnified(CostInput{
		Ctx: context.Background(), Model: "grok-voice-think-fast-2.0", Group: group,
		UsageUnits: 1.5, RateMultiplier: 1, Resolver: r,
	})
	require.NoError(t, err)
	require.InDelta(t, 0.12, cost.TotalCost, 1e-12)
}

func TestResolve_CompositeGroupMultipleSellingRulesAcrossPlatforms(t *testing.T) {
	groupID := int64(106)
	group := &Group{ID: groupID, Platform: PlatformComposite, RateMultiplier: 1}
	repo := &mockChannelRepository{
		listAllFn: func(context.Context) ([]Channel, error) {
			return []Channel{{
				ID: 3, Status: StatusActive, GroupIDs: []int64{groupID},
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
					{
						Platform: PlatformAnthropic, Models: []string{"claude-opus-5-5"}, BillingMode: BillingModeToken,
						InputPrice: testPtrFloat64(4e-6), OutputPrice: testPtrFloat64(20e-6),
					},
				},
				GroupSellingPricingRules: []GroupSellingPricingRule{
					{
						ID: 81, Name: "openai-rule", GroupIDs: []int64{groupID},
						Pricing: []ChannelModelPricing{
							{
								Platform: PlatformOpenAI, Models: []string{"gpt-image-2.6-sunburst"}, BillingMode: BillingModeToken,
								RateMultiplier: testPtrFloat64(2),
							},
							{
								// 平台隔离校验：OpenAI 的通配规则不得吞掉其他平台模型
								Platform: PlatformOpenAI, Models: []string{"*"}, BillingMode: BillingModeToken,
								RateMultiplier: testPtrFloat64(3),
							},
						},
					},
					{
						ID: 82, Name: "gemini-rule", GroupIDs: []int64{groupID},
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
						ID: 83, Name: "minimax-rule", GroupIDs: []int64{groupID},
						Pricing: []ChannelModelPricing{{
							Platform: PlatformMiniMax, Models: []string{"minimax-m4"}, BillingMode: BillingModeToken,
							RateMultiplier: testPtrFloat64(2),
						}},
					},
				},
			}}, nil
		},
		getGroupPlatformsFn: func(context.Context, []int64) (map[int64]string, error) {
			return map[int64]string{groupID: PlatformComposite}, nil
		},
	}
	channelService := NewChannelService(repo, nil, nil, nil, nil)
	billingService := newTestBillingServiceForResolver()
	resolver := NewModelPricingResolver(channelService, billingService)

	// 1. OpenAI 精确规则命中 ×2（优先于同平台 "*" 通配 ×3）
	openaiRes := resolver.Resolve(context.Background(), PricingInput{
		Model: "gpt-image-2.6-sunburst", GroupID: &groupID, Group: group, Platform: PlatformOpenAI,
	})
	require.True(t, openaiRes.GroupSellingApplied)
	require.InDelta(t, 2.0, openaiRes.PriceMultiplier, 1e-12)

	// 2. Gemini 固定按次规则命中 $0.32
	geminiFlashCost, err := billingService.CalculateCostUnified(CostInput{
		Ctx:   WithResolvedTargetPlatform(context.Background(), PlatformGemini),
		Model: "gemini-3.8-flash-c", GroupID: &groupID, Group: group, RequestCount: 1, RateMultiplier: 1, Resolver: resolver,
	})
	require.NoError(t, err)
	require.True(t, geminiFlashCost.GroupSellingApplied)
	require.InDelta(t, 0.32, geminiFlashCost.ActualCost, 1e-12)

	// 3. Gemini 按次倍率规则命中 0.15 × 4 = $0.60
	geminiNeonCCost, err := billingService.CalculateCostUnified(CostInput{
		Ctx:   WithResolvedTargetPlatform(context.Background(), PlatformGemini),
		Model: "gemini-4-neon-c", GroupID: &groupID, Group: group, RequestCount: 1, RateMultiplier: 1, Resolver: resolver,
	})
	require.NoError(t, err)
	require.True(t, geminiNeonCCost.GroupSellingApplied)
	require.InDelta(t, 0.60, geminiNeonCCost.ActualCost, 1e-12)

	// 4. Gemini token 倍率规则命中 $3 × 2 = $6 / 1M
	geminiNeonCost, err := billingService.CalculateCostUnified(CostInput{
		Ctx:   WithResolvedTargetPlatform(context.Background(), PlatformGemini),
		Model: "gemini-4-neon", GroupID: &groupID, Group: group,
		Tokens: UsageTokens{InputTokens: 1_000_000}, RateMultiplier: 1, Resolver: resolver,
	})
	require.NoError(t, err)
	require.True(t, geminiNeonCost.GroupSellingApplied)
	require.InDelta(t, 6.0, geminiNeonCost.ActualCost, 1e-12)

	// 5. MiniMax token 倍率规则命中 $5 × 2 = $10 / 1M
	minimaxCost, err := billingService.CalculateCostUnified(CostInput{
		Ctx:   WithResolvedTargetPlatform(context.Background(), PlatformMiniMax),
		Model: "minimax-m4", GroupID: &groupID, Group: group,
		Tokens: UsageTokens{InputTokens: 1_000_000}, RateMultiplier: 1, Resolver: resolver,
	})
	require.NoError(t, err)
	require.True(t, minimaxCost.GroupSellingApplied)
	require.InDelta(t, 10.0, minimaxCost.ActualCost, 1e-12)

	// 6. 未配规则的 Anthropic 模型不得被 OpenAI 的 "*" 通配规则误命中
	anthropicRes := resolver.Resolve(context.Background(), PricingInput{
		Model: "claude-opus-5-5", GroupID: &groupID, Group: group, Platform: PlatformAnthropic,
	})
	require.False(t, anthropicRes.GroupSellingApplied)
	require.InDelta(t, 4e-6, anthropicRes.BasePricing.InputPricePerToken, 1e-12)
}

func TestResolve_GroupSellingPerModelRuleBeatsOneClickMultiplier(t *testing.T) {
	groupID := int64(108)
	repo := &mockChannelRepository{
		listAllFn: func(context.Context) ([]Channel, error) {
			return []Channel{{
				ID: 1, Status: StatusActive, GroupIDs: []int64{groupID},
				ModelPricing: []ChannelModelPricing{
					{Platform: PlatformOpenAI, Models: []string{"gpt-5.4"}, BillingMode: BillingModeToken, InputPrice: testPtrFloat64(2e-6), OutputPrice: testPtrFloat64(10e-6)},
					{Platform: PlatformOpenAI, Models: []string{"gpt-5.5"}, BillingMode: BillingModeToken, InputPrice: testPtrFloat64(5e-6), OutputPrice: testPtrFloat64(20e-6)},
				},
				GroupSellingPricingRules: []GroupSellingPricingRule{
					{ID: 1, Name: "default-x1.5", GroupIDs: []int64{groupID}, RateMultiplier: testPtrFloat64(1.5)},
					{
						ID: 2, Name: "gpt55-x3", GroupIDs: []int64{groupID},
						Pricing: []ChannelModelPricing{{
							Platform: PlatformOpenAI, Models: []string{"gpt-5.5"}, BillingMode: BillingModeToken,
							RateMultiplier: testPtrFloat64(3),
						}},
					},
				},
			}}, nil
		},
		getGroupPlatformsFn: func(context.Context, []int64) (map[int64]string, error) {
			return map[int64]string{groupID: PlatformOpenAI}, nil
		},
	}
	channelService := NewChannelService(repo, nil, nil, nil, nil)
	resolver := NewModelPricingResolver(channelService, newTestBillingServiceForResolver())

	res55 := resolver.Resolve(context.Background(), PricingInput{Model: "gpt-5.5", GroupID: &groupID, Platform: PlatformOpenAI})
	require.True(t, res55.GroupSellingApplied)
	require.InDelta(t, 3.0, res55.PriceMultiplier, 1e-12)

	res54 := resolver.Resolve(context.Background(), PricingInput{Model: "gpt-5.4", GroupID: &groupID, Platform: PlatformOpenAI})
	require.True(t, res54.GroupSellingApplied)
	require.InDelta(t, 3e-6, res54.BasePricing.InputPricePerToken, 1e-12)
}

func TestResolve_GroupSellingMultiplierIgnoresStaleCrossModePrices(t *testing.T) {
	groupID := int64(106)
	group := &Group{ID: groupID, Platform: PlatformComposite, RateMultiplier: 1}
	repo := &mockChannelRepository{
		listAllFn: func(context.Context) ([]Channel, error) {
			return []Channel{{
				ID: 3, Status: StatusActive, GroupIDs: []int64{groupID},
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
					{
						Platform: PlatformGemini, Models: []string{"gemini-4-neon"}, BillingMode: BillingModeToken,
						InputPrice: testPtrFloat64(3e-6), OutputPrice: testPtrFloat64(15e-6),
					},
				},
				GroupSellingPricingRules: []GroupSellingPricingRule{{
					ID: 82, Name: "gemini-x4", GroupIDs: []int64{groupID},
					Pricing: []ChannelModelPricing{
						{
							// 历史切模式残留 token 价格、per_request_price 为空的按次倍率卡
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
						{
							// 反向：token 倍率卡残留 per_request_price 时也应回退到渠道 token 原价
							Platform: PlatformGemini, Models: []string{"gemini-4-neon"}, BillingMode: BillingModeToken,
							RateMultiplier:  testPtrFloat64(2),
							PerRequestPrice: testPtrFloat64(0.15),
						},
					},
				}},
			}}, nil
		},
		getGroupPlatformsFn: func(context.Context, []int64) (map[int64]string, error) {
			return map[int64]string{groupID: PlatformComposite}, nil
		},
	}
	channelService := NewChannelService(repo, nil, nil, nil, nil)
	billingService := newTestBillingServiceForResolver()
	resolver := NewModelPricingResolver(channelService, billingService)

	flashCost, err := billingService.CalculateCostUnified(CostInput{
		Ctx:   WithResolvedTargetPlatform(context.Background(), PlatformGemini),
		Model: "gemini-3.8-flash-c", GroupID: &groupID, Group: group,
		RequestCount: 1, RateMultiplier: 1, Resolver: resolver,
	})
	require.NoError(t, err)
	require.True(t, flashCost.GroupSellingApplied)
	require.InDelta(t, 0.32, flashCost.ActualCost, 1e-12, "must fall back to channel $0.08 * 4 instead of $0")

	hydrogenCost, err := billingService.CalculateCostUnified(CostInput{
		Ctx:   WithResolvedTargetPlatform(context.Background(), PlatformGemini),
		Model: "gemini-4-hydrogen-c", GroupID: &groupID, Group: group,
		RequestCount: 1, RateMultiplier: 1, Resolver: resolver,
	})
	require.NoError(t, err)
	require.True(t, hydrogenCost.GroupSellingApplied)
	require.InDelta(t, 0.64, hydrogenCost.ActualCost, 1e-12, "must fall back to channel $0.16 * 4 instead of $0")

	neonCost, err := billingService.CalculateCostUnified(CostInput{
		Ctx:   WithResolvedTargetPlatform(context.Background(), PlatformGemini),
		Model: "gemini-4-neon", GroupID: &groupID, Group: group,
		Tokens: UsageTokens{InputTokens: 1_000_000}, RateMultiplier: 1, Resolver: resolver,
	})
	require.NoError(t, err)
	require.True(t, neonCost.GroupSellingApplied)
	require.InDelta(t, 6.0, neonCost.ActualCost, 1e-12, "token multiplier card with stale per_request_price must fall back to channel token price")
}
