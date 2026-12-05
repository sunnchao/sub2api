package service

import (
	"context"
	"fmt"
	"strings"
)

// ModelPricingStatusSource 标识模型定价参数的生效来源。
type ModelPricingStatusSource string

const (
	ModelPricingStatusSourceGroup   ModelPricingStatusSource = "group"
	ModelPricingStatusSourceChannel ModelPricingStatusSource = "channel"
	ModelPricingStatusSourceDefault ModelPricingStatusSource = "default"
	ModelPricingStatusSourcePartial ModelPricingStatusSource = "partial"
	ModelPricingStatusSourceMissing ModelPricingStatusSource = "missing"
)

// ModelPricingStatusItemQuery 单个待检查模型的查询项。
type ModelPricingStatusItemQuery struct {
	Model       string
	TargetModel string
}

// ModelPricingStatusQuery 批量检查模型定价状态的输入。
type ModelPricingStatusQuery struct {
	Platform string
	GroupIDs []int64
	Models   []ModelPricingStatusItemQuery
}

// ModelPricingStatusItem 单个模型的定价配置状态。
type ModelPricingStatusItem struct {
	Model           string                   `json:"model"`
	Configured      bool                     `json:"configured"`
	Source          ModelPricingStatusSource `json:"source"`
	BillingMode     string                   `json:"billing_mode,omitempty"`
	InputPrice      *float64                 `json:"input_price,omitempty"`
	OutputPrice     *float64                 `json:"output_price,omitempty"`
	PerRequestPrice *float64                 `json:"per_request_price,omitempty"`
}

// CheckModelPricingStatus 按真实计费解析顺序（分组逐模型定价 → 渠道定价 → 默认目录价）
// 批量检查模型是否已配置有效价格参数。
//
// 当指定了活跃分组时，只有所有选中活跃分组均存在可用价格参数才标记 Configured=true；
// 若仅部分分组存在定价而其余分组缺失，返回 Source="partial"、Configured=false，避免多分组遗漏配价。
func (s *ChannelService) CheckModelPricingStatus(
	ctx context.Context,
	billingService *BillingService,
	query ModelPricingStatusQuery,
) ([]ModelPricingStatusItem, error) {
	if len(query.Models) == 0 {
		return []ModelPricingStatusItem{}, nil
	}

	platform := strings.TrimSpace(query.Platform)
	platformProvider := PricingProviderForPlatform(platform)
	var selectedGroups []Group
	if s != nil && s.groupRepo != nil && len(query.GroupIDs) > 0 {
		activeGroups, err := s.groupRepo.ListActive(ctx)
		if err != nil {
			return nil, fmt.Errorf("list active groups: %w", err)
		}
		byID := make(map[int64]Group, len(activeGroups))
		for i := range activeGroups {
			byID[activeGroups[i].ID] = activeGroups[i]
		}
		seenGroup := make(map[int64]struct{}, len(query.GroupIDs))
		selectedGroups = make([]Group, 0, len(query.GroupIDs))
		for _, gid := range query.GroupIDs {
			if _, dup := seenGroup[gid]; dup {
				continue
			}
			seenGroup[gid] = struct{}{}
			if g, ok := byID[gid]; ok {
				selectedGroups = append(selectedGroups, g)
			}
		}
	}

	out := make([]ModelPricingStatusItem, 0, len(query.Models))
	for _, item := range query.Models {
		reqModel := strings.TrimSpace(item.Model)
		if reqModel == "" {
			continue
		}
		targetModel := strings.TrimSpace(item.TargetModel)

		if len(selectedGroups) == 0 {
			if def, ok := s.lookupDefaultModelPricingStatus(billingService, reqModel, platformProvider); ok {
				def.Model = reqModel
				out = append(out, def)
			} else {
				out = append(out, ModelPricingStatusItem{
					Model:      reqModel,
					Configured: false,
					Source:     ModelPricingStatusSourceMissing,
				})
			}
			continue
		}

		var chosen *ModelPricingStatusItem
		coveredCount := 0
		for i := range selectedGroups {
			g := &selectedGroups[i]
			groupStatus, ok := s.resolveSingleGroupModelPricingStatus(ctx, billingService, g, platform, platformProvider, reqModel, targetModel)
			if !ok {
				continue
			}
			coveredCount++
			if chosen == nil || pricingStatusPriority(groupStatus.Source) > pricingStatusPriority(chosen.Source) {
				copied := groupStatus
				copied.Model = reqModel
				chosen = &copied
			}
		}

		switch {
		case coveredCount == 0:
			out = append(out, ModelPricingStatusItem{
				Model:      reqModel,
				Configured: false,
				Source:     ModelPricingStatusSourceMissing,
			})
		case coveredCount < len(selectedGroups):
			out = append(out, ModelPricingStatusItem{
				Model:      reqModel,
				Configured: false,
				Source:     ModelPricingStatusSourcePartial,
			})
		default:
			out = append(out, *chosen)
		}
	}

	return out, nil
}

func pricingStatusPriority(source ModelPricingStatusSource) int {
	switch source {
	case ModelPricingStatusSourceGroup:
		return 3
	case ModelPricingStatusSourceChannel:
		return 2
	case ModelPricingStatusSourceDefault:
		return 1
	default:
		return 0
	}
}

func (s *ChannelService) resolveSingleGroupModelPricingStatus(
	ctx context.Context,
	billingService *BillingService,
	g *Group,
	platform, platformProvider, reqModel, targetModel string,
) (ModelPricingStatusItem, bool) {
	provider := platformProvider
	if provider == "" && g.Platform != "" && g.Platform != PlatformComposite {
		provider = PricingProviderForPlatform(g.Platform)
	}
	if gp := matchGroupModelPricing(g, reqModel); gp != nil && !groupModelPricingNeedsFallback(gp) {
		gp = groupModelPricingStatusPricing(billingService, reqModel, provider, gp)
		return channelPricingToStatusItem(reqModel, ModelPricingStatusSourceGroup, gp), true
	}

	lookupCtx := ctx
	if g.Platform == PlatformComposite && platform != "" {
		lookupCtx = WithResolvedTargetPlatform(ctx, platform)
	}

	var mappingRes ChannelMappingResult
	if s != nil {
		mappingRes = s.ResolveChannelMapping(lookupCtx, g.ID, reqModel)
	} else {
		mappingRes = ChannelMappingResult{MappedModel: reqModel}
	}

	candidates := modelPricingLookupCandidates(mappingRes.BillingModelSource, reqModel, mappingRes.MappedModel, targetModel)
	if s != nil {
		for _, cand := range candidates {
			pricing := lookupNormalizedChannelPricing(cand, func(model string) *ChannelModelPricing {
				return s.GetChannelModelPricing(lookupCtx, g.ID, model)
			})
			if !pricingNeedsFallback(pricing) {
				return channelPricingToStatusItem(reqModel, ModelPricingStatusSourceChannel, pricing), true
			}
		}
	}

	for _, cand := range candidates {
		if def, ok := s.lookupDefaultModelPricingStatus(billingService, cand, provider); ok {
			def.Model = reqModel
			return def, true
		}
	}
	return ModelPricingStatusItem{}, false
}

func groupModelPricingStatusPricing(
	billingService *BillingService,
	model, provider string,
	pricing *ChannelModelPricing,
) *ChannelModelPricing {
	if pricing == nil {
		return nil
	}
	effective := pricing.Clone()
	if pricingNeedsFallback(&effective) && billingService != nil {
		var base *ModelPricing
		var err error
		if provider != "" {
			base, err = billingService.GetModelPricingForProvider(model, provider)
		} else {
			base, err = billingService.GetModelPricing(model)
		}
		if err == nil && base != nil {
			inputPrice := base.InputPricePerToken
			outputPrice := base.OutputPricePerToken
			effective.InputPrice = &inputPrice
			effective.OutputPrice = &outputPrice
		}
	}
	return channelModelPricingWithEffectivePrices(&effective)
}

func modelPricingLookupCandidates(billingModelSource, reqModel, channelMappedModel string, upstreamModels ...string) []string {
	out := make([]string, 0, len(upstreamModels)+2)
	seen := make(map[string]struct{}, len(upstreamModels)+2)
	add := func(m string) {
		m = strings.TrimSpace(m)
		if m == "" {
			return
		}
		key := strings.ToLower(m)
		if _, exists := seen[key]; exists {
			return
		}
		seen[key] = struct{}{}
		out = append(out, m)
	}

	switch billingModelSource {
	case BillingModelSourceRequested:
		add(reqModel)
	case BillingModelSourceUpstream, BillingModelSourceResponse:
		for _, upstreamModel := range upstreamModels {
			add(upstreamModel)
		}
		add(channelMappedModel)
		add(reqModel)
	default:
		add(channelMappedModel)
		add(reqModel)
	}
	return out
}

func (s *ChannelService) lookupDefaultModelPricingStatus(billingService *BillingService, model, provider string) (ModelPricingStatusItem, bool) {
	if billingService != nil {
		var mp *ModelPricing
		var err error
		if provider != "" {
			mp, err = billingService.GetModelPricingForProvider(model, provider)
		} else {
			mp, err = billingService.GetModelPricing(model)
		}
		if err == nil && mp != nil {
			in := mp.InputPricePerToken
			out := mp.OutputPricePerToken
			return ModelPricingStatusItem{
				Model:       model,
				Configured:  true,
				Source:      ModelPricingStatusSourceDefault,
				BillingMode: string(BillingModeToken),
				InputPrice:  &in,
				OutputPrice: &out,
			}, true
		}
	}
	if s != nil && s.pricingService != nil {
		var lp *LiteLLMModelPricing
		if provider != "" {
			lp = s.pricingService.GetModelPricingForProvider(model, provider)
		} else {
			lp = s.pricingService.GetModelPricing(model)
		}
		if lp != nil && lp.OutputCostPerImage > 0 {
			perImg := lp.OutputCostPerImage
			return ModelPricingStatusItem{
				Model:           model,
				Configured:      true,
				Source:          ModelPricingStatusSourceDefault,
				BillingMode:     string(BillingModeImage),
				PerRequestPrice: &perImg,
			}, true
		}
	}
	return ModelPricingStatusItem{}, false
}

func channelPricingToStatusItem(model string, source ModelPricingStatusSource, p *ChannelModelPricing) ModelPricingStatusItem {
	mode := string(p.BillingMode)
	if mode == "" {
		mode = string(BillingModeToken)
	}
	inputPrice := p.InputPrice
	outputPrice := p.OutputPrice
	perRequestPrice := p.PerRequestPrice
	if inputPrice == nil && outputPrice == nil && perRequestPrice == nil {
		for i := range p.Intervals {
			iv := &p.Intervals[i]
			if iv.InputPrice != nil || iv.OutputPrice != nil || iv.PerRequestPrice != nil {
				inputPrice = iv.InputPrice
				outputPrice = iv.OutputPrice
				perRequestPrice = iv.PerRequestPrice
				break
			}
		}
	}
	return ModelPricingStatusItem{
		Model:           model,
		Configured:      true,
		Source:          source,
		BillingMode:     mode,
		InputPrice:      inputPrice,
		OutputPrice:     outputPrice,
		PerRequestPrice: perRequestPrice,
	}
}
