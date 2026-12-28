package admin

import (
	"context"
	"strconv"

	"github.com/Wei-Shaw/sub2api/internal/handler/dto"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"

	"github.com/gin-gonic/gin"
)

// CompositeGroupPlatformResolver resolves concrete upstream platforms covered by composite groups.
type CompositeGroupPlatformResolver interface {
	ResolveCompositeGroupPlatforms(ctx context.Context, groups []service.Group) (map[int64][]string, error)
}

// AdminAPIKeyHandler handles admin API key management
type AdminAPIKeyHandler struct {
	adminService          service.AdminService
	apiKeyService         *service.APIKeyService
	groupPlatformResolver CompositeGroupPlatformResolver
}

// NewAdminAPIKeyHandler creates a new admin API key handler
func NewAdminAPIKeyHandler(adminService service.AdminService) *AdminAPIKeyHandler {
	return &AdminAPIKeyHandler{
		adminService: adminService,
	}
}

// SetAPIKeyService injects APIKeyService for admin create/status/delete operations.
func (h *AdminAPIKeyHandler) SetAPIKeyService(svc *service.APIKeyService) {
	if h == nil {
		return
	}
	h.apiKeyService = svc
}

// SetGroupPlatformResolver injects composite group platform resolver.
func (h *AdminAPIKeyHandler) SetGroupPlatformResolver(resolver CompositeGroupPlatformResolver) {
	if h == nil {
		return
	}
	h.groupPlatformResolver = resolver
}

// AdminUpdateAPIKeyGroupRequest represents the request to update an API key.
type AdminUpdateAPIKeyGroupRequest struct {
	GroupID             *int64  `json:"group_id"`                               // nil=不修改, 0=解绑, >0=绑定到目标分组
	Status              *string `json:"status" binding:"omitempty,oneof=active inactive"`
	ResetRateLimitUsage *bool   `json:"reset_rate_limit_usage"`                 // true=重置 5h/1d/7d 限速用量
}

// UpdateGroup handles updating an API key's admin-managed fields.
// PUT /api/v1/admin/api-keys/:id
func (h *AdminAPIKeyHandler) UpdateGroup(c *gin.Context) {
	keyID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		response.BadRequest(c, "Invalid API key ID")
		return
	}

	var req AdminUpdateAPIKeyGroupRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid request: "+err.Error())
		return
	}

	if req.Status != nil && h.apiKeyService == nil {
		response.ErrorFrom(c, infraerrors.InternalServer("API_KEY_SERVICE_UNAVAILABLE", "api key service is not configured"))
		return
	}

	var resetKey *service.APIKey
	if req.ResetRateLimitUsage != nil && *req.ResetRateLimitUsage {
		resetKey, err = h.adminService.AdminResetAPIKeyRateLimitUsage(c.Request.Context(), keyID)
		if err != nil {
			response.ErrorFrom(c, err)
			return
		}
	}

	var result *service.AdminUpdateAPIKeyGroupIDResult
	if req.GroupID != nil || req.Status == nil {
		result, err = h.adminService.AdminUpdateAPIKeyGroupID(c.Request.Context(), keyID, req.GroupID)
		if err != nil {
			response.ErrorFrom(c, err)
			return
		}
		if resetKey != nil && req.GroupID == nil {
			result.APIKey = resetKey
		}
	}

	if req.Status != nil {
		statusKey, statusErr := h.apiKeyService.AdminUpdateStatus(c.Request.Context(), keyID, *req.Status)
		if statusErr != nil {
			response.ErrorFrom(c, statusErr)
			return
		}
		if result == nil {
			result = &service.AdminUpdateAPIKeyGroupIDResult{APIKey: statusKey}
		} else {
			result.APIKey = statusKey
		}
	}

	h.enrichAPIKeySupportedPlatforms(c.Request.Context(), result.APIKey)

	resp := struct {
		APIKey                 *dto.APIKey `json:"api_key"`
		AutoGrantedGroupAccess bool        `json:"auto_granted_group_access"`
		GrantedGroupID         *int64      `json:"granted_group_id,omitempty"`
		GrantedGroupName       string      `json:"granted_group_name,omitempty"`
	}{
		APIKey:                 dto.APIKeyFromService(result.APIKey),
		AutoGrantedGroupAccess: result.AutoGrantedGroupAccess,
		GrantedGroupID:         result.GrantedGroupID,
		GrantedGroupName:       result.GrantedGroupName,
	}
	response.Success(c, resp)
}
