package service

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

const featureKeyCompositePlatforms = "composite_platforms"

var (
	ErrChannelMigrationSameTarget = infraerrors.BadRequest(
		"CHANNEL_MIGRATION_SAME_TARGET",
		"target channel must be different from source channel",
	)
	ErrChannelMigrationInvalidPlatform = infraerrors.BadRequest(
		"CHANNEL_MIGRATION_INVALID_PLATFORM",
		"platform must be a valid concrete platform",
	)
	ErrChannelPlatformNotFound = infraerrors.BadRequest(
		"CHANNEL_PLATFORM_NOT_FOUND",
		"platform is not configured on the source channel",
	)
	ErrChannelPlatformAlreadyExists = infraerrors.Conflict(
		"CHANNEL_PLATFORM_ALREADY_EXISTS",
		"target channel already has this platform configured",
	)
	ErrChannelPlatformMigrationEmpty = infraerrors.BadRequest(
		"CHANNEL_PLATFORM_MIGRATION_EMPTY",
		"platform only references composite group(s) shared with other platforms in the source channel and has no standalone configuration to migrate",
	)
)

// MigrateChannelPlatformInput 渠道平台迁移入参。
type MigrateChannelPlatformInput struct {
	Platform        string
	TargetChannelID int64
}

// MigrateChannelPlatformResult 渠道平台迁移结果。
type MigrateChannelPlatformResult struct {
	SourceChannel             *Channel
	TargetChannel             *Channel
	MovedGroupIDs             []int64
	RetainedCompositeGroupIDs []int64
}

// MigratePlatform 将源渠道中指定平台的完整配置（关联分组、模型定价、模型映射、
// 账号统计定价规则、分组售价规则及平台特性开关）在单个事务中原子迁移到目标渠道。
// 若目标渠道已启用同一平台则阻止迁移并返回冲突错误；
// 若源渠道中的组合分组仍被其他平台使用，则保留在源渠道，不强行迁走。
func (s *ChannelService) MigratePlatform(ctx context.Context, sourceChannelID int64, input *MigrateChannelPlatformInput) (*MigrateChannelPlatformResult, error) {
	if input == nil {
		return nil, ErrChannelMigrationInvalidPlatform
	}
	platform := strings.ToLower(strings.TrimSpace(input.Platform))
	if platform == "" || platform == PlatformComposite || !domain.IsConcretePlatform(platform) {
		return nil, ErrChannelMigrationInvalidPlatform.WithMetadata(map[string]string{"platform": platform})
	}
	if sourceChannelID <= 0 || input.TargetChannelID <= 0 {
		return nil, ErrChannelNotFound
	}
	if sourceChannelID == input.TargetChannelID {
		return nil, ErrChannelMigrationSameTarget
	}

	source, err := s.repo.GetByID(ctx, sourceChannelID)
	if err != nil {
		return nil, fmt.Errorf("get source channel: %w", err)
	}
	target, err := s.repo.GetByID(ctx, input.TargetChannelID)
	if err != nil {
		return nil, fmt.Errorf("get target channel: %w", err)
	}

	allGroupIDs := collectAllChannelGroupIDs(source, target)
	groupPlatforms, err := s.repo.GetGroupPlatforms(ctx, allGroupIDs)
	if err != nil {
		return nil, fmt.Errorf("get group platforms: %w", err)
	}

	if !channelHasPlatform(source, platform, groupPlatforms) {
		return nil, ErrChannelPlatformNotFound.WithMetadata(map[string]string{
			"platform": platform,
		})
	}
	if channelHasPlatformConflict(target, platform, groupPlatforms) {
		return nil, ErrChannelPlatformAlreadyExists.WithMetadata(map[string]string{
			"platform":            platform,
			"target_channel_id":   fmt.Sprintf("%d", target.ID),
			"target_channel_name": target.Name,
		})
	}

	sourceOldGroupIDs := slices.Clone(source.GroupIDs)
	targetOldGroupIDs := slices.Clone(target.GroupIDs)

	nextSource := source.Clone()
	nextTarget := target.Clone()
	if nextSource.FeaturesConfig == nil {
		nextSource.FeaturesConfig = make(map[string]any)
	}
	if nextTarget.FeaturesConfig == nil {
		nextTarget.FeaturesConfig = make(map[string]any)
	}
	if nextSource.ModelMapping == nil {
		nextSource.ModelMapping = make(map[string]map[string]string)
	}
	if nextTarget.ModelMapping == nil {
		nextTarget.ModelMapping = make(map[string]map[string]string)
	}

	// 1. 拆分模型定价
	remainingPricing := make([]ChannelModelPricing, 0, len(nextSource.ModelPricing))
	movedPricing := make([]ChannelModelPricing, 0)
	for _, entry := range nextSource.ModelPricing {
		if normalizedChannelPricingPlatform(entry.Platform) == platform {
			cp := entry.Clone()
			cp.ID = 0
			cp.ChannelID = nextTarget.ID
			cp.Platform = platform
			for i := range cp.Intervals {
				cp.Intervals[i].ID = 0
				cp.Intervals[i].PricingID = 0
			}
			movedPricing = append(movedPricing, cp)
		} else {
			remainingPricing = append(remainingPricing, entry)
		}
	}
	nextSource.ModelPricing = remainingPricing
	nextTarget.ModelPricing = appendNonNilPricing(nextTarget.ModelPricing, movedPricing)

	// 2. 拆分模型映射
	movedMapping := false
	if platformMapping, ok := nextSource.ModelMapping[platform]; ok && len(platformMapping) > 0 {
		nextTarget.ModelMapping[platform] = maps.Clone(platformMapping)
		movedMapping = true
	}
	delete(nextSource.ModelMapping, platform)

	// 3. 拆分分组：当前平台的具体分组直接迁走；组合分组仅当源渠道无其他平台共用时才迁走。
	sourceCompositeSet := make(map[int64]struct{})
	sourceRemainingGroups := make([]int64, 0, len(nextSource.GroupIDs))
	movedConcreteGroups := make([]int64, 0)
	sourceCompositeGroups := make([]int64, 0)
	for _, gid := range nextSource.GroupIDs {
		switch groupPlatforms[gid] {
		case platform:
			movedConcreteGroups = append(movedConcreteGroups, gid)
		case PlatformComposite:
			sourceCompositeSet[gid] = struct{}{}
			sourceCompositeGroups = append(sourceCompositeGroups, gid)
		default:
			sourceRemainingGroups = append(sourceRemainingGroups, gid)
		}
	}

	// 4. 拆分账号统计定价规则与分组售价规则（先确定归属平台，待决定组合分组去留后再裁剪 rule.GroupIDs）
	remainingStatsRules, platformStatsRules := partitionAccountStatsRulesForPlatform(nextSource.AccountStatsPricingRules, platform, groupPlatforms)
	remainingSellingRules, platformSellingRules := partitionGroupSellingRulesForPlatform(nextSource.GroupSellingPricingRules, platform, groupPlatforms)

	// 5. 拆分平台特性开关（不含 composite_platforms，composite_platforms 待组合分组归属确定后更新）
	movedFeatureFlag := migratePlatformFeatureFlags(platform, nextSource.FeaturesConfig, nextTarget.FeaturesConfig)

	// 6. 判断源渠道在移除当前平台后是否还有其他平台仍在使用组合分组
	remainingSourcePlatforms := detectRemainingSourcePlatforms(
		source,
		platform,
		sourceRemainingGroups,
		remainingPricing,
		nextSource.ModelMapping,
		remainingStatsRules,
		remainingSellingRules,
		nextSource.FeaturesConfig,
		groupPlatforms,
		len(sourceCompositeGroups) > 0,
	)

	movedGroupIDs := make([]int64, 0, len(movedConcreteGroups)+len(sourceCompositeGroups))
	movedGroupIDs = append(movedGroupIDs, movedConcreteGroups...)

	retainedCompositeGroupIDs := make([]int64, 0)
	retainedCompositeSet := make(map[int64]struct{})
	movedCompositeGroup := false

	sourceStoredCompositePlatforms, hasSourceStoredCompositePlatforms := parseCompositePlatformsConfig(source.FeaturesConfig)
	platformUsedComposite := len(sourceCompositeGroups) > 0 &&
		(!hasSourceStoredCompositePlatforms || len(sourceStoredCompositePlatforms) == 0 || slices.Contains(sourceStoredCompositePlatforms, platform))

	if len(sourceCompositeGroups) > 0 {
		if len(remainingSourcePlatforms) > 0 {
			// 仍有其他平台留在源渠道，组合分组保留在源渠道，并持久化剩余启用平台防止当前平台再次回显。
			sourceRemainingGroups = append(sourceRemainingGroups, sourceCompositeGroups...)
			if platformUsedComposite {
				retainedCompositeGroupIDs = append(retainedCompositeGroupIDs, sourceCompositeGroups...)
			}
			for _, gid := range sourceCompositeGroups {
				retainedCompositeSet[gid] = struct{}{}
			}
			nextSource.FeaturesConfig[featureKeyCompositePlatforms] = stringSliceToAny(remainingSourcePlatforms)
		} else {
			// 源渠道已无其他平台使用组合分组，一并迁移至目标渠道。
			movedGroupIDs = append(movedGroupIDs, sourceCompositeGroups...)
			movedCompositeGroup = true
			delete(nextSource.FeaturesConfig, featureKeyCompositePlatforms)
		}
	} else {
		delete(nextSource.FeaturesConfig, featureKeyCompositePlatforms)
	}

	// 若组合分组整体随当前平台迁走，仅引用该组合分组的纯倍率售价规则/统计规则也应一并迁走，避免留在源渠道成为悬空规则。
	if movedCompositeGroup && len(sourceCompositeSet) > 0 {
		stillRemainingStats := make([]AccountStatsPricingRule, 0, len(remainingStatsRules))
		for _, rule := range remainingStatsRules {
			if ruleOnlyTargetsGroupSet(rule.GroupIDs, sourceCompositeSet) {
				platformStatsRules = append(platformStatsRules, rule)
			} else {
				stillRemainingStats = append(stillRemainingStats, rule)
			}
		}
		remainingStatsRules = stillRemainingStats

		stillRemainingSelling := make([]GroupSellingPricingRule, 0, len(remainingSellingRules))
		for _, rule := range remainingSellingRules {
			if ruleOnlyTargetsGroupSet(rule.GroupIDs, sourceCompositeSet) {
				platformSellingRules = append(platformSellingRules, rule)
			} else {
				stillRemainingSelling = append(stillRemainingSelling, rule)
			}
		}
		remainingSellingRules = stillRemainingSelling
	}

	if movedCompositeGroup {
		targetCompositePlatforms := mergeTargetCompositePlatforms(target, platform, groupPlatforms)
		nextTarget.FeaturesConfig[featureKeyCompositePlatforms] = stringSliceToAny(targetCompositePlatforms)
	}

	nextSource.GroupIDs = sourceRemainingGroups
	nextTarget.GroupIDs = appendUniqueInt64s(nextTarget.GroupIDs, movedGroupIDs)

	// 7. 裁剪迁移规则中滞留在源渠道的组合分组 ID，避免目标渠道引用属于源渠道的分组。
	movedStatsRules := make([]AccountStatsPricingRule, 0, len(platformStatsRules))
	for _, rule := range platformStatsRules {
		filteredGroups := filterOutGroupIDs(rule.GroupIDs, retainedCompositeSet)
		if len(filteredGroups) == 0 && len(rule.AccountIDs) == 0 {
			continue
		}
		rule.ID = 0
		rule.ChannelID = nextTarget.ID
		rule.GroupIDs = filteredGroups
		for i := range rule.Pricing {
			rule.Pricing[i].ID = 0
			rule.Pricing[i].ChannelID = 0
			rule.Pricing[i].Platform = platform
			for j := range rule.Pricing[i].Intervals {
				rule.Pricing[i].Intervals[j].ID = 0
				rule.Pricing[i].Intervals[j].PricingID = 0
			}
		}
		movedStatsRules = append(movedStatsRules, rule)
	}
	nextSource.AccountStatsPricingRules = reindexAccountStatsRules(remainingStatsRules, nextSource.ID)
	nextTarget.AccountStatsPricingRules = reindexAccountStatsRules(
		append(slices.Clone(nextTarget.AccountStatsPricingRules), movedStatsRules...),
		nextTarget.ID,
	)

	movedSellingRules := make([]GroupSellingPricingRule, 0, len(platformSellingRules))
	for _, rule := range platformSellingRules {
		filteredGroups := filterOutGroupIDs(rule.GroupIDs, retainedCompositeSet)
		if len(filteredGroups) == 0 {
			continue
		}
		rule.ID = 0
		rule.ChannelID = nextTarget.ID
		rule.GroupIDs = filteredGroups
		for i := range rule.Pricing {
			rule.Pricing[i].ID = 0
			rule.Pricing[i].ChannelID = 0
			rule.Pricing[i].Platform = platform
			for j := range rule.Pricing[i].Intervals {
				rule.Pricing[i].Intervals[j].ID = 0
				rule.Pricing[i].Intervals[j].PricingID = 0
			}
		}
		movedSellingRules = append(movedSellingRules, rule)
	}
	nextSource.GroupSellingPricingRules = reindexGroupSellingRules(remainingSellingRules, nextSource.ID)
	nextTarget.GroupSellingPricingRules = reindexGroupSellingRules(
		append(slices.Clone(nextTarget.GroupSellingPricingRules), movedSellingRules...),
		nextTarget.ID,
	)

	// 8. 防止「仅关联共用组合分组且无任何独立配置」时默默清空原平台标签却未给目标渠道迁入任何内容。
	movedAnything := len(movedGroupIDs) > 0 ||
		len(movedPricing) > 0 ||
		movedMapping ||
		len(movedStatsRules) > 0 ||
		len(movedSellingRules) > 0 ||
		movedFeatureFlag
	if !movedAnything {
		return nil, ErrChannelPlatformMigrationEmpty.WithMetadata(map[string]string{
			"platform": platform,
		})
	}

	// 9. 校验迁移后的源/目标渠道配置合法性
	if err := validateChannelAllConfigs(nextSource); err != nil {
		return nil, err
	}
	if err := validateChannelAllConfigs(nextTarget); err != nil {
		return nil, err
	}

	// 10. 单事务原子持久化：先更新源渠道释放被迁走的分组唯一约束，再更新目标渠道挂载分组与配置。
	if err := s.repo.UpdatePair(ctx, nextSource, nextTarget); err != nil {
		return nil, fmt.Errorf("migrate channel platform: %w", err)
	}

	s.invalidateCache()
	s.invalidateAuthCacheForGroups(ctx, sourceOldGroupIDs, targetOldGroupIDs, nextSource.GroupIDs, nextTarget.GroupIDs)

	updatedSource, err := s.repo.GetByID(ctx, sourceChannelID)
	if err != nil {
		return nil, fmt.Errorf("reload source channel after migration: %w", err)
	}
	updatedTarget, err := s.repo.GetByID(ctx, input.TargetChannelID)
	if err != nil {
		return nil, fmt.Errorf("reload target channel after migration: %w", err)
	}
	updatedSource.normalizeBillingModelSource()
	updatedTarget.normalizeBillingModelSource()

	return &MigrateChannelPlatformResult{
		SourceChannel:             updatedSource,
		TargetChannel:             updatedTarget,
		MovedGroupIDs:             movedGroupIDs,
		RetainedCompositeGroupIDs: retainedCompositeGroupIDs,
	}, nil
}

func validateChannelAllConfigs(ch *Channel) error {
	if err := validateChannelConfig(ch.ModelPricing, ch.ModelMapping); err != nil {
		return err
	}
	if err := validateAccountStatsPricingRules(ch.AccountStatsPricingRules); err != nil {
		return err
	}
	return validateGroupSellingPricingRules(ch.GroupSellingPricingRules)
}

func normalizedChannelPricingPlatform(platform string) string {
	p := strings.ToLower(strings.TrimSpace(platform))
	if p == "" {
		return PlatformAnthropic
	}
	return p
}

func collectAllChannelGroupIDs(channels ...*Channel) []int64 {
	seen := make(map[int64]struct{})
	ids := make([]int64, 0)
	add := func(list []int64) {
		for _, gid := range list {
			if _, ok := seen[gid]; ok {
				continue
			}
			seen[gid] = struct{}{}
			ids = append(ids, gid)
		}
	}
	for _, ch := range channels {
		if ch == nil {
			continue
		}
		add(ch.GroupIDs)
		for _, r := range ch.AccountStatsPricingRules {
			add(r.GroupIDs)
		}
		for _, r := range ch.GroupSellingPricingRules {
			add(r.GroupIDs)
		}
	}
	return ids
}

func parseCompositePlatformsConfig(fc map[string]any) ([]string, bool) {
	if fc == nil {
		return nil, false
	}
	raw, exists := fc[featureKeyCompositePlatforms]
	if !exists || raw == nil {
		return nil, false
	}
	seen := make(map[string]struct{})
	out := make([]string, 0)
	appendValid := func(item string) {
		p := strings.ToLower(strings.TrimSpace(item))
		if p == "" || !domain.IsConcretePlatform(p) {
			return
		}
		if _, ok := seen[p]; ok {
			return
		}
		seen[p] = struct{}{}
		out = append(out, p)
	}
	switch v := raw.(type) {
	case []string:
		for _, item := range v {
			appendValid(item)
		}
		return out, true
	case []any:
		for _, item := range v {
			if s, ok := item.(string); ok {
				appendValid(s)
			}
		}
		return out, true
	default:
		return nil, false
	}
}

func channelHasCompositeGroup(ch *Channel, groupPlatforms map[int64]string) bool {
	for _, gid := range ch.GroupIDs {
		if groupPlatforms[gid] == PlatformComposite {
			return true
		}
	}
	return false
}

func inferExplicitPlatforms(ch *Channel, groupPlatforms map[int64]string) map[string]struct{} {
	platforms := make(map[string]struct{})
	for _, gid := range ch.GroupIDs {
		p := groupPlatforms[gid]
		if p != "" && p != PlatformComposite {
			platforms[p] = struct{}{}
		}
	}
	for _, entry := range ch.ModelPricing {
		platforms[normalizedChannelPricingPlatform(entry.Platform)] = struct{}{}
	}
	for p, mapping := range ch.ModelMapping {
		if len(mapping) > 0 && domain.IsConcretePlatform(p) {
			platforms[p] = struct{}{}
		}
	}
	for _, rule := range ch.AccountStatsPricingRules {
		if p := inferRulePlatform(rule.GroupIDs, rule.Pricing, groupPlatforms); p != "" {
			platforms[p] = struct{}{}
		}
	}
	for _, rule := range ch.GroupSellingPricingRules {
		if p := inferRulePlatform(rule.GroupIDs, rule.Pricing, groupPlatforms); p != "" {
			platforms[p] = struct{}{}
		}
	}
	return platforms
}

func inferFeatureFlagPlatforms(fc map[string]any) map[string]struct{} {
	platforms := make(map[string]struct{})
	if fc == nil {
		return platforms
	}
	if wse, ok := fc[featureKeyWebSearchEmulation].(map[string]any); ok {
		for p, v := range wse {
			if enabled, ok := v.(bool); ok && enabled && domain.IsConcretePlatform(p) {
				platforms[p] = struct{}{}
			}
		}
	}
	if img, ok := fc[featureKeyCodexImageGenerationBridge].(map[string]any); ok {
		for p, v := range img {
			if enabled, ok := v.(bool); ok && enabled && domain.IsConcretePlatform(p) {
				platforms[p] = struct{}{}
			}
		}
	}
	switch v := fc[featureKeyCodexVideoReadBridge].(type) {
	case bool:
		platforms[PlatformOpenAI] = struct{}{}
	case map[string]any:
		for p, item := range v {
			if _, ok := item.(bool); ok && domain.IsConcretePlatform(p) {
				platforms[p] = struct{}{}
			}
		}
	}
	if enabled, ok := fc[featureKeyBedrockCCCompat].(bool); ok && enabled {
		platforms[PlatformAnthropic] = struct{}{}
	}
	return platforms
}

// channelHasPlatform 判断源渠道是否启用了指定平台。
func channelHasPlatform(ch *Channel, platform string, groupPlatforms map[int64]string) bool {
	if _, ok := inferExplicitPlatforms(ch, groupPlatforms)[platform]; ok {
		return true
	}
	hasComposite := channelHasCompositeGroup(ch, groupPlatforms)
	if !hasComposite {
		return false
	}
	if stored, ok := parseCompositePlatformsConfig(ch.FeaturesConfig); ok && len(stored) > 0 {
		return slices.Contains(stored, platform)
	}
	if _, ok := inferFeatureFlagPlatforms(ch.FeaturesConfig)[platform]; ok {
		return true
	}
	// 存量纯组合分组渠道（无任何具体平台配置）：所有具体平台均视为存在于源渠道
	return len(inferExplicitPlatforms(ch, groupPlatforms)) == 0
}

// channelHasPlatformConflict 判断目标渠道是否已配置同一平台（用于冲突拦截）。
func channelHasPlatformConflict(ch *Channel, platform string, groupPlatforms map[int64]string) bool {
	if _, ok := inferExplicitPlatforms(ch, groupPlatforms)[platform]; ok {
		return true
	}
	if channelHasCompositeGroup(ch, groupPlatforms) {
		if stored, ok := parseCompositePlatformsConfig(ch.FeaturesConfig); ok && len(stored) > 0 {
			if slices.Contains(stored, platform) {
				return true
			}
		} else if _, ok := inferFeatureFlagPlatforms(ch.FeaturesConfig)[platform]; ok {
			return true
		}
	}
	return false
}

func inferRulePlatform(groupIDs []int64, pricing []ChannelModelPricing, groupPlatforms map[int64]string) string {
	for _, gid := range groupIDs {
		p := groupPlatforms[gid]
		if p != "" && p != PlatformComposite {
			return p
		}
	}
	if len(pricing) > 0 {
		return normalizedChannelPricingPlatform(pricing[0].Platform)
	}
	return ""
}

func partitionAccountStatsRulesForPlatform(
	rules []AccountStatsPricingRule,
	platform string,
	groupPlatforms map[int64]string,
) (remaining []AccountStatsPricingRule, matched []AccountStatsPricingRule) {
	remaining = make([]AccountStatsPricingRule, 0, len(rules))
	matched = make([]AccountStatsPricingRule, 0)
	for _, rule := range rules {
		if inferRulePlatform(rule.GroupIDs, rule.Pricing, groupPlatforms) == platform {
			matched = append(matched, rule)
		} else {
			remaining = append(remaining, rule)
		}
	}
	return remaining, matched
}

func partitionGroupSellingRulesForPlatform(
	rules []GroupSellingPricingRule,
	platform string,
	groupPlatforms map[int64]string,
) (remaining []GroupSellingPricingRule, matched []GroupSellingPricingRule) {
	remaining = make([]GroupSellingPricingRule, 0, len(rules))
	matched = make([]GroupSellingPricingRule, 0)
	for _, rule := range rules {
		if inferRulePlatform(rule.GroupIDs, rule.Pricing, groupPlatforms) == platform {
			matched = append(matched, rule)
		} else {
			remaining = append(remaining, rule)
		}
	}
	return remaining, matched
}

func migratePlatformFeatureFlags(platform string, sourceFC, targetFC map[string]any) bool {
	moved := false

	// 1. web_search_emulation (map[platform]bool)
	if wse, ok := sourceFC[featureKeyWebSearchEmulation].(map[string]any); ok {
		if raw, exists := wse[platform]; exists {
			if enabled, ok := raw.(bool); ok && enabled {
				targetWSE, ok := targetFC[featureKeyWebSearchEmulation].(map[string]any)
				if !ok || targetWSE == nil {
					targetWSE = make(map[string]any)
					targetFC[featureKeyWebSearchEmulation] = targetWSE
				}
				targetWSE[platform] = true
				moved = true
			}
			delete(wse, platform)
			if len(wse) == 0 {
				delete(sourceFC, featureKeyWebSearchEmulation)
			}
		}
	}

	// 2. codex_image_generation_bridge (OpenAI)
	if platform == PlatformOpenAI {
		if img, ok := sourceFC[featureKeyCodexImageGenerationBridge].(map[string]any); ok {
			if raw, exists := img[PlatformOpenAI]; exists {
				if enabled, ok := raw.(bool); ok && enabled {
					targetImg, ok := targetFC[featureKeyCodexImageGenerationBridge].(map[string]any)
					if !ok || targetImg == nil {
						targetImg = make(map[string]any)
						targetFC[featureKeyCodexImageGenerationBridge] = targetImg
					}
					targetImg[PlatformOpenAI] = true
					moved = true
				}
				delete(img, PlatformOpenAI)
				if len(img) == 0 {
					delete(sourceFC, featureKeyCodexImageGenerationBridge)
				}
			}
		}

		// 3. codex_video_read_bridge (OpenAI: bool shorthand or map[platform]bool)
		switch raw := sourceFC[featureKeyCodexVideoReadBridge].(type) {
		case bool:
			targetVideo, ok := targetFC[featureKeyCodexVideoReadBridge].(map[string]any)
			if !ok || targetVideo == nil {
				targetVideo = make(map[string]any)
				targetFC[featureKeyCodexVideoReadBridge] = targetVideo
			}
			targetVideo[PlatformOpenAI] = raw
			delete(sourceFC, featureKeyCodexVideoReadBridge)
			moved = true
		case map[string]any:
			if item, exists := raw[PlatformOpenAI]; exists {
				if enabled, ok := item.(bool); ok {
					targetVideo, ok := targetFC[featureKeyCodexVideoReadBridge].(map[string]any)
					if !ok || targetVideo == nil {
						targetVideo = make(map[string]any)
						targetFC[featureKeyCodexVideoReadBridge] = targetVideo
					}
					targetVideo[PlatformOpenAI] = enabled
					moved = true
				}
				delete(raw, PlatformOpenAI)
				if len(raw) == 0 {
					delete(sourceFC, featureKeyCodexVideoReadBridge)
				}
			}
		}
	}

	// 4. bedrock_cc_compat (Anthropic channel-level bool)
	if platform == PlatformAnthropic {
		if enabled, ok := sourceFC[featureKeyBedrockCCCompat].(bool); ok && enabled {
			targetFC[featureKeyBedrockCCCompat] = true
			sourceFC[featureKeyBedrockCCCompat] = false
			moved = true
		}
	}

	return moved
}

func detectRemainingSourcePlatforms(
	originalSource *Channel,
	removedPlatform string,
	remainingConcreteGroups []int64,
	remainingPricing []ChannelModelPricing,
	remainingMapping map[string]map[string]string,
	remainingStatsRules []AccountStatsPricingRule,
	remainingSellingRules []GroupSellingPricingRule,
	remainingFC map[string]any,
	groupPlatforms map[int64]string,
	hadCompositeGroup bool,
) []string {
	if !hadCompositeGroup {
		return nil
	}

	// 如果源渠道原本就持久化了 composite_platforms，以它为基础移除当前平台，并合并其他仍在源渠道存在配置的平台（仅当无自有具体分组或原本就在 composite_platforms 中）。
	if stored, ok := parseCompositePlatformsConfig(originalSource.FeaturesConfig); ok && len(stored) > 0 {
		out := make([]string, 0, len(stored))
		for _, p := range stored {
			if p != removedPlatform {
				out = append(out, p)
			}
		}
		return out
	}

	// 存量渠道未保存 composite_platforms：根据源渠道剩余配置反推仍使用组合分组的平台。
	remainingSet := make(map[string]struct{})
	for _, gid := range remainingConcreteGroups {
		if p := groupPlatforms[gid]; p != "" && p != PlatformComposite && p != removedPlatform {
			remainingSet[p] = struct{}{}
		}
	}
	for _, entry := range remainingPricing {
		if p := normalizedChannelPricingPlatform(entry.Platform); p != removedPlatform {
			remainingSet[p] = struct{}{}
		}
	}
	for p, mapping := range remainingMapping {
		if len(mapping) > 0 && p != removedPlatform && domain.IsConcretePlatform(p) {
			remainingSet[p] = struct{}{}
		}
	}
	for _, rule := range remainingStatsRules {
		if p := inferRulePlatform(rule.GroupIDs, rule.Pricing, groupPlatforms); p != "" && p != removedPlatform {
			remainingSet[p] = struct{}{}
		}
	}
	for _, rule := range remainingSellingRules {
		if p := inferRulePlatform(rule.GroupIDs, rule.Pricing, groupPlatforms); p != "" && p != removedPlatform {
			remainingSet[p] = struct{}{}
		}
	}
	for p := range inferFeatureFlagPlatforms(remainingFC) {
		if p != removedPlatform {
			remainingSet[p] = struct{}{}
		}
	}

	if len(remainingSet) == 0 {
		// 存量纯组合分组渠道（原渠道没有任何具体平台配置），迁移其中一个平台后其余平台仍视为保留。
		if len(inferExplicitPlatforms(originalSource, groupPlatforms)) == 0 && len(inferFeatureFlagPlatforms(originalSource.FeaturesConfig)) == 0 {
			for _, spec := range domain.Platforms() {
				if spec.ID != removedPlatform {
					remainingSet[spec.ID] = struct{}{}
				}
			}
		}
	}

	return sortPlatformsByCatalogOrder(remainingSet)
}

func mergeTargetCompositePlatforms(target *Channel, addedPlatform string, groupPlatforms map[int64]string) []string {
	set := make(map[string]struct{})
	if stored, ok := parseCompositePlatformsConfig(target.FeaturesConfig); ok && len(stored) > 0 {
		for _, p := range stored {
			set[p] = struct{}{}
		}
	} else if channelHasCompositeGroup(target, groupPlatforms) {
		for p := range inferExplicitPlatforms(target, groupPlatforms) {
			set[p] = struct{}{}
		}
		for p := range inferFeatureFlagPlatforms(target.FeaturesConfig) {
			set[p] = struct{}{}
		}
	}
	set[addedPlatform] = struct{}{}
	return sortPlatformsByCatalogOrder(set)
}

func stringSliceToAny(values []string) []any {
	out := make([]any, 0, len(values))
	for _, v := range values {
		out = append(out, v)
	}
	return out
}

func appendNonNilPricing(existing, added []ChannelModelPricing) []ChannelModelPricing {
	out := make([]ChannelModelPricing, 0, len(existing)+len(added))
	out = append(out, existing...)
	out = append(out, added...)
	return out
}

func appendUniqueInt64s(existing, added []int64) []int64 {
	seen := make(map[int64]struct{}, len(existing)+len(added))
	out := make([]int64, 0, len(existing)+len(added))
	for _, id := range existing {
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	for _, id := range added {
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return out
}

func filterOutGroupIDs(ids []int64, excluded map[int64]struct{}) []int64 {
	if len(ids) == 0 {
		return []int64{}
	}
	out := make([]int64, 0, len(ids))
	for _, id := range ids {
		if _, skip := excluded[id]; skip {
			continue
		}
		out = append(out, id)
	}
	return out
}

func reindexAccountStatsRules(rules []AccountStatsPricingRule, channelID int64) []AccountStatsPricingRule {
	out := make([]AccountStatsPricingRule, 0, len(rules))
	for i, rule := range rules {
		rule.ChannelID = channelID
		rule.SortOrder = i
		out = append(out, rule)
	}
	return out
}

func ruleOnlyTargetsGroupSet(groupIDs []int64, groupSet map[int64]struct{}) bool {
	if len(groupIDs) == 0 {
		return false
	}
	for _, gid := range groupIDs {
		if _, ok := groupSet[gid]; !ok {
			return false
		}
	}
	return true
}

func reindexGroupSellingRules(rules []GroupSellingPricingRule, channelID int64) []GroupSellingPricingRule {
	out := make([]GroupSellingPricingRule, 0, len(rules))
	for i, rule := range rules {
		rule.ChannelID = channelID
		rule.SortOrder = i
		out = append(out, rule)
	}
	return out
}
