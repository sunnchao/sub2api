//go:build unit

package admin

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/Wei-Shaw/sub2api/internal/pkg/tlsfingerprint"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type batchHandlerAccountRepo struct {
	service.AccountRepository
	mu              sync.Mutex
	account         *service.Account
	clearErrorCalls int
	clearRLCalls    int
	setErrorCalls   int
	updateCredCalls int
}

func (r *batchHandlerAccountRepo) GetByID(_ context.Context, id int64) (*service.Account, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.account == nil || r.account.ID != id {
		return nil, service.ErrAccountNotFound
	}
	cp := *r.account
	if r.account.Credentials != nil {
		creds := make(map[string]any, len(r.account.Credentials))
		for k, v := range r.account.Credentials {
			if m, ok := v.(map[string]any); ok {
				mc := make(map[string]any, len(m))
				for mk, mv := range m {
					mc[mk] = mv
				}
				creds[k] = mc
			} else {
				creds[k] = v
			}
		}
		cp.Credentials = creds
	}
	return &cp, nil
}

func (r *batchHandlerAccountRepo) UpdateCredentials(_ context.Context, id int64, credentials map[string]any) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.updateCredCalls++
	if r.account != nil && r.account.ID == id {
		r.account.Credentials = credentials
	}
	return nil
}

func (r *batchHandlerAccountRepo) RemoveAccountExplicitModels(_ context.Context, accountID int64, modelIDs []string) (*service.RemoveAccountExplicitModelsResult, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.account == nil || r.account.ID != accountID {
		return nil, service.ErrAccountNotFound
	}
	plan, err := service.ApplyExplicitModelRemoval(r.account.Platform, r.account.Credentials, r.account.Extra, modelIDs)
	if err != nil {
		return nil, err
	}
	if plan.Changed {
		switch plan.TargetColumn {
		case "credentials":
			if r.account.Credentials == nil {
				r.account.Credentials = make(map[string]any)
			}
			r.account.Credentials[plan.TargetField] = plan.NextValue
		case "extra":
			if r.account.Extra == nil {
				r.account.Extra = make(map[string]any)
			}
			r.account.Extra[plan.TargetField] = plan.NextValue
		}
	}
	return plan.Result, nil
}

func (r *batchHandlerAccountRepo) ClearError(_ context.Context, _ int64) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.clearErrorCalls++
	return nil
}

func (r *batchHandlerAccountRepo) ClearRateLimit(_ context.Context, _ int64) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.clearRLCalls++
	return nil
}

func (r *batchHandlerAccountRepo) SetError(_ context.Context, _ int64, _ string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.setErrorCalls++
	return nil
}

type batchHandlerUpstream struct {
	statusCode int
	body       string
}

func (u *batchHandlerUpstream) Do(_ *http.Request, _ string, _ int64, _ int) (*http.Response, error) {
	return &http.Response{
		StatusCode: u.statusCode,
		Header:     http.Header{"Content-Type": []string{"text/event-stream"}},
		Body:       io.NopCloser(strings.NewReader(u.body)),
	}, nil
}

func (u *batchHandlerUpstream) DoWithTLS(req *http.Request, proxyURL string, accountID int64, accountConcurrency int, _ *tlsfingerprint.Profile) (*http.Response, error) {
	return u.Do(req, proxyURL, accountID, accountConcurrency)
}

func TestAccountHandler_BatchTest_DoesNotRecoverAccountState(t *testing.T) {
	gin.SetMode(gin.TestMode)
	rateLimitUntil := time.Now().Add(10 * time.Minute)
	repo := &batchHandlerAccountRepo{
		account: &service.Account{
			ID:               55,
			Name:             "Anthropic Error Account",
			Platform:         service.PlatformAnthropic,
			Type:             service.AccountTypeAPIKey,
			Status:           service.StatusError,
			RateLimitResetAt: &rateLimitUntil,
			Credentials: map[string]any{
				"api_key": "sk-ant-test",
			},
		},
	}
	upstream := &batchHandlerUpstream{
		statusCode: http.StatusOK,
		body:       "data: {\"type\":\"content_block_delta\",\"delta\":{\"text\":\"ok\"}}\n\ndata: {\"type\":\"message_stop\"}\n\n",
	}
	accountTestSvc := service.NewAccountTestService(repo, nil, nil, nil, nil, upstream, &config.Config{}, nil)
	rateLimitSvc := service.NewRateLimitService(repo, nil, &config.Config{}, nil, nil)
	h := NewAccountHandler(newStubAdminService(), nil, nil, nil, nil, nil, rateLimitSvc, nil, accountTestSvc, nil, nil, nil, nil, nil)

	router := gin.New()
	router.POST("/api/v1/admin/accounts/:id/test/batch", h.BatchTest)

	// Invalid request returns 400 JSON before SSE starts
	recBad := httptest.NewRecorder()
	reqBad := httptest.NewRequest(http.MethodPost, "/api/v1/admin/accounts/55/test/batch", strings.NewReader(`{"model_ids":[]}`))
	reqBad.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(recBad, reqBad)
	require.Equal(t, http.StatusBadRequest, recBad.Code)
	require.Contains(t, recBad.Body.String(), "BATCH_TEST_MODELS_REQUIRED")

	// Valid batch succeeds over SSE and never calls RecoverAccountAfterSuccessfulTest
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(
		http.MethodPost,
		"/api/v1/admin/accounts/55/test/batch",
		strings.NewReader(`{"model_ids":["claude-sonnet-4-6","claude-haiku-4-5"],"concurrency":2}`),
	)
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(rec, req)

	require.Equal(t, http.StatusOK, rec.Code)
	require.Contains(t, rec.Header().Get("Content-Type"), "text/event-stream")
	require.Contains(t, rec.Body.String(), `"type":"batch_start"`)
	require.Contains(t, rec.Body.String(), `"type":"batch_complete"`)
	require.Zero(t, repo.clearErrorCalls, "batch test must not recover account error status")
	require.Zero(t, repo.clearRLCalls, "batch test must not clear account rate limit")
}

func TestAccountHandler_RemoveModels_SuccessAndEmptyMappingGuard(t *testing.T) {
	gin.SetMode(gin.TestMode)
	repo := &batchHandlerAccountRepo{
		account: &service.Account{
			ID:       66,
			Name:     "Anthropic Mapped",
			Platform: service.PlatformAnthropic,
			Type:     service.AccountTypeAPIKey,
			Status:   service.StatusActive,
			Credentials: map[string]any{
				"api_key": "sk-keep-me",
				"model_mapping": map[string]any{
					"claude-sonnet-4-6": "claude-sonnet-4-6",
					"claude-opus-4-6":   "claude-opus-4-6",
				},
			},
		},
	}
	accountTestSvc := service.NewAccountTestService(repo, nil, nil, nil, nil, nil, &config.Config{}, nil)
	h := NewAccountHandler(newStubAdminService(), nil, nil, nil, nil, nil, nil, nil, accountTestSvc, nil, nil, nil, nil, nil)

	router := gin.New()
	router.POST("/api/v1/admin/accounts/:id/models/remove", h.RemoveModels)

	// Remove 1 of 2 models -> succeeds and returns updated available_models
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(
		http.MethodPost,
		"/api/v1/admin/accounts/66/models/remove",
		strings.NewReader(`{"model_ids":["claude-opus-4-6"]}`),
	)
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)

	var resp struct {
		Code int `json:"code"`
		Data struct {
			RemovedModels      []string `json:"removed_models"`
			RemainingCount     int      `json:"remaining_count"`
			ExplicitModels     []string `json:"explicit_models"`
			ExplicitTotalCount int      `json:"explicit_total_count"`
			AvailableModels    []struct {
				ID string `json:"id"`
			} `json:"available_models"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp))
	require.Equal(t, 0, resp.Code)
	require.Equal(t, []string{"claude-opus-4-6"}, resp.Data.RemovedModels)
	require.Equal(t, 1, resp.Data.RemainingCount)
	require.Equal(t, []string{"claude-sonnet-4-6"}, resp.Data.ExplicitModels)
	require.Equal(t, 1, resp.Data.ExplicitTotalCount)
	require.Len(t, resp.Data.AvailableModels, 1)
	require.Equal(t, "claude-sonnet-4-6", resp.Data.AvailableModels[0].ID)

	// Attempting to remove the last remaining model -> blocked with 400 + reason
	recBlocked := httptest.NewRecorder()
	reqBlocked := httptest.NewRequest(
		http.MethodPost,
		"/api/v1/admin/accounts/66/models/remove",
		strings.NewReader(`{"model_ids":["claude-sonnet-4-6"]}`),
	)
	reqBlocked.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(recBlocked, reqBlocked)
	require.Equal(t, http.StatusBadRequest, recBlocked.Code)
	require.Contains(t, recBlocked.Body.String(), "ACCOUNT_MODEL_MAPPING_CANNOT_BE_EMPTY")
}

type scopedAdminStubForBatch struct {
	*stubAdminService
}

func (s *scopedAdminStubForBatch) ScopedAdminList(context.Context, pagination.PaginationParams, string, string, string, string, int64) ([]service.Account, int64, error) {
	return nil, 0, nil
}

func (s *scopedAdminStubForBatch) ScopedAdminWrite(context.Context, int64, string, map[string]json.RawMessage, func(context.Context, *service.Account) (*service.Account, error)) (*service.Account, error) {
	return nil, nil
}

func TestAccountHandler_ScopedAdminKeyRejectedForBatchTestAndRemoveModels(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := NewAccountHandler(&scopedAdminStubForBatch{stubAdminService: newStubAdminService()}, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil)

	router := gin.New()
	router.Use(func(c *gin.Context) {
		principal := &adminaccess.Principal{
			KeyID: "adm_sc_test",
			Policy: adminaccess.Policy{
				Rules: []adminaccess.Rule{{Permissions: []string{"accounts.read", "accounts.write"}}},
			},
		}
		c.Request = c.Request.WithContext(adminaccess.WithPrincipal(c.Request.Context(), principal))
		c.Next()
	})
	router.Use(h.ScopedAdminKeyAccounts)
	router.POST("/api/v1/admin/accounts/:id/test/batch", h.BatchTest)
	router.POST("/api/v1/admin/accounts/:id/models/remove", h.RemoveModels)

	for _, path := range []string{
		"/api/v1/admin/accounts/1/test/batch",
		"/api/v1/admin/accounts/1/models/remove",
	} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(`{"model_ids":["gpt-5"]}`))
		req.Header.Set("Content-Type", "application/json")
		router.ServeHTTP(rec, req)
		require.Equal(t, http.StatusForbidden, rec.Code, "scoped admin key must be denied on %s", path)
	}
}
