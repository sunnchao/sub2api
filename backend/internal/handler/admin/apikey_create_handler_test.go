package admin

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type handlerAdminAPIKeyRepoStub struct {
	service.APIKeyRepository
	byID   map[int64]*service.APIKey
	exists map[string]bool
	nextID int64
}

func (r *handlerAdminAPIKeyRepoStub) Create(_ context.Context, key *service.APIKey) error {
	r.nextID++
	key.ID = r.nextID
	if r.byID == nil {
		r.byID = make(map[int64]*service.APIKey)
	}
	if r.exists == nil {
		r.exists = make(map[string]bool)
	}
	cp := *key
	r.byID[key.ID] = &cp
	r.exists[key.Key] = true
	return nil
}

func (r *handlerAdminAPIKeyRepoStub) ExistsByKey(_ context.Context, key string) (bool, error) {
	return r.exists[key], nil
}

func (r *handlerAdminAPIKeyRepoStub) GetByID(_ context.Context, id int64) (*service.APIKey, error) {
	k, ok := r.byID[id]
	if !ok {
		return nil, service.ErrAPIKeyNotFound
	}
	cp := *k
	return &cp, nil
}

func (r *handlerAdminAPIKeyRepoStub) GetKeyAndOwnerID(_ context.Context, id int64) (string, int64, error) {
	k, ok := r.byID[id]
	if !ok {
		return "", 0, service.ErrAPIKeyNotFound
	}
	return k.Key, k.UserID, nil
}

func (r *handlerAdminAPIKeyRepoStub) Update(_ context.Context, key *service.APIKey, _ service.APIKeyUpdateFields) error {
	cp := *key
	r.byID[key.ID] = &cp
	return nil
}

func (r *handlerAdminAPIKeyRepoStub) DeleteWithAudit(_ context.Context, id int64) error {
	if _, ok := r.byID[id]; !ok {
		return service.ErrAPIKeyNotFound
	}
	delete(r.byID, id)
	return nil
}

type handlerAdminUserRepoStub struct {
	service.UserRepository
	users map[int64]*service.User
}

func (r *handlerAdminUserRepoStub) GetByID(_ context.Context, id int64) (*service.User, error) {
	u, ok := r.users[id]
	if !ok {
		return nil, service.ErrUserNotFound
	}
	return u, nil
}

type handlerAdminGroupRepoStub struct {
	service.GroupRepository
	groups map[int64]*service.Group
}

func (r *handlerAdminGroupRepoStub) GetByID(_ context.Context, id int64) (*service.Group, error) {
	g, ok := r.groups[id]
	if !ok {
		return nil, service.ErrGroupNotFound
	}
	return g, nil
}

type handlerAdminResolverStub struct{}

func (handlerAdminResolverStub) ResolveCompositeGroupPlatforms(_ context.Context, groups []service.Group) (map[int64][]string, error) {
	out := make(map[int64][]string, len(groups))
	for _, g := range groups {
		if g.Platform == service.PlatformComposite {
			out[g.ID] = []string{service.PlatformAnthropic, service.PlatformOpenAI}
		}
	}
	return out, nil
}

type sharedRepoAdminService struct {
	*stubAdminService
	keyRepo *handlerAdminAPIKeyRepoStub
}

func (s *sharedRepoAdminService) AdminUpdateAPIKeyGroupID(ctx context.Context, keyID int64, groupID *int64) (*service.AdminUpdateAPIKeyGroupIDResult, error) {
	k, err := s.keyRepo.GetByID(ctx, keyID)
	if err != nil {
		return nil, err
	}
	if groupID != nil {
		if *groupID == 0 {
			k.GroupID = nil
		} else {
			gid := *groupID
			k.GroupID = &gid
		}
		if err := s.keyRepo.Update(ctx, k, service.APIKeyUpdateFields{GroupID: true}); err != nil {
			return nil, err
		}
	}
	return &service.AdminUpdateAPIKeyGroupIDResult{APIKey: k}, nil
}

func (s *sharedRepoAdminService) AdminResetAPIKeyRateLimitUsage(ctx context.Context, keyID int64) (*service.APIKey, error) {
	k, err := s.keyRepo.GetByID(ctx, keyID)
	if err != nil {
		return nil, err
	}
	k.Usage5h, k.Usage1d, k.Usage7d = 0, 0, 0
	k.Window5hStart, k.Window1dStart, k.Window7dStart = nil, nil, nil
	if err := s.keyRepo.Update(ctx, k, service.APIKeyUpdateFields{RateLimitUsage: true}); err != nil {
		return nil, err
	}
	return k, nil
}

func setupAdminAPIKeyManageRouter() (*gin.Engine, *handlerAdminAPIKeyRepoStub) {
	gin.SetMode(gin.TestMode)
	keyRepo := &handlerAdminAPIKeyRepoStub{
		byID:   make(map[int64]*service.APIKey),
		exists: make(map[string]bool),
		nextID: 100,
	}
	userRepo := &handlerAdminUserRepoStub{users: map[int64]*service.User{
		1: {ID: 1, Status: service.StatusActive, Role: service.RoleUser},
	}}
	groupRepo := &handlerAdminGroupRepoStub{groups: map[int64]*service.Group{
		1:  {ID: 1, Name: "Composite", Platform: service.PlatformComposite, Status: service.StatusActive, SubscriptionType: service.SubscriptionTypeStandard},
		20: {ID: 20, Name: "Exclusive", Platform: service.PlatformOpenAI, Status: service.StatusActive, IsExclusive: true, SubscriptionType: service.SubscriptionTypeStandard},
	}}
	apiKeySvc := service.NewAPIKeyService(keyRepo, userRepo, groupRepo, nil, nil, nil, &config.Config{})
	adminSvc := &sharedRepoAdminService{stubAdminService: newStubAdminService(), keyRepo: keyRepo}
	h := NewAdminAPIKeyHandler(adminSvc)
	h.SetAPIKeyService(apiKeySvc)
	h.SetGroupPlatformResolver(handlerAdminResolverStub{})

	router := gin.New()
	router.POST("/api/v1/admin/users/:id/api-keys", h.CreateForUser)
	router.PUT("/api/v1/admin/api-keys/:id", h.UpdateGroup)
	router.DELETE("/api/v1/admin/api-keys/:id", h.Delete)
	return router, keyRepo
}

func TestAdminAPIKeyHandler_CreateForUser(t *testing.T) {
	router, _ := setupAdminAPIKeyManageRouter()

	// Success with composite group supported_platforms enriched and expires_at set
	future := time.Now().Add(72 * time.Hour).UTC().Format(time.RFC3339)
	body := `{"name":"admin-created","group_ids":[1],"quota":25,"expires_at":"` + future + `"}`
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/admin/users/1/api-keys", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(rec, req)

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var resp struct {
		Code int `json:"code"`
		Data struct {
			ID      int64  `json:"id"`
			UserID  int64  `json:"user_id"`
			Key     string `json:"key"`
			Name    string `json:"name"`
			GroupID *int64 `json:"group_id"`
			Group   struct {
				SupportedPlatforms []string `json:"supported_platforms"`
			} `json:"group"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp))
	require.Equal(t, 0, resp.Code)
	require.Equal(t, int64(1), resp.Data.UserID)
	require.NotEmpty(t, resp.Data.Key)
	require.Equal(t, "admin-created", resp.Data.Name)
	require.NotNil(t, resp.Data.GroupID)
	require.Equal(t, int64(1), *resp.Data.GroupID)
	require.Equal(t, []string{service.PlatformAnthropic, service.PlatformOpenAI}, resp.Data.Group.SupportedPlatforms)

	// Invalid user ID
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/v1/admin/users/0/api-keys", bytes.NewBufferString(`{"name":"x"}`))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(rec, req)
	require.Equal(t, http.StatusBadRequest, rec.Code)

	// Missing user -> 404
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/v1/admin/users/999/api-keys", bytes.NewBufferString(`{"name":"x"}`))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(rec, req)
	require.Equal(t, http.StatusNotFound, rec.Code)

	// Unauthorized exclusive group -> 403 GROUP_NOT_ALLOWED
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/v1/admin/users/1/api-keys", bytes.NewBufferString(`{"name":"x","group_id":20}`))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(rec, req)
	require.Equal(t, http.StatusForbidden, rec.Code)
	require.Contains(t, rec.Body.String(), "GROUP_NOT_ALLOWED")

	// Conflicting expires_in_days and expires_at -> 400
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/v1/admin/users/1/api-keys", bytes.NewBufferString(`{"name":"x","expires_in_days":7,"expires_at":"`+future+`"}`))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(rec, req)
	require.Equal(t, http.StatusBadRequest, rec.Code)
	require.Contains(t, rec.Body.String(), "API_KEY_EXPIRY_CONFLICT")
}

func TestAdminAPIKeyHandler_StatusCombinedAndDelete(t *testing.T) {
	router, keyRepo := setupAdminAPIKeyManageRouter()
	now := time.Now()
	keyRepo.byID[10] = &service.APIKey{
		ID:            10,
		UserID:        1,
		Key:           "sk-handler-test-10",
		Name:          "k10",
		Status:        service.StatusAPIKeyActive,
		Usage5h:       5,
		Window5hStart: &now,
	}

	// Status only
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPut, "/api/v1/admin/api-keys/10", bytes.NewBufferString(`{"status":"inactive"}`))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)
	require.Contains(t, rec.Body.String(), `"status":"inactive"`)

	// Combined reset_rate_limit_usage + group_id + status
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPut, "/api/v1/admin/api-keys/10", bytes.NewBufferString(`{"group_id":1,"reset_rate_limit_usage":true,"status":"active"}`))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)
	var updateResp struct {
		Data struct {
			APIKey struct {
				Status  string  `json:"status"`
				GroupID *int64  `json:"group_id"`
				Usage5h float64 `json:"usage_5h"`
			} `json:"api_key"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &updateResp))
	require.Equal(t, "active", updateResp.Data.APIKey.Status)
	require.NotNil(t, updateResp.Data.APIKey.GroupID)
	require.Equal(t, int64(1), *updateResp.Data.APIKey.GroupID)
	require.Zero(t, updateResp.Data.APIKey.Usage5h)

	// Invalid status -> 400
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPut, "/api/v1/admin/api-keys/10", bytes.NewBufferString(`{"status":"bogus"}`))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(rec, req)
	require.Equal(t, http.StatusBadRequest, rec.Code)

	// Delete invalid ID -> 400
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodDelete, "/api/v1/admin/api-keys/abc", nil)
	router.ServeHTTP(rec, req)
	require.Equal(t, http.StatusBadRequest, rec.Code)

	// Delete success -> 200
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodDelete, "/api/v1/admin/api-keys/10", nil)
	router.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)
	require.Contains(t, rec.Body.String(), "API key deleted successfully")

	// Delete missing -> 404
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodDelete, "/api/v1/admin/api-keys/10", nil)
	router.ServeHTTP(rec, req)
	require.Equal(t, http.StatusNotFound, rec.Code)
}

func TestAdminAPIKeyHandler_CreateForUser_Idempotency(t *testing.T) {
	router, keyRepo := setupAdminAPIKeyManageRouter()
	service.SetDefaultIdempotencyCoordinator(service.NewIdempotencyCoordinator(newMemoryIdempotencyRepoStub(), service.DefaultIdempotencyConfig()))
	t.Cleanup(func() {
		service.SetDefaultIdempotencyCoordinator(nil)
	})

	const idemKey = "admin-create-idem-1"
	body := `{"name":"idem-key","group_ids":[1]}`

	// First request creates the key
	rec1 := httptest.NewRecorder()
	req1 := httptest.NewRequest(http.MethodPost, "/api/v1/admin/users/1/api-keys", bytes.NewBufferString(body))
	req1.Header.Set("Content-Type", "application/json")
	req1.Header.Set("Idempotency-Key", idemKey)
	router.ServeHTTP(rec1, req1)

	require.Equal(t, http.StatusOK, rec1.Code, rec1.Body.String())
	require.Empty(t, rec1.Header().Get("X-Idempotency-Replayed"))
	var resp1 struct {
		Code int `json:"code"`
		Data struct {
			ID  int64  `json:"id"`
			Key string `json:"key"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(rec1.Body.Bytes(), &resp1))
	require.NotEmpty(t, resp1.Data.Key)
	require.Len(t, keyRepo.byID, 1)

	// Second identical request replays the stored response without creating a second key
	rec2 := httptest.NewRecorder()
	req2 := httptest.NewRequest(http.MethodPost, "/api/v1/admin/users/1/api-keys", bytes.NewBufferString(body))
	req2.Header.Set("Content-Type", "application/json")
	req2.Header.Set("Idempotency-Key", idemKey)
	router.ServeHTTP(rec2, req2)

	require.Equal(t, http.StatusOK, rec2.Code, rec2.Body.String())
	require.Equal(t, "true", rec2.Header().Get("X-Idempotency-Replayed"))
	var resp2 struct {
		Code int `json:"code"`
		Data struct {
			ID  int64  `json:"id"`
			Key string `json:"key"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(rec2.Body.Bytes(), &resp2))
	require.Equal(t, resp1.Data.ID, resp2.Data.ID)
	require.Equal(t, resp1.Data.Key, resp2.Data.Key)
	require.Len(t, keyRepo.byID, 1)

	// Third request with same key and different payload returns 409 Conflict
	rec3 := httptest.NewRecorder()
	req3 := httptest.NewRequest(http.MethodPost, "/api/v1/admin/users/1/api-keys", bytes.NewBufferString(`{"name":"idem-key-different","group_ids":[1]}`))
	req3.Header.Set("Content-Type", "application/json")
	req3.Header.Set("Idempotency-Key", idemKey)
	router.ServeHTTP(rec3, req3)

	require.Equal(t, http.StatusConflict, rec3.Code, rec3.Body.String())
}
