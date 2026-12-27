package admin

import (
	"strconv"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"

	"github.com/gin-gonic/gin"
)

// PaymentHandler handles admin payment management.
type PaymentHandler struct {
	paymentService *service.PaymentService
	configService  *service.PaymentConfigService
}

// NewPaymentHandler creates a new admin PaymentHandler.
func NewPaymentHandler(paymentService *service.PaymentService, configService *service.PaymentConfigService) *PaymentHandler {
	return &PaymentHandler{
		paymentService: paymentService,
		configService:  configService,
	}
}

// --- Dashboard ---

// GetDashboard returns payment dashboard statistics.
// GET /api/v1/admin/payment/dashboard
func (h *PaymentHandler) GetDashboard(c *gin.Context) {
	days := 30
	if d := c.Query("days"); d != "" {
		if v, err := strconv.Atoi(d); err == nil && v > 0 {
			days = v
		}
	}
	stats, err := h.paymentService.GetDashboardStats(c.Request.Context(), days)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, stats)
}

// --- Orders ---

// ListOrders returns a paginated list of all payment orders.
// GET /api/v1/admin/payment/orders
func (h *PaymentHandler) ListOrders(c *gin.Context) {
	page, pageSize := response.ParsePagination(c)
	var userID int64
	if uid := c.Query("user_id"); uid != "" {
		if v, err := strconv.ParseInt(uid, 10, 64); err == nil {
			userID = v
		}
	}
	orders, total, err := h.paymentService.AdminListOrders(c.Request.Context(), userID, service.OrderListParams{
		Page:        page,
		PageSize:    pageSize,
		Status:      c.Query("status"),
		OrderType:   c.Query("order_type"),
		PaymentType: c.Query("payment_type"),
		Keyword:     c.Query("keyword"),
	})
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Paginated(c, sanitizeAdminPaymentOrdersForResponse(orders), int64(total), page, pageSize)
}

// GetOrderDetail returns detailed information about a single order.
// GET /api/v1/admin/payment/orders/:id
func (h *PaymentHandler) GetOrderDetail(c *gin.Context) {
	orderID, ok := parseIDParam(c, "id")
	if !ok {
		return
	}
	order, err := h.paymentService.GetOrderByID(c.Request.Context(), orderID)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	auditLogs, _ := h.paymentService.GetOrderAuditLogs(c.Request.Context(), orderID)
	response.Success(c, gin.H{"order": sanitizeAdminPaymentOrderForResponse(order), "auditLogs": auditLogs})
}

// CancelOrder cancels a pending order (admin).
// POST /api/v1/admin/payment/orders/:id/cancel
func (h *PaymentHandler) CancelOrder(c *gin.Context) {
	orderID, ok := parseIDParam(c, "id")
	if !ok {
		return
	}
	msg, err := h.paymentService.AdminCancelOrder(c.Request.Context(), orderID)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"message": msg})
}

// RetryFulfillment retries fulfillment for a paid order.
// POST /api/v1/admin/payment/orders/:id/retry
func (h *PaymentHandler) RetryFulfillment(c *gin.Context) {
	orderID, ok := parseIDParam(c, "id")
	if !ok {
		return
	}
	if err := h.paymentService.RetryFulfillment(c.Request.Context(), orderID); err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"message": "fulfillment retried"})
}

type AdminPaymentOrderResult struct {
	ID                  int64      `json:"id"`
	UserID              int64      `json:"user_id"`
	UserEmail           string     `json:"user_email,omitempty"`
	UserName            string     `json:"user_name,omitempty"`
	UserNotes           *string    `json:"user_notes,omitempty"`
	Amount              float64    `json:"amount"`
	PayAmount           float64    `json:"pay_amount"`
	FeeRate             float64    `json:"fee_rate"`
	BonusAmount         float64    `json:"bonus_amount"`
	Currency            string     `json:"currency"`
	RechargeCode        string     `json:"recharge_code,omitempty"`
	OutTradeNo          string     `json:"out_trade_no"`
	PaymentType         string     `json:"payment_type"`
	PaymentTradeNo      string     `json:"payment_trade_no,omitempty"`
	PayURL              *string    `json:"pay_url,omitempty"`
	QRCode              *string    `json:"qr_code,omitempty"`
	QRCodeImg           *string    `json:"qr_code_img,omitempty"`
	OrderType           string     `json:"order_type"`
	PlanID              *int64     `json:"plan_id,omitempty"`
	SubscriptionGroupID *int64     `json:"subscription_group_id,omitempty"`
	SubscriptionDays    *int       `json:"subscription_days,omitempty"`
	ProviderInstanceID  *string    `json:"provider_instance_id,omitempty"`
	ProviderKey         *string    `json:"provider_key,omitempty"`
	Status              string     `json:"status"`
	RefundAmount        float64    `json:"refund_amount"`
	RefundReason        *string    `json:"refund_reason,omitempty"`
	RefundAt            *time.Time `json:"refund_at,omitempty"`
	ForceRefund         bool       `json:"force_refund,omitempty"`
	RefundRequestedAt   *time.Time `json:"refund_requested_at,omitempty"`
	RefundRequestReason *string    `json:"refund_request_reason,omitempty"`
	RefundRequestedBy   *string    `json:"refund_requested_by,omitempty"`
	ExpiresAt           time.Time  `json:"expires_at"`
	PaidAt              *time.Time `json:"paid_at,omitempty"`
	CompletedAt         *time.Time `json:"completed_at,omitempty"`
	FailedAt            *time.Time `json:"failed_at,omitempty"`
	FailedReason        *string    `json:"failed_reason,omitempty"`
	ClientIP            string     `json:"client_ip,omitempty"`
	SrcHost             string     `json:"src_host,omitempty"`
	SrcURL              *string    `json:"src_url,omitempty"`
	CreatedAt           time.Time  `json:"created_at"`
	UpdatedAt           time.Time  `json:"updated_at"`
}

func sanitizeAdminPaymentOrdersForResponse(orders []*dbent.PaymentOrder) []*AdminPaymentOrderResult {
	out := make([]*AdminPaymentOrderResult, 0, len(orders))
	for _, order := range orders {
		if item := sanitizeAdminPaymentOrderForResponse(order); item != nil {
			out = append(out, item)
		}
	}
	return out
}

func sanitizeAdminPaymentOrderForResponse(order *dbent.PaymentOrder) *AdminPaymentOrderResult {
	if order == nil {
		return nil
	}
	return &AdminPaymentOrderResult{
		ID:                  order.ID,
		UserID:              order.UserID,
		UserEmail:           order.UserEmail,
		UserName:            order.UserName,
		UserNotes:           order.UserNotes,
		Amount:              order.Amount,
		PayAmount:           order.PayAmount,
		FeeRate:             order.FeeRate,
		BonusAmount:         order.BonusAmount,
		Currency:            service.PaymentOrderCurrency(order),
		RechargeCode:        order.RechargeCode,
		OutTradeNo:          order.OutTradeNo,
		PaymentType:         order.PaymentType,
		PaymentTradeNo:      order.PaymentTradeNo,
		PayURL:              order.PayURL,
		QRCode:              order.QrCode,
		QRCodeImg:           order.QrCodeImg,
		OrderType:           order.OrderType,
		PlanID:              order.PlanID,
		SubscriptionGroupID: order.SubscriptionGroupID,
		SubscriptionDays:    order.SubscriptionDays,
		ProviderInstanceID:  order.ProviderInstanceID,
		ProviderKey:         order.ProviderKey,
		Status:              order.Status,
		RefundAmount:        order.RefundAmount,
		RefundReason:        order.RefundReason,
		RefundAt:            order.RefundAt,
		ForceRefund:         order.ForceRefund,
		RefundRequestedAt:   order.RefundRequestedAt,
		RefundRequestReason: order.RefundRequestReason,
		RefundRequestedBy:   order.RefundRequestedBy,
		ExpiresAt:           order.ExpiresAt,
		PaidAt:              order.PaidAt,
		CompletedAt:         order.CompletedAt,
		FailedAt:            order.FailedAt,
		FailedReason:        order.FailedReason,
		ClientIP:            order.ClientIP,
		SrcHost:             order.SrcHost,
		SrcURL:              order.SrcURL,
		CreatedAt:           order.CreatedAt,
		UpdatedAt:           order.UpdatedAt,
	}
}

// AdminProcessRefundRequest is the request body for admin refund processing.
type AdminProcessRefundRequest struct {
	Amount        float64 `json:"amount"`
	Reason        string  `json:"reason"`
	Force         bool    `json:"force"`
	DeductBalance bool    `json:"deduct_balance"`
}

// ProcessRefund processes a refund for an order (admin).
// POST /api/v1/admin/payment/orders/:id/refund
func (h *PaymentHandler) ProcessRefund(c *gin.Context) {
	orderID, ok := parseIDParam(c, "id")
	if !ok {
		return
	}

	var req AdminProcessRefundRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}

	plan, earlyResult, err := h.paymentService.PrepareRefund(c.Request.Context(), orderID, req.Amount, req.Reason, req.Force, req.DeductBalance)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	if earlyResult != nil {
		response.Success(c, earlyResult)
		return
	}

	result, err := h.paymentService.ExecuteRefund(c.Request.Context(), plan)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, result)
}

// QueryAndFinalizeRefund queries the provider refund status and finalizes a pending refund.
// POST /api/v1/admin/payment/orders/:id/refund/query
func (h *PaymentHandler) QueryAndFinalizeRefund(c *gin.Context) {
	orderID, ok := parseIDParam(c, "id")
	if !ok {
		return
	}

	result, err := h.paymentService.QueryAndFinalizeRefund(c.Request.Context(), orderID)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, result)
}

// --- Subscription Plans ---

// ListPlans returns all subscription plans.
// GET /api/v1/admin/payment/plans
func (h *PaymentHandler) ListPlans(c *gin.Context) {
	plans, err := h.configService.ListPlans(c.Request.Context())
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	planTemplates := h.configService.GetPlanTemplateMap(c.Request.Context(), plans)
	planGroupIDsMap := h.configService.GetPlanGroupIDsMap(c.Request.Context(), plans, planTemplates)
	groupInfo := h.configService.GetGroupInfoMapWithTemplates(c.Request.Context(), plans, planTemplates)
	displayGroupsMap := h.configService.GetPlanDisplayGroupsMap(c.Request.Context(), plans)
	response.Success(c, adminSubscriptionPlansForResponseAll(plans, groupInfo, planTemplates, planGroupIDsMap, displayGroupsMap))
}

type AdminPlanGroupSummary struct {
	ID                 int64    `json:"id"`
	Name               string   `json:"name"`
	Platform           string   `json:"platform"`
	SupportedPlatforms []string `json:"supported_platforms,omitempty"`
	SubscriptionType   string   `json:"subscription_type,omitempty"`
	Status             string   `json:"status,omitempty"`
	RateMultiplier     float64  `json:"rate_multiplier"`
	PeakRateEnabled    bool     `json:"peak_rate_enabled"`
	PeakStart          string   `json:"peak_start"`
	PeakEnd            string   `json:"peak_end"`
	PeakRateMultiplier float64  `json:"peak_rate_multiplier"`
	ModelScopes        []string `json:"supported_model_scopes,omitempty"`
}

type AdminSubscriptionPlanResult struct {
	ID                    int64                   `json:"id"`
	GroupID               int64                   `json:"group_id"`
	GroupIDs              []int64                           `json:"group_ids,omitempty"`
	Groups                []AdminPlanGroupSummary           `json:"groups,omitempty"`
	DisplayGroupIDs       []int64                           `json:"display_group_ids"`
	DisplayGroups         []service.PlanDisplayGroupSummary `json:"display_groups"`
	TemplateID            *int64                            `json:"template_id,omitempty"`
	TemplateName          string                  `json:"template_name,omitempty"`
	GroupPlatform         string                  `json:"group_platform,omitempty"`
	GroupName             string                  `json:"group_name,omitempty"`
	GroupSubscriptionType string                  `json:"group_subscription_type,omitempty"`
	GroupStatus           string                  `json:"group_status,omitempty"`
	RateMultiplier        float64                 `json:"rate_multiplier,omitempty"`
	DailyLimitUSD         *float64                `json:"daily_limit_usd,omitempty"`
	WeeklyLimitUSD        *float64                `json:"weekly_limit_usd,omitempty"`
	MonthlyLimitUSD       *float64                `json:"monthly_limit_usd,omitempty"`
	HourlyLimitUSD        *float64                `json:"hourly_limit_usd,omitempty"`
	HourlyWindowHours     int                     `json:"hourly_window_hours,omitempty"`
	ModelScopes           []string                `json:"supported_model_scopes,omitempty"`
	Name                  string                  `json:"name"`
	Description           string                  `json:"description"`
	Price                 float64                 `json:"price"`
	OriginalPrice         *float64                `json:"original_price,omitempty"`
	Currency              string                  `json:"currency,omitempty"`
	ValidityDays          int                     `json:"validity_days"`
	ValidityUnit          string                  `json:"validity_unit"`
	Features              string                  `json:"features"`
	ProductName           string                  `json:"product_name"`
	ForSale               bool                    `json:"for_sale"`
	SortOrder             int                     `json:"sort_order"`
	CreatedAt             time.Time               `json:"created_at,omitempty"`
	UpdatedAt             time.Time               `json:"updated_at,omitempty"`
}

func adminSubscriptionPlansForResponse(plans []*dbent.SubscriptionPlan, groupInfo map[int64]service.PlanGroupInfo) []AdminSubscriptionPlanResult {
	return adminSubscriptionPlansForResponseWithGroups(plans, groupInfo, nil, nil)
}

func adminSubscriptionPlansForResponseWithTemplates(
	plans []*dbent.SubscriptionPlan,
	groupInfo map[int64]service.PlanGroupInfo,
	planTemplates map[int64]service.PlanTemplateInfo,
) []AdminSubscriptionPlanResult {
	return adminSubscriptionPlansForResponseWithGroups(plans, groupInfo, planTemplates, nil)
}

func adminSubscriptionPlansForResponseWithGroups(
	plans []*dbent.SubscriptionPlan,
	groupInfo map[int64]service.PlanGroupInfo,
	planTemplates map[int64]service.PlanTemplateInfo,
	planGroupIDsMap map[int64][]int64,
) []AdminSubscriptionPlanResult {
	return adminSubscriptionPlansForResponseAll(plans, groupInfo, planTemplates, planGroupIDsMap, nil)
}

func adminSubscriptionPlansForResponseAll(
	plans []*dbent.SubscriptionPlan,
	groupInfo map[int64]service.PlanGroupInfo,
	planTemplates map[int64]service.PlanTemplateInfo,
	planGroupIDsMap map[int64][]int64,
	planDisplayGroupsMap map[int64][]service.PlanDisplayGroupSummary,
) []AdminSubscriptionPlanResult {
	result := make([]AdminSubscriptionPlanResult, 0, len(plans))
	for _, p := range plans {
		if p == nil {
			continue
		}
		gids := planGroupIDsMap[p.ID]
		if len(gids) == 0 && p.GroupID > 0 {
			gids = []int64{p.GroupID}
		}
		primaryGID := p.GroupID
		if len(gids) > 0 {
			primaryGID = gids[0]
		}
		gi := groupInfo[primaryGID]
		var summaries []AdminPlanGroupSummary
		if len(gids) > 0 {
			summaries = make([]AdminPlanGroupSummary, 0, len(gids))
			for _, gid := range gids {
				info, ok := groupInfo[gid]
				if !ok {
					continue
				}
				summaries = append(summaries, AdminPlanGroupSummary{
					ID:                 gid,
					Name:               info.Name,
					Platform:           info.Platform,
					SupportedPlatforms: append([]string(nil), info.SupportedPlatforms...),
					SubscriptionType:   info.SubscriptionType,
					Status:             info.Status,
					RateMultiplier:     info.RateMultiplier,
					PeakRateEnabled:    info.PeakRateEnabled,
					PeakStart:          info.PeakStart,
					PeakEnd:            info.PeakEnd,
					PeakRateMultiplier: info.PeakRateMultiplier,
					ModelScopes:        append([]string(nil), info.ModelScopes...),
				})
			}
		}
		displayGroups := planDisplayGroupsMap[p.ID]
		if displayGroups == nil {
			displayGroups = []service.PlanDisplayGroupSummary{}
		}
		displayGroupIDs := service.ExtractDisplayGroupIDs(displayGroups)
		item := AdminSubscriptionPlanResult{
			ID:                    int64(p.ID),
			GroupID:               primaryGID,
			GroupIDs:              gids,
			Groups:                summaries,
			DisplayGroupIDs:       displayGroupIDs,
			DisplayGroups:         displayGroups,
			GroupPlatform:         gi.Platform,
			GroupName:             gi.Name,
			GroupSubscriptionType: gi.SubscriptionType,
			GroupStatus:           gi.Status,
			RateMultiplier:        gi.RateMultiplier,
			DailyLimitUSD:         gi.DailyLimitUSD,
			WeeklyLimitUSD:        gi.WeeklyLimitUSD,
			MonthlyLimitUSD:       gi.MonthlyLimitUSD,
			HourlyLimitUSD:        gi.HourlyLimitUSD,
			HourlyWindowHours:     gi.HourlyWindowHours,
			ModelScopes:           gi.ModelScopes,
			Name:                  p.Name,
			Description:           p.Description,
			Price:                 p.Price,
			OriginalPrice:         p.OriginalPrice,
			Currency:              p.Currency,
			ValidityDays:          p.ValidityDays,
			ValidityUnit:          p.ValidityUnit,
			Features:              p.Features,
			ProductName:           p.ProductName,
			ForSale:               p.ForSale,
			SortOrder:             p.SortOrder,
			CreatedAt:             p.CreatedAt,
			UpdatedAt:             p.UpdatedAt,
		}
		if tpl, ok := planTemplates[p.ID]; ok {
			tid := tpl.TemplateID
			item.TemplateID = &tid
			item.TemplateName = tpl.TemplateName
			item.DailyLimitUSD = tpl.DailyLimitUSD
			item.WeeklyLimitUSD = tpl.WeeklyLimitUSD
			item.MonthlyLimitUSD = tpl.MonthlyLimitUSD
			item.HourlyLimitUSD = tpl.HourlyLimitUSD
			item.HourlyWindowHours = tpl.HourlyWindowHours
		}
		result = append(result, item)
	}
	return result
}

// CreatePlan creates a new subscription plan.
// POST /api/v1/admin/payment/plans
func (h *PaymentHandler) CreatePlan(c *gin.Context) {
	var req service.CreatePlanRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	plan, err := h.configService.CreatePlan(c.Request.Context(), req)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Created(c, plan)
}

// UpdatePlan updates an existing subscription plan.
// PUT /api/v1/admin/payment/plans/:id
func (h *PaymentHandler) UpdatePlan(c *gin.Context) {
	id, ok := parseIDParam(c, "id")
	if !ok {
		return
	}
	var req service.UpdatePlanRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	plan, err := h.configService.UpdatePlan(c.Request.Context(), id, req)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, plan)
}

// DeletePlan deletes a subscription plan.
// DELETE /api/v1/admin/payment/plans/:id
func (h *PaymentHandler) DeletePlan(c *gin.Context) {
	id, ok := parseIDParam(c, "id")
	if !ok {
		return
	}
	if err := h.configService.DeletePlan(c.Request.Context(), id); err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"message": "deleted"})
}

// --- Subscription Plan Display Groups ---

// ListPlanDisplayGroups returns all storefront display groups ordered by (sort_order ASC, id ASC).
// GET /api/v1/admin/payment/plan-display-groups
func (h *PaymentHandler) ListPlanDisplayGroups(c *gin.Context) {
	groups, err := h.configService.ListPlanDisplayGroups(c.Request.Context())
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, groups)
}

// CreatePlanDisplayGroup creates a new storefront display group (or returns the existing one when get_or_create is true).
// POST /api/v1/admin/payment/plan-display-groups
func (h *PaymentHandler) CreatePlanDisplayGroup(c *gin.Context) {
	var req service.CreatePlanDisplayGroupRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	group, err := h.configService.CreatePlanDisplayGroup(c.Request.Context(), req)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Created(c, group)
}

// UpdatePlanDisplayGroup updates a storefront display group's name and/or sort order.
// PUT /api/v1/admin/payment/plan-display-groups/:id
func (h *PaymentHandler) UpdatePlanDisplayGroup(c *gin.Context) {
	id, ok := parseIDParam(c, "id")
	if !ok {
		return
	}
	var req service.UpdatePlanDisplayGroupRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	group, err := h.configService.UpdatePlanDisplayGroup(c.Request.Context(), id, req)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, group)
}

// ReorderPlanDisplayGroups updates sort_order for all display groups according to ordered_ids.
// PUT /api/v1/admin/payment/plan-display-groups/reorder
func (h *PaymentHandler) ReorderPlanDisplayGroups(c *gin.Context) {
	var req service.ReorderPlanDisplayGroupsRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	groups, err := h.configService.ReorderPlanDisplayGroups(c.Request.Context(), req.OrderedIDs)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, groups)
}

// DeletePlanDisplayGroup deletes a storefront display group and unbinds all associated plans.
// DELETE /api/v1/admin/payment/plan-display-groups/:id
func (h *PaymentHandler) DeletePlanDisplayGroup(c *gin.Context) {
	id, ok := parseIDParam(c, "id")
	if !ok {
		return
	}
	if err := h.configService.DeletePlanDisplayGroup(c.Request.Context(), id); err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"message": "deleted"})
}

// --- Provider Instances ---

// ListProviders returns all payment provider instances.
// GET /api/v1/admin/payment/providers
func (h *PaymentHandler) ListProviders(c *gin.Context) {
	providers, err := h.configService.ListProviderInstancesWithConfig(c.Request.Context())
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, providers)
}

// CreateProvider creates a new payment provider instance.
// POST /api/v1/admin/payment/providers
func (h *PaymentHandler) CreateProvider(c *gin.Context) {
	var req service.CreateProviderInstanceRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	inst, err := h.configService.CreateProviderInstance(c.Request.Context(), req)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	h.paymentService.RefreshProviders(c.Request.Context())
	response.Created(c, inst)
}

// UpdateProvider updates an existing payment provider instance.
// PUT /api/v1/admin/payment/providers/:id
func (h *PaymentHandler) UpdateProvider(c *gin.Context) {
	id, ok := parseIDParam(c, "id")
	if !ok {
		return
	}
	var req service.UpdateProviderInstanceRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	inst, err := h.configService.UpdateProviderInstance(c.Request.Context(), id, req)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	h.paymentService.RefreshProviders(c.Request.Context())
	response.Success(c, inst)
}

// DeleteProvider deletes a payment provider instance.
// DELETE /api/v1/admin/payment/providers/:id
func (h *PaymentHandler) DeleteProvider(c *gin.Context) {
	id, ok := parseIDParam(c, "id")
	if !ok {
		return
	}
	if err := h.configService.DeleteProviderInstance(c.Request.Context(), id); err != nil {
		response.ErrorFrom(c, err)
		return
	}
	h.paymentService.RefreshProviders(c.Request.Context())
	response.Success(c, gin.H{"message": "deleted"})
}

// parseIDParam parses an int64 path parameter.
// Returns the parsed ID and true on success; on failure it writes a BadRequest response and returns false.
func parseIDParam(c *gin.Context, paramName string) (int64, bool) {
	id, err := strconv.ParseInt(c.Param(paramName), 10, 64)
	if err != nil {
		response.BadRequest(c, "Invalid "+paramName)
		return 0, false
	}
	return id, true
}

// --- Config ---

// GetConfig returns the payment configuration (admin view).
// GET /api/v1/admin/payment/config
func (h *PaymentHandler) GetConfig(c *gin.Context) {
	cfg, err := h.configService.GetPaymentConfig(c.Request.Context())
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, cfg)
}

// UpdateConfig updates the payment configuration.
// PUT /api/v1/admin/payment/config
func (h *PaymentHandler) UpdateConfig(c *gin.Context) {
	var req service.UpdatePaymentConfigRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	if err := h.configService.UpdatePaymentConfig(c.Request.Context(), req); err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"message": "updated"})
}
