package service

import (
	"context"
	"fmt"
	"strings"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/ent/group"
	"github.com/Wei-Shaw/sub2api/ent/subscriptionplan"
	"github.com/Wei-Shaw/sub2api/internal/payment"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

// normalizePlanCurrency validates and normalizes the display-only currency label.
// Empty means "no label" and is kept as-is so existing plans stay unchanged.
func normalizePlanCurrency(raw string) (string, error) {
	if strings.TrimSpace(raw) == "" {
		return "", nil
	}
	currency, err := payment.NormalizePaymentCurrency(raw)
	if err != nil {
		return "", infraerrors.BadRequest("PLAN_CURRENCY_INVALID", "currency must be a 3-letter ISO currency code")
	}
	return currency, nil
}

// validatePlanRequired checks that all required fields for a plan are provided.
func validatePlanRequired(name string, groupID int64, price float64, validityDays int, validityUnit string, originalPrice *float64) error {
	if strings.TrimSpace(name) == "" {
		return infraerrors.BadRequest("PLAN_NAME_REQUIRED", "plan name is required")
	}
	if groupID <= 0 {
		return infraerrors.BadRequest("PLAN_GROUP_REQUIRED", "group is required")
	}
	if price <= 0 {
		return infraerrors.BadRequest("PLAN_PRICE_INVALID", "price must be > 0")
	}
	if validityDays <= 0 {
		return infraerrors.BadRequest("PLAN_VALIDITY_REQUIRED", "validity days must be > 0")
	}
	if strings.TrimSpace(validityUnit) == "" {
		return infraerrors.BadRequest("PLAN_VALIDITY_UNIT_REQUIRED", "validity unit is required")
	}
	if originalPrice != nil && *originalPrice < 0 {
		return infraerrors.BadRequest("PLAN_ORIGINAL_PRICE_INVALID", "original price must be >= 0")
	}
	return nil
}

// validatePlanPatch validates only the non-nil fields in a patch update.
func validatePlanPatch(req UpdatePlanRequest) error {
	if req.Name != nil && strings.TrimSpace(*req.Name) == "" {
		return infraerrors.BadRequest("PLAN_NAME_REQUIRED", "plan name is required")
	}
	if req.GroupID != nil && *req.GroupID <= 0 {
		return infraerrors.BadRequest("PLAN_GROUP_REQUIRED", "group is required")
	}
	if req.Price != nil && *req.Price <= 0 {
		return infraerrors.BadRequest("PLAN_PRICE_INVALID", "price must be > 0")
	}
	if req.ValidityDays != nil && *req.ValidityDays <= 0 {
		return infraerrors.BadRequest("PLAN_VALIDITY_REQUIRED", "validity days must be > 0")
	}
	if req.ValidityUnit != nil && strings.TrimSpace(*req.ValidityUnit) == "" {
		return infraerrors.BadRequest("PLAN_VALIDITY_UNIT_REQUIRED", "validity unit is required")
	}
	if req.OriginalPrice != nil && *req.OriginalPrice < 0 {
		return infraerrors.BadRequest("PLAN_ORIGINAL_PRICE_INVALID", "original price must be >= 0")
	}
	return nil
}

// --- Plan CRUD ---

// PlanGroupInfo holds the group details needed for subscription plan display.
type PlanGroupInfo struct {
	ID                 int64    `json:"id"`
	Platform           string   `json:"platform"`
	SupportedPlatforms []string `json:"supported_platforms,omitempty"`
	Name               string   `json:"name"`
	SubscriptionType   string   `json:"subscription_type"`
	Status             string   `json:"status"`
	RateMultiplier     float64  `json:"rate_multiplier"`
	PeakRateEnabled    bool     `json:"peak_rate_enabled"`
	PeakStart          string   `json:"peak_start"`
	PeakEnd            string   `json:"peak_end"`
	PeakRateMultiplier float64  `json:"peak_rate_multiplier"`
	DailyLimitUSD      *float64 `json:"daily_limit_usd"`
	WeeklyLimitUSD     *float64 `json:"weekly_limit_usd"`
	MonthlyLimitUSD    *float64 `json:"monthly_limit_usd"`
	HourlyLimitUSD     *float64 `json:"hourly_limit_usd"`
	HourlyWindowHours  int      `json:"hourly_window_hours"`
	ModelScopes        []string `json:"supported_model_scopes"`

	// 不对外输出；handler 按请求语言用它换出 Name 的译文。
	I18n GroupI18n `json:"-"`
}

// GetPlanGroupIDsMap resolves authoritative ordered group IDs per plan:
// template-linked plans use the template's bound groups; direct plans use subscription_plan_groups (fallback plan.GroupID).
func (s *PaymentConfigService) GetPlanGroupIDsMap(ctx context.Context, plans []*dbent.SubscriptionPlan, planTemplates map[int64]PlanTemplateInfo) map[int64][]int64 {
	out := make(map[int64][]int64, len(plans))
	if len(plans) == 0 {
		return out
	}
	directPlanIDs := make([]int64, 0, len(plans))
	for _, p := range plans {
		if p == nil || p.ID <= 0 {
			continue
		}
		if tpl, ok := planTemplates[p.ID]; ok && len(tpl.GroupIDs) > 0 {
			out[p.ID] = normalizeOrderedGroupIDs(0, tpl.GroupIDs)
			continue
		}
		directPlanIDs = append(directPlanIDs, p.ID)
	}
	var stored map[int64][]int64
	if len(directPlanIDs) > 0 && s != nil && s.entClient != nil {
		if extStore, ok := newEntSubscriptionExtStore(s.entClient).(PlanGroupsRepository); ok && extStore != nil {
			if m, err := extStore.GetPlanGroupIDs(ctx, directPlanIDs); err == nil {
				stored = m
			}
		}
	}
	for _, p := range plans {
		if p == nil || p.ID <= 0 {
			continue
		}
		if _, exists := out[p.ID]; exists {
			continue
		}
		out[p.ID] = normalizeOrderedGroupIDs(p.GroupID, stored[p.ID])
	}
	return out
}

// GetGroupInfoMap returns a map of group_id → PlanGroupInfo for the given plans (including all multi-bound groups).
func (s *PaymentConfigService) GetGroupInfoMap(ctx context.Context, plans []*dbent.SubscriptionPlan) map[int64]PlanGroupInfo {
	planTemplates := s.GetPlanTemplateMap(ctx, plans)
	return s.GetGroupInfoMapWithTemplates(ctx, plans, planTemplates)
}

// GetGroupInfoMapWithTemplates returns group info covering all group IDs referenced by plans or their templates.
func (s *PaymentConfigService) GetGroupInfoMapWithTemplates(ctx context.Context, plans []*dbent.SubscriptionPlan, planTemplates map[int64]PlanTemplateInfo) map[int64]PlanGroupInfo {
	planGroupIDs := s.GetPlanGroupIDsMap(ctx, plans, planTemplates)
	ids := make([]int64, 0, len(plans))
	seen := make(map[int64]bool)
	addID := func(gid int64) {
		if gid > 0 && !seen[gid] {
			seen[gid] = true
			ids = append(ids, gid)
		}
	}
	for _, p := range plans {
		if p == nil {
			continue
		}
		addID(p.GroupID)
		for _, gid := range planGroupIDs[p.ID] {
			addID(gid)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	groups, err := s.entClient.Group.Query().Where(group.IDIn(ids...)).All(ctx)
	if err != nil {
		return nil
	}
	m := make(map[int64]PlanGroupInfo, len(groups))
	for _, g := range groups {
		m[int64(g.ID)] = PlanGroupInfo{
			ID:                 int64(g.ID),
			Platform:           g.Platform,
			Name:               g.Name,
			SubscriptionType:   g.SubscriptionType,
			Status:             g.Status,
			RateMultiplier:     g.RateMultiplier,
			PeakRateEnabled:    g.PeakRateEnabled,
			PeakStart:          g.PeakStart,
			PeakEnd:            g.PeakEnd,
			PeakRateMultiplier: g.PeakRateMultiplier,
			DailyLimitUSD:      g.DailyLimitUsd,
			WeeklyLimitUSD:     g.WeeklyLimitUsd,
			MonthlyLimitUSD:    g.MonthlyLimitUsd,
			HourlyLimitUSD:     g.HourlyLimitUsd,
			HourlyWindowHours:  g.HourlyWindowHours,
			ModelScopes:        g.SupportedModelScopes,
			I18n:               g.I18n,
		}
	}
	return m
}

func (s *PaymentConfigService) ListPlans(ctx context.Context) ([]*dbent.SubscriptionPlan, error) {
	return s.entClient.SubscriptionPlan.Query().Order(subscriptionplan.BySortOrder()).All(ctx)
}

func (s *PaymentConfigService) ListPlansForSale(ctx context.Context) ([]*dbent.SubscriptionPlan, error) {
	return s.entClient.SubscriptionPlan.Query().Where(subscriptionplan.ForSaleEQ(true)).Order(subscriptionplan.BySortOrder()).All(ctx)
}

func (s *PaymentConfigService) CreatePlan(ctx context.Context, req CreatePlanRequest) (*dbent.SubscriptionPlan, error) {
	var directGroupIDs []int64
	if req.TemplateID != nil && *req.TemplateID > 0 {
		tpl, err := s.resolveActiveTemplateForPlan(ctx, *req.TemplateID)
		if err != nil {
			return nil, err
		}
		tplGroupIDs := tpl.BoundGroupIDs()
		req.GroupID = tplGroupIDs[0]
		if req.ValidityDays <= 0 && tpl.DefaultValidityDays > 0 {
			req.ValidityDays = tpl.DefaultValidityDays
		}
	} else {
		directGroupIDs = normalizeOrderedGroupIDs(req.GroupID, req.GroupIDs)
		if len(directGroupIDs) > 0 {
			req.GroupID = directGroupIDs[0]
		}
		if err := s.validateDirectPlanGroups(ctx, directGroupIDs); err != nil {
			return nil, err
		}
	}
	if err := validatePlanRequired(req.Name, req.GroupID, req.Price, req.ValidityDays, req.ValidityUnit, req.OriginalPrice); err != nil {
		return nil, err
	}
	currency, err := normalizePlanCurrency(req.Currency)
	if err != nil {
		return nil, err
	}
	var resolvedDisplayGroupIDs []int64
	if len(req.DisplayGroupIDs) > 0 || len(req.DisplayGroupNames) > 0 {
		resolvedDisplayGroupIDs, err = s.resolveAndValidatePlanDisplayGroups(ctx, req.DisplayGroupIDs, req.DisplayGroupNames)
		if err != nil {
			return nil, err
		}
	}
	b := s.entClient.SubscriptionPlan.Create().
		SetGroupID(req.GroupID).SetName(req.Name).SetDescription(req.Description).
		SetPrice(req.Price).SetCurrency(currency).SetValidityDays(req.ValidityDays).SetValidityUnit(req.ValidityUnit).
		SetFeatures(req.Features).SetProductName(req.ProductName).
		SetForSale(req.ForSale).SetSortOrder(req.SortOrder)
	if req.OriginalPrice != nil {
		b.SetOriginalPrice(*req.OriginalPrice)
	}
	plan, err := b.Save(ctx)
	if err != nil {
		return nil, err
	}
	if req.TemplateID != nil && *req.TemplateID > 0 {
		if bindErr := s.setPlanTemplateBinding(ctx, plan.ID, *req.TemplateID); bindErr != nil {
			return nil, bindErr
		}
		_ = s.clearPlanGroupsBinding(ctx, plan.ID)
	} else if len(directGroupIDs) > 0 {
		if bindErr := s.setPlanGroupsBinding(ctx, plan.ID, directGroupIDs); bindErr != nil {
			return nil, bindErr
		}
	}
	if len(resolvedDisplayGroupIDs) > 0 {
		if bindErr := s.setPlanDisplayGroupsBinding(ctx, plan.ID, resolvedDisplayGroupIDs); bindErr != nil {
			return nil, bindErr
		}
	}
	return plan, nil
}

// UpdatePlan updates a subscription plan by ID (patch semantics).
// NOTE: This function exceeds 30 lines due to per-field nil-check patch update boilerplate
// plus a validation guard for non-nil fields.
func (s *PaymentConfigService) UpdatePlan(ctx context.Context, id int64, req UpdatePlanRequest) (*dbent.SubscriptionPlan, error) {
	if err := validatePlanPatch(req); err != nil {
		return nil, err
	}
	u := s.entClient.SubscriptionPlan.UpdateOneID(id)
	var directGroupIDs []int64
	updateDirectGroups := false
	if req.TemplateID != nil && *req.TemplateID > 0 {
		tpl, err := s.resolveActiveTemplateForPlan(ctx, *req.TemplateID)
		if err != nil {
			return nil, err
		}
		tplGroupIDs := tpl.BoundGroupIDs()
		u.SetGroupID(tplGroupIDs[0])
	} else if req.GroupIDs != nil {
		directGroupIDs = normalizeOrderedGroupIDs(0, req.GroupIDs)
		if len(directGroupIDs) == 0 {
			return nil, infraerrors.BadRequest("PLAN_GROUP_REQUIRED", "at least one group is required")
		}
		if err := s.validateDirectPlanGroups(ctx, directGroupIDs); err != nil {
			return nil, err
		}
		u.SetGroupID(directGroupIDs[0])
		updateDirectGroups = true
	} else if req.GroupID != nil {
		directGroupIDs = []int64{*req.GroupID}
		if err := s.validateDirectPlanGroups(ctx, directGroupIDs); err != nil {
			return nil, err
		}
		u.SetGroupID(*req.GroupID)
		updateDirectGroups = true
	}
	if req.Name != nil {
		u.SetName(*req.Name)
	}
	if req.Description != nil {
		u.SetDescription(*req.Description)
	}
	if req.Price != nil {
		u.SetPrice(*req.Price)
	}
	if req.OriginalPrice != nil {
		u.SetOriginalPrice(*req.OriginalPrice)
	}
	if req.Currency != nil {
		currency, err := normalizePlanCurrency(*req.Currency)
		if err != nil {
			return nil, err
		}
		u.SetCurrency(currency)
	}
	if req.ValidityDays != nil {
		u.SetValidityDays(*req.ValidityDays)
	}
	if req.ValidityUnit != nil {
		u.SetValidityUnit(*req.ValidityUnit)
	}
	if req.Features != nil {
		u.SetFeatures(*req.Features)
	}
	if req.ProductName != nil {
		u.SetProductName(*req.ProductName)
	}
	if req.ForSale != nil {
		u.SetForSale(*req.ForSale)
	}
	if req.SortOrder != nil {
		u.SetSortOrder(*req.SortOrder)
	}
	updateDisplayGroups := req.DisplayGroupIDs != nil || req.DisplayGroupNames != nil
	var resolvedDisplayGroupIDs []int64
	if updateDisplayGroups {
		var rawIDs []int64
		var rawNames []string
		if req.DisplayGroupIDs != nil {
			rawIDs = *req.DisplayGroupIDs
		}
		if req.DisplayGroupNames != nil {
			rawNames = *req.DisplayGroupNames
		}
		var dgErr error
		resolvedDisplayGroupIDs, dgErr = s.resolveAndValidatePlanDisplayGroups(ctx, rawIDs, rawNames)
		if dgErr != nil {
			return nil, dgErr
		}
	}
	plan, err := u.Save(ctx)
	if err != nil {
		return nil, err
	}
	if req.ClearTemplate {
		if clearErr := s.clearPlanTemplateBinding(ctx, plan.ID); clearErr != nil {
			return nil, clearErr
		}
		if updateDirectGroups {
			if bindErr := s.setPlanGroupsBinding(ctx, plan.ID, directGroupIDs); bindErr != nil {
				return nil, bindErr
			}
		} else if plan.GroupID > 0 {
			if bindErr := s.setPlanGroupsBinding(ctx, plan.ID, []int64{plan.GroupID}); bindErr != nil {
				return nil, bindErr
			}
		}
	} else if req.TemplateID != nil && *req.TemplateID > 0 {
		if bindErr := s.setPlanTemplateBinding(ctx, plan.ID, *req.TemplateID); bindErr != nil {
			return nil, bindErr
		}
		_ = s.clearPlanGroupsBinding(ctx, plan.ID)
	} else if updateDirectGroups {
		if bindErr := s.setPlanGroupsBinding(ctx, plan.ID, directGroupIDs); bindErr != nil {
			return nil, bindErr
		}
	}
	if updateDisplayGroups {
		if bindErr := s.setPlanDisplayGroupsBinding(ctx, plan.ID, resolvedDisplayGroupIDs); bindErr != nil {
			return nil, bindErr
		}
	}
	return plan, nil
}

func (s *PaymentConfigService) DeletePlan(ctx context.Context, id int64) error {
	count, err := s.countPendingOrdersByPlan(ctx, id)
	if err != nil {
		return fmt.Errorf("check pending orders: %w", err)
	}
	if count > 0 {
		return infraerrors.Conflict("PENDING_ORDERS",
			fmt.Sprintf("this plan has %d in-progress orders and cannot be deleted — wait for orders to complete first", count))
	}
	if err := s.entClient.SubscriptionPlan.DeleteOneID(id).Exec(ctx); err != nil {
		return err
	}
	_ = s.clearPlanDisplayGroupsBinding(ctx, id)
	return nil
}

// GetPlan returns a subscription plan by ID.
func (s *PaymentConfigService) GetPlan(ctx context.Context, id int64) (*dbent.SubscriptionPlan, error) {
	plan, err := s.entClient.SubscriptionPlan.Get(ctx, id)
	if err != nil {
		return nil, infraerrors.NotFound("PLAN_NOT_FOUND", "subscription plan not found")
	}
	return plan, nil
}
