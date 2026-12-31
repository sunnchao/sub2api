package service

import (
	"context"
	"errors"
	"fmt"
	"html"
	"strings"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/ip"
)

var (
	ErrInvalidAPIKeyStatus  = infraerrors.BadRequest("INVALID_API_KEY_STATUS", "status must be active or inactive")
	ErrSubscriptionRequired = infraerrors.BadRequest("SUBSCRIPTION_REQUIRED", "user does not have an active subscription for this group")
)

// AdminCreateAPIKeyInput represents an administrator creating an API key for a target user.
type AdminCreateAPIKeyInput struct {
	BenefitMode   string
	Name          string
	GroupID       *int64
	GroupIDs      []int64
	CustomKey     *string
	IPWhitelist   []string
	IPBlacklist   []string
	Quota         float64
	ExpiresInDays *int
	ExpiresAt     *time.Time
	RateLimit5h   float64
	RateLimit1d   float64
	RateLimit7d   float64
}

func validateAdminCreateAPIKeyInput(req AdminCreateAPIKeyInput) (string, error) {
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return "", infraerrors.BadRequest("API_KEY_NAME_REQUIRED", "name is required")
	}
	for _, v := range []float64{req.Quota, req.RateLimit5h, req.RateLimit1d, req.RateLimit7d} {
		if err := validateAPIKeyLimit(v); err != nil {
			return "", err
		}
	}
	if req.ExpiresInDays != nil && req.ExpiresAt != nil {
		return "", infraerrors.BadRequest("API_KEY_EXPIRY_CONFLICT", "expires_in_days and expires_at cannot both be set")
	}
	if req.ExpiresInDays != nil && *req.ExpiresInDays <= 0 {
		return "", infraerrors.BadRequest("API_KEY_EXPIRY_INVALID", "expires_in_days must be greater than zero")
	}
	if req.ExpiresAt != nil && !req.ExpiresAt.After(time.Now()) {
		return "", infraerrors.BadRequest("API_KEY_EXPIRY_INVALID", "expires_at must be in the future")
	}
	return name, nil
}

func (s *APIKeyService) validateAdminOrderedAPIKeyGroups(ctx context.Context, user *User, orderedIDs []int64) ([]*Group, error) {
	if len(orderedIDs) == 0 {
		return nil, nil
	}
	groups := make([]*Group, 0, len(orderedIDs))
	for _, gid := range orderedIDs {
		group, err := s.groupRepo.GetByID(ctx, gid)
		if err != nil {
			if errors.Is(err, ErrGroupNotFound) {
				return nil, ErrGroupNotFound
			}
			return nil, fmt.Errorf("get group: %w", err)
		}
		if !group.IsActive() {
			return nil, infraerrors.BadRequest("GROUP_NOT_ACTIVE", "target group is not active")
		}
		if group.IsSubscriptionType() {
			if s.userSubRepo == nil {
				return nil, infraerrors.InternalServer("SUBSCRIPTION_REPOSITORY_UNAVAILABLE", "subscription repository is not configured")
			}
			if _, err := s.userSubRepo.GetActiveByUserIDAndGroupID(ctx, user.ID, group.ID); err != nil {
				if errors.Is(err, ErrSubscriptionNotFound) {
					return nil, ErrSubscriptionRequired
				}
				return nil, err
			}
		} else if !s.canUserBindGroupPermanent(ctx, user, group) {
			// Strict validation: admin creation never auto-grants allowed_groups or relies on temporary timed-open grants.
			return nil, ErrGroupNotAllowed
		}
		groups = append(groups, group)
	}
	return groups, nil
}

// AdminCreateForUser creates an API key on behalf of an administrator for the target user.
// It strictly validates group permissions without auto-granting allowed_groups and exempts
// admin operations from user-facing anti-abuse rate/count limits.
func (s *APIKeyService) AdminCreateForUser(ctx context.Context, userID int64, req AdminCreateAPIKeyInput) (*APIKey, error) {
	if userID <= 0 {
		return nil, infraerrors.BadRequest("INVALID_USER_ID", "invalid user ID")
	}
	if req.BenefitMode == "" {
		req.BenefitMode = "auto"
	}
	if req.BenefitMode != "auto" && req.BenefitMode != "benefit_only" {
		return nil, invalidBenefit("Invalid API key mode")
	}
	name, err := validateAdminCreateAPIKeyInput(req)
	if err != nil {
		return nil, err
	}

	user, err := s.userRepo.GetByID(ctx, userID)
	if err != nil {
		if errors.Is(err, ErrUserNotFound) {
			return nil, ErrUserNotFound
		}
		return nil, fmt.Errorf("get user: %w", err)
	}

	if len(req.IPWhitelist) > 0 {
		if invalid := ip.ValidateIPPatterns(req.IPWhitelist); len(invalid) > 0 {
			return nil, fmt.Errorf("%w: %v", ErrInvalidIPPattern, invalid)
		}
	}
	if len(req.IPBlacklist) > 0 {
		if invalid := ip.ValidateIPPatterns(req.IPBlacklist); len(invalid) > 0 {
			return nil, fmt.Errorf("%w: %v", ErrInvalidIPPattern, invalid)
		}
	}

	orderedGroupIDs, err := normalizeAPIKeyGroupIDs(req.GroupID, req.GroupIDs)
	if err != nil {
		return nil, err
	}
	orderedGroups, err := s.validateAdminOrderedAPIKeyGroups(ctx, user, orderedGroupIDs)
	if err != nil {
		return nil, err
	}

	var primaryGroupID *int64
	var primaryGroup *Group
	if len(orderedGroupIDs) > 0 {
		gid := orderedGroupIDs[0]
		primaryGroupID = &gid
		primaryGroup = orderedGroups[0]
	}

	var key string
	isCustomKey := req.CustomKey != nil && *req.CustomKey != ""
	if isCustomKey {
		if err := s.ValidateCustomKey(*req.CustomKey); err != nil {
			return nil, err
		}
		exists, err := s.apiKeyRepo.ExistsByKey(ctx, *req.CustomKey)
		if err != nil {
			return nil, fmt.Errorf("check key exists: %w", err)
		}
		if exists {
			return nil, ErrAPIKeyUnavailable
		}
		key = *req.CustomKey
	} else {
		key, err = s.GenerateKey()
		if err != nil {
			return nil, fmt.Errorf("generate key: %w", err)
		}
	}

	apiKey := &APIKey{
		BenefitMode: req.BenefitMode,
		UserID:      userID,
		Key:         key,
		Name:        html.EscapeString(name),
		GroupID:     primaryGroupID,
		Group:       primaryGroup,
		GroupIDs:    orderedGroupIDs,
		Groups:      orderedGroups,
		Status:      StatusAPIKeyActive,
		IPWhitelist: req.IPWhitelist,
		IPBlacklist: req.IPBlacklist,
		Quota:       req.Quota,
		QuotaUsed:   0,
		RateLimit5h: req.RateLimit5h,
		RateLimit1d: req.RateLimit1d,
		RateLimit7d: req.RateLimit7d,
	}

	if req.ExpiresAt != nil {
		expiresAt := *req.ExpiresAt
		apiKey.ExpiresAt = &expiresAt
	} else if req.ExpiresInDays != nil && *req.ExpiresInDays > 0 {
		expiresAt := time.Now().AddDate(0, 0, *req.ExpiresInDays)
		apiKey.ExpiresAt = &expiresAt
	}

	if err := s.apiKeyRepo.Create(ctx, apiKey); err != nil {
		if isCustomKey && errors.Is(err, ErrAPIKeyExists) {
			return nil, ErrAPIKeyUnavailable
		}
		return nil, fmt.Errorf("create api key: %w", err)
	}

	s.InvalidateAuthCacheByKey(ctx, apiKey.Key)
	s.compileAPIKeyIPRules(apiKey)

	return apiKey, nil
}

// AdminUpdateStatus toggles an API key between active and inactive without touching usage columns.
func (s *APIKeyService) AdminUpdateStatus(ctx context.Context, keyID int64, status string) (*APIKey, error) {
	if status != StatusAPIKeyActive && status != StatusAPIKeyInactive {
		return nil, ErrInvalidAPIKeyStatus
	}
	apiKey, err := s.apiKeyRepo.GetByID(ctx, keyID)
	if err != nil {
		if errors.Is(err, ErrAPIKeyNotFound) {
			return nil, ErrAPIKeyNotFound
		}
		return nil, fmt.Errorf("get api key: %w", err)
	}
	apiKey.Status = status
	if err := s.apiKeyRepo.Update(ctx, apiKey, APIKeyUpdateFields{Status: true}); err != nil {
		return nil, fmt.Errorf("update api key status: %w", err)
	}
	s.InvalidateAuthCacheByKey(ctx, apiKey.Key)
	s.compileAPIKeyIPRules(apiKey)
	apiKey.CurrentConcurrency = s.currentConcurrencyForAPIKey(ctx, apiKey.ID)
	return apiKey, nil
}

// AdminDelete soft-deletes any user's API key (tombstoned) and invalidates its caches.
func (s *APIKeyService) AdminDelete(ctx context.Context, keyID int64) error {
	key, _, err := s.apiKeyRepo.GetKeyAndOwnerID(ctx, keyID)
	if err != nil {
		if errors.Is(err, ErrAPIKeyNotFound) {
			return ErrAPIKeyNotFound
		}
		return fmt.Errorf("get api key: %w", err)
	}
	if err := s.apiKeyRepo.DeleteWithAudit(ctx, keyID); err != nil {
		return fmt.Errorf("delete api key: %w", err)
	}
	s.InvalidateAuthCacheByKey(ctx, key)
	s.lastUsedTouchL1.Delete(keyID)
	if s.rateLimitCacheInvalid != nil {
		_ = s.rateLimitCacheInvalid.InvalidateAPIKeyRateLimit(ctx, keyID)
	}
	return nil
}
