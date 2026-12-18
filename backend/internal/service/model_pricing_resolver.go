package service

import (
	"context"
	"log/slog"
	"maps"
	"math"
	"strings"
)

// PricingSource 定价来源标识
const (
	PricingSourceGroup    = "group"
	PricingSourceChannel  = "channel"
	PricingSourceLiteLLM  = "litellm"
	PricingSourceFallback = "fallback"
)

// ResolvedPricing 统一定价解析结果
type ResolvedPricing struct {
	// Mode 计费模式
	Mode BillingMode

	// Token 模式：基础定价（来自 LiteLLM 或 fallback）
	BasePricing *ModelPricing

	// Token 模式：区间定价列表（如有，覆盖 BasePricing 中的对应字段）
	Intervals []PricingInterval

	// 按次/图片模式：分层定价
	RequestTiers []PricingInterval

	// 按次/图片模式：默认价格（未命中层级时使用）
	DefaultPerRequestPrice float64

	// PriceMultiplier 模型级售价倍率，在最终费用上叠乘；1 表示不调整。
	PriceMultiplier float64

	// GroupSellingApplied 标记本次定价是否命中了渠道级「分组售价」规则。
	// 只有 Channel.GroupSellingPricingRules 视为分组售价；分组自身的
	// Group.ModelPricing 属于分组定价，不计入此标记。
	GroupSellingApplied bool

	// 来源标识
	Source string // "channel", "litellm", "fallback"

	// 是否支持缓存细分
	SupportsCacheBreakdown bool

	// 渠道定价原始配置（用于区间模式下获取 ImageOutputPrice）
	channelPricing *ChannelModelPricing

	longContextPricingEnabled bool
}

// ignoreGroupSellingPricingKey 是 context 中跳过分组售价规则的标记键。
type ignoreGroupSellingPricingKey struct{}

// withIgnoreGroupSellingPricing 返回跳过渠道级分组售价规则的 context。
// 用于重算「基准售价」快照和账号计费统计，使解析结果只受渠道定价/目录价影响。
func withIgnoreGroupSellingPricing(ctx context.Context) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, ignoreGroupSellingPricingKey{}, true)
}

func ignoreGroupSellingPricing(ctx context.Context) bool {
	if ctx == nil {
		return false
	}
	ignored, _ := ctx.Value(ignoreGroupSellingPricingKey{}).(bool)
	return ignored
}

// ModelPricingResolver 统一模型定价解析器。
// 解析链：Group → Channel → LiteLLM → Fallback。
type ModelPricingResolver struct {
	channelService *ChannelService
	billingService *BillingService
}

// NewModelPricingResolver 创建定价解析器实例
func NewModelPricingResolver(channelService *ChannelService, billingService *BillingService) *ModelPricingResolver {
	return &ModelPricingResolver{
		channelService: channelService,
		billingService: billingService,
	}
}

// PricingInput 定价解析输入
type PricingInput struct {
	Model    string
	GroupID  *int64 // nil 表示不检查渠道
	Group    *Group
	Platform string // 可选；为空时从 Group.Platform 或请求上下文推导
}

// Resolve 解析模型定价。
// 1. 获取基础定价（LiteLLM → Fallback）
// 2. 如果指定了 GroupID，查找渠道定价并覆盖
func (r *ModelPricingResolver) Resolve(ctx context.Context, input PricingInput) *ResolvedPricing {
	longContextPricingEnabled := input.Group == nil || input.Group.LongContextPricingEnabled
	platform := strings.TrimSpace(input.Platform)
	if platform == "" && input.Group != nil {
		platform = input.Group.Platform
	}
	if platform == PlatformComposite {
		if resolved, ok := ResolvedTargetPlatformFromContext(ctx); ok {
			platform = resolved
		} else {
			platform = ""
		}
	}
	if platform == "" {
		if resolved, ok := ResolvedTargetPlatformFromContext(ctx); ok {
			platform = resolved
		}
	}
	if platform != "" && platform != PlatformComposite {
		ctx = WithResolvedTargetPlatform(ctx, platform)
	}
	provider := PricingProviderForPlatform(platform)

	if groupPricing := matchGroupModelPricing(input.Group, input.Model); groupPricing != nil {
		// Group token cards only override the first-tier / flat rates.
		// Long-context ladders come from official presets, gated by the checkbox.
		if groupPricing.BillingMode == "" || groupPricing.BillingMode == BillingModeToken {
			stripped := groupPricing.Clone()
			stripped.Intervals = nil
			groupPricing = &stripped
		}
		resolved := r.resolveConfiguredPricing(groupPricing, input.Model, provider, PricingSourceGroup)
		resolved.PriceMultiplier = channelModelPricingRateMultiplier(groupPricing)
		resolved.longContextPricingEnabled = longContextPricingEnabled
		return resolved
	}

	// Check channel-level per-group selling price rules (between Group.ModelPricing and global Channel.ModelPricing).
	if input.GroupID != nil && r.channelService != nil && !ignoreGroupSellingPricing(ctx) {
		rules := r.channelService.GetGroupSellingPricingRules(ctx, *input.GroupID)
		if matched := matchGroupSellingPricingRules(rules, platform, input.Model); matched != nil {
			if matched.card != nil {
				// 逐模型显式定价模式。
				rulePricing := matched.card
				config := rulePricing
				// 只配置倍率、没有配置单价时，以渠道原「模型定价」为基准；
				// 渠道未配置该模型时再回退到官方基础价。
				if base := r.groupSellingRuleBaseCard(ctx, *input.GroupID, input.Model, rulePricing); base != nil {
					config = base
				}
				resolved := r.resolveConfiguredPricing(config, input.Model, provider, PricingSourceChannel)
				resolved.PriceMultiplier = channelModelPricingRateMultiplier(rulePricing)
				resolved.GroupSellingApplied = true
				resolved.longContextPricingEnabled = longContextPricingEnabled
				return resolved
			}
			if matched.rule.RateMultiplier != nil {
				// 一键倍率模式先解析渠道价或目录回退价，再缩放最终实收价。
				baseCh := r.lookupChannelPricingNormalized(ctx, *input.GroupID, input.Model)
				var resolved *ResolvedPricing
				if baseCh != nil {
					resolved = r.resolveConfiguredPricing(baseCh, input.Model, provider, PricingSourceChannel)
				} else {
					basePricing, _ := r.resolveBasePricing(input.Model, provider)
					resolved = &ResolvedPricing{
						Mode:                   BillingModeToken,
						BasePricing:            basePricing,
						Source:                 PricingSourceChannel,
						SupportsCacheBreakdown: basePricing != nil && basePricing.SupportsCacheBreakdown,
					}
				}
				scaleResolvedPricing(resolved, *matched.rule.RateMultiplier)
				resolved.Source = PricingSourceChannel
				resolved.GroupSellingApplied = true
				resolved.longContextPricingEnabled = longContextPricingEnabled
				return resolved
			}
		}
	}

	var chPricing *ChannelModelPricing
	if input.GroupID != nil && r.channelService != nil {
		chPricing = r.lookupChannelPricingNormalized(ctx, *input.GroupID, input.Model)
		if chPricing != nil {
			mode := chPricing.BillingMode
			if mode == "" {
				mode = BillingModeToken
			}
			if mode == BillingModePerRequest || mode == BillingModeImage || mode == BillingModeVideo {
				resolved := &ResolvedPricing{
					Mode:           mode,
					Source:         PricingSourceChannel,
					channelPricing: chPricing,
				}
				resolved.longContextPricingEnabled = longContextPricingEnabled
				r.applyRequestTierOverrides(chPricing, resolved)
				return resolved
			}
		}
	}

	// 1. 获取基础定价
	basePricing, source := r.resolveBasePricing(input.Model, provider)

	resolved := &ResolvedPricing{
		Mode:                   BillingModeToken,
		BasePricing:            basePricing,
		Source:                 source,
		SupportsCacheBreakdown: basePricing != nil && basePricing.SupportsCacheBreakdown,
	}
	resolved.longContextPricingEnabled = longContextPricingEnabled

	// 2. 如果有 GroupID，尝试渠道覆盖
	if chPricing != nil {
		resolved.Source = PricingSourceChannel
		resolved.channelPricing = chPricing
		r.applyTokenOverrides(chPricing, resolved)
	} else if input.GroupID != nil && r.channelService != nil {
		r.applyChannelOverrides(ctx, *input.GroupID, input.Model, resolved)
	}

	return resolved
}

func (r *ModelPricingResolver) resolveConfiguredPricing(config *ChannelModelPricing, model, provider, source string) *ResolvedPricing {
	mode := config.BillingMode
	if mode == "" {
		mode = BillingModeToken
	}
	resolved := &ResolvedPricing{
		Mode:           mode,
		Source:         source,
		channelPricing: config,
	}
	if mode == BillingModePerRequest || mode == BillingModeImage || mode == BillingModeVideo {
		r.applyRequestTierOverrides(config, resolved)
		return resolved
	}
	resolved.BasePricing, _ = r.resolveBasePricing(model, provider)
	resolved.SupportsCacheBreakdown = resolved.BasePricing != nil && resolved.BasePricing.SupportsCacheBreakdown
	r.applyTokenOverrides(config, resolved)
	return resolved
}

// groupSellingRuleBaseCard 为「只配置倍率、未配置模型单价」的分组售价卡查找
// 渠道原「模型定价」作为基准价卡。倍率应作用在原模型定价上，而不是仅回退到
// 官方基础价；按次/图片/视频模式同样以原价卡的按次价（含档位）为基准。
// 渠道未配置该模型、基准价卡本身无价、或计费模式与售价卡不一致时返回 nil，
// 沿用现有目录/兜底价逻辑。
func (r *ModelPricingResolver) groupSellingRuleBaseCard(
	ctx context.Context,
	groupID int64,
	model string,
	rulePricing *ChannelModelPricing,
) *ChannelModelPricing {
	if rulePricing == nil || !channelModelPricingHasValidRateMultiplier(rulePricing) {
		return nil
	}
	if !pricingNeedsFallback(rulePricing) {
		return nil
	}
	ruleMode := rulePricing.BillingMode
	if ruleMode == "" {
		ruleMode = BillingModeToken
	}
	base := r.lookupChannelPricingNormalized(ctx, groupID, model)
	if base == nil || pricingNeedsFallback(base) {
		return nil
	}
	baseMode := base.BillingMode
	if baseMode == "" {
		baseMode = BillingModeToken
	}
	if baseMode != ruleMode {
		return nil
	}
	merged := base.Clone()
	merged.BillingMode = baseMode
	merged.RateMultiplier = nil
	if !rulePricing.TimePricing.IsEmpty() {
		merged.TimePricing = rulePricing.TimePricing
	}
	if rulePricing.FastMultiplier != nil {
		merged.FastMultiplier = rulePricing.FastMultiplier
	}
	if rulePricing.FlexMultiplier != nil {
		merged.FlexMultiplier = rulePricing.FlexMultiplier
	}
	if rulePricing.UltrafastMultiplier != nil {
		merged.UltrafastMultiplier = rulePricing.UltrafastMultiplier
	}
	if len(rulePricing.ReasoningEffortMultipliers) > 0 {
		merged.ReasoningEffortMultipliers = maps.Clone(rulePricing.ReasoningEffortMultipliers)
	}
	return &merged
}

// normalizePricingModelNameForLookup 返回模型名的第二级查价备选：剥掉最后一个
// ":tag" 后缀（如 "deepseek-v4-flash:0731" → "deepseek-v4-flash"）。ok=false 表示
// 没有可用备选（不含 ":"、":" 在首/末位或剥后为空）。
//
// 只作字面名 miss 后的第二级 fallback，调用方必须先完成字面查找；严禁把本函数
// 接入 normalizeChannelPricingModelName 之类的 cache key 归一化——bedrock 的
// canonical key（如 us.anthropic.claude-sonnet-4-5-20250929-v1:0）本身含 ":0"，
// 字面名与剥 tag 名塌缩成同一 cache key 会静默互覆渠道定价。
func normalizePricingModelNameForLookup(model string) (string, bool) {
	trimmed := strings.TrimSpace(model)
	idx := strings.LastIndex(trimmed, ":")
	if idx <= 0 || idx == len(trimmed)-1 {
		return "", false
	}
	return trimmed[:idx], true
}

func matchGroupModelPricing(group *Group, model string) *ChannelModelPricing {
	if group == nil {
		return nil
	}
	if cp := matchGroupModelPricingOnce(group, model); cp != nil {
		return cp
	}
	// 字面名（含 ":tag"）未命中时按剥 tag 名再跑一轮。通配 "prefix*" 本就能
	// 前缀命中带 tag 名，仅 exact 需要补；字面优先，配置名本身带 tag（如
	// bedrock 的 "-v1:0"）时字面即命中，不会走到这里。
	if stripped, ok := normalizePricingModelNameForLookup(model); ok {
		return matchGroupModelPricingOnce(group, stripped)
	}
	return nil
}

func matchGroupModelPricingOnce(group *Group, model string) *ChannelModelPricing {
	model = normalizeChannelPricingModelName(model)
	var wildcard *ChannelModelPricing
	for i := range group.ModelPricing {
		entry := &group.ModelPricing[i]
		for _, pattern := range entry.Models {
			normalized := normalizeChannelPricingModelName(pattern)
			if normalized == model {
				cp := entry.Clone()
				return &cp
			}
			if strings.HasSuffix(normalized, "*") && strings.HasPrefix(model, strings.TrimSuffix(normalized, "*")) && wildcard == nil {
				cp := entry.Clone()
				wildcard = &cp
			}
		}
	}
	return wildcard
}

// resolveBasePricing 从 LiteLLM 或 Fallback 获取基础定价
func (r *ModelPricingResolver) resolveBasePricing(model, provider string) (*ModelPricing, string) {
	var pricing *ModelPricing
	var err error
	if provider != "" {
		pricing, err = r.billingService.GetModelPricingForProvider(model, provider)
	} else {
		pricing, err = r.billingService.GetModelPricing(model)
	}
	if err != nil {
		slog.Debug("failed to get model pricing from LiteLLM, using fallback",
			"model", model, "error", err)
		return nil, PricingSourceFallback
	}
	return pricing, PricingSourceLiteLLM
}

// lookupChannelPricingNormalized 查找渠道定价：先用字面模型名做精确/通配匹配，
// 未命中时用与官方兜底价一致的归一化模型名再查一次。
//
// 官方兜底价对 OpenAI/Codex 族会把 gpt-5.6-luna-high 这类变体名归一化到基名
// （billing_service.go 的 normalizeKnownOpenAICodexModel 分支），而渠道定价此前
// 只认字面名。两者不对称导致：管理员只配基名、请求模型带 effort 后缀时，渠道定价
// 未命中而官方兜底命中，计费候选循环首个成功即返回，渠道定价永远轮不到（issue #5256）。
//
// 字面名优先，保证管理员对具体变体的显式配价不被基名覆盖；非 OpenAI 模型
// normalizeKnownOpenAICodexModel 返回空串，此处天然 no-op。
//
// 重试顺序钉死为：字面 → Codex 归一 → 剥 ":tag"。Codex 归一是官方兜底价已
// 承认的变体名形状，优先级高于剥 tag；剥 tag 只作最后一级（ollama 的
// /v1/models 返回名可带 tag，如 deepseek-v4-flash:0731）。字面命中时绝不剥：
// bedrock canonical key（us.anthropic.…-v1:0）本身含 ":0"，字面第一步即返回。
func (r *ModelPricingResolver) lookupChannelPricingNormalized(ctx context.Context, groupID int64, model string) *ChannelModelPricing {
	if r.channelService == nil {
		return nil
	}
	return lookupNormalizedChannelPricing(model, func(name string) *ChannelModelPricing {
		return r.channelService.GetChannelModelPricing(ctx, groupID, name)
	})
}

func lookupNormalizedChannelPricing(model string, lookup func(string) *ChannelModelPricing) *ChannelModelPricing {
	if pricing := lookup(model); pricing != nil {
		return pricing
	}
	// 第二级：OpenAI/Codex 归一重试（issue #5256，行为不变）。
	normalized := normalizeKnownOpenAICodexModel(model)
	if normalized != "" && !strings.EqualFold(normalized, strings.TrimSpace(model)) {
		if pricing := lookup(normalized); pricing != nil {
			return pricing
		}
	}
	// 第三级：剥 ":tag" 重试（剥后名必与字面名不同，无需再去重）。
	if stripped, ok := normalizePricingModelNameForLookup(model); ok {
		return lookup(stripped)
	}
	return nil
}

// applyChannelOverrides 应用渠道定价覆盖
func (r *ModelPricingResolver) applyChannelOverrides(ctx context.Context, groupID int64, model string, resolved *ResolvedPricing) {
	chPricing := r.lookupChannelPricingNormalized(ctx, groupID, model)
	if chPricing == nil {
		return
	}

	resolved.Source = PricingSourceChannel
	resolved.channelPricing = chPricing
	resolved.Mode = chPricing.BillingMode
	if resolved.Mode == "" {
		resolved.Mode = BillingModeToken
	}

	switch resolved.Mode {
	case BillingModeToken:
		r.applyTokenOverrides(chPricing, resolved)
	case BillingModePerRequest, BillingModeImage, BillingModeVideo:
		r.applyRequestTierOverrides(chPricing, resolved)
	}
}

func channelModelPricingHasTopLevelTokenRate(chPricing *ChannelModelPricing) bool {
	if chPricing == nil {
		return false
	}
	return chPricing.InputPrice != nil ||
		chPricing.OutputPrice != nil ||
		chPricing.CacheWritePrice != nil ||
		chPricing.CacheWrite1hPrice != nil ||
		chPricing.CacheWrite12hPrice != nil ||
		chPricing.CacheReadPrice != nil ||
		chPricing.ImageInputPrice != nil ||
		chPricing.ImageOutputPrice != nil ||
		chPricing.ImageCacheReadPrice != nil ||
		chPricing.AudioInputPrice != nil ||
		chPricing.AudioOutputPrice != nil
}

func intervalHasConcreteTokenRate(iv *PricingInterval) bool {
	if iv == nil {
		return false
	}
	return iv.InputPrice != nil ||
		iv.OutputPrice != nil ||
		iv.CacheWritePrice != nil ||
		iv.CacheWrite1hPrice != nil ||
		iv.CacheWrite12hPrice != nil ||
		iv.CacheReadPrice != nil ||
		iv.ImageInputPrice != nil ||
		iv.ImageOutputPrice != nil ||
		iv.ImageCacheReadPrice != nil ||
		iv.AudioInputPrice != nil ||
		iv.AudioOutputPrice != nil
}

// applyTokenOverrides 应用 token 模式的渠道覆盖
func (r *ModelPricingResolver) applyTokenOverrides(chPricing *ChannelModelPricing, resolved *ResolvedPricing) {
	if chPricing.CacheWrite1hPrice != nil {
		resolved.SupportsCacheBreakdown = true
	}
	for i := range chPricing.Intervals {
		if chPricing.Intervals[i].CacheWrite1hPrice != nil {
			resolved.SupportsCacheBreakdown = true
			break
		}
	}
	resolved.Intervals = filterValidIntervals(chPricing.Intervals)

	if resolved.BasePricing == nil {
		// 基础目录无价且渠道/分组卡片未显式填写任何顶层单价（例如仅配置 "*" 峰谷或推理倍率）时，
		// 保持 BasePricing 为 nil，避免把未定价模型伪装成 $0 已定价条目绕过预检与缺价告警。
		if !channelModelPricingHasTopLevelTokenRate(chPricing) {
			return
		}
		resolved.BasePricing = &ModelPricing{}
	} else {
		// 防止修改 fallbackPrices 中的共享指针
		cloned := *resolved.BasePricing
		resolved.BasePricing = &cloned
	}

	applyChannelTokenPriceOverrides(resolved.BasePricing, chPricing)
	if resolved.SupportsCacheBreakdown {
		resolved.BasePricing.SupportsCacheBreakdown = true
	}
	resolved.BasePricing.FastMultiplier = chPricing.FastMultiplier
	resolved.BasePricing.FlexMultiplier = chPricing.FlexMultiplier
	resolved.BasePricing.UltrafastMultiplierOverride = chPricing.UltrafastMultiplier
	resolved.BasePricing.ReasoningEffortMultipliers = maps.Clone(chPricing.ReasoningEffortMultipliers)
	applyChannelImagePriceOverrides(chPricing, resolved.BasePricing)
}

// applyChannelImagePriceOverrides 应用渠道多模态（图片输入/输出/缓存、音频输入/输出）价，规则与其他 token 字段一致：
//   - 渠道填写了（含 0）：覆盖目录价。显式 0 表示该模态免费，computeTokenBreakdown 不再回退普通文本/缓存价。
//   - 渠道留空（nil）：沿用目录价（LiteLLM 价格表或内置兜底价）。目录也没有独立价时，
//     computeTokenBreakdown 分别回退文本输入/输出/缓存读取价。
func applyChannelImagePriceOverrides(chPricing *ChannelModelPricing, pricing *ModelPricing) {
	if chPricing == nil || pricing == nil {
		return
	}
	if chPricing.ImageOutputPrice != nil {
		pricing.ImageOutputPricePerToken = *chPricing.ImageOutputPrice
		pricing.ImageOutputPriceExplicit = true
	}
	if chPricing.ImageInputPrice != nil {
		pricing.ImageInputPricePerToken = *chPricing.ImageInputPrice
		pricing.ImageInputPriceExplicit = true
	}
	if chPricing.ImageCacheReadPrice != nil {
		pricing.ImageCacheReadPricePerToken = *chPricing.ImageCacheReadPrice
		pricing.ImageCacheReadPriceExplicit = true
	}
	if chPricing.AudioInputPrice != nil {
		pricing.AudioInputPricePerTokenPriority = overrideAudioTierPrice(
			pricing.AudioInputPricePerToken, pricing.AudioInputPricePerTokenPriority,
			pricing.InputPricePerToken, pricing.InputPricePerTokenPriority,
			*chPricing.AudioInputPrice,
		)
		pricing.AudioInputPricePerToken = cloneFloat64Ptr(chPricing.AudioInputPrice)
	}
	if chPricing.AudioOutputPrice != nil {
		pricing.AudioOutputPricePerTokenPriority = overrideAudioTierPrice(
			pricing.AudioOutputPricePerToken, pricing.AudioOutputPricePerTokenPriority,
			pricing.OutputPricePerToken, pricing.OutputPricePerTokenPriority,
			*chPricing.AudioOutputPrice,
		)
		pricing.AudioOutputPricePerToken = cloneFloat64Ptr(chPricing.AudioOutputPrice)
	}
}

func channelModelPricingRateMultiplier(pricing *ChannelModelPricing) float64 {
	if !channelModelPricingHasValidRateMultiplier(pricing) {
		return 1
	}
	return *pricing.RateMultiplier
}

func channelModelPricingHasValidRateMultiplier(pricing *ChannelModelPricing) bool {
	if pricing == nil || pricing.RateMultiplier == nil {
		return false
	}
	multiplier := *pricing.RateMultiplier
	return multiplier > 0 && !math.IsNaN(multiplier) && !math.IsInf(multiplier, 0)
}

// groupModelPricingNeedsFallback 判断分组价卡是否只有模型倍率而没有显式价格。
// Token 价卡可以只配置倍率，计费时以官方/基础价乘倍率；按次/图片价卡仍必须有价格或档位。
func groupModelPricingNeedsFallback(pricing *ChannelModelPricing) bool {
	if pricing == nil {
		return true
	}
	mode := pricing.BillingMode
	if mode == "" {
		mode = BillingModeToken
	}
	if mode == BillingModeToken && channelModelPricingHasValidRateMultiplier(pricing) {
		return false
	}
	return pricingNeedsFallback(pricing)
}

// channelModelPricingWithEffectivePrices 返回价格已包含模型售价倍率的副本。
// 模型广场和定价状态只展示最终单价，避免前端再次乘倍率。
func channelModelPricingWithEffectivePrices(pricing *ChannelModelPricing) *ChannelModelPricing {
	if pricing == nil {
		return nil
	}
	multiplier := channelModelPricingRateMultiplier(pricing)
	if multiplier == 1 {
		if pricing.RateMultiplier == nil {
			return pricing
		}
		effective := pricing.Clone()
		effective.RateMultiplier = nil
		return &effective
	}
	effective := pricing.Clone()
	scaleChannelModelPricingPrices(&effective, multiplier)
	effective.RateMultiplier = nil
	return &effective
}

func scaleChannelModelPricingPrices(pricing *ChannelModelPricing, multiplier float64) {
	if pricing == nil || multiplier == 1 {
		return
	}
	pricing.InputPrice = scaleFloat64Ptr(pricing.InputPrice, multiplier)
	pricing.OutputPrice = scaleFloat64Ptr(pricing.OutputPrice, multiplier)
	pricing.CacheWritePrice = scaleFloat64Ptr(pricing.CacheWritePrice, multiplier)
	pricing.CacheWrite1hPrice = scaleFloat64Ptr(pricing.CacheWrite1hPrice, multiplier)
	pricing.CacheWrite12hPrice = scaleFloat64Ptr(pricing.CacheWrite12hPrice, multiplier)
	pricing.CacheReadPrice = scaleFloat64Ptr(pricing.CacheReadPrice, multiplier)
	pricing.ImageInputPrice = scaleFloat64Ptr(pricing.ImageInputPrice, multiplier)
	pricing.ImageOutputPrice = scaleFloat64Ptr(pricing.ImageOutputPrice, multiplier)
	pricing.ImageCacheReadPrice = scaleFloat64Ptr(pricing.ImageCacheReadPrice, multiplier)
	pricing.AudioInputPrice = scaleFloat64Ptr(pricing.AudioInputPrice, multiplier)
	pricing.AudioOutputPrice = scaleFloat64Ptr(pricing.AudioOutputPrice, multiplier)
	pricing.PerRequestPrice = scaleFloat64Ptr(pricing.PerRequestPrice, multiplier)
	for i := range pricing.Intervals {
		pricing.Intervals[i].InputPrice = scaleFloat64Ptr(pricing.Intervals[i].InputPrice, multiplier)
		pricing.Intervals[i].OutputPrice = scaleFloat64Ptr(pricing.Intervals[i].OutputPrice, multiplier)
		pricing.Intervals[i].CacheWritePrice = scaleFloat64Ptr(pricing.Intervals[i].CacheWritePrice, multiplier)
		pricing.Intervals[i].CacheWrite1hPrice = scaleFloat64Ptr(pricing.Intervals[i].CacheWrite1hPrice, multiplier)
		pricing.Intervals[i].CacheWrite12hPrice = scaleFloat64Ptr(pricing.Intervals[i].CacheWrite12hPrice, multiplier)
		pricing.Intervals[i].CacheReadPrice = scaleFloat64Ptr(pricing.Intervals[i].CacheReadPrice, multiplier)
		pricing.Intervals[i].ImageInputPrice = scaleFloat64Ptr(pricing.Intervals[i].ImageInputPrice, multiplier)
		pricing.Intervals[i].ImageOutputPrice = scaleFloat64Ptr(pricing.Intervals[i].ImageOutputPrice, multiplier)
		pricing.Intervals[i].ImageCacheReadPrice = scaleFloat64Ptr(pricing.Intervals[i].ImageCacheReadPrice, multiplier)
		pricing.Intervals[i].AudioInputPrice = scaleFloat64Ptr(pricing.Intervals[i].AudioInputPrice, multiplier)
		pricing.Intervals[i].AudioOutputPrice = scaleFloat64Ptr(pricing.Intervals[i].AudioOutputPrice, multiplier)
		pricing.Intervals[i].PerRequestPrice = scaleFloat64Ptr(pricing.Intervals[i].PerRequestPrice, multiplier)
	}
}

func scaleFloat64Ptr(price *float64, multiplier float64) *float64 {
	if price == nil {
		return nil
	}
	scaled := *price * multiplier
	return &scaled
}

// scaleChannelModelPricing 返回一个所有价格字段乘以 multiplier 的新 ChannelModelPricing 克隆。
// 用于"一键倍率"模式的分组售价规则：管理员只需填写一个系数即可覆盖该分组的所有价格。
func scaleChannelModelPricing(p *ChannelModelPricing, multiplier float64) ChannelModelPricing {
	scaled := p.Clone()
	scale := func(ptr **float64) {
		if *ptr != nil {
			v := **ptr * multiplier
			*ptr = &v
		}
	}
	scale(&scaled.InputPrice)
	scale(&scaled.OutputPrice)
	scale(&scaled.CacheWritePrice)
	scale(&scaled.CacheWrite1hPrice)
	scale(&scaled.CacheWrite12hPrice)
	scale(&scaled.CacheReadPrice)
	scale(&scaled.ImageInputPrice)
	scale(&scaled.ImageOutputPrice)
	scale(&scaled.ImageCacheReadPrice)
	scale(&scaled.AudioInputPrice)
	scale(&scaled.AudioOutputPrice)
	scale(&scaled.PerRequestPrice)
	for i := range scaled.Intervals {
		iv := &scaled.Intervals[i]
		scale(&iv.InputPrice)
		scale(&iv.OutputPrice)
		scale(&iv.CacheWritePrice)
		scale(&iv.CacheWrite1hPrice)
		scale(&iv.CacheWrite12hPrice)
		scale(&iv.CacheReadPrice)
		scale(&iv.ImageInputPrice)
		scale(&iv.ImageOutputPrice)
		scale(&iv.ImageCacheReadPrice)
		scale(&iv.AudioInputPrice)
		scale(&iv.AudioOutputPrice)
		scale(&iv.PerRequestPrice)
	}
	return scaled
}

func scaleResolvedPricing(resolved *ResolvedPricing, multiplier float64) {
	if resolved == nil {
		return
	}
	if resolved.BasePricing != nil {
		pricing := *resolved.BasePricing
		pricing.InputPricePerToken *= multiplier
		pricing.InputPricePerTokenPriority *= multiplier
		pricing.ImageInputPricePerToken *= multiplier
		pricing.ImageCacheReadPricePerToken *= multiplier
		pricing.OutputPricePerToken *= multiplier
		pricing.OutputPricePerTokenPriority *= multiplier
		pricing.CacheCreationPricePerToken *= multiplier
		pricing.CacheCreationPricePerTokenPriority *= multiplier
		pricing.CacheReadPricePerToken *= multiplier
		pricing.CacheReadPricePerTokenPriority *= multiplier
		pricing.CacheCreation5mPrice *= multiplier
		pricing.CacheCreation1hPrice *= multiplier
		pricing.ImageOutputPricePerToken *= multiplier
		pricing.CacheCreation12hPricePerToken = scaleFloat64Ptr(pricing.CacheCreation12hPricePerToken, multiplier)
		pricing.AudioInputPricePerToken = scaleFloat64Ptr(pricing.AudioInputPricePerToken, multiplier)
		pricing.AudioInputPricePerTokenPriority = scaleFloat64Ptr(pricing.AudioInputPricePerTokenPriority, multiplier)
		pricing.AudioOutputPricePerToken = scaleFloat64Ptr(pricing.AudioOutputPricePerToken, multiplier)
		pricing.AudioOutputPricePerTokenPriority = scaleFloat64Ptr(pricing.AudioOutputPricePerTokenPriority, multiplier)
		pricing.AudioCacheReadPricePerToken = scaleFloat64Ptr(pricing.AudioCacheReadPricePerToken, multiplier)
		pricing.AudioCacheReadPricePerTokenPriority = scaleFloat64Ptr(pricing.AudioCacheReadPricePerTokenPriority, multiplier)
		resolved.BasePricing = &pricing
	}
	if resolved.Intervals != nil {
		resolved.Intervals = scaleChannelModelPricing(&ChannelModelPricing{Intervals: resolved.Intervals}, multiplier).Intervals
	}
	if resolved.RequestTiers != nil {
		resolved.RequestTiers = scaleChannelModelPricing(&ChannelModelPricing{Intervals: resolved.RequestTiers}, multiplier).Intervals
	}
	resolved.DefaultPerRequestPrice *= multiplier
	if resolved.channelPricing != nil {
		scaled := scaleChannelModelPricing(resolved.channelPricing, multiplier)
		resolved.channelPricing = &scaled
	}
}

// groupSellingPricingMatch 表示在分组的售价规则列表中命中的规则及其逐模型价卡（一键倍率模式时 card 为 nil）。
type groupSellingPricingMatch struct {
	rule *GroupSellingPricingRule
	card *ChannelModelPricing
}

// matchGroupSellingPricingRules 在同一分组的多条售价规则中按平台与模型查找命中项。
// 优先级：精确模型匹配 > 通配模型匹配 > 规则级一键倍率；同级按配置顺序先匹配先使用。
// Composite 分组在多个平台面板分别配置逐模型规则时，按具体平台隔离，互不吞没。
func matchGroupSellingPricingRules(rules []*GroupSellingPricingRule, platform, model string) *groupSellingPricingMatch {
	var fallbackWildcard *groupSellingPricingMatch
	var fallbackRuleMultiplier *groupSellingPricingMatch
	for _, rule := range rules {
		if rule == nil {
			continue
		}
		if rule.RateMultiplier != nil {
			if fallbackRuleMultiplier == nil {
				fallbackRuleMultiplier = &groupSellingPricingMatch{rule: rule}
			}
			continue
		}
		if len(rule.Pricing) == 0 {
			continue
		}
		card, exact := lookupNormalizedChannelPricingWithExact(model, func(name string) (*ChannelModelPricing, bool) {
			return findMatchingChannelModelPricingForPlatform(rule.Pricing, platform, name)
		})
		if card == nil {
			continue
		}
		if exact {
			return &groupSellingPricingMatch{rule: rule, card: card}
		}
		if fallbackWildcard == nil {
			fallbackWildcard = &groupSellingPricingMatch{rule: rule, card: card}
		}
	}
	if fallbackWildcard != nil {
		return fallbackWildcard
	}
	return fallbackRuleMultiplier
}

func lookupNormalizedChannelPricingWithExact(model string, lookup func(string) (*ChannelModelPricing, bool)) (*ChannelModelPricing, bool) {
	if pricing, exact := lookup(model); pricing != nil {
		return pricing, exact
	}
	normalized := normalizeKnownOpenAICodexModel(model)
	if normalized != "" && !strings.EqualFold(normalized, strings.TrimSpace(model)) {
		if pricing, exact := lookup(normalized); pricing != nil {
			return pricing, exact
		}
	}
	if stripped, ok := normalizePricingModelNameForLookup(model); ok {
		return lookup(stripped)
	}
	return nil, false
}

func channelModelPricingMatchesPlatform(entryPlatform, targetPlatform string) bool {
	ep := strings.TrimSpace(entryPlatform)
	tp := strings.TrimSpace(targetPlatform)
	if ep == "" || tp == "" || ep == PlatformComposite || tp == PlatformComposite {
		return true
	}
	return strings.EqualFold(ep, tp)
}

func findMatchingChannelModelPricingForPlatform(pricing []ChannelModelPricing, targetPlatform, model string) (*ChannelModelPricing, bool) {
	modelLower := strings.ToLower(strings.TrimSpace(model))
	var wildcard *ChannelModelPricing
	for i := range pricing {
		p := &pricing[i]
		if !channelModelPricingMatchesPlatform(p.Platform, targetPlatform) {
			continue
		}
		for _, m := range p.Models {
			mLower := strings.ToLower(strings.TrimSpace(m))
			if mLower == modelLower {
				cp := p.Clone()
				return &cp, true
			}
			if strings.HasSuffix(mLower, "*") && strings.HasPrefix(modelLower, strings.TrimSuffix(mLower, "*")) && wildcard == nil {
				cp := p.Clone()
				wildcard = &cp
			}
		}
	}
	return wildcard, false
}

// findMatchingChannelModelPricing 在 pricing 切片中查找包含 modelLower 的条目（大小写不敏感精确匹配，支持通配符）。
// 语义与 channelCache 中的 pricingByGroupModel 一致。
func findMatchingChannelModelPricing(pricing []ChannelModelPricing, model string) *ChannelModelPricing {
	matched, _ := findMatchingChannelModelPricingForPlatform(pricing, "", model)
	return matched
}

func overrideAudioTierPrice(
	baseAudio, baseAudioTier *float64,
	baseText, baseTextTier float64,
	channelAudio float64,
) *float64 {
	if baseAudio != nil && *baseAudio > 0 && baseAudioTier != nil && *baseAudioTier > 0 {
		p := channelAudio * (*baseAudioTier / *baseAudio)
		return &p
	}
	if baseText > 0 && baseTextTier > 0 {
		p := channelAudio * (baseTextTier / baseText)
		return &p
	}
	return nil
}

// applyRequestTierOverrides 应用按次/图片模式的渠道覆盖
func (r *ModelPricingResolver) applyRequestTierOverrides(chPricing *ChannelModelPricing, resolved *ResolvedPricing) {
	resolved.RequestTiers = filterValidIntervals(chPricing.Intervals)
	if chPricing.PerRequestPrice != nil {
		resolved.DefaultPerRequestPrice = *chPricing.PerRequestPrice
	}
}

// filterValidIntervals 过滤掉所有价格字段都为空的无效 interval。
// 前端可能创建了只有 min/max 但无价格的空 interval。
func filterValidIntervals(intervals []PricingInterval) []PricingInterval {
	var valid []PricingInterval
	for _, iv := range intervals {
		if iv.InputPrice != nil || iv.OutputPrice != nil ||
			iv.CacheWritePrice != nil || iv.CacheWrite1hPrice != nil || iv.CacheWrite12hPrice != nil || iv.CacheReadPrice != nil ||
			iv.ImageInputPrice != nil || iv.ImageOutputPrice != nil || iv.ImageCacheReadPrice != nil ||
			iv.AudioInputPrice != nil || iv.AudioOutputPrice != nil ||
			iv.PerRequestPrice != nil || iv.InputMultiplier != nil ||
			iv.OutputMultiplier != nil || iv.CacheWriteMultiplier != nil ||
			iv.CacheReadMultiplier != nil {
			valid = append(valid, iv)
		}
	}
	return valid
}

// GetIntervalPricing 根据 context token 数获取区间定价。
// 如果有区间列表，找到匹配区间并构造 ModelPricing；否则直接返回 BasePricing。
func (r *ModelPricingResolver) GetIntervalPricing(resolved *ResolvedPricing, totalContextTokens int) *ModelPricing {
	if len(resolved.Intervals) == 0 {
		return resolved.BasePricing
	}

	iv := FindMatchingInterval(resolved.Intervals, totalContextTokens)
	if iv == nil {
		return resolved.BasePricing
	}
	if resolved.BasePricing == nil && !intervalHasConcreteTokenRate(iv) {
		return nil
	}

	pricing := intervalToModelPricing(iv, resolved.BasePricing, resolved.channelPricing)
	if resolved.BasePricing == nil && resolved.channelPricing != nil {
		pricing.FastMultiplier = resolved.channelPricing.FastMultiplier
		pricing.FlexMultiplier = resolved.channelPricing.FlexMultiplier
		pricing.UltrafastMultiplierOverride = resolved.channelPricing.UltrafastMultiplier
		pricing.ReasoningEffortMultipliers = maps.Clone(resolved.channelPricing.ReasoningEffortMultipliers)
	}
	// BasePricing 为 nil（仅配置区间）时拷贝不到该标志，从 resolved 回填，
	// 保证 computeCacheCreationCost 的 5m/1h 分档判断不被区间路径吞掉。
	pricing.SupportsCacheBreakdown = resolved.SupportsCacheBreakdown
	return pricing
}

// intervalToModelPricing 将区间定价转换为 ModelPricing
func intervalToModelPricing(iv *PricingInterval, base *ModelPricing, chPricing *ChannelModelPricing) *ModelPricing {
	pricing := &ModelPricing{}
	if base != nil {
		*pricing = *base
	}
	// First apply channel/catalog multimodal prices. Interval multipliers scale
	// them, then interval absolute prices take precedence below.
	applyChannelImagePriceOverrides(chPricing, pricing)
	applyMultiplier := func(value float64, multiplier *float64) float64 {
		if multiplier == nil {
			return value
		}
		return value * *multiplier
	}
	if iv.InputPrice != nil {
		pricing.InputPricePerTokenPriority = channelTierOverridePrice(pricing.InputPricePerToken, pricing.InputPricePerTokenPriority, *iv.InputPrice)
		pricing.InputPricePerToken = *iv.InputPrice
		if chPricing == nil || chPricing.AudioInputPrice == nil {
			pricing.AudioInputPricePerToken = nil
			pricing.AudioInputPricePerTokenPriority = nil
		}
	} else if iv.InputMultiplier != nil {
		pricing.InputPricePerToken = applyMultiplier(pricing.InputPricePerToken, iv.InputMultiplier)
		pricing.InputPricePerTokenPriority = applyMultiplier(pricing.InputPricePerTokenPriority, iv.InputMultiplier)
		pricing.AudioInputPricePerToken = scaleFloat64Ptr(pricing.AudioInputPricePerToken, *iv.InputMultiplier)
		pricing.AudioInputPricePerTokenPriority = scaleFloat64Ptr(pricing.AudioInputPricePerTokenPriority, *iv.InputMultiplier)
		if pricing.ImageInputPricePerToken > 0 {
			pricing.ImageInputPricePerToken = applyMultiplier(pricing.ImageInputPricePerToken, iv.InputMultiplier)
		}
	}
	if iv.OutputPrice != nil {
		pricing.OutputPricePerTokenPriority = channelTierOverridePrice(pricing.OutputPricePerToken, pricing.OutputPricePerTokenPriority, *iv.OutputPrice)
		pricing.OutputPricePerToken = *iv.OutputPrice
		if chPricing == nil || chPricing.AudioOutputPrice == nil {
			pricing.AudioOutputPricePerToken = nil
			pricing.AudioOutputPricePerTokenPriority = nil
		}
	} else if iv.OutputMultiplier != nil {
		pricing.OutputPricePerToken = applyMultiplier(pricing.OutputPricePerToken, iv.OutputMultiplier)
		pricing.OutputPricePerTokenPriority = applyMultiplier(pricing.OutputPricePerTokenPriority, iv.OutputMultiplier)
		pricing.AudioOutputPricePerToken = scaleFloat64Ptr(pricing.AudioOutputPricePerToken, *iv.OutputMultiplier)
		pricing.AudioOutputPricePerTokenPriority = scaleFloat64Ptr(pricing.AudioOutputPricePerTokenPriority, *iv.OutputMultiplier)
		if pricing.ImageOutputPricePerToken > 0 {
			pricing.ImageOutputPricePerToken = applyMultiplier(pricing.ImageOutputPricePerToken, iv.OutputMultiplier)
		}
	}
	if iv.CacheWritePrice != nil {
		pricing.CacheCreationPricePerTokenPriority = channelTierOverridePrice(pricing.CacheCreationPricePerToken, pricing.CacheCreationPricePerTokenPriority, *iv.CacheWritePrice)
		pricing.CacheCreationPricePerToken = *iv.CacheWritePrice
		pricing.CacheCreationPriceExplicit = true
		pricing.CacheCreation5mPrice = *iv.CacheWritePrice
		if iv.CacheWrite1hPrice == nil {
			pricing.CacheCreation1hPrice = *iv.CacheWritePrice
		}
	} else if iv.CacheWriteMultiplier != nil {
		pricing.CacheCreationPricePerToken = applyMultiplier(pricing.CacheCreationPricePerToken, iv.CacheWriteMultiplier)
		pricing.CacheCreationPricePerTokenPriority = applyMultiplier(pricing.CacheCreationPricePerTokenPriority, iv.CacheWriteMultiplier)
		pricing.CacheCreation5mPrice = applyMultiplier(pricing.CacheCreation5mPrice, iv.CacheWriteMultiplier)
		pricing.CacheCreation1hPrice = applyMultiplier(pricing.CacheCreation1hPrice, iv.CacheWriteMultiplier)
		if pricing.CacheCreation12hPricePerToken != nil {
			price := applyMultiplier(*pricing.CacheCreation12hPricePerToken, iv.CacheWriteMultiplier)
			pricing.CacheCreation12hPricePerToken = &price
		}
	}
	if iv.CacheWrite12hPrice != nil {
		pricing.CacheCreation12hPricePerToken = iv.CacheWrite12hPrice
	} else if iv.CacheWritePrice != nil {
		pricing.CacheCreation12hPricePerToken = nil
	}
	if iv.CacheWrite1hPrice != nil {
		pricing.CacheCreation1hPrice = *iv.CacheWrite1hPrice
		pricing.SupportsCacheBreakdown = true
	}
	if iv.CacheReadPrice != nil {
		pricing.CacheReadPricePerTokenPriority = channelTierOverridePrice(pricing.CacheReadPricePerToken, pricing.CacheReadPricePerTokenPriority, *iv.CacheReadPrice)
		pricing.CacheReadPricePerToken = *iv.CacheReadPrice
		pricing.AudioCacheReadPricePerToken = nil
		pricing.AudioCacheReadPricePerTokenPriority = nil
	} else if iv.CacheReadMultiplier != nil {
		pricing.CacheReadPricePerToken = applyMultiplier(pricing.CacheReadPricePerToken, iv.CacheReadMultiplier)
		pricing.CacheReadPricePerTokenPriority = applyMultiplier(pricing.CacheReadPricePerTokenPriority, iv.CacheReadMultiplier)
		pricing.AudioCacheReadPricePerToken = scaleFloat64Ptr(pricing.AudioCacheReadPricePerToken, *iv.CacheReadMultiplier)
		pricing.AudioCacheReadPricePerTokenPriority = scaleFloat64Ptr(pricing.AudioCacheReadPricePerTokenPriority, *iv.CacheReadMultiplier)
		if pricing.ImageCacheReadPricePerToken > 0 {
			pricing.ImageCacheReadPricePerToken = applyMultiplier(pricing.ImageCacheReadPricePerToken, iv.CacheReadMultiplier)
		}
	}
	if iv.ImageInputPrice != nil {
		pricing.ImageInputPricePerToken = *iv.ImageInputPrice
		pricing.ImageInputPriceExplicit = true
	}
	if iv.ImageOutputPrice != nil {
		pricing.ImageOutputPricePerToken = *iv.ImageOutputPrice
		pricing.ImageOutputPriceExplicit = true
	}
	if iv.ImageCacheReadPrice != nil {
		pricing.ImageCacheReadPricePerToken = *iv.ImageCacheReadPrice
		pricing.ImageCacheReadPriceExplicit = true
	}
	if iv.AudioInputPrice != nil {
		priority := overrideAudioTierPrice(
			pricing.AudioInputPricePerToken, pricing.AudioInputPricePerTokenPriority,
			pricing.InputPricePerToken, pricing.InputPricePerTokenPriority,
			*iv.AudioInputPrice,
		)
		pricing.AudioInputPricePerToken = cloneFloat64Ptr(iv.AudioInputPrice)
		pricing.AudioInputPricePerTokenPriority = priority
	}
	if iv.AudioOutputPrice != nil {
		priority := overrideAudioTierPrice(
			pricing.AudioOutputPricePerToken, pricing.AudioOutputPricePerTokenPriority,
			pricing.OutputPricePerToken, pricing.OutputPricePerTokenPriority,
			*iv.AudioOutputPrice,
		)
		pricing.AudioOutputPricePerToken = cloneFloat64Ptr(iv.AudioOutputPrice)
		pricing.AudioOutputPricePerTokenPriority = priority
	}
	return pricing
}

// GetRequestTierPrice 根据层级标签获取按次价格
func (r *ModelPricingResolver) GetRequestTierPrice(resolved *ResolvedPricing, tierLabel string) float64 {
	for _, tier := range resolved.RequestTiers {
		if tier.TierLabel == tierLabel && tier.PerRequestPrice != nil {
			return *tier.PerRequestPrice
		}
	}
	return 0
}

// GetRequestTierPriceByContext 根据 context token 数获取按次价格
func (r *ModelPricingResolver) GetRequestTierPriceByContext(resolved *ResolvedPricing, totalContextTokens int) float64 {
	iv := FindMatchingInterval(resolved.RequestTiers, totalContextTokens)
	if iv != nil && iv.PerRequestPrice != nil {
		return *iv.PerRequestPrice
	}
	return 0
}
