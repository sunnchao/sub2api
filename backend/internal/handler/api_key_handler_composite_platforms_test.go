//go:build unit

package handler

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	middleware2 "github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type apiKeyHandlerUserRepoStub struct {
	service.UserRepository
	user *service.User
}

func (r *apiKeyHandlerUserRepoStub) GetByID(context.Context, int64) (*service.User, error) {
	return r.user, nil
}

type apiKeyHandlerGroupRepoStub struct {
	service.GroupRepository
	groups []service.Group
}

func (r *apiKeyHandlerGroupRepoStub) ListActive(context.Context) ([]service.Group, error) {
	return r.groups, nil
}

type apiKeyHandlerSubRepoStub struct {
	service.UserSubscriptionRepository
}

func (r *apiKeyHandlerSubRepoStub) ListActiveByUserID(context.Context, int64) ([]service.UserSubscription, error) {
	return nil, nil
}

type apiKeyHandlerKeyRepoStub struct {
	service.APIKeyRepository
	keys []service.APIKey
}

func (r *apiKeyHandlerKeyRepoStub) ListByUserID(
	_ context.Context,
	_ int64,
	params pagination.PaginationParams,
	_ service.APIKeyListFilters,
) ([]service.APIKey, *pagination.PaginationResult, error) {
	return r.keys, &pagination.PaginationResult{
		Total:    int64(len(r.keys)),
		Page:     params.Page,
		PageSize: params.Limit(),
		Pages:    1,
	}, nil
}

type stubCompositeGroupPlatformResolver struct {
	resolved map[int64][]string
	err      error
	calls    int
	seenIDs  []int64
}

func (s *stubCompositeGroupPlatformResolver) ResolveCompositeGroupPlatforms(
	_ context.Context,
	groups []service.Group,
) (map[int64][]string, error) {
	s.calls++
	for _, g := range groups {
		s.seenIDs = append(s.seenIDs, g.ID)
	}
	if s.err != nil {
		return nil, s.err
	}
	return s.resolved, nil
}

func newTestAPIKeyHandler(
	groups []service.Group,
	keys []service.APIKey,
	resolver CompositeGroupPlatformResolver,
) *APIKeyHandler {
	svc := service.NewAPIKeyService(
		&apiKeyHandlerKeyRepoStub{keys: keys},
		&apiKeyHandlerUserRepoStub{user: &service.User{ID: 7, Status: service.StatusActive}},
		&apiKeyHandlerGroupRepoStub{groups: groups},
		&apiKeyHandlerSubRepoStub{},
		nil,
		nil,
		&config.Config{},
	)
	h := NewAPIKeyHandler(svc)
	h.SetGroupPlatformResolver(resolver)
	return h
}

func performAuthGET(handlerFn gin.HandlerFunc, target string) *httptest.ResponseRecorder {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, target, nil)
	c.Set(string(middleware2.ContextKeyUser), middleware2.AuthSubject{UserID: 7})
	handlerFn(c)
	return w
}

func TestAPIKeyHandler_GetAvailableGroupsEnrichesCompositePlatforms(t *testing.T) {
	groups := []service.Group{
		{ID: 1, Name: "anthropic-std", Platform: service.PlatformAnthropic, Status: service.StatusActive},
		{ID: 2, Name: "comp-cn", Platform: service.PlatformComposite, Status: service.StatusActive},
	}
	resolver := &stubCompositeGroupPlatformResolver{
		resolved: map[int64][]string{2: {service.PlatformKimi, service.PlatformDeepseek}},
	}
	h := newTestAPIKeyHandler(groups, nil, resolver)

	w := performAuthGET(h.GetAvailableGroups, "/api/v1/groups/available")
	require.Equal(t, http.StatusOK, w.Code)
	require.Equal(t, 1, resolver.calls)

	var body struct {
		Code int              `json:"code"`
		Data []map[string]any `json:"data"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	require.Equal(t, 0, body.Code)
	require.Len(t, body.Data, 2)

	_, hasOnStd := body.Data[0]["supported_platforms"]
	require.False(t, hasOnStd, "普通分组不应输出 supported_platforms")
	require.Equal(t, []any{service.PlatformKimi, service.PlatformDeepseek}, body.Data[1]["supported_platforms"])
}

func TestAPIKeyHandler_ListEnrichesCompositeGroupPlatformsAndDegradesOnError(t *testing.T) {
	compGroupA := &service.Group{ID: 10, Name: "comp-main", Platform: service.PlatformComposite, Status: service.StatusActive}
	compGroupB := &service.Group{ID: 10, Name: "comp-main", Platform: service.PlatformComposite, Status: service.StatusActive}
	stdGroup := &service.Group{ID: 11, Name: "openai-std", Platform: service.PlatformOpenAI, Status: service.StatusActive}

	keys := []service.APIKey{
		{
			ID:       101,
			UserID:   7,
			Name:     "k1",
			GroupID:  &compGroupA.ID,
			GroupIDs: []int64{10, 11},
			Group:    compGroupA,
			Groups:   []*service.Group{compGroupB, stdGroup},
		},
	}

	resolver := &stubCompositeGroupPlatformResolver{
		resolved: map[int64][]string{10: {service.PlatformOpenAI, service.PlatformDeepseek}},
	}
	h := newTestAPIKeyHandler(nil, keys, resolver)

	w := performAuthGET(h.List, "/api/v1/keys")
	require.Equal(t, http.StatusOK, w.Code)
	require.Equal(t, []int64{10}, resolver.seenIDs, "相同 ID 的组合分组只解析一次")

	var body struct {
		Code int `json:"code"`
		Data struct {
			Items []struct {
				Group  map[string]any   `json:"group"`
				Groups []map[string]any `json:"groups"`
			} `json:"items"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	require.Equal(t, 0, body.Code)
	require.Len(t, body.Data.Items, 1)
	require.Equal(t, []any{service.PlatformOpenAI, service.PlatformDeepseek}, body.Data.Items[0].Group["supported_platforms"])
	require.Equal(t, []any{service.PlatformOpenAI, service.PlatformDeepseek}, body.Data.Items[0].Groups[0]["supported_platforms"])
	_, hasOnStd := body.Data.Items[0].Groups[1]["supported_platforms"]
	require.False(t, hasOnStd)

	// 解析器异常时应优雅降级，主流程仍正常返回 200。
	failingHandler := newTestAPIKeyHandler(
		[]service.Group{{ID: 20, Name: "comp-err", Platform: service.PlatformComposite, Status: service.StatusActive}},
		keys,
		&stubCompositeGroupPlatformResolver{err: errors.New("resolver down")},
	)
	wAvail := performAuthGET(failingHandler.GetAvailableGroups, "/api/v1/groups/available")
	require.Equal(t, http.StatusOK, wAvail.Code)
	wList := performAuthGET(failingHandler.List, "/api/v1/keys")
	require.Equal(t, http.StatusOK, wList.Code)
}
