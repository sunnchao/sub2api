package routes

import (
	"time"

	"github.com/Wei-Shaw/sub2api/internal/handler"
	"github.com/Wei-Shaw/sub2api/internal/handler/admin"
	ratelimit "github.com/Wei-Shaw/sub2api/internal/middleware"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"

	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
)

// publicOrderVerifyRateLimit caps anonymous legacy out_trade_no lookups per
// client IP. The payment result page polls at most a handful of times per
// order, so this leaves ample headroom for real users while making
// out_trade_no enumeration impractical.
const (
	publicOrderVerifyRateLimit       = 20
	publicOrderVerifyRateLimitWindow = time.Minute
)

// RegisterPaymentRoutes registers all payment-related routes:
// user-facing endpoints, webhook endpoints, and admin endpoints.
func RegisterPaymentRoutes(
	v1 *gin.RouterGroup,
	paymentHandler *handler.PaymentHandler,
	webhookHandler *handler.PaymentWebhookHandler,
	adminPaymentHandler *admin.PaymentHandler,
	jwtAuth middleware.JWTAuthMiddleware,
	adminAuth middleware.AdminAuthMiddleware,
	auditLog middleware.AuditLogMiddleware,
	settingService *service.SettingService,
	panelRateLimiter *middleware.PanelRateLimiter,
	redisClient *redis.Client,
) {
	// --- User-facing payment endpoints (authenticated) ---
	authenticated := v1.Group("/payment")
	authenticated.Use(gin.HandlerFunc(jwtAuth))
	authenticated.Use(middleware.BackendModeUserGuard(settingService))
	// 面板全局按用户限流
	authenticated.Use(panelRateLimiter.Global())
	{
		authenticated.GET("/config", paymentHandler.GetPaymentConfig)
		authenticated.GET("/checkout-info", paymentHandler.GetCheckoutInfo)
		authenticated.POST("/terms/confirm", paymentHandler.ConfirmPaymentTerms)
		authenticated.GET("/plans", paymentHandler.GetPlans)
		authenticated.GET("/limits", paymentHandler.GetLimits)

		orders := authenticated.Group("/orders")
		{
			orders.POST("", paymentHandler.CreateOrder)
			orders.POST("/verify", paymentHandler.VerifyOrder)
			orders.GET("/my", paymentHandler.GetMyOrders)
			orders.GET("/:id", paymentHandler.GetOrder)
			orders.POST("/:id/cancel", paymentHandler.CancelOrder)
			orders.POST("/:id/refund-request", paymentHandler.RequestRefund)
			orders.GET("/refund-eligible-providers", paymentHandler.GetRefundEligibleProviders)
		}
	}

	authenticated.POST("/benefits/preview", paymentHandler.PreviewBenefits)
	benefits := v1.Group("/benefits", gin.HandlerFunc(jwtAuth), middleware.BackendModeUserGuard(settingService), panelRateLimiter.Global())
	benefits.GET("", paymentHandler.MarketingList("packs", false))
	for _, kind := range []string{"orders", "grants", "ledger", "usage", "summary"} {
		benefits.GET("/"+kind, paymentHandler.MarketingList(kind, false))
	}
	benefits.POST("/grants/:id/choose", paymentHandler.ChooseBenefit)
	benefits.GET("/timed-open", paymentHandler.ListUserTimedOpen)
	marketing := v1.Group("/admin/marketing", gin.HandlerFunc(adminAuth), panelRateLimiter.Global(), gin.HandlerFunc(auditLog), middleware.AdminComplianceGuard(settingService))
	for _, kind := range []string{"campaigns", "templates", "grants", "packs", "stats", "audit", "exceptions"} {
		marketing.GET("/"+kind, paymentHandler.MarketingList(kind, true))
	}
	for _, action := range []string{"campaigns", "templates", "simulate", "refund-preview", "publish", "pause", "end", "retry", "verify", "resolve", "adjust", "freeze", "unfreeze", "revoke", "release", "meter", "resume"} {
		marketing.POST("/"+action, paymentHandler.MarketingEdit(action))
	}
	marketing.POST("/timed-open/preview-schedule", paymentHandler.PreviewTimedOpenSchedule)
	marketing.GET("/timed-open/:id/schedules", paymentHandler.ListTimedOpenSchedules)
	marketing.POST("/timed-open/:id/schedules/override", paymentHandler.OverrideTimedOpenSchedule)
	marketing.POST("/timed-open/:id/schedules/regenerate", paymentHandler.RegenerateTimedOpenSchedule)
	marketing.POST("/timed-open/:id/emergency-toggle", paymentHandler.EmergencyToggleTimedOpen)
	marketing.GET("/timed-open/stats", paymentHandler.GetTimedOpenStats)
	// --- Public payment endpoints (no auth) ---
	// Signed resume-token recovery is the preferred public lookup path.
	// The legacy anonymous out_trade_no verify endpoint remains available as a
	// persisted-state compatibility path for staggered upgrades.
	// The anonymous verify endpoint is IP rate-limited to prevent out_trade_no
	// enumeration. It fails open on Redis errors so an outage never blocks a
	// user who is mid-payment from seeing their result.
	publicRateLimiter := ratelimit.NewRateLimiter(redisClient)
	public := v1.Group("/payment/public")
	{
		public.POST("/orders/verify",
			publicRateLimiter.Limit("payment-public-order-verify", publicOrderVerifyRateLimit, publicOrderVerifyRateLimitWindow),
			paymentHandler.VerifyOrderPublic)
		public.POST("/orders/resolve", paymentHandler.ResolveOrderPublicByResumeToken)
	}

	// --- Webhook endpoints (no auth) ---
	webhook := v1.Group("/payment/webhook")
	{
		// EasyPay sends GET callbacks with query params
		webhook.GET("/easypay", webhookHandler.EasyPayNotify)
		webhook.POST("/easypay", webhookHandler.EasyPayNotify)
		webhook.POST("/alipay", webhookHandler.AlipayNotify)
		webhook.POST("/wxpay", webhookHandler.WxpayNotify)
		webhook.POST("/stripe", webhookHandler.StripeWebhook)
		webhook.POST("/airwallex", webhookHandler.AirwallexWebhook)
	}

	// --- Admin payment endpoints (admin auth) ---
	adminGroup := v1.Group("/admin/payment")
	adminGroup.Use(gin.HandlerFunc(adminAuth))
	adminGroup.Use(panelRateLimiter.Global())
	adminGroup.Use(gin.HandlerFunc(auditLog))
	adminGroup.Use(middleware.AdminComplianceGuard(settingService))
	{
		// Dashboard
		adminGroup.GET("/dashboard", adminPaymentHandler.GetDashboard)

		// Config
		adminGroup.GET("/config", adminPaymentHandler.GetConfig)
		adminGroup.PUT("/config", adminPaymentHandler.UpdateConfig)

		// Orders
		adminOrders := adminGroup.Group("/orders")
		{
			adminOrders.GET("", adminPaymentHandler.ListOrders)
			adminOrders.GET("/:id", adminPaymentHandler.GetOrderDetail)
			adminOrders.POST("/:id/cancel", adminPaymentHandler.CancelOrder)
			adminOrders.POST("/:id/retry", adminPaymentHandler.RetryFulfillment)
			adminOrders.POST("/:id/refund", adminPaymentHandler.ProcessRefund)
			adminOrders.POST("/:id/refund/query", adminPaymentHandler.QueryAndFinalizeRefund)
		}

		// Subscription Plans
		plans := adminGroup.Group("/plans")
		{
			plans.GET("", adminPaymentHandler.ListPlans)
			plans.POST("", adminPaymentHandler.CreatePlan)
			plans.PUT("/:id", adminPaymentHandler.UpdatePlan)
			plans.DELETE("/:id", adminPaymentHandler.DeletePlan)
		}

		// Subscription Plan Display Groups (storefront checkout filter tabs)
		planDisplayGroups := adminGroup.Group("/plan-display-groups")
		{
			planDisplayGroups.GET("", adminPaymentHandler.ListPlanDisplayGroups)
			planDisplayGroups.POST("", adminPaymentHandler.CreatePlanDisplayGroup)
			planDisplayGroups.PUT("/reorder", adminPaymentHandler.ReorderPlanDisplayGroups)
			planDisplayGroups.PUT("/:id", adminPaymentHandler.UpdatePlanDisplayGroup)
			planDisplayGroups.DELETE("/:id", adminPaymentHandler.DeletePlanDisplayGroup)
		}

		// Provider Instances
		providers := adminGroup.Group("/providers")
		{
			providers.GET("", adminPaymentHandler.ListProviders)
			providers.POST("", adminPaymentHandler.CreateProvider)
			providers.PUT("/:id", adminPaymentHandler.UpdateProvider)
			providers.DELETE("/:id", adminPaymentHandler.DeleteProvider)
		}
	}
}
