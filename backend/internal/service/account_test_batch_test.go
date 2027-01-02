//go:build unit

package service

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/tlsfingerprint"
	"github.com/Wei-Shaw/sub2api/internal/pkg/typesafe"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type batchTestAccountRepo struct {
	mockAccountRepoForGemini
	mu                    sync.Mutex
	accounts              map[int64]*Account
	setErrorCalls         int
	setRateLimitedCalls   int
	setTempUnschedCalls   int
	setModelRateLimCalls  int
	updateExtraCalls      int
	clearErrorCalls       int
	clearRateLimitCalls   int
	updateCalls           int
	updateCredCalls       int
	removeExplicitCalls   int
	lastUpdatedCreds      map[string]any
	lastUpdatedExtra      map[string]any
}

func newBatchTestAccountRepo(accounts ...*Account) *batchTestAccountRepo {
	m := make(map[int64]*Account, len(accounts))
	for _, a := range accounts {
		m[a.ID] = a
	}
	return &batchTestAccountRepo{accounts: m}
}

func (r *batchTestAccountRepo) GetByID(_ context.Context, id int64) (*Account, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	acc, ok := r.accounts[id]
	if !ok {
		return nil, ErrAccountNotFound
	}
	return cloneAccountForBatchTest(acc), nil
}

func (r *batchTestAccountRepo) Update(_ context.Context, account *Account) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.updateCalls++
	r.accounts[account.ID] = cloneAccountForBatchTest(account)
	return nil
}

func (r *batchTestAccountRepo) UpdateCredentials(_ context.Context, id int64, credentials map[string]any) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.updateCredCalls++
	cp := deepCopyAnyMap(credentials)
	r.lastUpdatedCreds = cp
	if acc, ok := r.accounts[id]; ok {
		acc.Credentials = cp
		acc.preparedMapping = nil
		acc.modelMappingCache = nil
	}
	return nil
}

func (r *batchTestAccountRepo) RemoveAccountExplicitModels(_ context.Context, accountID int64, modelIDs []string) (*RemoveAccountExplicitModelsResult, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	acc, ok := r.accounts[accountID]
	if !ok || acc == nil {
		return nil, ErrAccountNotFound
	}
	plan, err := ApplyExplicitModelRemoval(acc.Platform, acc.Credentials, acc.Extra, modelIDs)
	if err != nil {
		return nil, err
	}
	if plan.Changed {
		r.removeExplicitCalls++
		switch plan.TargetColumn {
		case "credentials":
			if acc.Credentials == nil {
				acc.Credentials = make(map[string]any)
			}
			acc.Credentials[plan.TargetField] = deepCopyAnyValue(plan.NextValue)
			acc.preparedMapping = nil
			acc.modelMappingCache = nil
			r.lastUpdatedCreds = deepCopyAnyMap(acc.Credentials)
		case "extra":
			if acc.Extra == nil {
				acc.Extra = make(map[string]any)
			}
			acc.Extra[plan.TargetField] = deepCopyAnyValue(plan.NextValue)
			r.lastUpdatedExtra = deepCopyAnyMap(acc.Extra)
		}
	}
	return plan.Result, nil
}

func (r *batchTestAccountRepo) UpdateExtra(_ context.Context, id int64, updates map[string]any) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.updateExtraCalls++
	cp := deepCopyAnyMap(updates)
	r.lastUpdatedExtra = cp
	if acc, ok := r.accounts[id]; ok {
		if acc.Extra == nil {
			acc.Extra = make(map[string]any)
		}
		for k, v := range cp {
			acc.Extra[k] = v
		}
	}
	return nil
}

func (r *batchTestAccountRepo) SetError(_ context.Context, _ int64, _ string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.setErrorCalls++
	return nil
}

func (r *batchTestAccountRepo) SetRateLimited(_ context.Context, _ int64, _ time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.setRateLimitedCalls++
	return nil
}

func (r *batchTestAccountRepo) SetTempUnschedulable(_ context.Context, _ int64, _ time.Time, _ string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.setTempUnschedCalls++
	return nil
}

func (r *batchTestAccountRepo) SetModelRateLimit(_ context.Context, _ int64, _ string, _ time.Time, _ ...string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.setModelRateLimCalls++
	return nil
}

func (r *batchTestAccountRepo) ClearError(_ context.Context, _ int64) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.clearErrorCalls++
	return nil
}

func (r *batchTestAccountRepo) ClearRateLimit(_ context.Context, _ int64) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.clearRateLimitCalls++
	return nil
}

type funcHTTPUpstream struct {
	handler func(req *http.Request) (*http.Response, error)
}

func (u *funcHTTPUpstream) Do(req *http.Request, _ string, _ int64, _ int) (*http.Response, error) {
	return u.handler(req)
}

func (u *funcHTTPUpstream) DoWithTLS(req *http.Request, _ string, _ int64, _ int, _ *tlsfingerprint.Profile) (*http.Response, error) {
	return u.handler(req)
}

func parseBatchSSEEvents(t *testing.T, body string) []map[string]any {
	t.Helper()
	var events []map[string]any
	for _, line := range strings.Split(body, "\n") {
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, "data:") {
			continue
		}
		raw := strings.TrimSpace(strings.TrimPrefix(trimmed, "data:"))
		if raw == "" {
			continue
		}
		var ev map[string]any
		require.NoError(t, json.Unmarshal([]byte(raw), &ev))
		events = append(events, ev)
	}
	return events
}

func newClaudeStreamOKResponse(text string) *http.Response {
	sse := fmt.Sprintf(
		"data: {\"type\":\"content_block_delta\",\"delta\":{\"type\":\"text_delta\",\"text\":%q}}\n\n"+
			"data: {\"type\":\"message_stop\"}\n\n",
		text,
	)
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": []string{"text/event-stream"}},
		Body:       io.NopCloser(strings.NewReader(sse)),
	}
}

func TestAccountTestService_BatchTest_MultiplexedSSE_SlidingWindowConcurrency(t *testing.T) {
	account := &Account{
		ID:          101,
		Name:        "Anthropic Key",
		Platform:    PlatformAnthropic,
		Type:        AccountTypeAPIKey,
		Status:      StatusActive,
		Concurrency: 5,
		Credentials: map[string]any{
			"api_key": "sk-ant-test",
			"model_mapping": map[string]any{
				"m-slow": "m-slow",
				"m-fast": "m-fast",
				"m-next": "m-next-mapped",
				"m-4":    "m-4",
			},
		},
	}
	repo := newBatchTestAccountRepo(account)

	releaseSlow := make(chan struct{})
	nextStartedWhileSlowBlocked := make(chan struct{})
	var nextStartedOnce sync.Once
	var inFlight atomic.Int32
	var maxInFlight atomic.Int32

	upstream := &funcHTTPUpstream{handler: func(req *http.Request) (*http.Response, error) {
		cur := inFlight.Add(1)
		defer inFlight.Add(-1)
		for {
			prev := maxInFlight.Load()
			if cur <= prev || maxInFlight.CompareAndSwap(prev, cur) {
				break
			}
		}

		body, _ := io.ReadAll(req.Body)
		var payload struct {
			Model string `json:"model"`
		}
		_ = json.Unmarshal(body, &payload)

		switch payload.Model {
		case "m-slow":
			select {
			case <-releaseSlow:
			case <-req.Context().Done():
				return nil, req.Context().Err()
			}
			return newClaudeStreamOKResponse("slow-ok"), nil
		case "m-next-mapped":
			// Proves sliding-window pool: m-next started before m-slow finished.
			nextStartedOnce.Do(func() { close(nextStartedWhileSlowBlocked) })
			return newClaudeStreamOKResponse("next-ok"), nil
		default:
			return newClaudeStreamOKResponse("ok-" + payload.Model), nil
		}
	}}

	svc := &AccountTestService{
		accountRepo:            repo,
		httpUpstream:           upstream,
		cfg:                    &config.Config{},
		batchKeepaliveInterval: 15 * time.Millisecond,
	}

	gin.SetMode(gin.TestMode)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/admin/accounts/101/test/batch", nil)

	// Unblock m-slow only AFTER m-next has actually started (sliding window proof!)
	// plus wait enough time for at least one keepalive comment.
	go func() {
		<-nextStartedWhileSlowBlocked
		time.Sleep(35 * time.Millisecond)
		close(releaseSlow)
	}()

	summary, err := svc.BatchTestAccountConnections(c, 101, BatchTestAccountInput{
		ModelIDs:       []string{"m-slow", "m-fast", "m-next", "m-4", "m-fast"}, // duplicate m-fast deduped
		Concurrency:    2,
		TimeoutSeconds: 10,
	})
	require.NoError(t, err)
	require.Equal(t, 4, summary.Total)
	require.Equal(t, 2, summary.EffectiveWorkers)
	require.Equal(t, 4, summary.Succeeded)
	require.Equal(t, 0, summary.Failed)
	require.LessOrEqual(t, maxInFlight.Load(), int32(2))

	rawBody := rec.Body.String()
	require.Contains(t, rawBody, ": keepalive")

	events := parseBatchSSEEvents(t, rawBody)
	require.Equal(t, "batch_start", events[0]["type"])
	require.Equal(t, float64(4), events[0]["total"])
	require.Equal(t, float64(2), events[0]["concurrency"])
	require.Equal(t, "batch_complete", events[len(events)-1]["type"])
	require.Equal(t, float64(4), events[len(events)-1]["succeeded"])

	completedByModel := make(map[string]map[string]any)
	for _, ev := range events {
		if ev["type"] == "model_complete" {
			completedByModel[ev["model_id"].(string)] = ev
		}
	}
	require.Len(t, completedByModel, 4)
	require.Equal(t, "m-next-mapped", completedByModel["m-next"]["resolved_model"])
	require.Equal(t, "next-ok", completedByModel["m-next"]["text_preview"])
	require.Equal(t, true, completedByModel["m-next"]["success"])
	_, hasTTFT := completedByModel["m-next"]["ttft_ms"]
	_, hasLatency := completedByModel["m-next"]["latency_ms"]
	require.True(t, hasTTFT)
	require.True(t, hasLatency)
}

func TestAccountTestService_BatchTest_WildcardAndGrokSkipped(t *testing.T) {
	grokAcc := &Account{
		ID:          102,
		Name:        "Grok Key",
		Platform:    PlatformGrok,
		Type:        AccountTypeAPIKey,
		Status:      StatusActive,
		Concurrency: 5,
		Credentials: map[string]any{
			"api_key": "xai-test-key",
		},
	}
	repo := newBatchTestAccountRepo(grokAcc)
	var called int32
	upstream := &funcHTTPUpstream{handler: func(req *http.Request) (*http.Response, error) {
		atomic.AddInt32(&called, 1)
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": []string{"text/event-stream"}},
			Body:       io.NopCloser(strings.NewReader(successfulResponsesProbeSSE)),
		}, nil
	}}
	svc := &AccountTestService{
		accountRepo:  repo,
		httpUpstream: upstream,
		cfg:          &config.Config{},
	}

	gin.SetMode(gin.TestMode)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/admin/accounts/102/test/batch", nil)

	summary, err := svc.BatchTestAccountConnections(c, 102, BatchTestAccountInput{
		ModelIDs:    []string{"grok-*", "grok-imagine-image", "grok-4.3"},
		Concurrency: 3,
		Mode:        "text",
	})
	require.NoError(t, err)
	require.Equal(t, 1, summary.EffectiveWorkers, "Grok batch concurrency must be capped to 1")
	require.Equal(t, 1, summary.Succeeded)
	require.Equal(t, 2, summary.Skipped)
	require.Equal(t, int32(1), atomic.LoadInt32(&called))

	events := parseBatchSSEEvents(t, rec.Body.String())
	byModel := make(map[string]map[string]any)
	for _, ev := range events {
		if ev["type"] == "model_complete" {
			byModel[ev["model_id"].(string)] = ev
		}
	}
	require.Equal(t, BatchModelStatusSkipped, byModel["grok-*"]["status"])
	require.Equal(t, "unsupported_wildcard_model", byModel["grok-*"]["error_code"])
	require.Equal(t, BatchModelStatusSkipped, byModel["grok-imagine-image"]["status"])
	require.Equal(t, "unsupported_media_model", byModel["grok-imagine-image"]["error_code"])
	require.Equal(t, BatchModelStatusSuccess, byModel["grok-4.3"]["status"])
}

func TestAccountTestService_BatchTest_ReadOnlyIsolation_NoStateMutation(t *testing.T) {
	testCases := []struct {
		name       string
		account    *Account
		statusCode int
		respBody   string
		modelID    string
	}{
		{
			name: "anthropic_403_no_set_error",
			account: &Account{
				ID: 201, Platform: PlatformAnthropic, Type: AccountTypeAPIKey, Status: StatusActive,
				Credentials: map[string]any{"api_key": "sk-ant"},
			},
			statusCode: http.StatusForbidden,
			respBody:   `{"error":{"message":"forbidden"}}`,
			modelID:    "claude-sonnet-4-6",
		},
		{
			name: "openai_401_no_set_error",
			account: &Account{
				ID: 202, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Status: StatusActive,
				Credentials: map[string]any{"api_key": "sk-openai"},
			},
			statusCode: http.StatusUnauthorized,
			respBody:   `{"error":{"message":"invalid api key"}}`,
			modelID:    "gpt-5.4",
		},
		{
			name: "openai_429_no_rate_limit",
			account: &Account{
				ID: 203, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Status: StatusActive,
				Credentials: map[string]any{"api_key": "sk-openai"},
			},
			statusCode: http.StatusTooManyRequests,
			respBody:   `{"error":{"message":"rate limited","resets_at":1893456000}}`,
			modelID:    "gpt-5.4",
		},
		{
			name: "grok_401_no_temp_unsched_or_snapshot",
			account: &Account{
				ID: 204, Platform: PlatformGrok, Type: AccountTypeAPIKey, Status: StatusActive,
				Credentials: map[string]any{"api_key": "xai-key"},
			},
			statusCode: http.StatusUnauthorized,
			respBody:   `{"error":"unauthorized"}`,
			modelID:    "grok-4.3",
		},
		{
			name: "typesafe_401_no_set_error",
			account: &Account{
				ID: 205, Platform: PlatformTypeSafe, Type: AccountTypeAPIKey, Status: StatusActive,
				Credentials: map[string]any{"api_key": "ts-key"},
			},
			statusCode: http.StatusUnauthorized,
			respBody:   `{"detail":"unauthorized"}`,
			modelID:    typesafe.JevLatestModel,
		},
		{
			name: "cn_deepseek_adaptive_401_no_set_error",
			account: &Account{
				ID: 206, Platform: PlatformDeepseek, Type: AccountTypeAPIKey, Status: StatusActive,
				Credentials: map[string]any{"api_key": "ds-key", "api_protocol": APIProtocolAdaptive},
			},
			statusCode: http.StatusUnauthorized,
			respBody:   `{"error":{"message":"invalid key"}}`,
			modelID:    "deepseek-chat",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			repo := newBatchTestAccountRepo(tc.account)
			upstream := &funcHTTPUpstream{handler: func(_ *http.Request) (*http.Response, error) {
				return &http.Response{
					StatusCode: tc.statusCode,
					Header:     http.Header{"Retry-After": []string{"60"}},
					Body:       io.NopCloser(strings.NewReader(tc.respBody)),
				}, nil
			}}
			svc := &AccountTestService{
				accountRepo:  repo,
				httpUpstream: upstream,
				cfg:          &config.Config{},
			}

			gin.SetMode(gin.TestMode)
			rec := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(rec)
			c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/admin/accounts/test/batch", nil)

			summary, err := svc.BatchTestAccountConnections(c, tc.account.ID, BatchTestAccountInput{
				ModelIDs:           []string{tc.modelID},
				Concurrency:        1,
				MutateAccountState: false,
			})
			require.NoError(t, err)
			require.Equal(t, 1, summary.Failed)
			require.Zero(t, repo.setErrorCalls, "read-only batch must never call SetError")
			require.Zero(t, repo.setRateLimitedCalls, "read-only batch must never call SetRateLimited")
			require.Zero(t, repo.setTempUnschedCalls, "read-only batch must never call SetTempUnschedulable")
			require.Zero(t, repo.setModelRateLimCalls, "read-only batch must never call SetModelRateLimit")
			require.Zero(t, repo.updateExtraCalls, "read-only batch must never call UpdateExtra")
		})
	}
}

func TestAccountTestService_BatchTest_AntigravityReadOnlySkipsSmartRetryAndMutation(t *testing.T) {
	account := &Account{
		ID:       209,
		Name:     "AG Upstream",
		Platform: PlatformAntigravity,
		Type:     AccountTypeUpstream,
		Status:   StatusActive,
		Credentials: map[string]any{
			"api_key":    "ag-key",
			"project_id": "proj-1",
			"model_mapping": map[string]any{
				"claude-sonnet-4-6": "claude-sonnet-4-6",
			},
		},
	}
	repo := newBatchTestAccountRepo(account)
	var calls atomic.Int32
	upstream := &funcHTTPUpstream{handler: func(_ *http.Request) (*http.Response, error) {
		calls.Add(1)
		return &http.Response{
			StatusCode: http.StatusServiceUnavailable,
			Header:     make(http.Header),
			Body: io.NopCloser(strings.NewReader(`{
				"error": {
					"code": 503,
					"message": "No capacity available for model",
					"status": "UNAVAILABLE",
					"details": [
						{"@type": "type.googleapis.com/google.rpc.ErrorInfo", "reason": "MODEL_CAPACITY_EXHAUSTED", "metadata": {"model": "claude-sonnet-4-6"}},
						{"@type": "type.googleapis.com/google.rpc.RetryInfo", "retryDelay": "1s"}
					]
				}
			}`)),
		}, nil
	}}
	tokenProvider := NewAntigravityTokenProvider(repo, nil, nil)
	agSvc := NewAntigravityGatewayService(repo, nil, nil, tokenProvider, nil, upstream, nil, nil)
	svc := &AccountTestService{
		accountRepo:               repo,
		antigravityGatewayService: agSvc,
		httpUpstream:              upstream,
		cfg:                       &config.Config{},
	}

	gin.SetMode(gin.TestMode)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/admin/accounts/209/test/batch", nil)

	start := time.Now()
	summary, err := svc.BatchTestAccountConnections(c, 209, BatchTestAccountInput{
		ModelIDs:           []string{"claude-sonnet-4-6"},
		Concurrency:        1,
		MutateAccountState: false,
	})
	require.NoError(t, err)
	require.Equal(t, 1, summary.Failed)
	require.Equal(t, int32(1), calls.Load(), "read-only Antigravity probe must fail fast without 60x1s smart retry")
	require.Less(t, time.Since(start), 2*time.Second)
	require.Zero(t, repo.setModelRateLimCalls)
	require.Zero(t, repo.setTempUnschedCalls)
	require.Zero(t, repo.setErrorCalls)
}

func TestAccountTestService_BatchTest_CancellationAndPerModelTimeout(t *testing.T) {
	account := &Account{
		ID:          301,
		Platform:    PlatformAnthropic,
		Type:        AccountTypeAPIKey,
		Status:      StatusActive,
		Concurrency: 5,
		Credentials: map[string]any{"api_key": "sk-ant"},
	}
	repo := newBatchTestAccountRepo(account)

	t.Run("parent_cancel_aborts_inflight_and_marks_canceled", func(t *testing.T) {
		started := make(chan struct{})
		var startedOnce sync.Once
		upstream := &funcHTTPUpstream{handler: func(req *http.Request) (*http.Response, error) {
			startedOnce.Do(func() { close(started) })
			<-req.Context().Done()
			return nil, req.Context().Err()
		}}
		svc := &AccountTestService{
			accountRepo:  repo,
			httpUpstream: upstream,
			cfg:          &config.Config{},
		}

		ctx, cancel := context.WithCancel(context.Background())
		gin.SetMode(gin.TestMode)
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/admin/accounts/301/test/batch", nil).WithContext(ctx)

		go func() {
			<-started
			cancel()
		}()

		summary, err := svc.BatchTestAccountConnections(c, 301, BatchTestAccountInput{
			ModelIDs:    []string{"m1", "m2", "m3"},
			Concurrency: 1,
		})
		require.NoError(t, err)
		require.Equal(t, 3, summary.Canceled)
		require.Equal(t, 0, summary.Succeeded)
	})

	t.Run("per_model_timeout_reports_timeout_error_code", func(t *testing.T) {
		upstream := &funcHTTPUpstream{handler: func(req *http.Request) (*http.Response, error) {
			<-req.Context().Done()
			return nil, req.Context().Err()
		}}
		svc := &AccountTestService{
			accountRepo:  repo,
			httpUpstream: upstream,
			cfg:          &config.Config{},
		}
		ev := svc.runSingleBatchModelTest(
			context.Background(),
			cloneAccountForBatchTest(account),
			batchModelJob{index: 0, modelID: "slow-model"},
			"",
			AccountTestModeDefault,
			40*time.Millisecond,
			true,
		)
		require.Equal(t, BatchModelStatusError, ev.Status)
		require.Equal(t, "timeout", ev.ErrorCode)
		require.False(t, ev.Success)
	})
}

func TestAccountTestService_SingleModel_StampsTTFTAndLatency(t *testing.T) {
	account := &Account{
		ID:          302,
		Platform:    PlatformAnthropic,
		Type:        AccountTypeAPIKey,
		Status:      StatusActive,
		Credentials: map[string]any{"api_key": "sk-ant"},
	}
	repo := newBatchTestAccountRepo(account)
	upstream := &funcHTTPUpstream{handler: func(_ *http.Request) (*http.Response, error) {
		time.Sleep(10 * time.Millisecond)
		return newClaudeStreamOKResponse("hi there"), nil
	}}
	svc := &AccountTestService{
		accountRepo:  repo,
		httpUpstream: upstream,
		cfg:          &config.Config{},
	}

	gin.SetMode(gin.TestMode)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/admin/accounts/302/test", nil)

	require.NoError(t, svc.TestAccountConnection(c, 302, "claude-sonnet-4-6", "", AccountTestModeDefault))

	events := parseBatchSSEEvents(t, rec.Body.String())
	var completeEv map[string]any
	for _, ev := range events {
		if ev["type"] == "test_complete" {
			completeEv = ev
		}
	}
	require.NotNil(t, completeEv)
	_, hasTTFT := completeEv["ttft_ms"]
	_, hasLatency := completeEv["latency_ms"]
	require.True(t, hasTTFT, "test_complete must include ttft_ms")
	require.True(t, hasLatency, "test_complete must include latency_ms")
	require.GreaterOrEqual(t, completeEv["latency_ms"].(float64), float64(10))
}

func TestAccountTestService_TypeSafe_UsesExplicitRequestedModel(t *testing.T) {
	account := &Account{
		ID:       303,
		Platform: PlatformTypeSafe,
		Type:     AccountTypeAPIKey,
		Status:   StatusActive,
		Credentials: map[string]any{
			"api_key": "ts-secret",
			"model_mapping": map[string]any{
				"jev-latest": "jev-latest",
				"clef-2":     "upstream-clef-2",
			},
		},
	}
	repo := newBatchTestAccountRepo(account)
	var seenModel string
	upstream := &funcHTTPUpstream{handler: func(req *http.Request) (*http.Response, error) {
		body, _ := io.ReadAll(req.Body)
		var payload struct {
			Model string `json:"model"`
		}
		_ = json.Unmarshal(body, &payload)
		seenModel = payload.Model
		return newJSONResponse(http.StatusOK, `{"model":"upstream-clef-2","answers":{"connection_test":{"type":"noul"}}}`), nil
	}}
	svc := &AccountTestService{
		accountRepo:  repo,
		httpUpstream: upstream,
		cfg:          &config.Config{},
	}

	gin.SetMode(gin.TestMode)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/admin/accounts/303/test", nil)

	require.NoError(t, svc.TestAccountConnection(c, 303, "clef-2", "", AccountTestModeDefault))
	require.Equal(t, "upstream-clef-2", seenModel)
	require.Contains(t, rec.Body.String(), `"model":"upstream-clef-2"`)

	// Also verify extra.allowed_models path without model_mapping
	accountAllowed := &Account{
		ID:       304,
		Platform: PlatformTypeSafe,
		Type:     AccountTypeAPIKey,
		Status:   StatusActive,
		Credentials: map[string]any{
			"api_key": "ts-secret",
		},
		Extra: map[string]any{
			OllamaCloudAllowedModelsExtraKey: []any{"jev-1.16.0", "clef-2"},
		},
	}
	repo.accounts[304] = accountAllowed
	rec2 := httptest.NewRecorder()
	c2, _ := gin.CreateTestContext(rec2)
	c2.Request = httptest.NewRequest(http.MethodPost, "/api/v1/admin/accounts/304/test", nil)
	require.NoError(t, svc.TestAccountConnection(c2, 304, "clef-2", "", AccountTestModeDefault))
	require.Equal(t, "clef-2", seenModel)
}

func TestAccountTestService_BatchTest_ValidationErrorsBeforeSSE(t *testing.T) {
	repo := newBatchTestAccountRepo(&Account{ID: 305, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Status: StatusActive})
	svc := &AccountTestService{accountRepo: repo, cfg: &config.Config{}}

	gin.SetMode(gin.TestMode)
	for _, tc := range []struct {
		name   string
		id     int64
		input  BatchTestAccountInput
		reason string
	}{
		{"empty_models", 305, BatchTestAccountInput{ModelIDs: []string{"  ", ""}}, "BATCH_TEST_MODELS_REQUIRED"},
		{"invalid_timeout_low", 305, BatchTestAccountInput{ModelIDs: []string{"gpt-5"}, TimeoutSeconds: 5}, "BATCH_TEST_INVALID_TIMEOUT"},
		{"invalid_timeout_high", 305, BatchTestAccountInput{ModelIDs: []string{"gpt-5"}, TimeoutSeconds: 500}, "BATCH_TEST_INVALID_TIMEOUT"},
		{"not_found", 9999, BatchTestAccountInput{ModelIDs: []string{"gpt-5"}}, "ACCOUNT_NOT_FOUND"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(rec)
			c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/admin/accounts/305/test/batch", nil)
			_, err := svc.BatchTestAccountConnections(c, tc.id, tc.input)
			require.Error(t, err)
			require.Equal(t, tc.reason, infraerrors.Reason(err))
			require.False(t, c.Writer.Written(), "SSE headers must not be written on validation failure")
		})
	}
}

func TestAccountTestService_RemoveAccountModels_AtomicAndGuards(t *testing.T) {
	account := &Account{
		ID:       401,
		Platform: PlatformAnthropic,
		Type:     AccountTypeAPIKey,
		Status:   StatusActive,
		Credentials: map[string]any{
			"api_key":  "sk-secret-untouched",
			"base_url": "https://relay.example.com",
			"model_mapping": map[string]any{
				"claude-sonnet-4-6": "claude-sonnet-4-6",
				"claude-opus-4-6":   "claude-opus-4-6",
				"claude-*":          "claude-sonnet-4-6",
			},
		},
	}
	repo := newBatchTestAccountRepo(account)
	svc := &AccountTestService{accountRepo: repo, cfg: &config.Config{}}

	// 1. Removes exact key, skips wildcard & missing key, preserves api_key & base_url
	res, err := svc.RemoveAccountModels(context.Background(), 401, []string{"claude-opus-4-6", "claude-*", "not-exist"})
	require.NoError(t, err)
	require.Equal(t, []string{"claude-opus-4-6"}, res.RemovedModels)
	require.Equal(t, 2, res.RemainingCount)
	require.Equal(t, "model_mapping", res.ExplicitSource)
	require.Equal(t, []string{"claude-sonnet-4-6"}, res.ExplicitModels)
	require.Equal(t, []string{"claude-*"}, res.WildcardModels)
	require.Len(t, res.SkippedModels, 2)
	require.Equal(t, 1, repo.removeExplicitCalls)
	require.Equal(t, 0, repo.updateCredCalls, "atomic removal must not call full UpdateCredentials")
	require.Equal(t, "sk-secret-untouched", repo.lastUpdatedCreds["api_key"])
	require.Equal(t, "https://relay.example.com", repo.lastUpdatedCreds["base_url"])
	updatedMapping := repo.lastUpdatedCreds["model_mapping"].(map[string]any)
	require.Contains(t, updatedMapping, "claude-sonnet-4-6")
	require.Contains(t, updatedMapping, "claude-*")
	require.NotContains(t, updatedMapping, "claude-opus-4-6")

	// 2. Empty-mapping guard: account with only 2 exact keys rejects removing all of them
	exactOnly := &Account{
		ID:       402,
		Platform: PlatformOpenAI,
		Type:     AccountTypeAPIKey,
		Status:   StatusActive,
		Credentials: map[string]any{
			"api_key": "sk-openai",
			"model_mapping": map[string]any{
				"gpt-5":     "gpt-5",
				"gpt-5-pro": "gpt-5-pro",
			},
		},
	}
	repo.accounts[402] = exactOnly
	beforeRemoveCalls := repo.removeExplicitCalls
	_, err = svc.RemoveAccountModels(context.Background(), 402, []string{"gpt-5", "gpt-5-pro"})
	require.Error(t, err)
	require.Equal(t, "ACCOUNT_MODEL_MAPPING_CANNOT_BE_EMPTY", infraerrors.Reason(err))
	require.Equal(t, beforeRemoveCalls, repo.removeExplicitCalls, "blocked removal must not write to repository")

	// 3. TypeSafe extra.allowed_models path + empty guard
	typeSafeAcc := &Account{
		ID:          403,
		Platform:    PlatformTypeSafe,
		Type:        AccountTypeAPIKey,
		Status:      StatusActive,
		Credentials: map[string]any{"api_key": "ts-secret"},
		Extra: map[string]any{
			OllamaCloudAllowedModelsExtraKey: []any{"jev-1.16.0", "clef-2"},
			"keep_flag":                      true,
		},
	}
	repo.accounts[403] = typeSafeAcc

	resTS, err := svc.RemoveAccountModels(context.Background(), 403, []string{"clef-2"})
	require.NoError(t, err)
	require.Equal(t, []string{"clef-2"}, resTS.RemovedModels)
	require.Equal(t, "allowed_models", resTS.ExplicitSource)
	require.Equal(t, 1, resTS.RemainingCount)
	require.Equal(t, []string{"jev-1.16.0"}, resTS.ExplicitModels)
	require.Equal(t, 2, repo.removeExplicitCalls)
	require.Equal(t, 0, repo.updateExtraCalls, "atomic removal must use RemoveAccountExplicitModels")

	// Trying to remove last allowed model is blocked
	_, err = svc.RemoveAccountModels(context.Background(), 403, []string{"jev-1.16.0"})
	require.Error(t, err)
	require.Equal(t, "ACCOUNT_MODEL_MAPPING_CANNOT_BE_EMPTY", infraerrors.Reason(err))

	// 4. Account with no explicit mapping is rejected
	noMappingAcc := &Account{
		ID:          404,
		Platform:    PlatformAnthropic,
		Type:        AccountTypeOAuth,
		Status:      StatusActive,
		Credentials: map[string]any{"access_token": "tok"},
	}
	repo.accounts[404] = noMappingAcc
	_, err = svc.RemoveAccountModels(context.Background(), 404, []string{"claude-sonnet-4-6"})
	require.Error(t, err)
	require.Equal(t, "ACCOUNT_NO_EXPLICIT_MODEL_MAPPING", infraerrors.Reason(err))

	// 5. Concurrent removals race safety
	raceAcc := &Account{
		ID:       405,
		Platform: PlatformOpenAI,
		Type:     AccountTypeAPIKey,
		Status:   StatusActive,
		Credentials: map[string]any{
			"api_key": "sk-race",
			"model_mapping": map[string]any{
				"m1": "m1", "m2": "m2", "m3": "m3", "m4": "m4", "m5": "m5",
			},
		},
	}
	repo.accounts[405] = raceAcc
	var wg sync.WaitGroup
	for _, id := range []string{"m1", "m2", "m3"} {
		wg.Add(1)
		go func(modelID string) {
			defer wg.Done()
			_, removeErr := svc.RemoveAccountModels(context.Background(), 405, []string{modelID})
			require.NoError(t, removeErr)
		}(id)
	}
	wg.Wait()
	finalAcc, err := repo.GetByID(context.Background(), 405)
	require.NoError(t, err)
	finalMap := finalAcc.Credentials["model_mapping"].(map[string]any)
	require.Len(t, finalMap, 2)
	require.Contains(t, finalMap, "m4")
	require.Contains(t, finalMap, "m5")
}
