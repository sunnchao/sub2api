package handler

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ip"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

// RequireNewAPIOrigin also protects direct API requests made with an existing
// session through a different hostname on the same deployment.
func (h *AuthHandler) RequireNewAPIOrigin(c *gin.Context) {
	conn, err := h.newAPIConnection(c.Request.Context())
	if err != nil || ((conn.Enabled || conn.LinkEnabled || conn.MigrationEnabled) && conn.RedirectURL != "" && !matchesNewAPIOrigin(c, conn.RedirectURL)) {
		c.Abort()
		response.ErrorFrom(c, service.ErrNewAPIConnectionChanged)
		return
	}
	c.Next()
}

func quoteKey(c *gin.Context, uid int64, key string) string {
	return fmt.Sprintf("newapi:quote:%d:%s:%s", uid, newAPISession(c), key)
}

func (h *AuthHandler) NewAPIQuote(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	user, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok || newAPISession(c) == "" {
		response.Unauthorized(c, "Sign in again")
		return
	}
	var in struct {
		Quota int64 `json:"amount_quota"`
	}
	if c.ShouldBindJSON(&in) != nil || in.Quota <= 0 {
		response.ErrorFrom(c, service.ErrNewAPIAmount)
		return
	}
	ctx := c.Request.Context()
	quote, err := h.newAPI.QuoteNewAPI(ctx, user.UserID, in.Quota)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	raw, err := json.Marshal(quote)
	if err != nil || h.oauthStateStore.Set(ctx, quoteKey(c, user.UserID, quote.Request.Key), raw, 5*time.Minute) != nil {
		response.ErrorFrom(c, service.ErrServiceUnavailable)
		return
	}
	response.Success(c, gin.H{"transaction_id": quote.Request.Key, "amount_quota": quote.Request.Quota, "amount_usd": quote.Request.USD, "credit": quote.Credit, "exchange_rate": quote.ExchangeRate, "subject": quote.Request.Subject, "target": quote.Request.Target, "site_name": quote.DisplayName})
}

type transferRequest struct {
	Key       string `json:"transaction_id" binding:"required,len=43"`
	Confirmed bool   `json:"confirmed"`
}

func (h *AuthHandler) NewAPIConfirm(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	user, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok || newAPISession(c) == "" {
		response.Unauthorized(c, "Sign in again")
		return
	}
	var in transferRequest
	if c.ShouldBindJSON(&in) != nil || !in.Confirmed {
		response.ErrorFrom(c, service.ErrNewAPIAmount)
		return
	}
	ctx := c.Request.Context()
	raw, err := h.oauthStateStore.GetDel(ctx, quoteKey(c, user.UserID, in.Key))
	if err != nil {
		// A duplicate confirmation may only read/reconcile its existing transaction.
		h.reconcileNewAPI(c, user.UserID, in.Key)
		return
	}
	var quote service.NewAPITransfer
	if json.Unmarshal(raw, &quote) != nil || quote.UserID != user.UserID || quote.Request.Key != in.Key {
		response.ErrorFrom(c, service.ErrNewAPIConnectionChanged)
		return
	}
	result, err := h.newAPI.ConfirmNewAPI(ctx, quote, ip.GetClientIP(c))
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, result)
}

func (h *AuthHandler) NewAPIReconcile(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	user, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "Sign in again")
		return
	}
	var in transferRequest
	if c.ShouldBindJSON(&in) != nil {
		response.Error(c, http.StatusBadRequest, "Invalid transaction")
		return
	}
	h.reconcileNewAPI(c, user.UserID, in.Key)
}

func (h *AuthHandler) reconcileNewAPI(c *gin.Context, userID int64, key string) {
	result, err := h.newAPI.ReconcileNewAPI(c.Request.Context(), userID, key)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, result)
}
