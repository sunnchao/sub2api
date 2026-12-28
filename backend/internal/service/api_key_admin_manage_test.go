package service

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/stretchr/testify/require"
)

type adminManageAPIKeyRepoStub struct {
	APIKeyRepository
	byID       map[int64]*APIKey
	exists     map[string]bool
	nextID     int64
	createErr  error
	deleteErr  error
	created    []*APIKey
	updated    []*APIKey
	updateMask []APIKeyUpdateFields
	deletedIDs []int64
}

func (r *adminManageAPIKeyRepoStub) Create(_ context.Context, key *APIKey) error {
	if r.createErr != nil {
		return r.createErr
	}
	r.nextID++
	key.ID = r.nextID
	if r.byID == nil {
		r.byID = make(map[int64]*APIKey)
	}
	cp := *key
	r.byID[key.ID] = &cp
	r.created = append(r.created, &cp)
	if r.exists == nil {
		r.exists = make(map[string]bool)
	}
	r.exists[key.Key] = true
	return nil
}

func (r *adminManageAPIKeyRepoStub) ExistsByKey(_ context.Context, key string) (bool, error) {
	return r.exists[key], nil
}

func (r *adminManageAPIKeyRepoStub) GetByID(_ context.Context, id int64) (*APIKey, error) {
	k, ok := r.byID[id]
	if !ok {
		return nil, ErrAPIKeyNotFound
	}
	cp := *k
	return &cp, nil
}

func (r *adminManageAPIKeyRepoStub) GetKeyAndOwnerID(_ context.Context, id int64) (string, int64, error) {
	k, ok := r.byID[id]
	if !ok {
		return "", 0, ErrAPIKeyNotFound
	}
	return k.Key, k.UserID, nil
}

func (r *adminManageAPIKeyRepoStub) Update(_ context.Context, key *APIKey, fields APIKeyUpdateFields) error {
	cp := *key
	r.byID[key.ID] = &cp
	r.updated = append(r.updated, &cp)
	r.updateMask = append(r.updateMask, fields)
	return nil
}

func (r *adminManageAPIKeyRepoStub) DeleteWithAudit(_ context.Context, id int64) error {
	r.deletedIDs = append(r.deletedIDs, id)
	if r.deleteErr != nil {
		return r.deleteErr
	}
	delete(r.byID, id)
	return nil
}

func (r *adminManageAPIKeyRepoStub) CountByUserID(context.Context, int64) (int64, error) {
	panic("admin create must not check MaxActivePerUser")
}

type adminManageUserRepoStub struct {
	UserRepository
	users         map[int64]*User
	addGroupCalls int
}

func (r *adminManageUserRepoStub) GetByID(_ context.Context, id int64) (*User, error) {
	u, ok := r.users[id]
	if !ok {
		return nil, ErrUserNotFound
	}
	return u, nil
}

func (r *adminManageUserRepoStub) AddGroupToAllowedGroups(context.Context, int64, int64) error {
	r.addGroupCalls++
	return errors.New("AddGroupToAllowedGroups must not be called")
}

type adminManageGroupRepoStub struct {
	GroupRepository
	groups map[int64]*Group
}

func (r *adminManageGroupRepoStub) GetByID(_ context.Context, id int64) (*Group, error) {
	g, ok := r.groups[id]
	if !ok {
		return nil, ErrGroupNotFound
	}
	return g, nil
}

type adminManageSubRepoStub struct {
	UserSubscriptionRepository
	active map[int64]map[int64]*UserSubscription
}

func (r *adminManageSubRepoStub) GetActiveByUserIDAndGroupID(_ context.Context, userID, groupID int64) (*UserSubscription, error) {
	if r.active != nil {
		if byGroup, ok := r.active[userID]; ok {
			if sub, ok := byGroup[groupID]; ok && sub != nil {
				return sub, nil
			}
		}
	}
	return nil, ErrSubscriptionNotFound
}

type adminManageCacheStub struct {
	APIKeyCache
	deleteKeys      []string
	publishedKeys   []string
	attemptIncCalls int
	createIncCalls  int
}

func (c *adminManageCacheStub) GetCreateAttemptCount(context.Context, int64) (int, error) {
	return 999, nil // Must be ignored for admin create
}

func (c *adminManageCacheStub) IncrementCreateAttemptCount(context.Context, int64) error {
	c.attemptIncCalls++
	return nil
}

func (c *adminManageCacheStub) IncrementCreateCount(context.Context, int64, time.Duration) (int64, error) {
	c.createIncCalls++
	return 999, nil // Must be ignored for admin create
}

func (c *adminManageCacheStub) DeleteAuthCache(_ context.Context, key string) error {
	c.deleteKeys = append(c.deleteKeys, key)
	return nil
}

func (c *adminManageCacheStub) PublishAuthCacheInvalidation(_ context.Context, key string) error {
	c.publishedKeys = append(c.publishedKeys, key)
	return nil
}

type adminManageRateLimitInvalidatorStub struct {
	invalidatedIDs []int64
}

func (s *adminManageRateLimitInvalidatorStub) InvalidateAPIKeyRateLimit(_ context.Context, keyID int64) error {
	s.invalidatedIDs = append(s.invalidatedIDs, keyID)
	return nil
}

func newAdminManageTestService() (
	*APIKeyService,
	*adminManageAPIKeyRepoStub,
	*adminManageUserRepoStub,
	*adminManageGroupRepoStub,
	*adminManageSubRepoStub,
	*adminManageCacheStub,
	*adminManageRateLimitInvalidatorStub,
) {
	keyRepo := &adminManageAPIKeyRepoStub{byID: make(map[int64]*APIKey), exists: make(map[string]bool)}
	userRepo := &adminManageUserRepoStub{users: map[int64]*User{
		1: {ID: 1, Status: StatusActive, Role: RoleUser, AllowedGroups: []int64{10}},
		2: {ID: 2, Status: StatusActive, Role: RoleUser, RestrictPublicGroups: true, AllowedGroups: []int64{1}},
		3: {ID: 3, Status: StatusDisabled, Role: RoleUser},
	}}
	groupRepo := &adminManageGroupRepoStub{groups: map[int64]*Group{
		1:  {ID: 1, Name: "Public-A", Platform: PlatformAnthropic, Status: StatusActive, SubscriptionType: SubscriptionTypeStandard},
		2:  {ID: 2, Name: "Public-B", Platform: PlatformOpenAI, Status: StatusActive, SubscriptionType: SubscriptionTypeStandard},
		3:  {ID: 3, Name: "Inactive", Platform: PlatformOpenAI, Status: StatusDisabled, SubscriptionType: SubscriptionTypeStandard},
		10: {ID: 10, Name: "Exclusive-Allowed", Platform: PlatformGemini, Status: StatusActive, IsExclusive: true, SubscriptionType: SubscriptionTypeStandard},
		20: {ID: 20, Name: "Exclusive-Forbidden", Platform: PlatformGrok, Status: StatusActive, IsExclusive: true, SubscriptionType: SubscriptionTypeStandard},
		30: {ID: 30, Name: "Sub-Group", Platform: PlatformOpenAI, Status: StatusActive, SubscriptionType: SubscriptionTypeSubscription},
	}}
	subRepo := &adminManageSubRepoStub{active: map[int64]map[int64]*UserSubscription{
		1: {30: {ID: 90, UserID: 1, GroupID: 30, Status: SubscriptionStatusActive, ExpiresAt: time.Now().Add(24 * time.Hour)}},
	}}
	cache := &adminManageCacheStub{}
	rlInv := &adminManageRateLimitInvalidatorStub{}
	cfg := &config.Config{}
	cfg.APIKeyCreate.MaxActivePerUser = 1
	cfg.APIKeyCreate.MaxPerUserPerHour = 1
	svc := NewAPIKeyService(keyRepo, userRepo, groupRepo, subRepo, nil, cache, cfg)
	svc.SetRateLimitCacheInvalidator(rlInv)
	return svc, keyRepo, userRepo, groupRepo, subRepo, cache, rlInv
}

func TestAPIKeyService_AdminCreateForUser_MultiGroupAndLimitsExempt(t *testing.T) {
	svc, keyRepo, userRepo, _, _, cache, _ := newAdminManageTestService()
	expiresAt := time.Now().Add(48 * time.Hour).UTC().Truncate(time.Second)

	key, err := svc.AdminCreateForUser(context.Background(), 1, AdminCreateAPIKeyInput{
		Name:        "  ops-multi-key  ",
		GroupIDs:    []int64{30, 1, 10, 1},
		IPWhitelist: []string{"192.168.1.0/24"},
		IPBlacklist: []string{"10.0.0.1"},
		Quota:       100,
		ExpiresAt:   &expiresAt,
		RateLimit5h: 10,
		RateLimit1d: 25,
		RateLimit7d: 50,
	})
	require.NoError(t, err)
	require.Equal(t, int64(1), key.UserID)
	require.Equal(t, "ops-multi-key", key.Name)
	require.Equal(t, StatusAPIKeyActive, key.Status)
	require.True(t, strings.HasPrefix(key.Key, "sk-"))
	require.Equal(t, []int64{30, 1, 10}, key.GroupIDs)
	require.NotNil(t, key.GroupID)
	require.Equal(t, int64(30), *key.GroupID)
	require.Equal(t, 100.0, key.Quota)
	require.Equal(t, 10.0, key.RateLimit5h)
	require.Equal(t, 25.0, key.RateLimit1d)
	require.Equal(t, 50.0, key.RateLimit7d)
	require.NotNil(t, key.ExpiresAt)
	require.True(t, key.ExpiresAt.Equal(expiresAt))
	require.Len(t, keyRepo.created, 1)
	require.Zero(t, userRepo.addGroupCalls)
	require.Zero(t, cache.createIncCalls)
	require.Zero(t, cache.attemptIncCalls)
	require.Equal(t, []string{svc.authCacheKey(key.Key)}, cache.deleteKeys)
}

func TestAPIKeyService_AdminCreateForUser_StrictGroupValidation(t *testing.T) {
	ctx := context.Background()
	svc, keyRepo, userRepo, _, _, _, _ := newAdminManageTestService()

	// Unauthorized exclusive standard group -> 403 GROUP_NOT_ALLOWED (no auto-grant)
	_, err := svc.AdminCreateForUser(ctx, 1, AdminCreateAPIKeyInput{
		Name:     "exclusive-denied",
		GroupIDs: []int64{1, 20},
	})
	require.ErrorIs(t, err, ErrGroupNotAllowed)
	require.Equal(t, 403, infraerrors.Code(err))
	require.Zero(t, userRepo.addGroupCalls)
	require.Empty(t, keyRepo.created)

	// Restricted user binding unauthorized public group -> 403 GROUP_NOT_ALLOWED
	publicB := int64(2)
	_, err = svc.AdminCreateForUser(ctx, 2, AdminCreateAPIKeyInput{
		Name:    "restricted-public-denied",
		GroupID: &publicB,
	})
	require.ErrorIs(t, err, ErrGroupNotAllowed)
	require.Zero(t, userRepo.addGroupCalls)

	// Restricted user binding allowed public group -> OK
	publicA := int64(1)
	created, err := svc.AdminCreateForUser(ctx, 2, AdminCreateAPIKeyInput{
		Name:    "restricted-public-ok",
		GroupID: &publicA,
	})
	require.NoError(t, err)
	require.Equal(t, int64(1), *created.GroupID)

	// Subscription group without active subscription -> 400 SUBSCRIPTION_REQUIRED
	subGroup := int64(30)
	_, err = svc.AdminCreateForUser(ctx, 2, AdminCreateAPIKeyInput{
		Name:    "sub-denied",
		GroupID: &subGroup,
	})
	require.ErrorIs(t, err, ErrSubscriptionRequired)
	require.Equal(t, 400, infraerrors.Code(err))

	// Inactive group -> 400 GROUP_NOT_ACTIVE
	inactive := int64(3)
	_, err = svc.AdminCreateForUser(ctx, 1, AdminCreateAPIKeyInput{
		Name:    "inactive-denied",
		GroupID: &inactive,
	})
	require.Equal(t, "GROUP_NOT_ACTIVE", infraerrors.Reason(err))

	// Non-existent group -> 404 GROUP_NOT_FOUND
	missing := int64(999)
	_, err = svc.AdminCreateForUser(ctx, 1, AdminCreateAPIKeyInput{
		Name:    "missing-group",
		GroupID: &missing,
	})
	require.ErrorIs(t, err, ErrGroupNotFound)
	require.Equal(t, 404, infraerrors.Code(err))
}

func TestAPIKeyService_AdminCreateForUser_UserStateAndExpiry(t *testing.T) {
	ctx := context.Background()
	svc, _, _, _, _, _, _ := newAdminManageTestService()

	// Disabled user is allowed to have keys created
	k, err := svc.AdminCreateForUser(ctx, 3, AdminCreateAPIKeyInput{Name: "disabled-user-key"})
	require.NoError(t, err)
	require.Equal(t, int64(3), k.UserID)

	// Missing user -> 404
	_, err = svc.AdminCreateForUser(ctx, 404, AdminCreateAPIKeyInput{Name: "missing-user"})
	require.ErrorIs(t, err, ErrUserNotFound)
	require.Equal(t, 404, infraerrors.Code(err))

	// Conflicting expiry fields -> 400
	days := 7
	future := time.Now().Add(24 * time.Hour)
	_, err = svc.AdminCreateForUser(ctx, 1, AdminCreateAPIKeyInput{
		Name:          "conflict-expiry",
		ExpiresInDays: &days,
		ExpiresAt:     &future,
	})
	require.Equal(t, "API_KEY_EXPIRY_CONFLICT", infraerrors.Reason(err))

	// Past expires_at -> 400
	past := time.Now().Add(-time.Minute)
	_, err = svc.AdminCreateForUser(ctx, 1, AdminCreateAPIKeyInput{
		Name:      "past-expiry",
		ExpiresAt: &past,
	})
	require.Equal(t, "API_KEY_EXPIRY_INVALID", infraerrors.Reason(err))

	// Empty name after trim -> 400
	_, err = svc.AdminCreateForUser(ctx, 1, AdminCreateAPIKeyInput{Name: "   "})
	require.Equal(t, "API_KEY_NAME_REQUIRED", infraerrors.Reason(err))
}

func TestAPIKeyService_AdminCreateForUser_CustomKeyValidation(t *testing.T) {
	ctx := context.Background()
	svc, keyRepo, _, _, _, cache, _ := newAdminManageTestService()
	keyRepo.exists["sk-existing-0123456789"] = true

	short := "sk-short"
	_, err := svc.AdminCreateForUser(ctx, 1, AdminCreateAPIKeyInput{Name: "k", CustomKey: &short})
	require.ErrorIs(t, err, ErrAPIKeyTooShort)

	tooLong := strings.Repeat("a", MaxAPIKeyCredentialBytes+1)
	_, err = svc.AdminCreateForUser(ctx, 1, AdminCreateAPIKeyInput{Name: "k", CustomKey: &tooLong})
	require.ErrorIs(t, err, ErrAPIKeyTooLong)

	invalidChars := "sk-invalid key!0123456789"
	_, err = svc.AdminCreateForUser(ctx, 1, AdminCreateAPIKeyInput{Name: "k", CustomKey: &invalidChars})
	require.ErrorIs(t, err, ErrAPIKeyInvalidChars)

	colliding := "sk-existing-0123456789"
	_, err = svc.AdminCreateForUser(ctx, 1, AdminCreateAPIKeyInput{Name: "k", CustomKey: &colliding})
	require.ErrorIs(t, err, ErrAPIKeyUnavailable)
	require.Zero(t, cache.attemptIncCalls, "admin collision must not penalize user rate limit bucket")

	// Boundary lengths: 16 and 128 succeed
	len16 := strings.Repeat("b", 16)
	k16, err := svc.AdminCreateForUser(ctx, 1, AdminCreateAPIKeyInput{Name: "k16", CustomKey: &len16})
	require.NoError(t, err)
	require.Equal(t, len16, k16.Key)

	len128 := strings.Repeat("c", MaxAPIKeyCredentialBytes)
	k128, err := svc.AdminCreateForUser(ctx, 1, AdminCreateAPIKeyInput{Name: "k128", CustomKey: &len128})
	require.NoError(t, err)
	require.Equal(t, len128, k128.Key)
}

func TestAPIKeyService_AdminUpdateStatusAndDelete(t *testing.T) {
	ctx := context.Background()
	svc, keyRepo, _, _, _, cache, rlInv := newAdminManageTestService()
	keyRepo.byID[55] = &APIKey{ID: 55, UserID: 99, Key: "sk-admin-manage-55", Status: StatusAPIKeyActive, QuotaUsed: 12.34}

	// Invalid status rejected
	_, err := svc.AdminUpdateStatus(ctx, 55, "disabled")
	require.ErrorIs(t, err, ErrInvalidAPIKeyStatus)

	// Missing key returns 404
	_, err = svc.AdminUpdateStatus(ctx, 999, StatusAPIKeyInactive)
	require.ErrorIs(t, err, ErrAPIKeyNotFound)

	// Toggle inactive only updates Status column and invalidates auth cache
	updated, err := svc.AdminUpdateStatus(ctx, 55, StatusAPIKeyInactive)
	require.NoError(t, err)
	require.Equal(t, StatusAPIKeyInactive, updated.Status)
	require.Equal(t, []APIKeyUpdateFields{{Status: true}}, keyRepo.updateMask)
	require.Equal(t, []string{svc.authCacheKey("sk-admin-manage-55")}, cache.deleteKeys)

	// Toggle back active
	updated, err = svc.AdminUpdateStatus(ctx, 55, StatusAPIKeyActive)
	require.NoError(t, err)
	require.Equal(t, StatusAPIKeyActive, updated.Status)

	// Admin delete skips ownership check, invalidates auth + rate limit cache, clears debounce
	svc.lastUsedTouchL1.Store(int64(55), time.Now())
	require.NoError(t, svc.AdminDelete(ctx, 55))
	require.Equal(t, []int64{55}, keyRepo.deletedIDs)
	require.Equal(t, []int64{55}, rlInv.invalidatedIDs)
	_, stillExists := svc.lastUsedTouchL1.Load(int64(55))
	require.False(t, stillExists)

	// Second delete returns 404
	err = svc.AdminDelete(ctx, 55)
	require.ErrorIs(t, err, ErrAPIKeyNotFound)

	// Delete failure must not invalidate auth cache
	keyRepo.byID[56] = &APIKey{ID: 56, UserID: 99, Key: "sk-admin-manage-56", Status: StatusAPIKeyActive}
	keyRepo.deleteErr = errors.New("db error")
	cache.deleteKeys = nil
	err = svc.AdminDelete(ctx, 56)
	require.Error(t, err)
	require.Empty(t, cache.deleteKeys)
}
