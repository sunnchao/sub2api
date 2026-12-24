//go:build unit

package service

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestMigratePlatform_FullConcretePlatformMove(t *testing.T) {
	inPrice := 0.000003
	outPrice := 0.000015
	mult := 1.25

	channels := map[int64]*Channel{
		1: {
			ID:                 1,
			Name:               "Source",
			Status:             StatusActive,
			BillingModelSource: BillingModelSourceChannelMapped,
			GroupIDs:           []int64{11, 22},
			ModelPricing: []ChannelModelPricing{
				{ID: 101, ChannelID: 1, Platform: PlatformAnthropic, Models: []string{"claude-sonnet-4"}, BillingMode: BillingModeToken, InputPrice: &inPrice, OutputPrice: &outPrice},
				{ID: 102, ChannelID: 1, Platform: PlatformOpenAI, Models: []string{"gpt-5"}, BillingMode: BillingModeToken, InputPrice: &inPrice, OutputPrice: &outPrice},
			},
			ModelMapping: map[string]map[string]string{
				PlatformAnthropic: {"claude-alias": "claude-sonnet-4"},
				PlatformOpenAI:    {"gpt-alias": "gpt-5"},
			},
			FeaturesConfig: map[string]any{
				featureKeyWebSearchEmulation:         map[string]any{PlatformAnthropic: true, PlatformOpenAI: true},
				featureKeyBedrockCCCompat:            true,
				featureKeyCodexImageGenerationBridge: map[string]any{PlatformOpenAI: true},
				featureKeyCodexVideoReadBridge:       map[string]any{PlatformOpenAI: false},
				featureKeyExposeResponseModel:        true,
			},
			AccountStatsPricingRules: []AccountStatsPricingRule{
				{
					ID: 201, ChannelID: 1, Name: "Anthropic Stats", GroupIDs: []int64{11}, AccountIDs: []int64{501}, SortOrder: 0,
					Pricing: []ChannelModelPricing{{Platform: PlatformAnthropic, Models: []string{"claude-sonnet-4"}, BillingMode: BillingModeToken, InputPrice: &inPrice}},
				},
				{
					ID: 202, ChannelID: 1, Name: "OpenAI Stats", GroupIDs: []int64{22}, AccountIDs: []int64{502}, SortOrder: 1,
					Pricing: []ChannelModelPricing{{Platform: PlatformOpenAI, Models: []string{"gpt-5"}, BillingMode: BillingModeToken, InputPrice: &inPrice}},
				},
			},
			GroupSellingPricingRules: []GroupSellingPricingRule{
				{ID: 301, ChannelID: 1, Name: "Anthropic Selling", GroupIDs: []int64{11}, RateMultiplier: &mult, SortOrder: 0},
				{ID: 302, ChannelID: 1, Name: "OpenAI Selling", GroupIDs: []int64{22}, RateMultiplier: &mult, SortOrder: 1},
			},
		},
		2: {
			ID:                 2,
			Name:               "Target",
			Status:             StatusActive,
			BillingModelSource: BillingModelSourceChannelMapped,
			GroupIDs:           []int64{33},
			ModelPricing: []ChannelModelPricing{
				{ID: 103, ChannelID: 2, Platform: PlatformGemini, Models: []string{"gemini-2.5-pro"}, BillingMode: BillingModeToken, InputPrice: &inPrice},
			},
			ModelMapping: map[string]map[string]string{
				PlatformGemini: {"gem-alias": "gemini-2.5-pro"},
			},
			FeaturesConfig: map[string]any{
				featureKeyExposeResponseModel: false,
			},
		},
	}

	groupPlatforms := map[int64]string{
		11: PlatformAnthropic,
		22: PlatformOpenAI,
		33: PlatformGemini,
	}

	var updatePairCalls int
	repo := &mockChannelRepository{
		getByIDFn: func(_ context.Context, id int64) (*Channel, error) {
			ch, ok := channels[id]
			if !ok {
				return nil, ErrChannelNotFound
			}
			return ch.Clone(), nil
		},
		getGroupPlatformsFn: func(_ context.Context, _ []int64) (map[int64]string, error) {
			return groupPlatforms, nil
		},
		updatePairFn: func(_ context.Context, first, second *Channel) error {
			updatePairCalls++
			// Source must be updated first so unique group_id constraints are released before target insert.
			require.Equal(t, int64(1), first.ID)
			require.Equal(t, int64(2), second.ID)
			channels[first.ID] = first.Clone()
			channels[second.ID] = second.Clone()
			return nil
		},
		listAllFn: func(_ context.Context) ([]Channel, error) {
			return []Channel{*channels[1].Clone(), *channels[2].Clone()}, nil
		},
	}

	authInvalidator := &mockChannelAuthCacheInvalidator{}
	svc := newTestChannelServiceWithAuth(repo, authInvalidator)

	res, err := svc.MigratePlatform(context.Background(), 1, &MigrateChannelPlatformInput{
		Platform:        PlatformAnthropic,
		TargetChannelID: 2,
	})
	require.NoError(t, err)
	require.Equal(t, 1, updatePairCalls)
	require.Equal(t, []int64{11}, res.MovedGroupIDs)
	require.Empty(t, res.RetainedCompositeGroupIDs)

	// Source channel retains OpenAI only.
	require.Equal(t, []int64{22}, res.SourceChannel.GroupIDs)
	require.Len(t, res.SourceChannel.ModelPricing, 1)
	require.Equal(t, PlatformOpenAI, res.SourceChannel.ModelPricing[0].Platform)
	require.NotContains(t, res.SourceChannel.ModelMapping, PlatformAnthropic)
	require.Contains(t, res.SourceChannel.ModelMapping, PlatformOpenAI)
	require.Len(t, res.SourceChannel.AccountStatsPricingRules, 1)
	require.Equal(t, "OpenAI Stats", res.SourceChannel.AccountStatsPricingRules[0].Name)
	require.Equal(t, 0, res.SourceChannel.AccountStatsPricingRules[0].SortOrder)
	require.Len(t, res.SourceChannel.GroupSellingPricingRules, 1)
	require.Equal(t, "OpenAI Selling", res.SourceChannel.GroupSellingPricingRules[0].Name)
	require.False(t, res.SourceChannel.IsBedrockCCCompatEnabled(PlatformAnthropic))
	require.False(t, res.SourceChannel.IsWebSearchEmulationEnabled(PlatformAnthropic))
	require.True(t, res.SourceChannel.IsWebSearchEmulationEnabled(PlatformOpenAI))
	require.True(t, res.SourceChannel.IsResponseModelExposed())

	// Target channel now has Gemini + migrated Anthropic.
	require.Equal(t, []int64{33, 11}, res.TargetChannel.GroupIDs)
	require.Len(t, res.TargetChannel.ModelPricing, 2)
	require.Equal(t, PlatformAnthropic, res.TargetChannel.ModelPricing[1].Platform)
	require.Equal(t, map[string]string{"claude-alias": "claude-sonnet-4"}, res.TargetChannel.ModelMapping[PlatformAnthropic])
	require.Equal(t, map[string]string{"gem-alias": "gemini-2.5-pro"}, res.TargetChannel.ModelMapping[PlatformGemini])
	require.Len(t, res.TargetChannel.AccountStatsPricingRules, 1)
	require.Equal(t, "Anthropic Stats", res.TargetChannel.AccountStatsPricingRules[0].Name)
	require.Len(t, res.TargetChannel.GroupSellingPricingRules, 1)
	require.Equal(t, "Anthropic Selling", res.TargetChannel.GroupSellingPricingRules[0].Name)
	require.True(t, res.TargetChannel.IsBedrockCCCompatEnabled(PlatformAnthropic))
	require.True(t, res.TargetChannel.IsWebSearchEmulationEnabled(PlatformAnthropic))
	require.False(t, res.TargetChannel.IsResponseModelExposed())
	require.Contains(t, authInvalidator.invalidatedGroupIDs, int64(11))
}

func TestMigratePlatform_BlocksWhenTargetAlreadyHasPlatform(t *testing.T) {
	channels := map[int64]*Channel{
		1: {ID: 1, Name: "Source", Status: StatusActive, GroupIDs: []int64{11}},
		2: {ID: 2, Name: "Target", Status: StatusActive, GroupIDs: []int64{12}},
	}
	groupPlatforms := map[int64]string{
		11: PlatformAnthropic,
		12: PlatformAnthropic,
	}

	calledUpdatePair := false
	repo := &mockChannelRepository{
		getByIDFn: func(_ context.Context, id int64) (*Channel, error) { return channels[id].Clone(), nil },
		getGroupPlatformsFn: func(_ context.Context, _ []int64) (map[int64]string, error) {
			return groupPlatforms, nil
		},
		updatePairFn: func(_ context.Context, _, _ *Channel) error {
			calledUpdatePair = true
			return nil
		},
	}

	svc := newTestChannelService(repo)
	_, err := svc.MigratePlatform(context.Background(), 1, &MigrateChannelPlatformInput{
		Platform:        PlatformAnthropic,
		TargetChannelID: 2,
	})
	require.ErrorIs(t, err, ErrChannelPlatformAlreadyExists)
	require.False(t, calledUpdatePair)
}

func TestMigratePlatform_RejectsInvalidInputs(t *testing.T) {
	channels := map[int64]*Channel{
		1: {ID: 1, Name: "Source", Status: StatusActive, GroupIDs: []int64{11}},
		2: {ID: 2, Name: "Target", Status: StatusActive, GroupIDs: []int64{}},
	}
	repo := &mockChannelRepository{
		getByIDFn: func(_ context.Context, id int64) (*Channel, error) {
			if ch, ok := channels[id]; ok {
				return ch.Clone(), nil
			}
			return nil, ErrChannelNotFound
		},
		getGroupPlatformsFn: func(_ context.Context, _ []int64) (map[int64]string, error) {
			return map[int64]string{11: PlatformAnthropic}, nil
		},
	}
	svc := newTestChannelService(repo)

	_, err := svc.MigratePlatform(context.Background(), 1, &MigrateChannelPlatformInput{
		Platform:        PlatformAnthropic,
		TargetChannelID: 1,
	})
	require.ErrorIs(t, err, ErrChannelMigrationSameTarget)

	_, err = svc.MigratePlatform(context.Background(), 1, &MigrateChannelPlatformInput{
		Platform:        PlatformComposite,
		TargetChannelID: 2,
	})
	require.ErrorIs(t, err, ErrChannelMigrationInvalidPlatform)

	_, err = svc.MigratePlatform(context.Background(), 1, &MigrateChannelPlatformInput{
		Platform:        PlatformOpenAI,
		TargetChannelID: 2,
	})
	require.ErrorIs(t, err, ErrChannelPlatformNotFound)
}

func TestMigratePlatform_RetainsSharedCompositeGroupOnSource(t *testing.T) {
	price := 0.000002
	channels := map[int64]*Channel{
		1: {
			ID:       1,
			Name:     "Source",
			Status:   StatusActive,
			GroupIDs: []int64{10},
			ModelPricing: []ChannelModelPricing{
				{ID: 1, Platform: PlatformAnthropic, Models: []string{"claude-sonnet-4"}, BillingMode: BillingModeToken, InputPrice: &price},
				{ID: 2, Platform: PlatformOpenAI, Models: []string{"gpt-5"}, BillingMode: BillingModeToken, InputPrice: &price},
			},
			FeaturesConfig: map[string]any{
				featureKeyCompositePlatforms: []any{PlatformAnthropic, PlatformOpenAI},
			},
		},
		2: {
			ID:       2,
			Name:     "Target",
			Status:   StatusActive,
			GroupIDs: []int64{33},
		},
	}
	groupPlatforms := map[int64]string{
		10: PlatformComposite,
		33: PlatformGemini,
	}

	repo := &mockChannelRepository{
		getByIDFn:           func(_ context.Context, id int64) (*Channel, error) { return channels[id].Clone(), nil },
		getGroupPlatformsFn: func(_ context.Context, _ []int64) (map[int64]string, error) { return groupPlatforms, nil },
		updatePairFn: func(_ context.Context, first, second *Channel) error {
			channels[first.ID] = first.Clone()
			channels[second.ID] = second.Clone()
			return nil
		},
		listAllFn: func(_ context.Context) ([]Channel, error) {
			return []Channel{*channels[1].Clone(), *channels[2].Clone()}, nil
		},
	}

	svc := newTestChannelService(repo)
	res, err := svc.MigratePlatform(context.Background(), 1, &MigrateChannelPlatformInput{
		Platform:        PlatformOpenAI,
		TargetChannelID: 2,
	})
	require.NoError(t, err)
	require.Empty(t, res.MovedGroupIDs)
	require.Equal(t, []int64{10}, res.RetainedCompositeGroupIDs)

	// Composite group remains on source, composite_platforms narrowed to anthropic only.
	require.Equal(t, []int64{10}, res.SourceChannel.GroupIDs)
	require.Equal(t, []any{PlatformAnthropic}, res.SourceChannel.FeaturesConfig[featureKeyCompositePlatforms])
	require.Len(t, res.SourceChannel.ModelPricing, 1)
	require.Equal(t, PlatformAnthropic, res.SourceChannel.ModelPricing[0].Platform)

	// Target gets OpenAI pricing without stealing source's shared composite group.
	require.Equal(t, []int64{33}, res.TargetChannel.GroupIDs)
	require.Len(t, res.TargetChannel.ModelPricing, 1)
	require.Equal(t, PlatformOpenAI, res.TargetChannel.ModelPricing[0].Platform)
}

func TestMigratePlatform_MovesSoleCompositeGroupWhenNoOtherPlatformRemainsOnSource(t *testing.T) {
	price := 0.000002
	mult := 1.5
	channels := map[int64]*Channel{
		1: {
			ID:       1,
			Name:     "Source",
			Status:   StatusActive,
			GroupIDs: []int64{10},
			ModelPricing: []ChannelModelPricing{
				{ID: 1, Platform: PlatformOpenAI, Models: []string{"gpt-5"}, BillingMode: BillingModeToken, InputPrice: &price},
			},
			GroupSellingPricingRules: []GroupSellingPricingRule{
				{ID: 10, ChannelID: 1, Name: "Composite multiplier", GroupIDs: []int64{10}, RateMultiplier: &mult},
			},
			FeaturesConfig: map[string]any{
				featureKeyCompositePlatforms: []any{PlatformOpenAI},
			},
		},
		2: {
			ID:       2,
			Name:     "Target",
			Status:   StatusActive,
			GroupIDs: []int64{33},
		},
	}
	groupPlatforms := map[int64]string{
		10: PlatformComposite,
		33: PlatformGemini,
	}

	repo := &mockChannelRepository{
		getByIDFn:           func(_ context.Context, id int64) (*Channel, error) { return channels[id].Clone(), nil },
		getGroupPlatformsFn: func(_ context.Context, _ []int64) (map[int64]string, error) { return groupPlatforms, nil },
		updatePairFn: func(_ context.Context, first, second *Channel) error {
			channels[first.ID] = first.Clone()
			channels[second.ID] = second.Clone()
			return nil
		},
		listAllFn: func(_ context.Context) ([]Channel, error) {
			return []Channel{*channels[1].Clone(), *channels[2].Clone()}, nil
		},
	}

	svc := newTestChannelService(repo)
	res, err := svc.MigratePlatform(context.Background(), 1, &MigrateChannelPlatformInput{
		Platform:        PlatformOpenAI,
		TargetChannelID: 2,
	})
	require.NoError(t, err)
	require.Equal(t, []int64{10}, res.MovedGroupIDs)
	require.Empty(t, res.RetainedCompositeGroupIDs)
	require.Empty(t, res.SourceChannel.GroupIDs)
	require.NotContains(t, res.SourceChannel.FeaturesConfig, featureKeyCompositePlatforms)
	require.Empty(t, res.SourceChannel.GroupSellingPricingRules)

	require.Equal(t, []int64{33, 10}, res.TargetChannel.GroupIDs)
	require.Equal(t, []any{PlatformOpenAI}, res.TargetChannel.FeaturesConfig[featureKeyCompositePlatforms])
	require.Len(t, res.TargetChannel.GroupSellingPricingRules, 1)
	require.Equal(t, []int64{10}, res.TargetChannel.GroupSellingPricingRules[0].GroupIDs)
}

func TestMigratePlatform_RejectsEmptyStandaloneConfigWhenCompositeShared(t *testing.T) {
	channels := map[int64]*Channel{
		1: {
			ID:       1,
			Name:     "Source",
			Status:   StatusActive,
			GroupIDs: []int64{10},
			FeaturesConfig: map[string]any{
				featureKeyCompositePlatforms: []any{PlatformAnthropic, PlatformOpenAI},
			},
		},
		2: {ID: 2, Name: "Target", Status: StatusActive},
	}
	groupPlatforms := map[int64]string{10: PlatformComposite}

	repo := &mockChannelRepository{
		getByIDFn:           func(_ context.Context, id int64) (*Channel, error) { return channels[id].Clone(), nil },
		getGroupPlatformsFn: func(_ context.Context, _ []int64) (map[int64]string, error) { return groupPlatforms, nil },
	}

	svc := newTestChannelService(repo)
	_, err := svc.MigratePlatform(context.Background(), 1, &MigrateChannelPlatformInput{
		Platform:        PlatformOpenAI,
		TargetChannelID: 2,
	})
	require.ErrorIs(t, err, ErrChannelPlatformMigrationEmpty)
}

func TestMigratePlatform_MovesOpenAIBridgeSettings(t *testing.T) {
	channels := map[int64]*Channel{
		1: {
			ID:       1,
			Name:     "Source",
			Status:   StatusActive,
			GroupIDs: []int64{22},
			FeaturesConfig: map[string]any{
				featureKeyCodexImageGenerationBridge: map[string]any{PlatformOpenAI: true},
				featureKeyCodexVideoReadBridge:       true,
			},
		},
		2: {ID: 2, Name: "Target", Status: StatusActive},
	}
	groupPlatforms := map[int64]string{22: PlatformOpenAI}

	repo := &mockChannelRepository{
		getByIDFn:           func(_ context.Context, id int64) (*Channel, error) { return channels[id].Clone(), nil },
		getGroupPlatformsFn: func(_ context.Context, _ []int64) (map[int64]string, error) { return groupPlatforms, nil },
		updatePairFn: func(_ context.Context, first, second *Channel) error {
			channels[first.ID] = first.Clone()
			channels[second.ID] = second.Clone()
			return nil
		},
		listAllFn: func(_ context.Context) ([]Channel, error) {
			return []Channel{*channels[1].Clone(), *channels[2].Clone()}, nil
		},
	}

	svc := newTestChannelService(repo)
	res, err := svc.MigratePlatform(context.Background(), 1, &MigrateChannelPlatformInput{
		Platform:        PlatformOpenAI,
		TargetChannelID: 2,
	})
	require.NoError(t, err)
	require.NotContains(t, res.SourceChannel.FeaturesConfig, featureKeyCodexImageGenerationBridge)
	require.NotContains(t, res.SourceChannel.FeaturesConfig, featureKeyCodexVideoReadBridge)
	require.Equal(t, map[string]any{PlatformOpenAI: true}, res.TargetChannel.FeaturesConfig[featureKeyCodexImageGenerationBridge])
	require.Equal(t, map[string]any{PlatformOpenAI: true}, res.TargetChannel.FeaturesConfig[featureKeyCodexVideoReadBridge])
}
