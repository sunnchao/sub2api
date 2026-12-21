package service

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/internal/pkg/claude"
	"github.com/Wei-Shaw/sub2api/internal/pkg/timezone"
)

// PlazaOfficialPricing 模型广场展示用的官方参考价（USD per token），与计费同源：
// LiteLLM → 内置兜底价卡 → 模型策略。字段为 nil 表示该项缺失（0 视为未配置）。
type PlazaOfficialPricing struct {
	InputPrice          *float64
	OutputPrice         *float64
	CacheWritePrice     *float64 // 5m 缓存写入（= LiteLLM cache_creation）
	CacheWrite1hPrice   *float64 // 1h 缓存写入，仅计费会区分 5m/1h 时给出
	CacheWrite12hPrice  *float64 // OpenAI 12h cache-write price
	CacheReadPrice      *float64
	ImageInputPrice     *float64
	ImageOutputPrice    *float64
	ImageCacheReadPrice *float64
	// Intervals 官方长上下文阶梯（多档时给出），不受分组开关影响。
	Intervals []PricingInterval
}

// PlazaModel 模型广场中单个模型条目：按实收口径合成的展示定价 + 官方参考价。
type PlazaModel struct {
	Name     string
	Platform string
	Pricing  *ChannelModelPricing
	// BasePricing 分组售价规则生效前的原模型单价（仅倍率模式返回），
	// 供广场在实付价旁展示划线的原基准单价。
	BasePricing *ChannelModelPricing
	// GroupSellingPricing 命中的分组售价规则；nil 表示该模型未命中规则。
	GroupSellingPricing *PlazaGroupSellingPricing
	OfficialPricing     *PlazaOfficialPricing
	// LongContextBasis 多档时的计价基准（整单 / 仅超出部分），单档为空。
	LongContextBasis ContextPricingBasis
	// TimePricing 计费会生效的每日分时与日期阶段倍率。
	TimePricing *TimePricingSchedule
}

// PlazaGroupSellingPricing 广场展示用的分组售价规则元数据。
// Scope=rule 表示规则级一键倍率，Scope=model 表示逐模型定价卡；
// Mode=multiplier 时 RateMultiplier 为实际叠乘倍率，Mode=pricing 时单价直接取规则价。
type PlazaGroupSellingPricing struct {
	RuleName       string
	Scope          string
	Mode           string
	RateMultiplier float64
}

// PlazaGroup 模型广场中以分组为顶层的条目。
//
// 与 AvailableGroupRef 相比多了 Description 与 Models；Models 来自该分组关联渠道的
// 支持模型（普通分组按分组平台隔离，Composite 分组展开关联渠道已配置的
// 具体平台），与「可用渠道」页口径一致。
type PlazaGroup struct {
	ID                 int64
	Name               string
	Description        string
	I18n               GroupI18n
	Platform           string
	SubscriptionType   string
	RateMultiplier     float64
	PeakRateEnabled    bool
	PeakStart          string
	PeakEnd            string
	PeakRateMultiplier float64
	IsExclusive        bool
	ShowInModelPlaza   bool
	// 图片按次实付倍率：ImageRateIndependent 为 true 时，图片计费模型的实付
	// = 档位价 × ImageRateMultiplier，不乘分组/用户专属倍率（与计费口径一致）。
	ImageRateIndependent bool
	ImageRateMultiplier  float64
	// 视频独立倍率与图片独立倍率分别配置，开启时覆盖分组/用户专属倍率。
	VideoRateIndependent bool
	VideoRateMultiplier  float64
	// LongContextPricingEnabled 分组是否按上下文长度应用阶梯价；关闭时模型展示的是最低档。
	LongContextPricingEnabled bool
	Models                    []PlazaModel
}

// ModelPlazaService 聚合模型广场数据。
//
// 模型枚举来自渠道配置，并按分组的实际访问权限收敛（分组模型白名单 + 分组内活跃
// 可调度账号实际支持的平台与模型）；token 模型的展示单价与阶梯由 BillingService 的阶梯表查询给出
// （与扣费走同一条解析链与计费函数），图片/按次模型沿用渠道/分组档位价。
type ModelPlazaService struct {
	channelRepo        ChannelRepository
	groupRepo          GroupRepository
	accountRepo        AccountRepository
	compositeRouteRepo CompositeModelRouteRepository
	pricingService     *PricingService
	billingService     *BillingService
	resolver           *ModelPricingResolver
}

// NewModelPlazaService 创建模型广场服务。
func NewModelPlazaService(
	channelRepo ChannelRepository,
	groupRepo GroupRepository,
	accountRepo AccountRepository,
	compositeRouteRepo CompositeModelRouteRepository,
	pricingService *PricingService,
	billingService *BillingService,
	resolver *ModelPricingResolver,
) *ModelPlazaService {
	return &ModelPlazaService{
		channelRepo:        channelRepo,
		groupRepo:          groupRepo,
		accountRepo:        accountRepo,
		compositeRouteRepo: compositeRouteRepo,
		pricingService:     pricingService,
		billingService:     billingService,
		resolver:           resolver,
	}
}

// ResolveCompositeGroupPlatforms 按模型广场同口径计算每个组合分组实际覆盖的
// 具体上游平台集合（按 domain.Platforms() 目录顺序）。仅针对传入分组中的
// Platform == PlatformComposite 分组执行；无组合分组时零数据库查询直接返回。
func (s *ModelPlazaService) ResolveCompositeGroupPlatforms(
	ctx context.Context,
	groups []Group,
) (map[int64][]string, error) {
	if s == nil || len(groups) == 0 {
		return nil, nil
	}

	groupEnt := make(map[int64]*Group)
	order := make([]int64, 0)
	for i := range groups {
		g := &groups[i]
		if g.ID <= 0 || !g.IsActive() || g.Platform != PlatformComposite {
			continue
		}
		if _, exists := groupEnt[g.ID]; exists {
			continue
		}
		groupEnt[g.ID] = g
		order = append(order, g.ID)
	}
	if len(order) == 0 {
		return nil, nil
	}

	var channels []Channel
	if s.channelRepo != nil {
		var err error
		channels, err = s.channelRepo.ListAll(ctx)
		if err != nil {
			return nil, fmt.Errorf("list channels: %w", err)
		}
		sort.SliceStable(channels, func(i, j int) bool {
			return strings.ToLower(channels[i].Name) < strings.ToLower(channels[j].Name)
		})
	}

	activeChannelsByGroup := make(map[int64][]*Channel, len(order))
	hasInactiveChannel := make(map[int64]bool, len(order))
	pricingByChannel := newEmptyChannelCache()
	for i := range channels {
		ch := &channels[i]
		matchedComposite := false
		for _, gid := range ch.GroupIDs {
			if _, ok := groupEnt[gid]; !ok {
				continue
			}
			matchedComposite = true
			if ch.Status == StatusActive {
				activeChannelsByGroup[gid] = append(activeChannelsByGroup[gid], ch)
			} else {
				hasInactiveChannel[gid] = true
			}
		}
		if matchedComposite && ch.IsActive() && ch.RestrictModels {
			ch.normalizeBillingModelSource()
			expandPricingToCache(pricingByChannel, ch, ch.ID, PlatformComposite)
		}
	}

	eligibleGroups := make(map[int64]*Group, len(order))
	for _, gid := range order {
		// 与 ListGroups 一致：仅绑定到已停用渠道、且无活跃渠道的分组整体隐藏。
		if len(activeChannelsByGroup[gid]) == 0 && hasInactiveChannel[gid] {
			continue
		}
		eligibleGroups[gid] = groupEnt[gid]
	}
	if len(eligibleGroups) == 0 {
		return nil, nil
	}

	accountsByGroup, err := s.loadGroupAvailabilityAccounts(ctx, eligibleGroups)
	if err != nil {
		return nil, err
	}
	compositeRoutesByGroup, err := s.loadCompositeRoutesByGroup(ctx, order, eligibleGroups, accountsByGroup)
	if err != nil {
		return nil, err
	}

	platformsByGroup := make(map[int64]map[string]struct{}, len(eligibleGroups))
	recordPlatform := func(gid int64, platform string) {
		if !isConcreteRequestPlatform(platform) {
			return
		}
		set := platformsByGroup[gid]
		if set == nil {
			set = make(map[string]struct{})
			platformsByGroup[gid] = set
		}
		set[platform] = struct{}{}
	}

	for i := range channels {
		ch := &channels[i]
		if !ch.IsActive() {
			continue
		}
		supported := ch.SupportedModels()
		for _, gid := range ch.GroupIDs {
			g, ok := eligibleGroups[gid]
			if !ok {
				continue
			}
			for j := range supported {
				m := supported[j]
				if !isConcreteRequestPlatform(m.Platform) {
					continue
				}
				if _, seen := platformsByGroup[gid][m.Platform]; seen {
					continue
				}
				if !isModelAccessibleForGroup(g, ch, m, accountsByGroup[gid], compositeRoutesByGroup[gid]) {
					continue
				}
				model := PlazaModel{Name: m.Name, Platform: m.Platform}
				if !plazaModelPassesChannelRestrictions(
					g, model, activeChannelsByGroup[gid], accountsByGroup[gid], compositeRoutesByGroup[gid], pricingByChannel,
				) {
					continue
				}
				recordPlatform(gid, m.Platform)
			}
		}
	}

	for _, gid := range order {
		g, ok := eligibleGroups[gid]
		if !ok || plazaGroupRestrictedByChannel(activeChannelsByGroup[gid]) {
			continue
		}
		supplemented := collectGroupAndAccountDeclaredModels(
			g,
			activeChannelsByGroup[gid],
			accountsByGroup[gid],
			compositeRoutesByGroup[gid],
		)
		for j := range supplemented {
			if _, seen := platformsByGroup[gid][supplemented[j].Platform]; seen {
				continue
			}
			recordPlatform(gid, supplemented[j].Platform)
		}
	}

	if len(platformsByGroup) == 0 {
		return nil, nil
	}
	out := make(map[int64][]string, len(platformsByGroup))
	for _, gid := range order {
		sorted := sortPlatformsByCatalogOrder(platformsByGroup[gid])
		if len(sorted) > 0 {
			out[gid] = sorted
		}
	}
	return out, nil
}

func sortPlatformsByCatalogOrder(set map[string]struct{}) []string {
	if len(set) == 0 {
		return nil
	}
	specs := domain.Platforms()
	order := make(map[string]int, len(specs))
	for i, spec := range specs {
		order[spec.ID] = i
	}
	out := make([]string, 0, len(set))
	for p := range set {
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool {
		oi, oki := order[out[i]]
		oj, okj := order[out[j]]
		switch {
		case oki && okj:
			return oi < oj
		case oki:
			return true
		case okj:
			return false
		default:
			return out[i] < out[j]
		}
	})
	return out
}

// ListGroups 返回模型广场数据：每个活跃分组附带其有权限访问的可用模型与定价。
//
// 模型枚举在渠道配置（Active 渠道、SupportedModels ∪ 全局定价回落、平台隔离）基础上，
// 按分组权限收敛：
//   - 若分组启用了模型白名单（ModelAllowlist），仅保留命中白名单的模型；
//   - 仅保留至少一个分组内活跃且持久可调度的账号已配置并支持的平台与模型
//     （Composite 分组结合显式路由与实际账号平台；anthropic/gemini 兼容混合调度 Antigravity）；
//   - 渠道按 lower(name) 排序后遍历，保证同名模型去重结果确定；
//   - 同分组同名模型保留首个显示名称，定价取首个匹配的活跃渠道并应用分组覆盖；
//   - token 模型的单价与阶梯按实收口径合成（见 ResolveContextPricingSchedule），
//     图片计费模型的档位价按实收口径合成（见 plazaImageDisplayPricing）；
//   - 每个模型附带官方参考价（查不到为 nil）；
//   - 只返回 Models 非空的分组；分组按 RateMultiplier 升序（同倍率按名称），
//     组内模型按名称排序。
//
// 可见性过滤（专属分组）不在此层做，由 handler 按登录态裁剪。
func (s *ModelPlazaService) ListGroups(ctx context.Context) ([]PlazaGroup, error) {
	at := timezone.Now()
	channels, err := s.channelRepo.ListAll(ctx)
	if err != nil {
		return nil, fmt.Errorf("list channels: %w", err)
	}
	groups, err := s.groupRepo.ListActive(ctx)
	if err != nil {
		return nil, fmt.Errorf("list active groups: %w", err)
	}

	sort.SliceStable(channels, func(i, j int) bool {
		return strings.ToLower(channels[i].Name) < strings.ToLower(channels[j].Name)
	})

	byGroup := make(map[int64]*PlazaGroup, len(groups))
	groupEnt := make(map[int64]*Group, len(groups))
	order := make([]int64, 0, len(groups))
	for i := range groups {
		g := &groups[i]
		if !g.IsActive() {
			continue
		}
		byGroup[g.ID] = &PlazaGroup{
			ID:                        g.ID,
			Name:                      g.Name,
			Description:               g.Description,
			I18n:                      g.I18n,
			Platform:                  g.Platform,
			SubscriptionType:          g.SubscriptionType,
			RateMultiplier:            g.RateMultiplier,
			PeakRateEnabled:           g.PeakRateEnabled,
			PeakStart:                 g.PeakStart,
			PeakEnd:                   g.PeakEnd,
			PeakRateMultiplier:        g.PeakRateMultiplier,
			IsExclusive:               g.IsExclusive,
			ShowInModelPlaza:          g.ShowInModelPlaza,
			ImageRateIndependent:      g.ImageRateIndependent,
			ImageRateMultiplier:       g.ImageRateMultiplier,
			VideoRateIndependent:      g.VideoRateIndependent,
			VideoRateMultiplier:       g.VideoRateMultiplier,
			LongContextPricingEnabled: g.LongContextPricingEnabled,
		}
		groupEnt[g.ID] = g
		order = append(order, g.ID)
	}

	activeChannelsByGroup := make(map[int64][]*Channel, len(groups))
	hasInactiveChannel := make(map[int64]bool, len(groups))
	pricingByChannel := newEmptyChannelCache()
	for i := range channels {
		ch := &channels[i]
		if ch.IsActive() {
			ch.normalizeBillingModelSource()
			expandPricingToCache(pricingByChannel, ch, ch.ID, PlatformComposite)
		}
		for _, gid := range ch.GroupIDs {
			if _, ok := groupEnt[gid]; !ok {
				continue
			}
			if ch.Status == StatusActive {
				activeChannelsByGroup[gid] = append(activeChannelsByGroup[gid], ch)
			} else {
				hasInactiveChannel[gid] = true
			}
		}
	}

	eligibleGroups := make(map[int64]*Group, len(groups))
	for _, gid := range order {
		// 仅绑定到已停用渠道、且无活跃渠道的分组整体隐藏；未绑定任何渠道的分组仍允许展示账号/分组已声明模型。
		if len(activeChannelsByGroup[gid]) == 0 && hasInactiveChannel[gid] {
			continue
		}
		eligibleGroups[gid] = groupEnt[gid]
	}
	if len(eligibleGroups) == 0 {
		return []PlazaGroup{}, nil
	}

	accountsByGroup, err := s.loadGroupAvailabilityAccounts(ctx, eligibleGroups)
	if err != nil {
		return nil, err
	}
	compositeRoutesByGroup, err := s.loadCompositeRoutesByGroup(ctx, order, eligibleGroups, accountsByGroup)
	if err != nil {
		return nil, err
	}

	type modelKey struct {
		platform string
		name     string
	}
	// Each group keeps the first spelling of a model name within its platform.
	modelIdx := make(map[int64]map[modelKey]struct{}, len(groups))
	addGroupModel := func(gid int64, m SupportedModel) {
		pg, ok := byGroup[gid]
		if !ok {
			return
		}
		if pg.Platform == PlatformComposite {
			if !isConcreteRequestPlatform(m.Platform) {
				return
			}
		} else if m.Platform != pg.Platform {
			return
		}
		idx := modelIdx[gid]
		if idx == nil {
			idx = make(map[modelKey]struct{})
			modelIdx[gid] = idx
		}
		key := modelKey{platform: m.Platform, name: strings.ToLower(m.Name)}
		if _, seen := idx[key]; seen {
			return
		}
		idx[key] = struct{}{}
		pg.Models = append(pg.Models, PlazaModel{
			Name:     m.Name,
			Platform: m.Platform,
		})
	}

	for i := range channels {
		ch := &channels[i]
		if ch.Status != StatusActive {
			continue
		}
		supported := ch.SupportedModels()

		for _, gid := range ch.GroupIDs {
			g, ok := eligibleGroups[gid]
			if !ok {
				continue
			}
			for j := range supported {
				m := supported[j]
				if !isModelAccessibleForGroup(g, ch, m, accountsByGroup[gid], compositeRoutesByGroup[gid]) {
					continue
				}
				addGroupModel(gid, m)
			}
		}
	}

	// 补充未在渠道定价中逐条录入、但已在分组或账号上显式声明的可用模型（例如自定义平台在账号管理中同步/添加的模型）。
	// 若关联渠道开启了 RestrictModels（仅允许渠道定价列表中的模型），则不额外放行渠道外模型。
	for _, gid := range order {
		g, ok := eligibleGroups[gid]
		if !ok || plazaGroupRestrictedByChannel(activeChannelsByGroup[gid]) {
			continue
		}
		supplemented := collectGroupAndAccountDeclaredModels(
			g,
			activeChannelsByGroup[gid],
			accountsByGroup[gid],
			compositeRoutesByGroup[gid],
		)
		for j := range supplemented {
			addGroupModel(gid, supplemented[j])
		}
	}

	officialMemo := make(map[string]*PlazaOfficialPricing)
	out := make([]PlazaGroup, 0, len(order))
	for _, gid := range order {
		pg := byGroup[gid]
		g := groupEnt[gid]
		visible := pg.Models[:0]
		for _, model := range pg.Models {
			pricingModel, price, allowed := s.resolvePlazaPricing(
				g, model, activeChannelsByGroup[gid], accountsByGroup[gid], compositeRoutesByGroup[gid], pricingByChannel,
			)
			if !allowed {
				continue
			}
			model.Pricing = price
			s.fillDisplayPricing(ctx, &model, g, pricingModel, at)
			model.OfficialPricing = s.lookupOfficialPricing(ctx, model.Name, model.Platform, officialMemo)
			visible = append(visible, model)
		}
		pg.Models = visible
		if len(pg.Models) == 0 {
			continue
		}
		sort.SliceStable(pg.Models, func(i, j int) bool {
			if pg.Models[i].Name != pg.Models[j].Name {
				return pg.Models[i].Name < pg.Models[j].Name
			}
			return pg.Models[i].Platform < pg.Models[j].Platform
		})
		out = append(out, *pg)
	}

	sort.SliceStable(out, func(i, j int) bool {
		if out[i].RateMultiplier != out[j].RateMultiplier {
			return out[i].RateMultiplier < out[j].RateMultiplier
		}
		return out[i].Name < out[j].Name
	})
	return out, nil
}

// fillDisplayPricing 把模型的展示定价换成实收口径：
// token 模型取计费阶梯表（单价与档位均由真实计费函数得出），
// 图片/按次模型（或阶梯表不可用时）沿用渠道定价与分组图片档位价。
func (s *ModelPlazaService) fillDisplayPricing(ctx context.Context, m *PlazaModel, g *Group, pricingModel string, at time.Time) {
	rawGroupPricing := matchGroupModelPricing(g, m.Name)
	groupPricing := channelModelPricingWithEffectivePrices(rawGroupPricing)
	if !groupModelPricingNeedsFallback(rawGroupPricing) {
		m.Pricing = groupPricing
		pricingModel = m.Name
		// 分组模型级固定价就是实收价，不能再被分组图片兜底档位覆盖。
		// 否则模型广场会显示 image_price_1k/2k/4k/8k，而实际按 model_pricing 扣费。
		if groupPricing.BillingMode == BillingModeImage || groupPricing.BillingMode == BillingModePerRequest {
			return
		}
	} else if m.Pricing == nil {
		m.Pricing = groupPricing
	} else if groupPricing != nil && len(groupPricing.ReasoningEffortMultipliers) > 0 {
		pricing := m.Pricing.Clone()
		pricing.ReasoningEffortMultipliers = groupPricing.ReasoningEffortMultipliers
		m.Pricing = &pricing
	}
	var sellingMeta *PlazaGroupSellingPricing
	var basePricing *ChannelModelPricing
	if rawGroupPricing == nil && s.resolver != nil && s.resolver.channelService != nil {
		groupID := g.ID
		rules := s.resolver.channelService.GetGroupSellingPricingRules(ctx, groupID)
		if matched := matchGroupSellingPricingRules(rules, m.Platform, m.Name); matched != nil {
			scope, mode := "", ""
			multiplier := 1.0
			switch {
			case matched.card == nil && matched.rule.RateMultiplier != nil:
				// 规则级一键倍率：以原模型定价为基准。
				scope, mode, multiplier = "rule", "multiplier", *matched.rule.RateMultiplier
				basePricing = plazaBasePricing(m.Pricing)
			case matched.card != nil:
				rulePricing := matched.card
				scope = "model"
				if channelModelPricingHasValidRateMultiplier(rulePricing) {
					mode = "multiplier"
					multiplier = *rulePricing.RateMultiplier
					if pricingNeedsFallback(rulePricing) {
						// 只配置模型倍率：基准价取渠道原模型定价。
						basePricing = plazaBasePricing(m.Pricing)
					} else {
						// 同时配置了模型单价：原基准价是叠乘倍率前的规则价。
						basePricing = plazaBasePricing(rulePricing)
					}
				} else {
					mode = "pricing"
				}
			}
			if mode != "" {
				sellingMeta = &PlazaGroupSellingPricing{
					RuleName:       matched.rule.Name,
					Scope:          scope,
					Mode:           mode,
					RateMultiplier: multiplier,
				}
			}
		}
	}
	m.GroupSellingPricing = sellingMeta
	m.BasePricing = basePricing
	if sellingMeta != nil {
		groupID := g.ID
		resolved := s.resolver.Resolve(ctx, PricingInput{
			Model: m.Name, GroupID: &groupID, Group: g, Platform: m.Platform,
		})
		if resolved != nil {
			pricingModel = m.Name
			if resolved.channelPricing != nil {
				m.Pricing = plazaEffectiveChannelPricing(resolved)
				if resolved.Mode != BillingModeToken {
					return
				}
			}
		}
	}
	if s.billingService != nil && s.resolver != nil {
		sched, err := s.billingService.ResolveContextPricingSchedule(ctx, s.resolver, ContextPricingScheduleInput{
			Model:    pricingModel,
			Group:    g,
			Platform: m.Platform,
			At:       at,
		})
		if err == nil && sched != nil && len(sched.Tiers) > 0 {
			m.Pricing = plazaPricingFromSchedule(m.Pricing, sched)
			if sellingMeta != nil && sellingMeta.Mode == "multiplier" && sellingMeta.RateMultiplier > 0 && sellingMeta.RateMultiplier != 1 {
				m.BasePricing = plazaBasePricingWithScheduleFallback(m.BasePricing, m.Pricing, sellingMeta.RateMultiplier)
			}
			if len(sched.Tiers) > 1 {
				m.LongContextBasis = sched.Basis
			}
			m.TimePricing = sched.TimePricing
			return
		}
	}
	m.Pricing = plazaImageDisplayPricing(m.Pricing, g)
	if m.Pricing != nil && pricingNeedsFallback(m.Pricing) && len(m.Pricing.ReasoningEffortMultipliers) == 0 {
		m.Pricing = nil
	}
}

// plazaPricingFromSchedule 把阶梯表压成展示用的 ChannelModelPricing：
// 平价取首档单价，多档时 Intervals 逐档给出绝对单价；多模态单价同源取自计费探针，
// 避免漏乘分组售价倍率或丢失官方目录继承价。
func plazaPricingFromSchedule(raw *ChannelModelPricing, sched *ContextPricingSchedule) *ChannelModelPricing {
	out := &ChannelModelPricing{BillingMode: BillingModeToken}
	if raw != nil {
		out.PerRequestPrice = raw.PerRequestPrice
		out.ReasoningEffortMultipliers = reasoningEffortMultipliersFromPricing(raw)
	}
	first := sched.Tiers[0]
	out.InputPrice = first.Input
	out.OutputPrice = first.Output
	out.CacheWritePrice = first.CacheWrite
	out.CacheWrite1hPrice = first.CacheWrite1h
	out.CacheWrite12hPrice = first.CacheWrite12h
	out.CacheReadPrice = first.CacheRead
	out.ImageInputPrice = first.ImageInput
	out.ImageOutputPrice = first.ImageOutput
	out.ImageCacheReadPrice = first.ImageCacheRead
	out.AudioInputPrice = first.AudioInput
	out.AudioOutputPrice = first.AudioOutput
	if len(sched.Tiers) > 1 {
		out.Intervals = plazaIntervalsFromTiers(sched.Tiers)
	}
	return out
}

func plazaIntervalsFromTiers(tiers []ContextPricingTier) []PricingInterval {
	intervals := make([]PricingInterval, 0, len(tiers))
	for i, t := range tiers {
		intervals = append(intervals, PricingInterval{
			MinTokens:           t.MinTokens,
			MaxTokens:           t.MaxTokens,
			TierLabel:           t.Label,
			InputPrice:          t.Input,
			OutputPrice:         t.Output,
			CacheWritePrice:     t.CacheWrite,
			CacheWrite1hPrice:   t.CacheWrite1h,
			CacheWrite12hPrice:  t.CacheWrite12h,
			CacheReadPrice:      t.CacheRead,
			ImageInputPrice:     t.ImageInput,
			ImageOutputPrice:    t.ImageOutput,
			ImageCacheReadPrice: t.ImageCacheRead,
			AudioInputPrice:     t.AudioInput,
			AudioOutputPrice:    t.AudioOutput,
			SortOrder:           i,
		})
	}
	return intervals
}

// plazaBasePricingWithScheduleFallback 补齐倍率模式下 base_pricing 缺失的目录继承项：
// 渠道/规则卡上已显式填写的字段保持原值，留空并从官方目录继承的字段（如图片输入/输出/缓存读取价）
// 按有效展示价 ÷ 分组售价倍率还原，确保前端划线原价与实付价一一对应。
func plazaBasePricingWithScheduleFallback(base, effective *ChannelModelPricing, multiplier float64) *ChannelModelPricing {
	if effective == nil || multiplier <= 0 {
		return base
	}
	unscale := func(p *float64) *float64 {
		if p == nil {
			return nil
		}
		v := roundContextPrice(*p / multiplier)
		return &v
	}
	fill := func(dst **float64, eff *float64) {
		if *dst == nil && eff != nil {
			*dst = unscale(eff)
		}
	}
	var out ChannelModelPricing
	if base != nil {
		out = base.Clone()
	} else {
		out = ChannelModelPricing{BillingMode: effective.BillingMode}
	}
	out.RateMultiplier = nil
	fill(&out.InputPrice, effective.InputPrice)
	fill(&out.OutputPrice, effective.OutputPrice)
	fill(&out.CacheWritePrice, effective.CacheWritePrice)
	fill(&out.CacheWrite1hPrice, effective.CacheWrite1hPrice)
	fill(&out.CacheWrite12hPrice, effective.CacheWrite12hPrice)
	fill(&out.CacheReadPrice, effective.CacheReadPrice)
	fill(&out.ImageInputPrice, effective.ImageInputPrice)
	fill(&out.ImageOutputPrice, effective.ImageOutputPrice)
	fill(&out.ImageCacheReadPrice, effective.ImageCacheReadPrice)
	fill(&out.AudioInputPrice, effective.AudioInputPrice)
	fill(&out.AudioOutputPrice, effective.AudioOutputPrice)
	if len(out.Intervals) == 0 && len(effective.Intervals) > 0 {
		out.Intervals = make([]PricingInterval, len(effective.Intervals))
		for i, iv := range effective.Intervals {
			out.Intervals[i] = PricingInterval{
				MinTokens:           iv.MinTokens,
				MaxTokens:           iv.MaxTokens,
				TierLabel:           iv.TierLabel,
				InputPrice:          unscale(iv.InputPrice),
				OutputPrice:         unscale(iv.OutputPrice),
				CacheWritePrice:     unscale(iv.CacheWritePrice),
				CacheWrite1hPrice:   unscale(iv.CacheWrite1hPrice),
				CacheWrite12hPrice:  unscale(iv.CacheWrite12hPrice),
				CacheReadPrice:      unscale(iv.CacheReadPrice),
				ImageInputPrice:     unscale(iv.ImageInputPrice),
				ImageOutputPrice:    unscale(iv.ImageOutputPrice),
				ImageCacheReadPrice: unscale(iv.ImageCacheReadPrice),
				AudioInputPrice:     unscale(iv.AudioInputPrice),
				AudioOutputPrice:    unscale(iv.AudioOutputPrice),
				SortOrder:           iv.SortOrder,
			}
		}
	} else if len(out.Intervals) == len(effective.Intervals) {
		for i := range out.Intervals {
			iv := &out.Intervals[i]
			eff := &effective.Intervals[i]
			fill(&iv.InputPrice, eff.InputPrice)
			fill(&iv.OutputPrice, eff.OutputPrice)
			fill(&iv.CacheWritePrice, eff.CacheWritePrice)
			fill(&iv.CacheWrite1hPrice, eff.CacheWrite1hPrice)
			fill(&iv.CacheWrite12hPrice, eff.CacheWrite12hPrice)
			fill(&iv.CacheReadPrice, eff.CacheReadPrice)
			fill(&iv.ImageInputPrice, eff.ImageInputPrice)
			fill(&iv.ImageOutputPrice, eff.ImageOutputPrice)
			fill(&iv.ImageCacheReadPrice, eff.ImageCacheReadPrice)
			fill(&iv.AudioInputPrice, eff.AudioInputPrice)
			fill(&iv.AudioOutputPrice, eff.AudioOutputPrice)
		}
	}
	return &out
}

// plazaEffectiveChannelPricing 返回模型广场展示用的渠道定价副本：
// 若 channelPricing 自带 RateMultiplier 则由 channelModelPricingWithEffectivePrices 叠乘；
// 若售价倍率来自「只填倍率、复用渠道原价卡」（groupSellingRuleBaseCard 已清掉 channelPricing.RateMultiplier，
// 倍率保存在 resolved.PriceMultiplier），则按 effectivePriceMultiplier 叠乘一次，确保按次/按图模型也展示最终实付价。
func plazaEffectiveChannelPricing(resolved *ResolvedPricing) *ChannelModelPricing {
	if resolved == nil || resolved.channelPricing == nil {
		return nil
	}
	effective := channelModelPricingWithEffectivePrices(resolved.channelPricing)
	if resolved.channelPricing.RateMultiplier == nil {
		if mult := resolved.effectivePriceMultiplier(); mult != 1 {
			scaled := effective.Clone()
			scaleChannelModelPricingPrices(&scaled, mult)
			return &scaled
		}
	}
	return effective
}

// plazaBasePricing 返回分组售价倍率生效前的原价副本：保留价格与档位，
// 清掉倍率字段，避免广场前端重复叠乘。
func plazaBasePricing(p *ChannelModelPricing) *ChannelModelPricing {
	if p == nil {
		return nil
	}
	clone := p.Clone()
	clone.RateMultiplier = nil
	return &clone
}

// plazaImageDisplayPricing 为图片计费模型合成展示定价，使档位价与实收口径一致：
//   - 1K/2K/4K 单价 = 分组图片价 > 渠道同档位价 > 渠道默认按次价；
//   - 8K 仅在分组图片价或渠道 8K 档位价显式配置时展示（不回落到渠道默认按次价）；
//   - 无价的档不展示；分组未配任何图片价或定价非图片模式时原样返回。
//
// 返回克隆，不修改入参（渠道定价指针指向缓存共享数据）。
func plazaImageDisplayPricing(p *ChannelModelPricing, g *Group) *ChannelModelPricing {
	if p == nil || g == nil || p.BillingMode != BillingModeImage {
		return p
	}
	if g.ImagePrice1K == nil && g.ImagePrice2K == nil && g.ImagePrice4K == nil && g.ImagePrice8K == nil {
		return p
	}
	channelExplicitTierPrice := func(label string) *float64 {
		for i := range p.Intervals {
			if p.Intervals[i].TierLabel == label && p.Intervals[i].PerRequestPrice != nil {
				return p.Intervals[i].PerRequestPrice
			}
		}
		return nil
	}
	channelTierPrice := func(label string) *float64 {
		if explicit := channelExplicitTierPrice(label); explicit != nil {
			return explicit
		}
		return p.PerRequestPrice
	}
	tiers := []struct {
		label            string
		groupPrice       *float64
		fallbackToPerReq bool
	}{
		{"1K", g.ImagePrice1K, true},
		{"2K", g.ImagePrice2K, true},
		{"4K", g.ImagePrice4K, true},
		{"8K", g.ImagePrice8K, false},
	}
	clone := *p
	clone.Intervals = make([]PricingInterval, 0, len(tiers))
	for i, t := range tiers {
		price := t.groupPrice
		if price == nil {
			if t.fallbackToPerReq {
				price = channelTierPrice(t.label)
			} else {
				price = channelExplicitTierPrice(t.label)
			}
		}
		if price == nil {
			continue
		}
		v := *price
		clone.Intervals = append(clone.Intervals, PricingInterval{
			TierLabel:       t.label,
			PerRequestPrice: &v,
			SortOrder:       i,
		})
	}
	return &clone
}

// lookupOfficialPricing 查询模型的官方参考价（与计费同源：LiteLLM → 内置兜底 → 模型策略），
// 带 memo 避免同名模型重复解析。官方阶梯按无分组、无渠道的口径查阶梯表。
// billingService 为 nil（测试场景）或查不到时返回 nil。
func (s *ModelPlazaService) lookupOfficialPricing(ctx context.Context, modelName, platform string, memo map[string]*PlazaOfficialPricing) *PlazaOfficialPricing {
	if s.billingService == nil {
		return nil
	}
	memoKey := platform + "\x00" + modelName
	if cached, ok := memo[memoKey]; ok {
		return cached
	}
	var result *PlazaOfficialPricing
	provider := PricingProviderForPlatform(platform)
	var mp *ModelPricing
	var err error
	if provider != "" {
		mp, err = s.billingService.GetModelPricingForProvider(modelName, provider)
	} else {
		mp, err = s.billingService.GetModelPricing(modelName)
	}
	if err == nil && mp != nil {
		result = &PlazaOfficialPricing{
			InputPrice:          nonZeroPtr(mp.InputPricePerToken),
			OutputPrice:         nonZeroPtr(mp.OutputPricePerToken),
			CacheWritePrice:     nonZeroPtr(mp.CacheCreationPricePerToken),
			CacheReadPrice:      nonZeroPtr(mp.CacheReadPricePerToken),
			ImageInputPrice:     nonZeroPtr(mp.ImageInputPricePerToken),
			ImageOutputPrice:    nonZeroPtr(mp.ImageOutputPricePerToken),
			ImageCacheReadPrice: nonZeroPtr(mp.ImageCacheReadPricePerToken),
		}
		// 计费只在支持 5m/1h 分档时使用 1h 价，其余情况 1h 价对用户无意义。
		if mp.SupportsCacheBreakdown {
			result.CacheWrite1hPrice = nonZeroPtr(mp.CacheCreation1hPrice)
		}
		result.CacheWrite12hPrice = mp.CacheCreation12hPricePerToken
		if s.resolver != nil {
			sched, schedErr := s.billingService.ResolveContextPricingSchedule(ctx, s.resolver, ContextPricingScheduleInput{Model: modelName, Platform: platform})
			if schedErr == nil && sched != nil && len(sched.Tiers) > 1 {
				result.Intervals = plazaIntervalsFromTiers(sched.Tiers)
			}
		}
		if result.InputPrice == nil && result.OutputPrice == nil && result.CacheWritePrice == nil &&
			result.CacheWrite1hPrice == nil && result.CacheWrite12hPrice == nil && result.CacheReadPrice == nil &&
			result.ImageInputPrice == nil && result.ImageOutputPrice == nil && result.ImageCacheReadPrice == nil &&
			len(result.Intervals) == 0 {
			result = nil
		}
	}
	memo[memoKey] = result
	return result
}

type plazaAccount struct {
	*Account
	defaultModels []string
}

func newPlazaAccount(account *Account) (plazaAccount, bool) {
	account.PrepareSharedSnapshot()
	candidate := plazaAccount{Account: account}
	unfiltered := account.IsOpenAIPassthroughEnabled() && !account.IsOpenAIPassthroughModelFilterEnabled()
	if !unfiltered && len(account.GetModelMapping()) > 0 {
		return candidate, true
	}
	switch {
	case account.IsBedrock(), account.IsOllamaCloud(), account.Platform == PlatformDeepseek:
		return candidate, true
	case account.IsOAuth(), account.IsShadow(), account.Platform == PlatformOpenCodeGo, account.Platform == PlatformTypeSafe:
		candidate.defaultModels = accountDefaultModelCandidates(account, nil)
		return candidate, len(candidate.defaultModels) > 0
	default:
		return plazaAccount{}, false
	}
}

func (acc plazaAccount) supportsModel(model string) bool {
	if !isAccountModelSupported(acc.Account, model) {
		return false
	}
	if acc.IsAnthropic() && acc.Type != AccountTypeAPIKey && !acc.IsBedrock() {
		model = claude.NormalizeModelID(model)
		if acc.Type == AccountTypeServiceAccount {
			model = normalizeVertexAnthropicModelID(model)
		}
	}
	if len(acc.defaultModels) > 0 {
		return slices.Contains(acc.defaultModels, model)
	}
	if len(acc.GetModelMapping()) == 0 {
		return true
	}
	if acc.Platform == PlatformGrok {
		raw, _ := acc.Credentials["model_mapping"].(map[string]any)
		if len(raw) == 0 {
			_, declared := grokNativeDefaultModelMapping()[model]
			return declared
		}
	}
	if acc.Platform == PlatformAntigravity {
		model = strings.TrimPrefix(model, "models/")
	}
	target, matched := acc.ResolveMappedModel(model)
	return matched && strings.TrimSpace(target) != "" && !acc.isAntigravityInjectedDefaultPassthrough(model, target)
}

// loadGroupAvailabilityAccounts 一次性拉取所有活跃且持久可调度的账号，并按分组归类。
// 复用 ListModelAvailabilityCandidates：只看持久化配置（status=active, schedulable=true），
// 忽略限流/过载/临时不可调度等瞬态，避免账号短暂 429 导致模型广场展示抖动。
func (s *ModelPlazaService) loadGroupAvailabilityAccounts(
	ctx context.Context,
	groups map[int64]*Group,
) (map[int64][]plazaAccount, error) {
	if s.accountRepo == nil || len(groups) == 0 {
		return nil, nil
	}
	accounts, err := s.accountRepo.ListModelAvailabilityCandidates(ctx, nil, domain.ConcretePlatformIDs(), true)
	if err != nil {
		return nil, fmt.Errorf("list availability accounts: %w", err)
	}
	byGroup := make(map[int64][]plazaAccount, len(groups))
	for i := range accounts {
		acc := accounts[i]
		if !acc.IsActive() || !acc.Schedulable {
			continue
		}
		candidate, ok := newPlazaAccount(&acc)
		if !ok {
			continue
		}
		for _, gid := range accountAssignedGroupIDs(&acc) {
			g, ok := groups[gid]
			if !ok {
				continue
			}
			if !plazaAccountBelongsToGroup(g, &acc) {
				continue
			}
			byGroup[gid] = append(byGroup[gid], candidate)
		}
	}
	return byGroup, nil
}

// loadCompositeRoutesByGroup 加载参与模型广场展示且存在活跃可调度账号的 Composite 分组已启用显式路由。
// compositeRouteRepo 为 nil 或分组无活跃可调度账号时跳过查询。
func (s *ModelPlazaService) loadCompositeRoutesByGroup(
	ctx context.Context,
	order []int64,
	activeChannelGroups map[int64]*Group,
	accountsByGroup map[int64][]plazaAccount,
) (map[int64][]CompositeModelRoute, error) {
	if s.compositeRouteRepo == nil || len(activeChannelGroups) == 0 {
		return nil, nil
	}
	var out map[int64][]CompositeModelRoute
	for _, gid := range order {
		g, ok := activeChannelGroups[gid]
		if !ok || g.Platform != PlatformComposite || len(accountsByGroup[gid]) == 0 {
			continue
		}
		routes, err := s.compositeRouteRepo.ListByGroup(ctx, gid, false)
		if err != nil {
			return nil, fmt.Errorf("list composite routes for group %d: %w", gid, err)
		}
		if len(routes) == 0 {
			continue
		}
		if out == nil {
			out = make(map[int64][]CompositeModelRoute)
		}
		out[gid] = routes
	}
	return out, nil
}

func accountAssignedGroupIDs(acc *Account) []int64 {
	if acc == nil {
		return nil
	}
	if len(acc.GroupIDs) > 0 {
		return acc.GroupIDs
	}
	if len(acc.AccountGroups) == 0 {
		return nil
	}
	ids := make([]int64, 0, len(acc.AccountGroups))
	for i := range acc.AccountGroups {
		ids = append(ids, acc.AccountGroups[i].GroupID)
	}
	return ids
}

func plazaAccountEligibleForPlatform(acc *Account, targetPlatform string) bool {
	if acc == nil || targetPlatform == "" {
		return false
	}
	if acc.Platform == targetPlatform {
		return true
	}
	useMixed := targetPlatform == PlatformAnthropic || targetPlatform == PlatformGemini
	return useMixed && acc.Platform == PlatformAntigravity && acc.IsMixedSchedulingEnabled()
}

func plazaAccountBelongsToGroup(g *Group, acc *Account) bool {
	if g == nil || acc == nil {
		return false
	}
	if g.Platform == PlatformComposite {
		return isConcreteRequestPlatform(acc.Platform)
	}
	return plazaAccountEligibleForPlatform(acc, g.Platform)
}

// isModelAccessibleForGroup 判断渠道中的候选模型 m 是否对分组 g 有权访问：
//  1. 分组模型白名单：开启时必须命中 g.ModelAllowlist.Allows(m.Name)；
//  2. 分组账号池：至少一个活跃且持久可调度的账号配置并支持该模型。
func isModelAccessibleForGroup(
	g *Group,
	ch *Channel,
	m SupportedModel,
	groupAccounts []plazaAccount,
	compositeRoutes []CompositeModelRoute,
) bool {
	if g == nil || len(groupAccounts) == 0 {
		return false
	}
	if g.ModelAllowlistEnabled() && !g.ModelAllowlist.Allows(m.Name) {
		return false
	}

	candidates := []string{m.Name}
	if g.Platform == PlatformComposite && len(compositeRoutes) > 0 {
		candidates = compositePlazaCandidateModels(compositeRoutes, m.Name, m.Platform)
		if len(candidates) == 0 {
			return false
		}
	}

	for _, candidate := range candidates {
		if plazaAccountsSupportModel(groupAccounts, ch, m.Platform, candidate) {
			return true
		}
	}
	return false
}

// compositePlazaCandidateModels 计算 Composite 分组中模型 model 经显式路由后
// 能落到 targetPlatform 的候选上游模型名集合。
//   - 若存在任意 endpoint 的显式路由命中且目标为 targetPlatform，收集对应的上游模型名；
//   - 若无 any 端点路由拦截（未配置显式路由的端点仍走默认解析），保留 model 本身；
//   - 若 any 端点路由把 model 重定向到其他平台且无特定端点路由指向 targetPlatform，返回空切片。
func compositePlazaCandidateModels(routes []CompositeModelRoute, model, targetPlatform string) []string {
	enabledRoutes := make([]CompositeModelRoute, 0, len(routes))
	endpoints := make([]string, 0, len(routes))
	seenEndpoint := make(map[string]struct{}, len(routes))
	for _, r := range routes {
		if !r.Enabled {
			continue
		}
		enabledRoutes = append(enabledRoutes, r)
		ep := normalizeCompositeRouteEndpoint(r.Endpoint)
		if ep != CompositeRouteEndpointAny {
			if _, ok := seenEndpoint[ep]; !ok {
				seenEndpoint[ep] = struct{}{}
				endpoints = append(endpoints, ep)
			}
		}
	}
	if len(enabledRoutes) == 0 {
		return []string{model}
	}

	seenModel := make(map[string]struct{}, 2)
	candidates := make([]string, 0, 2)
	addCandidate := func(name string) {
		name = strings.TrimSpace(name)
		if name == "" {
			return
		}
		if _, ok := seenModel[name]; ok {
			return
		}
		seenModel[name] = struct{}{}
		candidates = append(candidates, name)
	}

	if route, matched := matchCompositeRoute(enabledRoutes, model, CompositeRouteEndpointAny); matched {
		if route.TargetPlatform == targetPlatform {
			upstream := strings.TrimSpace(route.UpstreamModel)
			if upstream == "" {
				upstream = model
			}
			addCandidate(upstream)
		}
	} else {
		addCandidate(model)
	}

	for _, ep := range endpoints {
		route, matched := matchCompositeRoute(enabledRoutes, model, ep)
		if !matched || route.TargetPlatform != targetPlatform {
			continue
		}
		upstream := strings.TrimSpace(route.UpstreamModel)
		if upstream == "" {
			upstream = model
		}
		addCandidate(upstream)
	}
	return candidates
}

// plazaAccountsSupportModel 判断 accounts 中是否有至少一个合格账号能够服务 (targetPlatform, model)。
// 与运行时网关保持一致：
//   - OpenAI 网关族平台在选号前已应用渠道映射，按映射后的模型名校验；
//   - Gemini 原生端点按渠道映射后的模型名选号，Messages 兼容端点按原始模型名选号，两者任一命中即可；
//   - Anthropic / Antigravity / TypeSafe 在选号阶段按原始模型名校验。
func plazaAccountsSupportModel(accounts []plazaAccount, ch *Channel, targetPlatform, model string) bool {
	mappedModel, _ := resolveChannelMappedModelForPlatform(ch, targetPlatform, model)
	for i := range accounts {
		if _, ok := accounts[i].requestModel(targetPlatform, model, mappedModel); ok {
			return true
		}
	}
	return false
}

func (acc plazaAccount) requestModel(platform, model, mappedModel string) (string, bool) {
	if !plazaAccountEligibleForPlatform(acc.Account, platform) {
		return "", false
	}
	if domain.UsesOpenAIGateway(platform) {
		return mappedModel, acc.supportsModel(mappedModel)
	}
	if platform == PlatformGemini && mappedModel != model && acc.supportsModel(mappedModel) {
		return mappedModel, true
	}
	return model, acc.supportsModel(model)
}

// resolveChannelMappedModelForPlatform 按指定平台解析渠道级模型映射（精确优先、最长前缀次之）。
// 目标为空或仍带尾部通配符时视作未改写，原样返回。
func resolveChannelMappedModelForPlatform(ch *Channel, platform, model string) (string, bool) {
	if ch == nil || len(ch.ModelMapping) == 0 {
		return model, false
	}
	mapping := ch.ModelMapping[platform]
	if len(mapping) == 0 {
		return model, false
	}
	modelLower := strings.ToLower(model)

	var exactSrc, exactDst string
	for src, dst := range mapping {
		if strings.HasSuffix(src, wildcardSuffix) {
			continue
		}
		if strings.ToLower(src) == modelLower {
			if exactSrc == "" || src < exactSrc {
				exactSrc = src
				exactDst = dst
			}
		}
	}
	if exactSrc != "" {
		if exactDst != "" && !strings.HasSuffix(exactDst, wildcardSuffix) {
			return exactDst, true
		}
		return model, false
	}

	bestLen := -1
	bestSrc := ""
	bestDst := ""
	for src, dst := range mapping {
		prefix, isWild := splitWildcardSuffix(src)
		if !isWild || dst == "" || strings.HasSuffix(dst, wildcardSuffix) {
			continue
		}
		prefixLower := strings.ToLower(prefix)
		if !strings.HasPrefix(modelLower, prefixLower) {
			continue
		}
		if len(prefixLower) > bestLen || (len(prefixLower) == bestLen && src < bestSrc) {
			bestLen = len(prefixLower)
			bestSrc = src
			bestDst = dst
		}
	}
	if bestLen >= 0 {
		return bestDst, true
	}
	return model, false
}

func plazaGroupRestrictedByChannel(channels []*Channel) bool {
	for _, ch := range channels {
		if ch != nil && ch.RestrictModels {
			return true
		}
	}
	return false
}

func collectGroupAndAccountDeclaredModels(
	g *Group,
	groupChannels []*Channel,
	groupAccounts []plazaAccount,
	compositeRoutes []CompositeModelRoute,
) []SupportedModel {
	if g == nil || len(groupAccounts) == 0 {
		return nil
	}
	var primaryChannel *Channel
	if len(groupChannels) > 0 {
		primaryChannel = groupChannels[0]
	}

	type seenKey struct {
		platform string
		name     string
	}
	seen := make(map[seenKey]struct{})
	var out []SupportedModel
	tryAdd := func(platform, rawName string) {
		name := strings.TrimSpace(rawName)
		if name == "" || strings.Contains(name, "*") || !isConcreteRequestPlatform(platform) {
			return
		}
		key := seenKey{platform: platform, name: strings.ToLower(name)}
		if _, ok := seen[key]; ok {
			return
		}
		m := SupportedModel{Name: name, Platform: platform}
		if !isModelAccessibleForGroup(g, primaryChannel, m, groupAccounts, compositeRoutes) {
			return
		}
		seen[key] = struct{}{}
		out = append(out, m)
	}

	for i := range g.ModelPricing {
		entry := &g.ModelPricing[i]
		platform := g.Platform
		if g.Platform == PlatformComposite {
			platform = entry.Platform
		}
		for _, modelName := range entry.Models {
			tryAdd(platform, modelName)
		}
	}

	if g.Platform == PlatformComposite {
		for i := range compositeRoutes {
			r := &compositeRoutes[i]
			if !r.Enabled {
				continue
			}
			tryAdd(r.TargetPlatform, r.PublicModel)
		}
	}

	for i := range groupAccounts {
		acc := groupAccounts[i].Account
		targetPlatform := g.Platform
		if g.Platform == PlatformComposite {
			targetPlatform = acc.Platform
		} else if acc.Platform != g.Platform {
			continue
		}
		for _, modelName := range explicitAccountRequestModels(acc) {
			tryAdd(targetPlatform, modelName)
		}
	}

	if g.Platform != PlatformComposite && g.ModelAllowlistEnabled() {
		for _, modelName := range g.ModelAllowlist.Models {
			tryAdd(g.Platform, modelName)
		}
	}

	return out
}

func explicitAccountRequestModels(acc *Account) []string {
	if acc == nil {
		return nil
	}
	if acc.IsOllamaCloud() && len(acc.GetModelMapping()) == 0 {
		return acc.GetOllamaCloudOutboundModels()
	}
	// 透传模式未开启模型过滤时，credentials.model_mapping 为残留数据，不作为账号显式模型列表。
	if acc.IsOpenAIPassthroughEnabled() && !acc.IsOpenAIPassthroughModelFilterEnabled() {
		return nil
	}
	rawMapping, ok := acc.Credentials["model_mapping"].(map[string]any)
	if !ok || len(rawMapping) == 0 {
		return nil
	}
	models := make([]string, 0, len(rawMapping))
	for k, v := range rawMapping {
		target, isStr := v.(string)
		if !isStr || strings.TrimSpace(target) == "" {
			continue
		}
		name := strings.TrimSpace(k)
		if name == "" || strings.Contains(name, "*") {
			continue
		}
		models = append(models, name)
	}
	sort.Strings(models)
	return models
}

func plazaUpstreamModels(g *Group, ch *Channel, model PlazaModel, accounts []plazaAccount, routes []CompositeModelRoute) []string {
	requests := []string{model.Name}
	if g.Platform == PlatformComposite && len(routes) > 0 {
		requests = compositePlazaCandidateModels(routes, model.Name, model.Platform)
	}
	var upstreams []string
	for _, requestModel := range requests {
		mappedModel, _ := resolveChannelMappedModelForPlatform(ch, model.Platform, requestModel)
		for i := range accounts {
			account := accounts[i].Account
			accountModel, supported := accounts[i].requestModel(model.Platform, requestModel, mappedModel)
			if !supported {
				continue
			}
			if domain.UsesOpenAIGateway(model.Platform) {
				upstreams = append(upstreams, resolveOpenAIAccountUpstreamModelForRequest(account, accountModel, false))
			} else {
				upstreams = append(upstreams, resolveAccountUpstreamModel(account, accountModel))
			}
		}
	}
	return upstreams
}

func (s *ModelPlazaService) resolvePlazaPricing(
	g *Group, model PlazaModel, channels []*Channel, accounts []plazaAccount, routes []CompositeModelRoute, pricingIndex *channelCache,
) (string, *ChannelModelPricing, bool) {
	type fallbackModel struct {
		name  string
		price *ChannelModelPricing
	}
	var pricingModel string
	var price *ChannelModelPricing
	var defaultModels []fallbackModel
	for _, ch := range channels {
		lookup := func(name string) *ChannelModelPricing {
			return lookupPricingAcrossPlatforms(pricingIndex, ch.ID, model.Platform, name)
		}
		mappedModel, _ := resolveChannelMappedModelForPlatform(ch, model.Platform, model.Name)
		var upstreams []string
		if ch.BillingModelSource == BillingModelSourceUpstream || ch.BillingModelSource == BillingModelSourceResponse {
			upstreams = plazaUpstreamModels(g, ch, model, accounts, routes)
		}
		if !plazaChannelAllowsModel(ch, model, mappedModel, upstreams, pricingIndex) {
			return "", nil, false
		}
		if price != nil {
			continue
		}
		candidates := modelPricingLookupCandidates(ch.BillingModelSource, model.Name, mappedModel, upstreams...)
		for _, candidate := range candidates {
			channelPrice := lookupNormalizedChannelPricing(candidate, lookup)
			if !pricingNeedsFallback(channelPrice) {
				pricingModel = candidate
				price = channelPrice
				break
			}
			defaultModels = append(defaultModels, fallbackModel{name: candidate, price: channelPrice})
		}
	}
	if price != nil {
		cloned := price.Clone()
		return pricingModel, &cloned, true
	}
	if len(defaultModels) == 0 {
		defaultModels = append(defaultModels, fallbackModel{name: model.Name})
	}
	provider := PricingProviderForPlatform(model.Platform)
	var unpriced *ChannelModelPricing
	for _, candidate := range defaultModels {
		if s.pricingService != nil {
			var catalogPrice *LiteLLMModelPricing
			if provider != "" {
				catalogPrice = s.pricingService.GetModelPricingForProvider(candidate.name, provider)
			} else {
				catalogPrice = s.pricingService.GetModelPricing(candidate.name)
			}
			if catalogPrice != nil {
				return candidate.name, synthesizePricingFromLiteLLM(catalogPrice, candidate.price), true
			}
		}
		if s.billingService != nil && s.resolver != nil {
			var err error
			if provider != "" {
				_, err = s.billingService.GetModelPricingForProvider(candidate.name, provider)
			} else {
				_, err = s.billingService.GetModelPricing(candidate.name)
			}
			if err == nil {
				return candidate.name, candidate.price, true
			}
		}
		if unpriced == nil && candidate.price != nil {
			unpriced = candidate.price
			pricingModel = candidate.name
		}
	}
	if unpriced != nil {
		return pricingModel, unpriced, true
	}
	return model.Name, nil, true
}

func plazaChannelAllowsModel(
	ch *Channel,
	model PlazaModel,
	mappedModel string,
	upstreams []string,
	pricingIndex *channelCache,
) bool {
	if ch == nil || !ch.RestrictModels {
		return true
	}
	restrictionModels := upstreams
	if ch.BillingModelSource != BillingModelSourceUpstream {
		restrictionModels = []string{billingModelForRestriction(ch.BillingModelSource, model.Name, mappedModel)}
	}
	return slices.ContainsFunc(restrictionModels, func(name string) bool {
		return name != "" && lookupPricingAcrossPlatforms(pricingIndex, ch.ID, model.Platform, name) != nil
	})
}

func plazaModelPassesChannelRestrictions(
	g *Group,
	model PlazaModel,
	channels []*Channel,
	accounts []plazaAccount,
	routes []CompositeModelRoute,
	pricingIndex *channelCache,
) bool {
	for _, ch := range channels {
		if ch == nil || !ch.RestrictModels {
			continue
		}
		mappedModel, _ := resolveChannelMappedModelForPlatform(ch, model.Platform, model.Name)
		var upstreams []string
		if ch.BillingModelSource == BillingModelSourceUpstream {
			upstreams = plazaUpstreamModels(g, ch, model, accounts, routes)
		}
		if !plazaChannelAllowsModel(ch, model, mappedModel, upstreams, pricingIndex) {
			return false
		}
	}
	return true
}
