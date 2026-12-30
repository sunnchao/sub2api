package admin

import (
	"context"
	"log/slog"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/handler/dto"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"

	"github.com/gin-gonic/gin"
)

// AdminCreateUserAPIKeyRequest represents the request to create an API key for a specified user.
type AdminCreateUserAPIKeyRequest struct {
	BenefitMode   string   `json:"benefit_mode" binding:"omitempty,oneof=auto benefit_only"`
	Name          string   `json:"name" binding:"required"`
	GroupID       *int64   `json:"group_id"`
	GroupIDs      []int64  `json:"group_ids"`
	CustomKey     *string  `json:"custom_key"`
	IPWhitelist   []string `json:"ip_whitelist"`
	IPBlacklist   []string `json:"ip_blacklist"`
	Quota         *float64 `json:"quota"`
	ExpiresInDays *int     `json:"expires_in_days"`
	ExpiresAt     *string  `json:"expires_at"`
	RateLimit5h   *float64 `json:"rate_limit_5h"`
	RateLimit1d   *float64 `json:"rate_limit_1d"`
	RateLimit7d   *float64 `json:"rate_limit_7d"`
}

func validAdminAPIKeyLimit(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0) && v >= 0
}

func validateAdminCreateUserAPIKeyRequest(req AdminCreateUserAPIKeyRequest) (*time.Time, error) {
	if strings.TrimSpace(req.Name) == "" {
		return nil, infraerrors.BadRequest("API_KEY_NAME_REQUIRED", "name is required")
	}
	for _, field := range []struct {
		name string
		val  *float64
	}{
		{"quota", req.Quota},
		{"rate_limit_5h", req.RateLimit5h},
		{"rate_limit_1d", req.RateLimit1d},
		{"rate_limit_7d", req.RateLimit7d},
	} {
		if field.val != nil && !validAdminAPIKeyLimit(*field.val) {
			return nil, infraerrors.BadRequest("API_KEY_LIMIT_INVALID", "invalid "+field.name)
		}
	}

	var parsedExpiresAt *time.Time
	hasExpiresAt := req.ExpiresAt != nil && strings.TrimSpace(*req.ExpiresAt) != ""
	if req.ExpiresInDays != nil && hasExpiresAt {
		return nil, infraerrors.BadRequest("API_KEY_EXPIRY_CONFLICT", "expires_in_days and expires_at cannot both be set")
	}
	if req.ExpiresInDays != nil && *req.ExpiresInDays <= 0 {
		return nil, infraerrors.BadRequest("API_KEY_EXPIRY_INVALID", "expires_in_days must be greater than zero")
	}
	if hasExpiresAt {
		t, err := time.Parse(time.RFC3339, strings.TrimSpace(*req.ExpiresAt))
		if err != nil {
			return nil, infraerrors.BadRequest("API_KEY_EXPIRY_INVALID", "invalid expires_at format: "+err.Error())
		}
		if !t.After(time.Now()) {
			return nil, infraerrors.BadRequest("API_KEY_EXPIRY_INVALID", "expires_at must be in the future")
		}
		parsedExpiresAt = &t
	}
	return parsedExpiresAt, nil
}

func (h *AdminAPIKeyHandler) enrichAPIKeySupportedPlatforms(ctx context.Context, key *service.APIKey) {
	if h == nil || h.groupPlatformResolver == nil || key == nil {
		return
	}
	seen := make(map[int64]struct{})
	var unique []service.Group
	var refs []*service.Group
	visit := func(g *service.Group) {
		if g == nil || g.ID <= 0 || g.Platform != service.PlatformComposite {
			return
		}
		refs = append(refs, g)
		if _, ok := seen[g.ID]; ok {
			return
		}
		seen[g.ID] = struct{}{}
		unique = append(unique, *g)
	}
	visit(key.Group)
	for _, g := range key.Groups {
		visit(g)
	}
	if len(unique) == 0 {
		return
	}
	resolved, err := h.groupPlatformResolver.ResolveCompositeGroupPlatforms(ctx, unique)
	if err != nil {
		slog.Warn("admin_api_key_resolve_composite_platforms_failed", "error", err)
		return
	}
	for _, ref := range refs {
		if platforms := resolved[ref.ID]; len(platforms) > 0 {
			ref.SupportedPlatforms = append([]string(nil), platforms...)
		}
	}
}

// CreateForUser handles creating an API key for a target user.
// POST /api/v1/admin/users/:id/api-keys
func (h *AdminAPIKeyHandler) CreateForUser(c *gin.Context) {
	userID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || userID <= 0 {
		response.BadRequest(c, "Invalid user ID")
		return
	}
	if h.apiKeyService == nil {
		response.ErrorFrom(c, infraerrors.InternalServer("API_KEY_SERVICE_UNAVAILABLE", "api key service is not configured"))
		return
	}

	var req AdminCreateUserAPIKeyRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}
	expiresAt, err := validateAdminCreateUserAPIKeyRequest(req)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}

	input := service.AdminCreateAPIKeyInput{
		BenefitMode:   req.BenefitMode,
		Name:          req.Name,
		GroupID:       req.GroupID,
		GroupIDs:      req.GroupIDs,
		CustomKey:     req.CustomKey,
		IPWhitelist:   req.IPWhitelist,
		IPBlacklist:   req.IPBlacklist,
		ExpiresInDays: req.ExpiresInDays,
		ExpiresAt:     expiresAt,
	}
	if req.Quota != nil {
		input.Quota = *req.Quota
	}
	if req.RateLimit5h != nil {
		input.RateLimit5h = *req.RateLimit5h
	}
	if req.RateLimit1d != nil {
		input.RateLimit1d = *req.RateLimit1d
	}
	if req.RateLimit7d != nil {
		input.RateLimit7d = *req.RateLimit7d
	}

	idempotencyPayload := struct {
		UserID int64                        `json:"user_id"`
		Body   AdminCreateUserAPIKeyRequest `json:"body"`
	}{
		UserID: userID,
		Body:   req,
	}
	executeAdminIdempotentJSON(c, "admin.users.api_keys.create", idempotencyPayload, service.DefaultWriteIdempotencyTTL(), func(ctx context.Context) (any, error) {
		key, createErr := h.apiKeyService.AdminCreateForUser(ctx, userID, input)
		if createErr != nil {
			return nil, createErr
		}
		h.enrichAPIKeySupportedPlatforms(ctx, key)
		return dto.APIKeyFromService(key), nil
	})
}

// Delete handles soft-deleting a user's API key.
// DELETE /api/v1/admin/api-keys/:id
func (h *AdminAPIKeyHandler) Delete(c *gin.Context) {
	keyID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || keyID <= 0 {
		response.BadRequest(c, "Invalid API key ID")
		return
	}
	if h.apiKeyService == nil {
		response.ErrorFrom(c, infraerrors.InternalServer("API_KEY_SERVICE_UNAVAILABLE", "api key service is not configured"))
		return
	}

	if err := h.apiKeyService.AdminDelete(c.Request.Context(), keyID); err != nil {
		response.ErrorFrom(c, err)
		return
	}

	response.Success(c, gin.H{"message": "API key deleted successfully"})
}
