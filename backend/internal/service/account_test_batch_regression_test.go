//go:build unit

package service

import (
	"context"
	"encoding/json"
	"errors"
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
	"github.com/Wei-Shaw/sub2api/internal/pkg/geminicli"
	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	"github.com/Wei-Shaw/sub2api/internal/pkg/tlsfingerprint"
	"github.com/Wei-Shaw/sub2api/internal/pkg/typesafe"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"
)

// P0-1 + P2-6 regression: cross-instance concurrent model removals interleaved
// with OAuth refresh_token rotation and admin api_key rotation never lose updates,
// never roll back rotated secrets, and never wipe upstream_billing_probe.
func TestRemoveAccountModels_CrossInstanceConcurrentWithCredentialRotationPreservesSecretsAndProbe(t *testing.T) {
	t.Parallel()

	account := &Account{
		ID:       501,
		Platform: PlatformOpenAI,
		Type:     AccountTypeAPIKey,
		Status:   StatusActive,
		Credentials: map[string]any{
			"api_key":       "sk-initial",
			"refresh_token": "rt-initial",
			"access_token":  "at-initial",
			"model_mapping": map[string]any{
				"m1": "m1",
				"m2": "m2",
				"m3": "m3",
				"m4": "m4",
			},
		},
		Extra: map[string]any{
			UpstreamBillingProbeExtraKey: map[string]any{
				"status": "ok",
				"rate":   1.5,
			},
		},
	}

	repo := newBatchTestAccountRepo(account)
	svcA := &AccountTestService{accountRepo: repo, cfg: &config.Config{}}
	svcB := &AccountTestService{accountRepo: repo, cfg: &config.Config{}}

	var wg sync.WaitGroup
	wg.Add(4)

	// Instance A removes m1
	go func() {
		defer wg.Done()
		res, err := svcA.RemoveAccountModels(context.Background(), 501, []string{"m1"})
		require.NoError(t, err)
		require.Equal(t, []string{"m1"}, res.RemovedModels)
	}()

	// Instance B removes m2 concurrently (different AccountTestService instance)
	go func() {
		defer wg.Done()
		res, err := svcB.RemoveAccountModels(context.Background(), 501, []string{"m2"})
		require.NoError(t, err)
		require.Equal(t, []string{"m2"}, res.RemovedModels)
	}()

	// Concurrent OAuth refresh_token / access_token rotation directly on the row
	go func() {
		defer wg.Done()
		repo.mu.Lock()
		defer repo.mu.Unlock()
		repo.accounts[501].Credentials["refresh_token"] = "rt-rotated-v2"
		repo.accounts[501].Credentials["access_token"] = "at-rotated-v2"
	}()

	// Concurrent admin api_key rotation directly on the row
	go func() {
		defer wg.Done()
		repo.mu.Lock()
		defer repo.mu.Unlock()
		repo.accounts[501].Credentials["api_key"] = "sk-rotated-v2"
	}()

	wg.Wait()

	finalAcc, err := repo.GetByID(context.Background(), 501)
	require.NoError(t, err)
	require.Equal(t, "sk-rotated-v2", finalAcc.Credentials["api_key"])
	require.Equal(t, "rt-rotated-v2", finalAcc.Credentials["refresh_token"])
	require.Equal(t, "at-rotated-v2", finalAcc.Credentials["access_token"])
	require.NotNil(t, finalAcc.Extra[UpstreamBillingProbeExtraKey], "upstream_billing_probe must remain untouched")
	mapping := finalAcc.Credentials["model_mapping"].(map[string]any)
	require.Len(t, mapping, 2)
	require.Contains(t, mapping, "m3")
	require.Contains(t, mapping, "m4")
	require.NotContains(t, mapping, "m1")
	require.NotContains(t, mapping, "m2")
}

type failingSSEWriter struct {
	header     http.Header
	statusCode int
	failAfter  int
	writes     int
}

func (w *failingSSEWriter) Header() http.Header {
	if w.header == nil {
		w.header = make(http.Header)
	}
	return w.header
}

func (w *failingSSEWriter) Write(p []byte) (int, error) {
	w.writes++
	if w.writes > w.failAfter {
		return 0, errors.New("broken pipe")
	}
	return len(p), nil
}

func (w *failingSSEWriter) WriteHeader(code int) {
	w.statusCode = code
}

func (w *failingSSEWriter) Flush() {}

// P1-4 regression: SSE writer write failure must immediately cascade-cancel
// batchCtx so queued serial models do NOT execute upstream requests, and worker
// panics are recovered deterministically without leaking goroutines.
func TestBatchTestAccountConnections_SSEWriteFailureCascadesCancelAndRecoversPanic(t *testing.T) {
	gin.SetMode(gin.TestMode)

	t.Run("writer failure cascades cancel to remaining serial models", func(t *testing.T) {
		account := &Account{
			ID:          502,
			Platform:    PlatformAnthropic,
			Type:        AccountTypeAPIKey,
			Status:      StatusActive,
			Concurrency: 1,
			Credentials: map[string]any{
				"api_key":  "sk-ant-test",
				"base_url": "https://api.anthropic.com",
			},
		}
		var upstreamCalls atomic.Int32
		upstream := &funcHTTPUpstream{
			handler: func(req *http.Request) (*http.Response, error) {
				upstreamCalls.Add(1)
				// Wait slightly so writer failure on batch_start/model_start cancels batchCtx.
				select {
				case <-req.Context().Done():
					return nil, req.Context().Err()
				case <-time.After(40 * time.Millisecond):
					return newClaudeStreamOKResponse("ok"), nil
				}
			},
		}
		repo := newBatchTestAccountRepo(account)
		svc := &AccountTestService{
			accountRepo:  repo,
			httpUpstream: upstream,
			cfg:          &config.Config{},
		}

		fw := &failingSSEWriter{failAfter: 0} // fail on the very first SSE write
		c, _ := gin.CreateTestContext(fw)
		c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/admin/accounts/502/test/batch", nil)

		summary, err := svc.BatchTestAccountConnections(c, 502, BatchTestAccountInput{
			ModelIDs:    []string{"m1", "m2", "m3", "m4"},
			Concurrency: 1,
		})
		require.NoError(t, err)
		require.NotNil(t, summary)
		require.LessOrEqual(t, upstreamCalls.Load(), int32(1), "cascade cancel must prevent queued models from hitting upstream")
		require.GreaterOrEqual(t, summary.Canceled, 3, "queued models must be marked canceled after writer failure")
	})

	t.Run("worker panic is recovered cleanly and emits batch_complete", func(t *testing.T) {
		account := &Account{
			ID:          503,
			Platform:    PlatformAnthropic,
			Type:        AccountTypeAPIKey,
			Status:      StatusActive,
			Concurrency: 2,
			Credentials: map[string]any{
				"api_key":  "sk-ant-test",
				"base_url": "https://api.anthropic.com",
			},
		}
		upstream := &funcHTTPUpstream{
			handler: func(req *http.Request) (*http.Response, error) {
				raw, _ := io.ReadAll(req.Body)
				if strings.Contains(string(raw), "panic-model") {
					panic("unexpected nil dereference in probe")
				}
				return newClaudeStreamOKResponse("ok"), nil
			},
		}
		repo := newBatchTestAccountRepo(account)
		svc := &AccountTestService{
			accountRepo:  repo,
			httpUpstream: upstream,
			cfg:          &config.Config{},
		}

		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/admin/accounts/503/test/batch", nil)

		summary, err := svc.BatchTestAccountConnections(c, 503, BatchTestAccountInput{
			ModelIDs:    []string{"panic-model", "good-model"},
			Concurrency: 2,
		})
		require.NoError(t, err)
		require.Equal(t, 1, summary.Succeeded)
		require.Equal(t, 1, summary.Failed)

		events := parseBatchSSEEvents(t, rec.Body.String())
		var sawPanicErr, sawBatchComplete bool
		for _, ev := range events {
			if ev["type"] == "model_complete" && ev["model_id"] == "panic-model" {
				sawPanicErr = true
				require.Equal(t, BatchModelStatusError, ev["status"])
				require.Equal(t, "internal_panic", ev["error_code"])
				require.Equal(t, true, ev["account_level"])
			}
			if ev["type"] == "batch_complete" {
				sawBatchComplete = true
			}
		}
		require.True(t, sawPanicErr)
		require.True(t, sawBatchComplete)
	})
}

// P1-5 regression: TypeSafe batch mode must never silently rewrite an unknown
// pasted custom model ID to jev-latest and report it as succeeded under the
// bogus ID.
func TestBatchTestAccountConnections_TypeSafeRejectsUnknownCustomModelID(t *testing.T) {
	gin.SetMode(gin.TestMode)

	t.Run("explicit mapping skips unknown custom model without probing jev-latest", func(t *testing.T) {
		account := &Account{
			ID:          504,
			Platform:    PlatformTypeSafe,
			Type:        AccountTypeAPIKey,
			Status:      StatusActive,
			Concurrency: 2,
			Credentials: map[string]any{
				"api_key":  "ts-key",
				"base_url": "https://typesafe.example.com",
				"model_mapping": map[string]any{
					"jev-1.16.0": "jev-1.16.0",
				},
			},
		}
		var probedModels []string
		var mu sync.Mutex
		upstream := &funcHTTPUpstream{
			handler: func(req *http.Request) (*http.Response, error) {
				raw, _ := io.ReadAll(req.Body)
				var payload map[string]any
				_ = json.Unmarshal(raw, &payload)
				mu.Lock()
				probedModels = append(probedModels, payload["model"].(string))
				mu.Unlock()
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": []string{"application/json"}},
					Body:       io.NopCloser(strings.NewReader(`{"answers":{"connection_test":"yes"}}`)),
				}, nil
			},
		}
		repo := newBatchTestAccountRepo(account)
		svc := &AccountTestService{
			accountRepo:  repo,
			httpUpstream: upstream,
			cfg:          &config.Config{},
		}

		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/admin/accounts/504/test/batch", nil)

		summary, err := svc.BatchTestAccountConnections(c, 504, BatchTestAccountInput{
			ModelIDs:    []string{"jev-1.16.0", "totally-unknown-custom-model"},
			Concurrency: 2,
		})
		require.NoError(t, err)
		require.Equal(t, 1, summary.Succeeded)
		require.Equal(t, 1, summary.Skipped)
		require.Equal(t, []string{"jev-1.16.0"}, probedModels, "unknown custom model must NOT hit upstream as jev-latest")

		events := parseBatchSSEEvents(t, rec.Body.String())
		var unknownEv map[string]any
		var knownEv map[string]any
		for _, ev := range events {
			if ev["type"] == "model_complete" {
				if ev["model_id"] == "totally-unknown-custom-model" {
					unknownEv = ev
				} else if ev["model_id"] == "jev-1.16.0" {
					knownEv = ev
				}
			}
		}
		require.NotNil(t, unknownEv)
		require.Equal(t, BatchModelStatusSkipped, unknownEv["status"])
		require.Equal(t, "unsupported_model", unknownEv["error_code"])
		require.NotNil(t, knownEv)
		require.Equal(t, BatchModelStatusSuccess, knownEv["status"])
		// P2-5: TypeSafe non-streaming probe must omit ttft_ms instead of reporting 0/latency.
		_, hasTTFT := knownEv["ttft_ms"]
		require.False(t, hasTTFT, "non-streaming TypeSafe probe must omit ttft_ms")
	})

	t.Run("default TypeSafe account without mapping only allows jev-latest", func(t *testing.T) {
		account := &Account{
			ID:       505,
			Platform: PlatformTypeSafe,
			Type:     AccountTypeAPIKey,
			Credentials: map[string]any{
				"api_key": "ts-key",
			},
		}
		jobUnknown := classifyBatchModelJob(account, 0, "random-unknown-id", AccountTestModeDefault)
		require.Equal(t, "unsupported_model", jobUnknown.skipCode)

		jobDefault := classifyBatchModelJob(account, 1, typesafe.JevLatestModel, AccountTestModeDefault)
		require.Empty(t, jobDefault.skipCode)
	})
}

// P1-6 regression: Anthropic and Gemini streams must reject HTTP 200 empty
// responses and must process trailing SSE lines without a final newline.
func TestProcessClaudeAndGeminiStreams_RejectEmpty200AndHandleTrailingEOF(t *testing.T) {
	gin.SetMode(gin.TestMode)

	svc := &AccountTestService{}

	t.Run("claude empty 200 fails instead of succeeding", func(t *testing.T) {
		c, rec := newTestContext()
		err := svc.processClaudeStream(c, strings.NewReader(""))
		require.Error(t, err)
		require.Contains(t, rec.Body.String(), `"type":"error"`)
		require.NotContains(t, rec.Body.String(), `"success":true`)
	})

	t.Run("claude trailing error without newline is surfaced", func(t *testing.T) {
		c, rec := newTestContext()
		err := svc.processClaudeStream(c, strings.NewReader(`data: {"type":"error","error":{"message":"model overloaded"}}`))
		require.ErrorContains(t, err, "model overloaded")
		require.Contains(t, rec.Body.String(), "model overloaded")
	})

	t.Run("claude trailing content without newline succeeds", func(t *testing.T) {
		c, rec := newTestContext()
		err := svc.processClaudeStream(c, strings.NewReader(`data: {"type":"content_block_delta","delta":{"text":"hi"}}`))
		require.NoError(t, err)
		require.Contains(t, rec.Body.String(), `"text":"hi"`)
		require.Contains(t, rec.Body.String(), `"success":true`)
	})

	t.Run("gemini empty 200 fails instead of succeeding", func(t *testing.T) {
		c, rec := newTestContext()
		err := svc.processGeminiStream(c, strings.NewReader("   \n"))
		require.Error(t, err)
		require.Contains(t, rec.Body.String(), `"type":"error"`)
		require.NotContains(t, rec.Body.String(), `"success":true`)
	})

	t.Run("gemini trailing error without newline is surfaced", func(t *testing.T) {
		c, rec := newTestContext()
		err := svc.processGeminiStream(c, strings.NewReader(`data: {"error":{"message":"quota exceeded"}}`))
		require.ErrorContains(t, err, "quota exceeded")
		require.Contains(t, rec.Body.String(), "quota exceeded")
	})

	t.Run("gemini trailing valid candidate without newline succeeds", func(t *testing.T) {
		c, rec := newTestContext()
		err := svc.processGeminiStream(c, strings.NewReader(`data: {"candidates":[{"content":{"parts":[{"text":"hello"}]},"finishReason":"STOP"}]}`))
		require.NoError(t, err)
		require.Contains(t, rec.Body.String(), `"text":"hello"`)
		require.Contains(t, rec.Body.String(), `"success":true`)
	})
}

type stubAgentIdentityWSInvalidator struct {
	mu    sync.Mutex
	calls []int64
}

func (s *stubAgentIdentityWSInvalidator) InvalidateAgentIdentityWSConnections(accountID int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = append(s.calls, accountID)
}

func (s *stubAgentIdentityWSInvalidator) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.calls)
}

// P1-7 regression: OpenAI Agent Identity read-only probes must NEVER register a
// new task, NEVER persist credentials, and NEVER invalidate active WS sessions.
func TestBatchTestAccountConnections_OpenAIAgentIdentityReadOnlyIsolation(t *testing.T) {
	gin.SetMode(gin.TestMode)

	_, privKeyB64 := newTestAgentIdentityKey(t)

	t.Run("missing task_id short-circuits in read-only mode with zero persistence and zero WS invalidation", func(t *testing.T) {
		account := &Account{
			ID:          506,
			Platform:    PlatformOpenAI,
			Type:        AccountTypeOAuth,
			Status:      StatusActive,
			Concurrency: 2,
			Credentials: map[string]any{
				"auth_mode":         OpenAIAuthModeAgentIdentity,
				"agent_runtime_id":  "runtime-ro-1",
				"agent_private_key": privKeyB64,
				// intentionally missing task_id
			},
		}
		var upstreamCalls atomic.Int32
		upstream := &funcHTTPUpstream{
			handler: func(req *http.Request) (*http.Response, error) {
				upstreamCalls.Add(1)
				return newClaudeStreamOKResponse("should-not-run"), nil
			},
		}
		wsInv := &stubAgentIdentityWSInvalidator{}
		repo := newBatchTestAccountRepo(account)
		svc := &AccountTestService{
			accountRepo:     repo,
			httpUpstream:    upstream,
			agentIdentityWS: wsInv,
			cfg:             &config.Config{},
		}

		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/admin/accounts/506/test/batch", nil)

		summary, err := svc.BatchTestAccountConnections(c, 506, BatchTestAccountInput{
			ModelIDs:           []string{"gpt-5", "gpt-5.1"},
			Concurrency:        2,
			MutateAccountState: false,
		})
		require.NoError(t, err)
		require.Equal(t, 2, summary.Failed)
		require.Equal(t, int32(0), upstreamCalls.Load())
		require.Equal(t, 0, repo.updateCredCalls, "read-only probe must not persist credentials")
		require.Equal(t, 0, repo.updateCalls, "read-only probe must not update account")
		require.Equal(t, 0, wsInv.count(), "read-only probe must not invalidate live WS connections")

		events := parseBatchSSEEvents(t, rec.Body.String())
		for _, ev := range events {
			if ev["type"] == "model_complete" {
				require.Equal(t, "agent_identity_task_missing", ev["error_code"])
				require.Equal(t, true, ev["account_level"])
			}
		}
	})

	t.Run("401 invalid_task_id skips re-registration in read-only mode with zero persistence and zero WS invalidation", func(t *testing.T) {
		account := &Account{
			ID:          507,
			Platform:    PlatformOpenAI,
			Type:        AccountTypeOAuth,
			Status:      StatusActive,
			Concurrency: 1,
			Credentials: map[string]any{
				"auth_mode":         OpenAIAuthModeAgentIdentity,
				"agent_runtime_id":  "runtime-ro-2",
				"agent_private_key": privKeyB64,
				"task_id":           "existing-task-id",
			},
		}
		var upstreamCalls atomic.Int32
		upstream := &funcHTTPUpstream{
			handler: func(req *http.Request) (*http.Response, error) {
				upstreamCalls.Add(1)
				return &http.Response{
					StatusCode: http.StatusUnauthorized,
					Header:     http.Header{"Content-Type": []string{"application/json"}},
					Body:       io.NopCloser(strings.NewReader(`{"error":{"code":"invalid_task_id","message":"task expired"}}`)),
				}, nil
			},
		}
		wsInv := &stubAgentIdentityWSInvalidator{}
		repo := newBatchTestAccountRepo(account)
		svc := &AccountTestService{
			accountRepo:     repo,
			httpUpstream:    upstream,
			agentIdentityWS: wsInv,
			cfg:             &config.Config{},
		}

		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/admin/accounts/507/test/batch", nil)

		summary, err := svc.BatchTestAccountConnections(c, 507, BatchTestAccountInput{
			ModelIDs:           []string{"gpt-5"},
			Concurrency:        1,
			MutateAccountState: false,
		})
		require.NoError(t, err)
		require.Equal(t, 1, summary.Failed)
		require.Equal(t, int32(1), upstreamCalls.Load(), "must not retry after invalid_task_id in read-only mode")
		require.Equal(t, 0, repo.updateCredCalls)
		require.Equal(t, 0, repo.updateCalls)
		require.Equal(t, 0, repo.setErrorCalls)
		require.Equal(t, 0, wsInv.count())

		events := parseBatchSSEEvents(t, rec.Body.String())
		var found bool
		for _, ev := range events {
			if ev["type"] == "model_complete" {
				found = true
				require.Equal(t, "agent_identity_task_invalid", ev["error_code"])
				require.Equal(t, true, ev["account_level"])
			}
		}
		require.True(t, found)
	})

	t.Run("agentIdentityContextLock respects context cancellation", func(t *testing.T) {
		lock := newAgentIdentityContextLock()
		require.NoError(t, lock.lockContext(context.Background()))
		defer lock.unlock()

		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
		defer cancel()
		err := lock.lockContext(ctx)
		require.ErrorIs(t, err, context.DeadlineExceeded)
	})
}

type failingOAuthRefreshExecutor struct {
	calls atomic.Int32
	err   error
}

func (e *failingOAuthRefreshExecutor) Refresh(_ context.Context, _ *Account) (map[string]any, error) {
	e.calls.Add(1)
	return nil, e.err
}

// P1-8 regression:
//  1. Prewarm failure short-circuits the batch cleanly with account_level: true
//     instead of repeating N failing refreshes across workers.
//  2. Gemini OAuth read-only auto_detect_project_id discovers project_id in memory
//     so workers target Code Assist instead of misrouting to AI Studio, with zero DB writes.
func TestBatchTestAccountConnections_PrewarmShortCircuitAndReadOnlyGeminiProjectDiscovery(t *testing.T) {
	gin.SetMode(gin.TestMode)

	t.Run("grok prewarm failure short-circuits all models once with account_level error", func(t *testing.T) {
		expiredAt := time.Now().Add(-10 * time.Minute).Format(time.RFC3339)
		account := &Account{
			ID:          508,
			Platform:    PlatformGrok,
			Type:        AccountTypeOAuth,
			Status:      StatusActive,
			Concurrency: 2,
			Credentials: map[string]any{
				"access_token":  "expired-tok",
				"refresh_token": "rt-grok",
				"expires_at":    expiredAt,
			},
		}
		repo := newBatchTestAccountRepo(account)
		grokTP := NewGrokTokenProvider(repo, nil)
		// refreshAPI nil with expired token => errGrokOAuthRefreshNotConfigured during prewarm!
		var upstreamCalls atomic.Int32
		upstream := &funcHTTPUpstream{
			handler: func(req *http.Request) (*http.Response, error) {
				upstreamCalls.Add(1)
				return newClaudeStreamOKResponse("unused"), nil
			},
		}
		svc := &AccountTestService{
			accountRepo:       repo,
			grokTokenProvider: grokTP,
			httpUpstream:      upstream,
			cfg:               &config.Config{},
		}

		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/admin/accounts/508/test/batch", nil)

		summary, err := svc.BatchTestAccountConnections(c, 508, BatchTestAccountInput{
			ModelIDs:    []string{"grok-4.5", "grok-4", "grok-3"},
			Concurrency: 1,
		})
		require.NoError(t, err)
		require.Equal(t, 3, summary.Failed)
		require.Equal(t, int32(0), upstreamCalls.Load(), "prewarm failure must short-circuit before hitting upstream")

		events := parseBatchSSEEvents(t, rec.Body.String())
		completeCount := 0
		for _, ev := range events {
			if ev["type"] == "model_complete" {
				completeCount++
				require.Equal(t, "account_credential_error", ev["error_code"])
				require.Equal(t, true, ev["account_level"])
			}
		}
		require.Equal(t, 3, completeCount)
	})

	t.Run("gemini oauth read-only discovers project_id in memory without DB persistence", func(t *testing.T) {
		var codeAssistLoadCalls atomic.Int32
		codeAssistSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			codeAssistLoadCalls.Add(1)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"cloudaicompanionProject":"discovered-proj-123","currentTier":{"id":"standard-tier"}}`))
		}))
		defer codeAssistSrv.Close()

		futureExp := time.Now().Add(1 * time.Hour).Format(time.RFC3339)
		account := &Account{
			ID:          509,
			Platform:    PlatformGemini,
			Type:        AccountTypeOAuth,
			Status:      StatusActive,
			Concurrency: 2,
			Credentials: map[string]any{
				"access_token":           "valid-gemini-oauth-token",
				"expires_at":             futureExp,
				"auto_detect_project_id": "true",
				// intentionally no project_id yet
			},
		}
		repo := newBatchTestAccountRepo(account)
		oauthSvc := &GeminiOAuthService{
			codeAssist: &stubGeminiCodeAssistClient{
				projectID: "discovered-proj-123",
				tierID:    "standard-tier",
				calls:     &codeAssistLoadCalls,
			},
		}
		geminiTP := NewGeminiTokenProvider(repo, nil, oauthSvc)

		var seenURLs []string
		var seenBodies []string
		var mu sync.Mutex
		upstream := &funcHTTPUpstream{
			handler: func(req *http.Request) (*http.Response, error) {
				raw, _ := io.ReadAll(req.Body)
				mu.Lock()
				seenURLs = append(seenURLs, req.URL.String())
				seenBodies = append(seenBodies, string(raw))
				mu.Unlock()
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": []string{"text/event-stream"}},
					Body:       io.NopCloser(strings.NewReader("data: {\"response\":{\"candidates\":[{\"content\":{\"parts\":[{\"text\":\"ok\"}]},\"finishReason\":\"STOP\"}]}}\n\n")),
				}, nil
			},
		}

		svc := &AccountTestService{
			accountRepo:         repo,
			geminiTokenProvider: geminiTP,
			httpUpstream:        upstream,
			cfg:                 &config.Config{},
		}

		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/admin/accounts/509/test/batch", nil)

		summary, err := svc.BatchTestAccountConnections(c, 509, BatchTestAccountInput{
			ModelIDs:           []string{"gemini-2.5-flash", "gemini-2.5-pro"},
			Concurrency:        2,
			MutateAccountState: false,
		})
		require.NoError(t, err)
		require.Equal(t, 2, summary.Succeeded)
		require.Equal(t, int32(1), codeAssistLoadCalls.Load(), "project_id auto-detection must run once during prewarm")
		require.Equal(t, 0, repo.updateCredCalls, "read-only mode must NOT persist discovered project_id to DB")
		require.Equal(t, 0, repo.updateCalls)
		require.Len(t, seenURLs, 2)
		for i := range seenURLs {
			require.Contains(t, seenURLs[i], "v1internal:streamGenerateContent", "workers must target Code Assist using in-memory discovered project_id")
			require.Contains(t, seenBodies[i], `"project":"discovered-proj-123"`)
		}
	})
}

type stubGeminiCodeAssistClient struct {
	projectID string
	tierID    string
	calls     *atomic.Int32
}

func (c *stubGeminiCodeAssistClient) LoadCodeAssist(_ context.Context, _ string, _ string, _ *geminicli.LoadCodeAssistRequest) (*geminicli.LoadCodeAssistResponse, error) {
	if c.calls != nil {
		c.calls.Add(1)
	}
	return &geminicli.LoadCodeAssistResponse{
		CloudAICompanionProject: c.projectID,
		CurrentTier:             &geminicli.TierInfo{ID: c.tierID},
	}, nil
}

func (c *stubGeminiCodeAssistClient) OnboardUser(_ context.Context, _ string, _ string, _ *geminicli.OnboardUserRequest) (*geminicli.OnboardUserResponse, error) {
	return nil, errors.New("unexpected OnboardUser")
}

// P2-1 regression: deep copy isolates nested maps, slices of maps, Proxy
// pointer fields, and clears shared relation pointers under -race.
func TestCloneAccountForBatchTest_DeepCopyIsolationUnderRace(t *testing.T) {
	t.Parallel()

	exp := time.Now().Add(time.Hour)
	backupID := int64(99)
	proxyID := int64(10)
	src := &Account{
		ID:       510,
		Platform: PlatformOpenAI,
		Type:     AccountTypeAPIKey,
		ProxyID:  &proxyID,
		Proxy: &Proxy{
			ID:            proxyID,
			Protocol:      "http",
			Host:          "127.0.0.1",
			Port:          8080,
			ExpiresAt:     &exp,
			BackupProxyID: &backupID,
		},
		GroupIDs: []int64{1, 2},
		Groups:   []*Group{{ID: 1, Name: "shared-group"}},
		AccountGroups: []AccountGroup{
			{AccountID: 510, GroupID: 1, Priority: 50},
		},
		Credentials: map[string]any{
			"api_key": "sk-orig",
			"nested_list": []map[string]any{
				{"k": "v1"},
			},
		},
		Extra: map[string]any{
			"allowed_models": []string{"m1", "m2"},
			"nested_map": map[string]any{
				"items": []any{map[string]any{"x": "orig"}},
			},
		},
	}

	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			cp := cloneAccountForBatchTest(src)
			require.Nil(t, cp.Groups)
			require.Nil(t, cp.AccountGroups)
			cp.Credentials["api_key"] = "mutated"
			cp.Credentials["nested_list"].([]map[string]any)[0]["k"] = "mutated"
			cp.Extra["allowed_models"].([]string)[0] = "mutated"
			cp.Extra["nested_map"].(map[string]any)["items"].([]any)[0].(map[string]any)["x"] = "mutated"
			*cp.Proxy.BackupProxyID = int64(idx + 1000)
			*cp.Proxy.ExpiresAt = time.Now().Add(24 * time.Hour)
		}(i)
	}
	wg.Wait()

	require.Equal(t, "sk-orig", src.Credentials["api_key"])
	require.Equal(t, "v1", src.Credentials["nested_list"].([]map[string]any)[0]["k"])
	require.Equal(t, "m1", src.Extra["allowed_models"].([]string)[0])
	require.Equal(t, "orig", src.Extra["nested_map"].(map[string]any)["items"].([]any)[0].(map[string]any)["x"])
	require.Equal(t, int64(99), *src.Proxy.BackupProxyID)
}

// P2-5 regression:
//  1. Single-model TestAccountConnection initializes initAccountTestLogger only once
//     (producing a single test_id field, never duplicated).
//  2. OpenAI Compact probe omits ttft_ms because its completion message is local/synthetic.
func TestAccountTestLoggerInitOnceAndCompactOmitsSyntheticTTFT(t *testing.T) {
	gin.SetMode(gin.TestMode)

	t.Run("initAccountTestLogger runs once per single-model test", func(t *testing.T) {
		core, logs := observer.New(zap.WarnLevel)
		baseLogger := zap.New(core)

		account := &Account{
			ID:       511,
			Platform: PlatformAnthropic,
			Type:     AccountTypeAPIKey,
			Credentials: map[string]any{
				"api_key": "", // triggers sendErrorAndEnd -> logAccountTestError
			},
		}
		repo := newBatchTestAccountRepo(account)
		svc := &AccountTestService{accountRepo: repo, cfg: &config.Config{}}

		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		req := httptest.NewRequest(http.MethodPost, "/api/v1/admin/accounts/511/test", nil)
		c.Request = req.WithContext(logger.IntoContext(req.Context(), baseLogger))

		err := svc.TestAccountConnection(c, 511, "claude-sonnet-4-6", "", AccountTestModeDefault)
		require.Error(t, err)

		entries := logs.All()
		require.Len(t, entries, 1)
		testIDCount := 0
		for _, field := range entries[0].Context {
			if field.Key == "test_id" {
				testIDCount++
			}
		}
		require.Equal(t, 1, testIDCount, "initAccountTestLogger must only attach a single test_id")
	})

	t.Run("openai compact batch probe omits ttft_ms while preserving latency_ms", func(t *testing.T) {
		account := &Account{
			ID:          512,
			Platform:    PlatformOpenAI,
			Type:        AccountTypeAPIKey,
			Status:      StatusActive,
			Concurrency: 1,
			Credentials: map[string]any{
				"api_key":  "sk-openai-compact",
				"base_url": "https://api.openai.com",
			},
		}
		upstream := &funcHTTPUpstream{
			handler: func(req *http.Request) (*http.Response, error) {
				body := "data: {\"type\":\"response.completed\",\"response\":{\"status\":\"completed\",\"output\":[{\"type\":\"compaction\",\"encrypted_content\":\"enc\"}]}}\n\n"
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": []string{"text/event-stream"}},
					Body:       io.NopCloser(strings.NewReader(body)),
				}, nil
			},
		}
		repo := newBatchTestAccountRepo(account)
		svc := &AccountTestService{
			accountRepo:  repo,
			httpUpstream: upstream,
			cfg:          &config.Config{},
		}

		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/admin/accounts/512/test/batch", nil)

		summary, err := svc.BatchTestAccountConnections(c, 512, BatchTestAccountInput{
			ModelIDs:    []string{"gpt-5.4"},
			Concurrency: 1,
			Mode:        AccountTestModeCompact,
		})
		require.NoError(t, err)
		require.Equal(t, 1, summary.Succeeded)

		events := parseBatchSSEEvents(t, rec.Body.String())
		var modelComplete map[string]any
		for _, ev := range events {
			if ev["type"] == "model_complete" {
				modelComplete = ev
			}
		}
		require.NotNil(t, modelComplete)
		require.Equal(t, BatchModelStatusSuccess, modelComplete["status"])
		_, hasTTFT := modelComplete["ttft_ms"]
		require.False(t, hasTTFT, "compact probe synthetic text must not produce a fake ttft_ms")
		_, hasLatency := modelComplete["latency_ms"]
		require.True(t, hasLatency)
	})
}

// ---------- R2 P0-B, P1-E, P1-F, P2-I, P2-J regression tests ----------

// P0-B regression: backend fail-closed whitelist for removable_failure.
// Auth (401 / missing key), quota/rate-limit (429), upstream 5xx, timeout, and
// HTML 404 errors must NEVER set removable_failure=true; only confirmed
// model-level rejections (e.g., JSON 404 model_not_found) set removable_failure=true.
func TestBatchTestAccountConnections_ErrorClassificationAndRemovableFailureWhitelist(t *testing.T) {
	gin.SetMode(gin.TestMode)

	runSingle := func(t *testing.T, acc *Account, modelID string, upstream *funcHTTPUpstream, timeoutSec int) map[string]any {
		t.Helper()
		repo := newBatchTestAccountRepo(acc)
		svc := &AccountTestService{
			accountRepo:  repo,
			httpUpstream: upstream,
			cfg:          &config.Config{},
		}
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/admin/accounts/test/batch", nil)
		_, err := svc.BatchTestAccountConnections(c, acc.ID, BatchTestAccountInput{
			ModelIDs:       []string{modelID},
			Concurrency:    1,
			TimeoutSeconds: timeoutSec,
		})
		require.NoError(t, err)
		for _, ev := range parseBatchSSEEvents(t, rec.Body.String()) {
			if ev["type"] == "model_complete" && ev["model_id"] == modelID {
				return ev
			}
		}
		t.Fatalf("missing model_complete event for %s in %s", modelID, rec.Body.String())
		return nil
	}

	t.Run("TypeSafe 401 is auth_error account_level and non-removable", func(t *testing.T) {
		acc := &Account{
			ID:       601,
			Platform: PlatformTypeSafe,
			Type:     AccountTypeAPIKey,
			Status:   StatusActive,
			Credentials: map[string]any{
				"api_key":       "bad-ts-key",
				"base_url":      "https://typesafe.example.com",
				"model_mapping": map[string]any{"jev-a": "jev-a", "jev-b": "jev-b"},
			},
		}
		upstream := &funcHTTPUpstream{handler: func(req *http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusUnauthorized,
				Header:     http.Header{"Content-Type": []string{"application/json"}},
				Body:       io.NopCloser(strings.NewReader(`{"error":"invalid credential"}`)),
			}, nil
		}}
		ev := runSingle(t, acc, "jev-a", upstream, 15)
		require.Equal(t, BatchModelStatusError, ev["status"])
		require.Equal(t, BatchErrorCategoryAuthError, ev["error_category"])
		require.Equal(t, true, ev["account_level"])
		require.NotEqual(t, true, ev["removable_failure"])
	})

	t.Run("OpenAI 401 is auth_error account_level and non-removable", func(t *testing.T) {
		acc := &Account{
			ID:       602,
			Platform: PlatformOpenAI,
			Type:     AccountTypeAPIKey,
			Status:   StatusActive,
			Credentials: map[string]any{
				"api_key":       "sk-bad",
				"base_url":      "https://api.openai.com",
				"model_mapping": map[string]any{"gpt-5": "gpt-5", "gpt-5.1": "gpt-5.1"},
			},
		}
		upstream := &funcHTTPUpstream{handler: func(req *http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusUnauthorized,
				Header:     http.Header{"Content-Type": []string{"application/json"}},
				Body:       io.NopCloser(strings.NewReader(`{"error":{"message":"Incorrect API key provided","type":"invalid_request_error","code":"invalid_api_key"}}`)),
			}, nil
		}}
		ev := runSingle(t, acc, "gpt-5", upstream, 15)
		require.Equal(t, BatchErrorCategoryAuthError, ev["error_category"])
		require.Equal(t, true, ev["account_level"])
		require.NotEqual(t, true, ev["removable_failure"])
	})

	t.Run("missing API key is auth_error account_level and non-removable", func(t *testing.T) {
		acc := &Account{
			ID:          603,
			Platform:    PlatformAnthropic,
			Type:        AccountTypeAPIKey,
			Status:      StatusActive,
			Credentials: map[string]any{"api_key": ""},
		}
		ev := runSingle(t, acc, "claude-sonnet-4-6", &funcHTTPUpstream{}, 15)
		require.Equal(t, BatchErrorCategoryAuthError, ev["error_category"])
		require.Equal(t, true, ev["account_level"])
		require.NotEqual(t, true, ev["removable_failure"])
	})

	t.Run("upstream 429 is quota_error account_level and non-removable", func(t *testing.T) {
		acc := &Account{
			ID:       604,
			Platform: PlatformOpenAI,
			Type:     AccountTypeAPIKey,
			Status:   StatusActive,
			Credentials: map[string]any{
				"api_key":  "sk-ok",
				"base_url": "https://api.openai.com",
			},
		}
		upstream := &funcHTTPUpstream{handler: func(req *http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusTooManyRequests,
				Header:     http.Header{"Content-Type": []string{"application/json"}},
				Body:       io.NopCloser(strings.NewReader(`{"error":{"message":"Rate limit reached","type":"rate_limit_error"}}`)),
			}, nil
		}}
		ev := runSingle(t, acc, "gpt-5", upstream, 15)
		require.Equal(t, BatchErrorCategoryQuotaError, ev["error_category"])
		require.Equal(t, true, ev["account_level"])
		require.NotEqual(t, true, ev["removable_failure"])
	})

	t.Run("upstream 500 is upstream_server_error and non-removable", func(t *testing.T) {
		acc := &Account{
			ID:       605,
			Platform: PlatformOpenAI,
			Type:     AccountTypeAPIKey,
			Status:   StatusActive,
			Credentials: map[string]any{
				"api_key":  "sk-ok",
				"base_url": "https://api.openai.com",
			},
		}
		upstream := &funcHTTPUpstream{handler: func(req *http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusInternalServerError,
				Header:     http.Header{"Content-Type": []string{"application/json"}},
				Body:       io.NopCloser(strings.NewReader(`{"error":{"message":"internal error"}}`)),
			}, nil
		}}
		ev := runSingle(t, acc, "gpt-5", upstream, 15)
		require.Equal(t, BatchErrorCategoryUpstreamServerError, ev["error_category"])
		require.NotEqual(t, true, ev["removable_failure"])
	})

	t.Run("HTML proxy 404 is account_error and non-removable", func(t *testing.T) {
		acc := &Account{
			ID:       606,
			Platform: PlatformOpenAI,
			Type:     AccountTypeAPIKey,
			Status:   StatusActive,
			Credentials: map[string]any{
				"api_key":  "sk-ok",
				"base_url": "https://wrong-path.example.com",
			},
		}
		upstream := &funcHTTPUpstream{handler: func(req *http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusNotFound,
				Header:     http.Header{"Content-Type": []string{"text/html"}},
				Body:       io.NopCloser(strings.NewReader(`<!DOCTYPE html><html><body>404 page not found</body></html>`)),
			}, nil
		}}
		ev := runSingle(t, acc, "gpt-5", upstream, 15)
		require.Equal(t, BatchErrorCategoryAccountError, ev["error_category"])
		require.Equal(t, true, ev["account_level"])
		require.NotEqual(t, true, ev["removable_failure"])
	})

	t.Run("JSON 404 model_not_found is model_error and explicitly removable", func(t *testing.T) {
		acc := &Account{
			ID:       607,
			Platform: PlatformOpenAI,
			Type:     AccountTypeAPIKey,
			Status:   StatusActive,
			Credentials: map[string]any{
				"api_key":  "sk-ok",
				"base_url": "https://api.openai.com",
			},
		}
		upstream := &funcHTTPUpstream{handler: func(req *http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusNotFound,
				Header:     http.Header{"Content-Type": []string{"application/json"}},
				Body:       io.NopCloser(strings.NewReader(`{"error":{"message":"The model 'gpt-nonexistent' does not exist","type":"invalid_request_error","code":"model_not_found"}}`)),
			}, nil
		}}
		ev := runSingle(t, acc, "gpt-nonexistent", upstream, 15)
		require.Equal(t, BatchErrorCategoryModelError, ev["error_category"])
		require.NotEqual(t, true, ev["account_level"])
		require.Equal(t, true, ev["removable_failure"])
	})

	t.Run("per-model timeout is timeout and non-removable", func(t *testing.T) {
		cat, acctLvl, removable := classifyBatchTestError(0, "timeout", false, "Model test timed out after 10s")
		require.Equal(t, BatchErrorCategoryTimeout, cat)
		require.False(t, acctLvl)
		require.False(t, removable)
	})
}

// inMemoryCountingTokenCache implements GeminiTokenCache / AntigravityTokenCache
// with real in-memory storage and call counters for P1-E and P1-F regressions.
type inMemoryCountingTokenCache struct {
	mu          sync.Mutex
	tokens      map[string]string
	lockResult  bool
	getCalls    atomic.Int32
	setCalls    atomic.Int32
	deleteCalls atomic.Int32
}

func newInMemoryCountingTokenCache(lockResult bool) *inMemoryCountingTokenCache {
	return &inMemoryCountingTokenCache{
		tokens:     make(map[string]string),
		lockResult: lockResult,
	}
}

func (c *inMemoryCountingTokenCache) GetAccessToken(_ context.Context, key string) (string, error) {
	c.getCalls.Add(1)
	c.mu.Lock()
	defer c.mu.Unlock()
	if tok, ok := c.tokens[key]; ok {
		return tok, nil
	}
	return "", errors.New("cache miss")
}

func (c *inMemoryCountingTokenCache) SetAccessToken(_ context.Context, key string, token string, _ time.Duration) error {
	c.setCalls.Add(1)
	c.mu.Lock()
	defer c.mu.Unlock()
	c.tokens[key] = token
	return nil
}

func (c *inMemoryCountingTokenCache) DeleteAccessToken(_ context.Context, key string) error {
	c.deleteCalls.Add(1)
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.tokens, key)
	return nil
}

func (c *inMemoryCountingTokenCache) AcquireRefreshLock(_ context.Context, _ string, _ time.Duration) (bool, error) {
	return c.lockResult, nil
}

func (c *inMemoryCountingTokenCache) ReleaseRefreshLock(_ context.Context, _ string) error {
	return nil
}

// P1-E regression: Gemini OAuth read-only batch tests must keep routing to
// Code Assist (cloudcode-pa.googleapis.com / v1internal:streamGenerateContent)
// across (1) first cold run, (2) second warm token-cache-hit run, and
// (3) post-refresh run where RefreshIfNeeded returns a new result.Account pointer,
// with ZERO DB credential mutations in read-only mode.
func TestBatchTestAccountConnections_GeminiSecondReadOnlyRunPreservesCodeAssistProjectID(t *testing.T) {
	gin.SetMode(gin.TestMode)

	var codeAssistCalls atomic.Int32
	futureExp := time.Now().Add(1 * time.Hour).Format(time.RFC3339)
	account := &Account{
		ID:          610,
		Platform:    PlatformGemini,
		Type:        AccountTypeOAuth,
		Status:      StatusActive,
		Concurrency: 2,
		Credentials: map[string]any{
			"access_token":           "cached-gemini-oauth-token",
			"expires_at":             futureExp,
			"auto_detect_project_id": "true",
			// intentionally no project_id stored in DB
		},
	}
	repo := newBatchTestAccountRepo(account)
	cache := newInMemoryCountingTokenCache(true)
	oauthSvc := &GeminiOAuthService{
		codeAssist: &stubGeminiCodeAssistClient{
			projectID: "discovered-proj-123",
			tierID:    "standard-tier",
			calls:     &codeAssistCalls,
		},
	}
	geminiTP := NewGeminiTokenProvider(repo, cache, oauthSvc)

	var mu sync.Mutex
	var seenURLs []string
	var seenBodies []string
	upstream := &funcHTTPUpstream{
		handler: func(req *http.Request) (*http.Response, error) {
			raw, _ := io.ReadAll(req.Body)
			mu.Lock()
			seenURLs = append(seenURLs, req.URL.String())
			seenBodies = append(seenBodies, string(raw))
			mu.Unlock()
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": []string{"text/event-stream"}},
				Body:       io.NopCloser(strings.NewReader("data: {\"response\":{\"candidates\":[{\"content\":{\"parts\":[{\"text\":\"ok\"}]},\"finishReason\":\"STOP\"}]}}\n\n")),
			}, nil
		},
	}

	svc := &AccountTestService{
		accountRepo:         repo,
		geminiTokenProvider: geminiTP,
		httpUpstream:        upstream,
		cfg:                 &config.Config{},
	}

	runBatch := func() {
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/admin/accounts/610/test/batch", nil)
		summary, err := svc.BatchTestAccountConnections(c, 610, BatchTestAccountInput{
			ModelIDs:           []string{"gemini-2.5-flash"},
			Concurrency:        1,
			MutateAccountState: false,
		})
		require.NoError(t, err)
		require.Equal(t, 1, summary.Succeeded)
	}

	// Run #1: cold cache miss -> discovers project_id in memory & caches token
	runBatch()
	require.Equal(t, int32(1), cache.setCalls.Load(), "run #1 must populate token cache")

	// Run #2: warm token cache HIT -> must STILL discover/attach project_id in memory and target Code Assist!
	runBatch()

	require.Len(t, seenURLs, 2)
	for i, u := range seenURLs {
		require.Contains(t, u, "cloudcode-pa.googleapis.com", "run #%d must hit Code Assist, not AI Studio", i+1)
		require.Contains(t, u, "v1internal:streamGenerateContent", "run #%d must use Code Assist endpoint", i+1)
		require.NotContains(t, u, "generativelanguage.googleapis.com")
		require.Contains(t, seenBodies[i], `"project":"discovered-proj-123"`)
	}
	require.Equal(t, 0, repo.updateCredCalls, "read-only probes must never persist project_id to DB")
	require.Equal(t, 0, repo.updateCalls)

	// Run #3: expired token refreshed via OAuthRefreshAPI (replaces local account
	// pointer with result.Account) -> callerAccount snapshot still receives project_id.
	expiredAcc := &Account{
		ID:          611,
		Platform:    PlatformGemini,
		Type:        AccountTypeOAuth,
		Status:      StatusActive,
		Concurrency: 1,
		Credentials: map[string]any{
			"access_token":           "expired-gemini-tok",
			"refresh_token":          "rt-gemini",
			"expires_at":             time.Now().Add(-10 * time.Minute).Format(time.RFC3339),
			"auto_detect_project_id": "true",
		},
	}
	repo3 := newBatchTestAccountRepo(expiredAcc)
	cache3 := newInMemoryCountingTokenCache(true)
	refreshedExp := time.Now().Add(1 * time.Hour).Format(time.RFC3339)
	exec3 := &dynamicRefreshExecutor{
		canRefresh:       true,
		cacheKey:         GeminiTokenCacheKey(expiredAcc),
		needsRefreshFunc: func() bool { return true },
		refreshFunc: func(_ context.Context, fresh *Account) (map[string]any, error) {
			return MergeCredentials(deepCopyAnyMap(fresh.Credentials), map[string]any{
				"access_token": "refreshed-gemini-tok",
				"expires_at":   refreshedExp,
			}), nil
		},
	}
	geminiTP3 := NewGeminiTokenProvider(repo3, cache3, oauthSvc)
	geminiTP3.SetRefreshAPI(NewOAuthRefreshAPI(repo3, cache3), exec3)

	mu.Lock()
	seenURLs = nil
	seenBodies = nil
	mu.Unlock()

	svc3 := &AccountTestService{
		accountRepo:         repo3,
		geminiTokenProvider: geminiTP3,
		httpUpstream:        upstream,
		cfg:                 &config.Config{},
	}
	rec3 := httptest.NewRecorder()
	c3, _ := gin.CreateTestContext(rec3)
	c3.Request = httptest.NewRequest(http.MethodPost, "/api/v1/admin/accounts/611/test/batch", nil)
	summary3, err := svc3.BatchTestAccountConnections(c3, 611, BatchTestAccountInput{
		ModelIDs:           []string{"gemini-2.5-pro"},
		Concurrency:        1,
		MutateAccountState: false,
	})
	require.NoError(t, err)
	require.Equal(t, 1, summary3.Succeeded)
	require.Len(t, seenURLs, 1)
	require.Contains(t, seenURLs[0], "cloudcode-pa.googleapis.com")
	require.Contains(t, seenBodies[0], `"project":"discovered-proj-123"`)
}

// P1-F regression:
//  1. AntigravityGatewayService.TestConnectionWithPrompt consumes the batch
//     prewarmed token so testing 2 models reads the token cache ONCE (not 3x).
//  2. When an Antigravity OAuth token is expired and the refresh lock is held,
//     read-only batch prewarm fails cleanly with account_level=true,
//     removable_failure=false instead of silently reusing the expired token.
func TestBatchTestAccountConnections_AntigravityConsumesPrewarmedTokenOnceAndShortCircuitsLockHeldExpired(t *testing.T) {
	gin.SetMode(gin.TestMode)

	t.Run("2 models consume prewarmed token once without per-model cache reads", func(t *testing.T) {
		account := &Account{
			ID:          620,
			Platform:    PlatformAntigravity,
			Type:        AccountTypeOAuth,
			Status:      StatusActive,
			Concurrency: 2,
			Credentials: map[string]any{
				"access_token": "ag-old-db-token",
				"project_id":   "ag-proj-1",
				"expires_at":   time.Now().Add(1 * time.Hour).Format(time.RFC3339),
			},
		}
		repo := newBatchTestAccountRepo(account)
		cache := newInMemoryCountingTokenCache(true)
		_ = cache.SetAccessToken(context.Background(), AntigravityTokenCacheKey(account), "ag-prewarmed-cache-token", time.Hour)

		agTP := NewAntigravityTokenProvider(repo, cache, nil)

		var authHeaders []string
		var mu sync.Mutex
		upstream := &funcHTTPUpstream{
			handler: func(req *http.Request) (*http.Response, error) {
				mu.Lock()
				authHeaders = append(authHeaders, req.Header.Get("Authorization"))
				mu.Unlock()
				body := "data: {\"response\":{\"candidates\":[{\"content\":{\"parts\":[{\"text\":\"ok\"}]},\"finishReason\":\"STOP\"}]}}\n\n"
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": []string{"text/event-stream"}},
					Body:       io.NopCloser(strings.NewReader(body)),
				}, nil
			},
		}

		agGateway := &AntigravityGatewayService{
			accountRepo:   repo,
			tokenProvider: agTP,
			httpUpstream:  upstream,
		}
		svc := &AccountTestService{
			accountRepo:               repo,
			antigravityGatewayService: agGateway,
			httpUpstream:              upstream,
			cfg:                       &config.Config{},
		}

		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/admin/accounts/620/test/batch", nil)

		summary, err := svc.BatchTestAccountConnections(c, 620, BatchTestAccountInput{
			ModelIDs:    []string{"gemini-2.5-flash", "gemini-2.5-pro"},
			Concurrency: 2,
		})
		require.NoError(t, err)
		require.Equal(t, 2, summary.Succeeded)
		require.Equal(t, int32(1), cache.getCalls.Load(), "Antigravity token cache must be read only once during prewarm, not per model")
		require.Len(t, authHeaders, 2)
		for _, auth := range authHeaders {
			require.Equal(t, "Bearer ag-prewarmed-cache-token", auth)
		}
	})

	t.Run("expired Antigravity token with LockHeld short-circuits read-only batch instead of using expired token", func(t *testing.T) {
		account := &Account{
			ID:          621,
			Platform:    PlatformAntigravity,
			Type:        AccountTypeOAuth,
			Status:      StatusActive,
			Concurrency: 1,
			Credentials: map[string]any{
				"access_token":  "ag-expired-token",
				"refresh_token": "ag-rt",
				"project_id":    "ag-proj-1",
				"expires_at":    time.Now().Add(-15 * time.Minute).Format(time.RFC3339),
			},
		}
		repo := newBatchTestAccountRepo(account)
		cache := newInMemoryCountingTokenCache(false) // LockHeld=true, cache miss!
		exec := &refreshAPIExecutorStub{needsRefresh: true}
		agTP := NewAntigravityTokenProvider(repo, cache, nil)
		agTP.SetRefreshAPI(NewOAuthRefreshAPI(repo, cache), exec)

		var upstreamCalls atomic.Int32
		upstream := &funcHTTPUpstream{handler: func(req *http.Request) (*http.Response, error) {
			upstreamCalls.Add(1)
			return newClaudeStreamOKResponse("should-not-run"), nil
		}}
		agGateway := &AntigravityGatewayService{
			accountRepo:   repo,
			tokenProvider: agTP,
			httpUpstream:  upstream,
		}
		svc := &AccountTestService{
			accountRepo:               repo,
			antigravityGatewayService: agGateway,
			httpUpstream:              upstream,
			cfg:                       &config.Config{},
		}

		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/admin/accounts/621/test/batch", nil)

		summary, err := svc.BatchTestAccountConnections(c, 621, BatchTestAccountInput{
			ModelIDs:    []string{"gemini-2.5-flash", "gemini-2.5-pro"},
			Concurrency: 1,
		})
		require.NoError(t, err)
		require.Equal(t, 2, summary.Failed)
		require.Equal(t, int32(0), upstreamCalls.Load(), "must not send expired token upstream")
		require.Equal(t, 0, repo.setTempUnschedCalls, "read-only mode must not mark temp unschedulable")
		for _, ev := range parseBatchSSEEvents(t, rec.Body.String()) {
			if ev["type"] == "model_complete" {
				require.Equal(t, BatchErrorCategoryAuthError, ev["error_category"])
				require.Equal(t, true, ev["account_level"])
				require.NotEqual(t, true, ev["removable_failure"])
			}
		}
	})
}

// flushErrorOnlyWriter succeeds on Write() and exposes FlushError() error
// (no WriteTimeout) while wrapped beneath gin.ResponseWriter.
type flushErrorOnlyWriter struct {
	header        http.Header
	statusCode    int
	flushErrCalls atomic.Int32
	flushErr      error
}

func (w *flushErrorOnlyWriter) Header() http.Header {
	if w.header == nil {
		w.header = make(http.Header)
	}
	return w.header
}

func (w *flushErrorOnlyWriter) Write(p []byte) (int, error) {
	return len(p), nil
}

func (w *flushErrorOnlyWriter) WriteHeader(code int) {
	w.statusCode = code
}

func (w *flushErrorOnlyWriter) Flush() {
	_ = w.FlushError()
}

func (w *flushErrorOnlyWriter) FlushError() error {
	w.flushErrCalls.Add(1)
	return w.flushErr
}

// P2-I regression: when Write succeeds and only FlushError() reports a broken
// connection beneath Gin's responseWriter (with WriteTimeout == 0), the batch
// writer must unwrap to FlushError(), cancel batchCtx immediately, and prevent
// remaining models from hitting upstream.
func TestBatchTestAccountConnections_FlushErrorBeneathGinCancelsRemainingModels(t *testing.T) {
	gin.SetMode(gin.TestMode)

	account := &Account{
		ID:          630,
		Platform:    PlatformAnthropic,
		Type:        AccountTypeAPIKey,
		Status:      StatusActive,
		Concurrency: 1,
		Credentials: map[string]any{
			"api_key":  "sk-ant-test",
			"base_url": "https://api.anthropic.com",
		},
	}
	var upstreamCalls atomic.Int32
	upstream := &funcHTTPUpstream{
		handler: func(req *http.Request) (*http.Response, error) {
			upstreamCalls.Add(1)
			return newClaudeStreamOKResponse("should-not-run"), nil
		},
	}
	repo := newBatchTestAccountRepo(account)
	svc := &AccountTestService{
		accountRepo:  repo,
		httpUpstream: upstream,
		cfg:          &config.Config{},
	}

	fw := &flushErrorOnlyWriter{flushErr: errors.New("client disconnected on flush")}
	c, _ := gin.CreateTestContext(fw)
	c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/admin/accounts/630/test/batch", nil)

	summary, err := svc.BatchTestAccountConnections(c, 630, BatchTestAccountInput{
		ModelIDs:    []string{"m1", "m2", "m3"},
		Concurrency: 1,
	})
	require.NoError(t, err)
	require.NotNil(t, summary)
	require.GreaterOrEqual(t, fw.flushErrCalls.Load(), int32(1), "flushResponseWriter must unwrap Gin writer and call FlushError()")
	require.Equal(t, int32(0), upstreamCalls.Load(), "immediate FlushError failure on batch_start must cancel before any upstream call")
	require.Equal(t, 3, summary.Canceled)
}

// P2-J regression: blank mapping target values must be rejected in both
// map[string]any and map[string]string representations so a blank target entry
// can never become the sole remaining mapping entry.
func TestApplyExplicitModelRemoval_RejectsBlankTargetValues(t *testing.T) {
	t.Parallel()

	t.Run("map[string]any with whitespace target rejected", func(t *testing.T) {
		creds := map[string]any{
			"api_key": "sk-test",
			"model_mapping": map[string]any{
				"a": "a",
				"b": "   ",
			},
		}
		_, err := ApplyExplicitModelRemoval(PlatformOpenAI, creds, nil, []string{"a"})
		require.Error(t, err)
		require.Equal(t, "ACCOUNT_INVALID_MODEL_MAPPING", infraerrors.Reason(err))
	})

	t.Run("map[string]string with empty target rejected", func(t *testing.T) {
		creds := map[string]any{
			"api_key": "sk-test",
			"model_mapping": map[string]string{
				"a": "a",
				"b": "",
			},
		}
		_, err := ApplyExplicitModelRemoval(PlatformOpenAI, creds, nil, []string{"a"})
		require.Error(t, err)
		require.Equal(t, "ACCOUNT_INVALID_MODEL_MAPPING", infraerrors.Reason(err))
	})
}

// ---------- R3 P0-2, P0-3, P1-3, P1-4, P1-5 regression tests ----------

type backfillAwareBatchAccountRepo struct {
	*casAwareBatchAccountRepo
	backfillCalls atomic.Int32
}

func (r *backfillAwareBatchAccountRepo) BackfillOAuthProjectIDIfMissing(
	_ context.Context,
	id int64,
	platform string,
	expectedAccessToken string,
	expectedRefreshToken string,
	expectedTokenVersion int64,
	projectID string,
	tierID string,
) (bool, error) {
	r.backfillCalls.Add(1)
	r.mu.Lock()
	defer r.mu.Unlock()
	acc, ok := r.accounts[id]
	if !ok || acc == nil || acc.Platform != platform || acc.Type != AccountTypeOAuth {
		return false, nil
	}
	if strings.TrimSpace(acc.GetCredential("project_id")) != "" {
		return false, nil
	}
	if acc.GetCredential("refresh_token") != expectedRefreshToken {
		return false, nil
	}
	if expectedTokenVersion != 0 && acc.GetCredentialAsInt64("_token_version") != expectedTokenVersion {
		return false, nil
	}
	if expectedAccessToken != "" && acc.GetCredential("access_token") != expectedAccessToken {
		return false, nil
	}
	if acc.Credentials == nil {
		acc.Credentials = make(map[string]any)
	}
	acc.Credentials["project_id"] = projectID
	if tierID != "" {
		acc.Credentials["tier_id"] = tierID
	}
	return true, nil
}

// P0-2 regression: non-read-only Gemini warm-cache project_id discovery and
// Antigravity online project_id backfill must NEVER overwrite rotated tokens or
// resurrect concurrently removed model_mapping entries.
func TestProjectIDBackfill_WarmCacheAndAntigravityDoNotOverwriteRotatedTokensOrResurrectModels(t *testing.T) {
	t.Run("Gemini warm-cache hit with stale snapshot does not rollback rotated refresh_token or resurrect removed model", func(t *testing.T) {
		initial := &Account{
			ID:       640,
			Platform: PlatformGemini,
			Type:     AccountTypeOAuth,
			Status:   StatusActive,
			Credentials: map[string]any{
				"access_token":           "at-initial",
				"refresh_token":          "rt-initial",
				"_token_version":         int64(1),
				"expires_at":             time.Now().Add(time.Hour).Format(time.RFC3339),
				"auto_detect_project_id": "true",
				"model_mapping":          map[string]any{"a": "a", "b": "b"},
			},
		}
		oldSnapshot := cloneAccountForBatchTest(initial)

		casRepo := &casAwareBatchAccountRepo{batchTestAccountRepo: newBatchTestAccountRepo(initial)}
		testSvc := &AccountTestService{accountRepo: casRepo}

		// 1. Remove model "a" via real RemoveAccountModels
		res, err := testSvc.RemoveAccountModels(context.Background(), initial.ID, []string{"a"})
		require.NoError(t, err)
		require.Equal(t, []string{"a"}, res.RemovedModels)

		// 2. Rotate refresh_token/access_token via CAS and put rotated token in cache
		liveBeforeRot, err := casRepo.GetByID(context.Background(), initial.ID)
		require.NoError(t, err)
		rotatedCreds := deepCopyAnyMap(liveBeforeRot.Credentials)
		rotatedCreds["refresh_token"] = "rt-rotated"
		rotatedCreds["access_token"] = "at-rotated"
		rotatedCreds["_token_version"] = int64(2)
		applied, err := casRepo.UpdateOAuthCredentialsIfUnchanged(
			context.Background(),
			initial.ID,
			PlatformGemini,
			AccountTypeOAuth,
			liveBeforeRot.Credentials,
			liveBeforeRot.ProxyID,
			rotatedCreds,
		)
		require.NoError(t, err)
		require.True(t, applied)
		updateCallsBeforeWarm := casRepo.updateCredCalls

		cache := newInMemoryCountingTokenCache(true)
		require.NoError(t, cache.SetAccessToken(context.Background(), GeminiTokenCacheKey(oldSnapshot), "at-rotated", time.Hour))

		var loadCalls atomic.Int32
		oauthSvc := &GeminiOAuthService{
			codeAssist: &stubGeminiCodeAssistClient{
				projectID: "discovered-proj-warm",
				tierID:    "gcp_standard",
				calls:     &loadCalls,
			},
		}
		geminiTP := NewGeminiTokenProvider(casRepo, cache, oauthSvc)

		// 3. Non-read-only warm cache hit with the stale oldSnapshot
		gotToken, err := geminiTP.GetAccessToken(context.Background(), oldSnapshot)
		require.NoError(t, err)
		require.Equal(t, "at-rotated", gotToken)
		require.Equal(t, "discovered-proj-warm", oldSnapshot.GetCredential("project_id"), "in-memory request snapshot still receives discovered project_id")
		require.Equal(t, updateCallsBeforeWarm, casRepo.updateCredCalls, "stale warm snapshot must not perform full-column overwrite")

		stored, err := casRepo.GetByID(context.Background(), initial.ID)
		require.NoError(t, err)
		require.Equal(t, "rt-rotated", stored.GetCredential("refresh_token"), "rotated refresh_token must NOT be rolled back")
		require.Equal(t, "at-rotated", stored.GetCredential("access_token"))
		require.Equal(t, map[string]any{"b": "b"}, stored.Credentials["model_mapping"], "removed model 'a' must NOT be resurrected")
	})

	t.Run("Gemini backfill via BackfillOAuthProjectIDIfMissing preserves removed model_mapping when tokens unchanged", func(t *testing.T) {
		initial := &Account{
			ID:       641,
			Platform: PlatformGemini,
			Type:     AccountTypeOAuth,
			Status:   StatusActive,
			Credentials: map[string]any{
				"access_token":           "at-live",
				"refresh_token":          "rt-live",
				"_token_version":         int64(1),
				"expires_at":             time.Now().Add(time.Hour).Format(time.RFC3339),
				"auto_detect_project_id": "true",
				"model_mapping":          map[string]any{"a": "a", "b": "b"},
			},
		}
		oldSnapshot := cloneAccountForBatchTest(initial)
		repo := &backfillAwareBatchAccountRepo{
			casAwareBatchAccountRepo: &casAwareBatchAccountRepo{batchTestAccountRepo: newBatchTestAccountRepo(initial)},
		}
		testSvc := &AccountTestService{accountRepo: repo}
		_, err := testSvc.RemoveAccountModels(context.Background(), initial.ID, []string{"a"})
		require.NoError(t, err)

		cache := newInMemoryCountingTokenCache(true)
		require.NoError(t, cache.SetAccessToken(context.Background(), GeminiTokenCacheKey(oldSnapshot), "at-live", time.Hour))
		oauthSvc := &GeminiOAuthService{
			codeAssist: &stubGeminiCodeAssistClient{projectID: "proj-safe-backfill", tierID: "gcp_standard"},
		}
		geminiTP := NewGeminiTokenProvider(repo, cache, oauthSvc)

		gotToken, err := geminiTP.GetAccessToken(context.Background(), oldSnapshot)
		require.NoError(t, err)
		require.Equal(t, "at-live", gotToken)
		require.Equal(t, int32(1), repo.backfillCalls.Load())
		require.Equal(t, 0, repo.updateCredCalls, "atomic partial backfill must not call full UpdateCredentials")

		stored, err := repo.GetByID(context.Background(), initial.ID)
		require.NoError(t, err)
		require.Equal(t, "proj-safe-backfill", stored.GetCredential("project_id"))
		require.Equal(t, map[string]any{"b": "b"}, stored.Credentials["model_mapping"], "removed model 'a' must remain deleted")
	})

	t.Run("Antigravity persistBackfilledOAuthProjectID skips stale rotated snapshot and preserves model_mapping", func(t *testing.T) {
		initial := &Account{
			ID:       642,
			Platform: PlatformAntigravity,
			Type:     AccountTypeOAuth,
			Status:   StatusActive,
			Credentials: map[string]any{
				"access_token":   "ag-at-initial",
				"refresh_token":  "ag-rt-initial",
				"_token_version": int64(1),
				"model_mapping":  map[string]any{"a": "a", "b": "b"},
			},
		}
		staleSnapshot := cloneAccountForBatchTest(initial)
		casRepo := &casAwareBatchAccountRepo{batchTestAccountRepo: newBatchTestAccountRepo(initial)}
		testSvc := &AccountTestService{accountRepo: casRepo}
		_, err := testSvc.RemoveAccountModels(context.Background(), initial.ID, []string{"a"})
		require.NoError(t, err)

		// Concurrently rotate credentials
		live, err := casRepo.GetByID(context.Background(), initial.ID)
		require.NoError(t, err)
		rot := deepCopyAnyMap(live.Credentials)
		rot["refresh_token"] = "ag-rt-rotated"
		rot["access_token"] = "ag-at-rotated"
		rot["_token_version"] = int64(2)
		applied, err := casRepo.UpdateOAuthCredentialsIfUnchanged(
			context.Background(), initial.ID, PlatformAntigravity, AccountTypeOAuth, live.Credentials, live.ProxyID, rot,
		)
		require.NoError(t, err)
		require.True(t, applied)
		callsBefore := casRepo.updateCredCalls

		err = persistBackfilledOAuthProjectID(context.Background(), casRepo, staleSnapshot, "ag-at-initial", "ag-proj-backfill", "")
		require.NoError(t, err)
		require.Equal(t, callsBefore, casRepo.updateCredCalls)

		stored, err := casRepo.GetByID(context.Background(), initial.ID)
		require.NoError(t, err)
		require.Equal(t, "ag-rt-rotated", stored.GetCredential("refresh_token"))
		require.Equal(t, map[string]any{"b": "b"}, stored.Credentials["model_mapping"])
	})
}

// P0-3 regression: generic 404, HTML 404 (even mentioning "models"), project/org
// errors, and 401/402/429/503 (even containing "model_not_found") must NEVER be
// marked removable_failure=true; only explicit structured model errors qualify.
func TestBatchTestAccountConnections_R3StrictModelErrorWhitelist(t *testing.T) {
	gin.SetMode(gin.TestMode)

	runTypeSafe := func(t *testing.T, modelID string, mapping map[string]any, statusCode int, contentType, body string) map[string]any {
		t.Helper()
		if modelID == "" {
			modelID = "jev-a"
		}
		if mapping == nil {
			mapping = map[string]any{modelID: modelID, "jev-b": "jev-b"}
		}
		acc := &Account{
			ID:       650,
			Platform: PlatformTypeSafe,
			Type:     AccountTypeAPIKey,
			Status:   StatusActive,
			Credentials: map[string]any{
				"api_key":       "ts-key",
				"base_url":      "https://typesafe.example.com",
				"model_mapping": mapping,
			},
		}
		upstream := &funcHTTPUpstream{handler: func(req *http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: statusCode,
				Header:     http.Header{"Content-Type": []string{contentType}},
				Body:       io.NopCloser(strings.NewReader(body)),
			}, nil
		}}
		svc := &AccountTestService{
			accountRepo:  newBatchTestAccountRepo(acc),
			httpUpstream: upstream,
			cfg:          &config.Config{},
		}
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/admin/accounts/650/test/batch", nil)
		_, err := svc.BatchTestAccountConnections(c, acc.ID, BatchTestAccountInput{
			ModelIDs:    []string{modelID},
			Concurrency: 1,
		})
		require.NoError(t, err)
		for _, ev := range parseBatchSSEEvents(t, rec.Body.String()) {
			if ev["type"] == "model_complete" && ev["model_id"] == modelID {
				return ev
			}
		}
		t.Fatalf("missing model_complete event")
		return nil
	}

	cases := []struct {
		name             string
		modelID          string
		mapping          map[string]any
		statusCode       int
		contentType      string
		body             string
		wantRemovable    bool
		wantCategory     string
		wantAccountLevel bool
	}{
		{
			name:          "generic JSON 404 Not Found is NOT removable",
			statusCode:    http.StatusNotFound,
			contentType:   "application/json",
			body:          `{"detail":"Not Found"}`,
			wantRemovable: false,
			wantCategory:  BatchErrorCategoryUnknownError,
		},
		{
			name:          "HTML 404 mentioning /models/stream is NOT removable",
			statusCode:    http.StatusNotFound,
			contentType:   "text/html",
			body:          `<!doctype html><html>Cannot POST /models/stream</html>`,
			wantRemovable: false,
			wantCategory:  BatchErrorCategoryAccountError,
		},
		{
			name:          "400 The project does not exist is NOT removable",
			statusCode:    http.StatusBadRequest,
			contentType:   "application/json",
			body:          `{"error":{"message":"The project does not exist"}}`,
			wantRemovable: false,
			wantCategory:  BatchErrorCategoryAccountError,
		},
		{
			name:          "403 You do not have access to this organization is NOT removable",
			statusCode:    http.StatusForbidden,
			contentType:   "application/json",
			body:          `{"error":{"message":"You do not have access to this organization"}}`,
			wantRemovable: false,
			wantCategory:  BatchErrorCategoryAccountError,
		},
		{
			name:          "401 with model_not_found in body is STILL auth_error and NOT removable",
			statusCode:    http.StatusUnauthorized,
			contentType:   "application/json",
			body:          `{"error":{"code":"model_not_found","message":"The model foo does not exist"}}`,
			wantRemovable: false,
			wantCategory:  BatchErrorCategoryAuthError,
		},
		{
			name:          "429 with model_not_found in body is STILL quota_error and NOT removable",
			statusCode:    http.StatusTooManyRequests,
			contentType:   "application/json",
			body:          `{"error":{"code":"model_not_found","message":"The model foo does not exist"}}`,
			wantRemovable: false,
			wantCategory:  BatchErrorCategoryQuotaError,
		},
		{
			name:          "503 with model_not_found in body is STILL upstream_server_error and NOT removable",
			statusCode:    http.StatusServiceUnavailable,
			contentType:   "application/json",
			body:          `{"error":{"code":"model_not_found","message":"The model foo does not exist"}}`,
			wantRemovable: false,
			wantCategory:  BatchErrorCategoryUpstreamServerError,
		},
		{
			name:          "structured 404 model_not_found IS removable model_error",
			statusCode:    http.StatusNotFound,
			contentType:   "application/json",
			body:          `{"error":{"code":"model_not_found","message":"The model foo does not exist"}}`,
			wantRemovable: true,
			wantCategory:  BatchErrorCategoryModelError,
		},
		{
			name:          "Anthropic 404 not_found_error with exact tested model: ID IS removable model_error",
			modelID:       "claude-nonexistent",
			statusCode:    http.StatusNotFound,
			contentType:   "application/json",
			body:          `{"type":"error","error":{"type":"not_found_error","message":"model: claude-nonexistent"}}`,
			wantRemovable: true,
			wantCategory:  BatchErrorCategoryModelError,
		},
		{
			name:          "Gemini 404 models/<tested-id> is not found IS removable model_error",
			modelID:       "gemini-bad",
			statusCode:    http.StatusNotFound,
			contentType:   "application/json",
			body:          `{"error":{"code":404,"message":"models/gemini-bad is not found for API version v1beta","status":"NOT_FOUND"}}`,
			wantRemovable: true,
			wantCategory:  BatchErrorCategoryModelError,
		},
		// R4-1 counterexamples: structured non-model codes and non-model subjects
		// mentioning the word "model" must NEVER set removable_failure=true.
		{
			name:          "R4-1 400 project_not_found mentioning model jev-a is NOT removable",
			statusCode:    http.StatusBadRequest,
			contentType:   "application/json",
			body:          `{"error":{"code":"project_not_found","message":"Cannot run model jev-a because the project does not exist"}}`,
			wantRemovable: false,
			wantCategory:  BatchErrorCategoryAccountError,
		},
		{
			name:          "R4-1 404 endpoint_not_found Model endpoint not found is NOT removable",
			statusCode:    http.StatusNotFound,
			contentType:   "application/json",
			body:          `{"error":{"code":"endpoint_not_found","message":"Model endpoint not found"}}`,
			wantRemovable: false,
			wantCategory:  BatchErrorCategoryAccountError,
		},
		{
			name:          "R4-1 400 unsupported_parameter Unsupported model parameter is NOT removable",
			statusCode:    http.StatusBadRequest,
			contentType:   "application/json",
			body:          `{"error":{"code":"unsupported_parameter","message":"Unsupported model parameter: temperature"}}`,
			wantRemovable: false,
			wantCategory:  BatchErrorCategoryUnknownError,
		},
		{
			name:          "R4-1 404 resource_not_found workspace not found mentioning model is NOT removable",
			statusCode:    http.StatusNotFound,
			contentType:   "application/json",
			body:          `{"error":{"code":"resource_not_found","message":"The model jev-a is valid but the workspace was not found"}}`,
			wantRemovable: false,
			wantCategory:  BatchErrorCategoryAccountError,
		},
		// Pure text-fallback checks (no error.code) for the same 4 non-model messages
		{
			name:          "R4-1 text-only 400 project error mentioning model is NOT removable",
			statusCode:    http.StatusBadRequest,
			contentType:   "application/json",
			body:          `{"error":{"message":"Cannot run model jev-a because the project does not exist"}}`,
			wantRemovable: false,
			wantCategory:  BatchErrorCategoryAccountError,
		},
		{
			name:          "R4-1 text-only 404 Model endpoint not found is NOT removable",
			statusCode:    http.StatusNotFound,
			contentType:   "application/json",
			body:          `{"error":{"message":"Model endpoint not found"}}`,
			wantRemovable: false,
			wantCategory:  BatchErrorCategoryAccountError,
		},
		{
			name:          "R4-1 text-only 400 Unsupported model parameter is NOT removable",
			statusCode:    http.StatusBadRequest,
			contentType:   "application/json",
			body:          `{"error":{"message":"Unsupported model parameter: temperature"}}`,
			wantRemovable: false,
			wantCategory:  BatchErrorCategoryUnknownError,
		},
		{
			name:          "R4-1 text-only 404 workspace not found mentioning model is NOT removable",
			statusCode:    http.StatusNotFound,
			contentType:   "application/json",
			body:          `{"error":{"message":"The model jev-a is valid but the workspace was not found"}}`,
			wantRemovable: false,
			wantCategory:  BatchErrorCategoryAccountError,
		},
		// Compact direct model-subject positive controls without explicit model error code
		{
			name:          "R4-1 positive text-only 404 The model does not exist IS removable",
			statusCode:    http.StatusNotFound,
			contentType:   "application/json",
			body:          `{"error":{"message":"The model 'jev-a' does not exist"}}`,
			wantRemovable: true,
			wantCategory:  BatchErrorCategoryModelError,
		},
		{
			name:          "R4-1 positive text-only 400 Unsupported model: jev-a IS removable",
			statusCode:    http.StatusBadRequest,
			contentType:   "application/json",
			body:          `{"error":{"message":"Unsupported model: jev-a"}}`,
			wantRemovable: true,
			wantCategory:  BatchErrorCategoryModelError,
		},
		// R5-1 counterexamples: structured non-model param, ordinary nouns after
		// "model" (input/configuration/output/metadata), Anthropic trailing clause,
		// and non-matching model IDs must NEVER set removable_failure=true.
		{
			name:          "R5-1 400 param=messages Model input is invalid is NOT removable",
			statusCode:    http.StatusBadRequest,
			contentType:   "application/json",
			body:          `{"error":{"code":"invalid_request_error","param":"messages","message":"Model input is invalid"}}`,
			wantRemovable: false,
			wantCategory:  BatchErrorCategoryUnknownError,
		},
		{
			name:          "R5-1 no-param 400 Model input is invalid is NOT removable",
			statusCode:    http.StatusBadRequest,
			contentType:   "application/json",
			body:          `{"error":{"message":"Model input is invalid"}}`,
			wantRemovable: false,
			wantCategory:  BatchErrorCategoryUnknownError,
		},
		{
			name:          "R5-1 no-param 400 Model configuration is invalid is NOT removable",
			statusCode:    http.StatusBadRequest,
			contentType:   "application/json",
			body:          `{"error":{"message":"Model configuration is invalid"}}`,
			wantRemovable: false,
			wantCategory:  BatchErrorCategoryUnknownError,
		},
		{
			name:          "R5-1 no-param 400 Model output is invalid is NOT removable",
			statusCode:    http.StatusBadRequest,
			contentType:   "application/json",
			body:          `{"error":{"message":"Model output is invalid"}}`,
			wantRemovable: false,
			wantCategory:  BatchErrorCategoryUnknownError,
		},
		{
			name:          "R5-1 no-param 404 Model metadata not found is NOT removable",
			statusCode:    http.StatusNotFound,
			contentType:   "application/json",
			body:          `{"error":{"message":"Model metadata not found"}}`,
			wantRemovable: false,
			wantCategory:  BatchErrorCategoryUnknownError,
		},
		{
			name:          "R5-1 404 Anthropic not_found_error with trailing project clause is NOT removable",
			statusCode:    http.StatusNotFound,
			contentType:   "application/json",
			body:          `{"error":{"type":"not_found_error","message":"model: jev-a, project not found"}}`,
			wantRemovable: false,
			wantCategory:  BatchErrorCategoryAccountError,
		},
		{
			name:          "R5-1 404 Anthropic not_found_error with mismatched model ID is NOT removable",
			statusCode:    http.StatusNotFound,
			contentType:   "application/json",
			body:          `{"error":{"type":"not_found_error","message":"model: other-model-id"}}`,
			wantRemovable: false,
			wantCategory:  BatchErrorCategoryUnknownError,
		},
		{
			name:          "R5-1 400 unquoted mismatched model ID is NOT removable",
			statusCode:    http.StatusBadRequest,
			contentType:   "application/json",
			body:          `{"error":{"message":"Unsupported model other-model-id"}}`,
			wantRemovable: false,
			wantCategory:  BatchErrorCategoryUnknownError,
		},
		{
			name:          "R5-1 400 non-model param=temperature overrides matching model text",
			statusCode:    http.StatusBadRequest,
			contentType:   "application/json",
			body:          `{"error":{"param":"temperature","message":"Unsupported model jev-a"}}`,
			wantRemovable: false,
			wantCategory:  BatchErrorCategoryUnknownError,
		},
		// R5-3 positive controls: unquoted rejections naming the exact tested or
		// mapped/resolved model ID MUST be accepted as removable model_error.
		{
			name:          "R5-3 400 text/plain Unsupported model jev-a IS removable",
			statusCode:    http.StatusBadRequest,
			contentType:   "text/plain",
			body:          `Unsupported model jev-a`,
			wantRemovable: true,
			wantCategory:  BatchErrorCategoryModelError,
		},
		{
			name:          "R5-3 400 JSON Invalid model jev-a IS removable",
			statusCode:    http.StatusBadRequest,
			contentType:   "application/json",
			body:          `{"error":{"message":"Invalid model jev-a"}}`,
			wantRemovable: true,
			wantCategory:  BatchErrorCategoryModelError,
		},
		{
			name:          "R5-3 404 text/plain Unknown model jev-a IS removable",
			statusCode:    http.StatusNotFound,
			contentType:   "text/plain",
			body:          `Unknown model jev-a`,
			wantRemovable: true,
			wantCategory:  BatchErrorCategoryModelError,
		},
		{
			name:          "R5-3 404 Anthropic not_found_error exact model: jev-a IS removable",
			statusCode:    http.StatusNotFound,
			contentType:   "application/json",
			body:          `{"error":{"type":"not_found_error","message":"model: jev-a"}}`,
			wantRemovable: true,
			wantCategory:  BatchErrorCategoryModelError,
		},
		{
			name:          "R5-3 400 mapped resolved model ID Unsupported model upstream-jev-target IS removable",
			modelID:       "alias-a",
			mapping:       map[string]any{"alias-a": "upstream-jev-target", "jev-b": "jev-b"},
			statusCode:    http.StatusBadRequest,
			contentType:   "application/json",
			body:          `{"error":{"message":"Unsupported model upstream-jev-target"}}`,
			wantRemovable: true,
			wantCategory:  BatchErrorCategoryModelError,
		},
		// R6 P0-1: internal version dots (e.g. jev-a.v2) must NEVER backtrack to jev-a,
		// while trailing sentence periods (jev-a., gpt-4.5.) still match cleanly.
		{
			name:          "R6 P0-1 400 text/plain Unsupported model jev-a.v2 for this operation is NOT removable",
			statusCode:    http.StatusBadRequest,
			contentType:   "text/plain",
			body:          `Unsupported model jev-a.v2 for this operation`,
			wantRemovable: false,
			wantCategory:  BatchErrorCategoryUnknownError,
		},
		{
			name:          "R6 P0-1 403 text/plain You do not have access to model jev-a.v2 in this region is NOT removable",
			statusCode:    http.StatusForbidden,
			contentType:   "text/plain",
			body:          `You do not have access to model jev-a.v2 in this region`,
			wantRemovable: false,
			wantCategory:  BatchErrorCategoryUnknownError,
		},
		{
			name:          "R6 P0-1 positive 400 text/plain Unsupported model jev-a. IS removable",
			statusCode:    http.StatusBadRequest,
			contentType:   "text/plain",
			body:          `Unsupported model jev-a.`,
			wantRemovable: true,
			wantCategory:  BatchErrorCategoryModelError,
		},
		{
			name:          "R6 P0-1 positive 400 decimal version model gpt-4.5 with trailing period IS removable",
			modelID:       "gpt-4.5",
			statusCode:    http.StatusBadRequest,
			contentType:   "text/plain",
			body:          `Unsupported model gpt-4.5.`,
			wantRemovable: true,
			wantCategory:  BatchErrorCategoryModelError,
		},
		// R6 P1-1: all param/field/parameter aliases across nested error and top-level
		// objects are inspected; ANY non-model value blocks removable_failure.
		{
			name:          "R6 P1-1 400 param=model plus nested field=messages is NOT removable",
			statusCode:    http.StatusBadRequest,
			contentType:   "application/json",
			body:          `{"error":{"param":"model","field":"messages","message":"Unsupported model jev-a"}}`,
			wantRemovable: false,
			wantCategory:  BatchErrorCategoryUnknownError,
		},
		{
			name:          "R6 P1-1 400 param=model plus top-level parameter=messages is NOT removable",
			statusCode:    http.StatusBadRequest,
			contentType:   "application/json",
			body:          `{"error":{"param":"model","message":"Unsupported model jev-a"},"parameter":"messages"}`,
			wantRemovable: false,
			wantCategory:  BatchErrorCategoryUnknownError,
		},
		{
			name:          "R6 P1-1 positive 400 only param=model with matching model IS removable",
			statusCode:    http.StatusBadRequest,
			contentType:   "application/json",
			body:          `{"error":{"param":"model","message":"Unsupported model jev-a"}}`,
			wantRemovable: true,
			wantCategory:  BatchErrorCategoryModelError,
		},
		// R6 P1-2: exact case-sensitive model ID matching aligned with model_mapping keys.
		{
			name:          "R6 P1-2 400 case mismatch testing jev-a with Unsupported model JEV-A is NOT removable",
			modelID:       "jev-a",
			mapping:       map[string]any{"jev-a": "jev-a", "JEV-A": "JEV-A"},
			statusCode:    http.StatusBadRequest,
			contentType:   "text/plain",
			body:          `Unsupported model JEV-A`,
			wantRemovable: false,
			wantCategory:  BatchErrorCategoryUnknownError,
		},
		{
			name:          "R6 P1-2 positive 400 exact uppercase match testing JEV-A with Unsupported model JEV-A IS removable",
			modelID:       "JEV-A",
			mapping:       map[string]any{"jev-a": "jev-a", "JEV-A": "JEV-A"},
			statusCode:    http.StatusBadRequest,
			contentType:   "text/plain",
			body:          `Unsupported model JEV-A`,
			wantRemovable: true,
			wantCategory:  BatchErrorCategoryModelError,
		},
		// R7 P1: multi-element JSON error arrays must NEVER merge code/type/message
		// across distinct elements or grant removable_failure, while preserving
		// primary account_error attribution, cross-element param vetoes, and
		// single-element Gemini error array compatibility.
		{
			name:             "R7 P1 403 multi-item array org error + second item model_not_found jev-b is account_error and NOT removable",
			statusCode:       http.StatusForbidden,
			contentType:      "application/json",
			body:             `[{"message":"You do not have access to this organization"},{"code":"model_not_found","message":"Unsupported model jev-b"}]`,
			wantRemovable:    false,
			wantCategory:     BatchErrorCategoryAccountError,
			wantAccountLevel: true,
		},
		{
			name:             "R7 P1 400 multi-item array project error + second item model_not_found jev-b is account_error and NOT removable",
			statusCode:       http.StatusBadRequest,
			contentType:      "application/json",
			body:             `[{"message":"The project does not exist"},{"code":"model_not_found","message":"Unsupported model jev-b"}]`,
			wantRemovable:    false,
			wantCategory:     BatchErrorCategoryAccountError,
			wantAccountLevel: true,
		},
		{
			name:          "R7 P1 404 multi-item array split not_found_error type + model: jev-a message is unknown_error and NOT removable",
			statusCode:    http.StatusNotFound,
			contentType:   "application/json",
			body:          `[{"type":"not_found_error"},{"message":"model: jev-a"}]`,
			wantRemovable: false,
			wantCategory:  BatchErrorCategoryUnknownError,
		},
		{
			name:          "R7 P1 400 multi-item array model_not_found + second item field=messages is NOT removable",
			statusCode:    http.StatusBadRequest,
			contentType:   "application/json",
			body:          `[{"code":"model_not_found","message":"Unsupported model jev-a"},{"field":"messages"}]`,
			wantRemovable: false,
			wantCategory:  BatchErrorCategoryUnknownError,
		},
		{
			name:          "R7 P1 400 multi-item array model_not_found + second item without param is STILL NOT removable",
			statusCode:    http.StatusBadRequest,
			contentType:   "application/json",
			body:          `[{"code":"model_not_found","message":"Unsupported model jev-a"},{"message":"another unrelated error"}]`,
			wantRemovable: false,
			wantCategory:  BatchErrorCategoryUnknownError,
		},
		{
			name:          "R7 P1 positive 404 single-element Gemini error array models/jev-a is not found IS removable",
			statusCode:    http.StatusNotFound,
			contentType:   "application/json",
			body:          `[{"error":{"code":404,"message":"models/jev-a is not found","status":"NOT_FOUND"}}]`,
			wantRemovable: true,
			wantCategory:  BatchErrorCategoryModelError,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ev := runTypeSafe(t, tc.modelID, tc.mapping, tc.statusCode, tc.contentType, tc.body)
			require.Equal(t, tc.wantCategory, ev["error_category"])
			if tc.wantAccountLevel {
				require.Equal(t, true, ev["account_level"])
			}
			if tc.wantRemovable {
				require.Equal(t, true, ev["removable_failure"])
				require.NotEqual(t, true, ev["account_level"])
			} else {
				require.NotEqual(t, true, ev["removable_failure"])
			}
		})
	}
}

type stubGeminiOAuthClientForR3 struct {
	resp *geminicli.TokenResponse
	err  error
}

func (s *stubGeminiOAuthClientForR3) ExchangeCode(context.Context, string, string, string, string, string) (*geminicli.TokenResponse, error) {
	return nil, nil
}

func (s *stubGeminiOAuthClientForR3) RefreshToken(context.Context, string, string, string) (*geminicli.TokenResponse, error) {
	if s.err != nil {
		return nil, s.err
	}
	return s.resp, nil
}

// P1-3 regression: real GeminiTokenRefresher under read-only batch test mode
// persists rotated OAuth tokens while NEVER persisting newly discovered
// project_id/tier_id to the repository, yet still routes upstream requests to
// cloudcode-pa.googleapis.com with the discovered project_id across cold, warm,
// and expired-refresh paths.
func TestBatchTestAccountConnections_GeminiRealRefresherReadOnlyDoesNotPersistProjectID(t *testing.T) {
	gin.SetMode(gin.TestMode)

	expiredAcc := &Account{
		ID:          660,
		Platform:    PlatformGemini,
		Type:        AccountTypeOAuth,
		Status:      StatusActive,
		Concurrency: 1,
		Credentials: map[string]any{
			"access_token":           "expired-ca-tok",
			"refresh_token":          "rt-ca-initial",
			"oauth_type":             "code_assist",
			"auto_detect_project_id": "true",
			"expires_at":             time.Now().Add(-15 * time.Minute).Format(time.RFC3339),
			// intentionally missing project_id and tier_id in DB
		},
	}
	casRepo := &casAwareBatchAccountRepo{batchTestAccountRepo: newBatchTestAccountRepo(expiredAcc)}
	cache := newInMemoryCountingTokenCache(true)

	var loadCalls atomic.Int32
	oauthSvc := NewGeminiOAuthService(
		nil,
		&stubGeminiOAuthClientForR3{
			resp: &geminicli.TokenResponse{
				AccessToken:  "rotated-ca-tok",
				RefreshToken: "rt-ca-rotated",
				ExpiresIn:    3600,
				TokenType:    "Bearer",
			},
		},
		&stubGeminiCodeAssistClient{
			projectID: "discovered-ro-proj-999",
			tierID:    "gcp_standard",
			calls:     &loadCalls,
		},
		nil,
		&config.Config{},
	)
	defer oauthSvc.Stop()

	realRefresher := NewGeminiTokenRefresher(oauthSvc)
	geminiTP := NewGeminiTokenProvider(casRepo, cache, oauthSvc)
	geminiTP.SetRefreshAPI(NewOAuthRefreshAPI(casRepo, cache), realRefresher)

	var mu sync.Mutex
	var seenURLs []string
	var seenBodies []string
	upstream := &funcHTTPUpstream{
		handler: func(req *http.Request) (*http.Response, error) {
			raw, _ := io.ReadAll(req.Body)
			mu.Lock()
			seenURLs = append(seenURLs, req.URL.String())
			seenBodies = append(seenBodies, string(raw))
			mu.Unlock()
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": []string{"text/event-stream"}},
				Body:       io.NopCloser(strings.NewReader("data: {\"response\":{\"candidates\":[{\"content\":{\"parts\":[{\"text\":\"ok\"}]},\"finishReason\":\"STOP\"}]}}\n\n")),
			}, nil
		},
	}

	svc := &AccountTestService{
		accountRepo:         casRepo,
		geminiTokenProvider: geminiTP,
		httpUpstream:        upstream,
		cfg:                 &config.Config{},
	}

	runOnce := func(t *testing.T) {
		t.Helper()
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/admin/accounts/660/test/batch", nil)
		summary, err := svc.BatchTestAccountConnections(c, 660, BatchTestAccountInput{
			ModelIDs:           []string{"gemini-2.5-flash"},
			Concurrency:        1,
			MutateAccountState: false,
		})
		require.NoError(t, err)
		require.Equal(t, 1, summary.Succeeded)
	}

	// 1. Expired refresh path (uses real GeminiTokenRefresher -> LoadCodeAssist discovery)
	runOnce(t)
	storedAfterRefresh, err := casRepo.GetByID(context.Background(), 660)
	require.NoError(t, err)
	require.Equal(t, "rotated-ca-tok", storedAfterRefresh.GetCredential("access_token"), "rotated OAuth token must persist")
	require.Equal(t, "rt-ca-rotated", storedAfterRefresh.GetCredential("refresh_token"))
	require.Empty(t, storedAfterRefresh.GetCredential("project_id"), "read-only refresh must NOT persist newly discovered project_id to repo")
	require.Empty(t, storedAfterRefresh.GetCredential("tier_id"), "read-only refresh must NOT persist newly discovered tier_id to repo")

	// 2. Warm cache hit path (subsequent read-only batch)
	runOnce(t)
	storedAfterWarm, err := casRepo.GetByID(context.Background(), 660)
	require.NoError(t, err)
	require.Empty(t, storedAfterWarm.GetCredential("project_id"), "warm read-only run must NOT persist project_id to repo")

	// 3. Cold cache path (clear cache while token is valid)
	require.NoError(t, cache.DeleteAccessToken(context.Background(), GeminiTokenCacheKey(storedAfterWarm)))
	runOnce(t)
	storedAfterCold, err := casRepo.GetByID(context.Background(), 660)
	require.NoError(t, err)
	require.Empty(t, storedAfterCold.GetCredential("project_id"), "cold read-only run must NOT persist project_id to repo")

	require.Len(t, seenURLs, 3)
	for i := range seenURLs {
		require.Contains(t, seenURLs[i], "cloudcode-pa.googleapis.com")
		require.Contains(t, seenURLs[i], "v1internal:streamGenerateContent")
		require.Contains(t, seenBodies[i], `"project":"discovered-ro-proj-999"`)
	}
}

// sequenceTokenCache returns scripted results on successive GetAccessToken calls
// for reproducing P1-4 (1st miss, 2nd returns stale expired token identical to
// account's local expired token while LockHeld=true).
type sequenceTokenCache struct {
	mu         sync.Mutex
	responses  []string
	idx        int
	lockResult bool
	setCalls   atomic.Int32
}

func (c *sequenceTokenCache) GetAccessToken(_ context.Context, _ string) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.idx >= len(c.responses) {
		if len(c.responses) == 0 {
			return "", errors.New("miss")
		}
		last := c.responses[len(c.responses)-1]
		if last == "" {
			return "", errors.New("miss")
		}
		return last, nil
	}
	v := c.responses[c.idx]
	c.idx++
	if v == "" {
		return "", errors.New("miss")
	}
	return v, nil
}

func (c *sequenceTokenCache) SetAccessToken(_ context.Context, _ string, _ string, _ time.Duration) error {
	c.setCalls.Add(1)
	return nil
}

func (c *sequenceTokenCache) DeleteAccessToken(_ context.Context, _ string) error { return nil }
func (c *sequenceTokenCache) AcquireRefreshLock(_ context.Context, _ string, _ time.Duration) (bool, error) {
	return c.lockResult, nil
}
func (c *sequenceTokenCache) ReleaseRefreshLock(_ context.Context, _ string) error { return nil }

// P1-4 regression: AntigravityTokenProvider must reject cached tokens identical
// to a locally known expired access_token (across initial lookup, LockHeld
// wait, and cache writes) unless DB proves a renewed future expires_at.
func TestAntigravityTokenProvider_RejectsStaleExpiredCachedTokenMatchingLocal(t *testing.T) {
	t.Run("read-only LockHeld wait rejects stale identical expired cached token", func(t *testing.T) {
		acc := &Account{
			ID:       670,
			Platform: PlatformAntigravity,
			Type:     AccountTypeOAuth,
			Status:   StatusActive,
			Credentials: map[string]any{
				"access_token":  "expired-ag-tok",
				"refresh_token": "ag-rt",
				"project_id":    "ag-proj",
				"expires_at":    time.Now().Add(-15 * time.Minute).Format(time.RFC3339),
			},
		}
		repo := newBatchTestAccountRepo(acc)
		// 1st cache lookup misses; subsequent lookups during LockHeld wait return
		// the stale expired token string identical to local access_token.
		cache := &sequenceTokenCache{
			responses:  []string{"", "expired-ag-tok"},
			lockResult: false, // LockHeld = true
		}
		agTP := NewAntigravityTokenProvider(repo, cache, nil)
		agTP.SetRefreshAPI(NewOAuthRefreshAPI(repo, cache), &refreshAPIExecutorStub{needsRefresh: true})

		tok, err := agTP.GetAccessToken(withAccountTestReadOnly(context.Background()), acc)
		require.Error(t, err)
		require.Empty(t, tok)
		require.Equal(t, 0, repo.setTempUnschedCalls, "read-only mode must not mark temp unschedulable")
		require.Equal(t, int32(0), cache.setCalls.Load(), "expired token must never be written back to cache")
	})

	t.Run("non-read-only fallback does not cache an already-expired token with 1m TTL", func(t *testing.T) {
		acc := &Account{
			ID:       671,
			Platform: PlatformAntigravity,
			Type:     AccountTypeOAuth,
			Status:   StatusActive,
			Credentials: map[string]any{
				"access_token":  "expired-ag-tok",
				"refresh_token": "ag-rt",
				"project_id":    "ag-proj",
				"expires_at":    time.Now().Add(-15 * time.Minute).Format(time.RFC3339),
			},
		}
		repo := newBatchTestAccountRepo(acc)
		cache := &sequenceTokenCache{
			responses:  []string{"expired-ag-tok"},
			lockResult: false,
		}
		agTP := NewAntigravityTokenProvider(repo, cache, nil)
		agTP.SetRefreshAPI(NewOAuthRefreshAPI(repo, cache), &refreshAPIExecutorStub{needsRefresh: true})

		tok, err := agTP.GetAccessToken(context.Background(), acc)
		require.NoError(t, err)
		require.Equal(t, "expired-ag-tok", tok)
		require.Equal(t, int32(0), cache.setCalls.Load(), "expired token must not be written back into cache")
	})
}

// P1-5 regression: fast batch paths (all-skipped TypeSafe models or immediate
// Antigravity prewarm failure) must ALWAYS drain and flush every model_complete
// AND exactly one batch_complete to the SSE response even under GOMAXPROCS=1.
func TestBatchTestAccountConnections_FastPathsEmitAllEventsAndBatchComplete(t *testing.T) {
	gin.SetMode(gin.TestMode)

	t.Run("TypeSafe all-skipped fast path emits model_complete and unique batch_complete", func(t *testing.T) {
		acc := &Account{
			ID:       680,
			Platform: PlatformTypeSafe,
			Type:     AccountTypeAPIKey,
			Status:   StatusActive,
			Credentials: map[string]any{
				"api_key":       "ts-key",
				"model_mapping": map[string]any{"jev-1.16.0": "jev-1.16.0"},
			},
		}
		svc := &AccountTestService{
			accountRepo: newBatchTestAccountRepo(acc),
			cfg:         &config.Config{},
		}
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/admin/accounts/680/test/batch", nil)

		summary, err := svc.BatchTestAccountConnections(c, acc.ID, BatchTestAccountInput{
			ModelIDs:    []string{"unknown-1", "unknown-2"},
			Concurrency: 1,
		})
		require.NoError(t, err)
		require.Equal(t, 2, summary.Skipped)

		events := parseBatchSSEEvents(t, rec.Body.String())
		modelCompleteCount := 0
		batchCompleteCount := 0
		for _, ev := range events {
			switch ev["type"] {
			case "model_complete":
				modelCompleteCount++
				require.Equal(t, BatchModelStatusSkipped, ev["status"])
			case "batch_complete":
				batchCompleteCount++
			}
		}
		require.Equal(t, 2, modelCompleteCount, "SSE output must contain all 2 skipped model_complete events")
		require.Equal(t, 1, batchCompleteCount, "SSE output must contain exactly 1 batch_complete event")
	})

	t.Run("Antigravity immediate prewarm failure emits all model_complete and unique batch_complete", func(t *testing.T) {
		acc := &Account{
			ID:       681,
			Platform: PlatformAntigravity,
			Type:     AccountTypeOAuth,
			Status:   StatusActive,
			Credentials: map[string]any{
				// Missing access_token -> immediate prewarm error without sleeping
				"project_id": "ag-proj",
			},
		}
		repo := newBatchTestAccountRepo(acc)
		agTP := NewAntigravityTokenProvider(repo, nil, nil)
		agGateway := &AntigravityGatewayService{
			accountRepo:   repo,
			tokenProvider: agTP,
		}
		svc := &AccountTestService{
			accountRepo:               repo,
			antigravityGatewayService: agGateway,
			cfg:                       &config.Config{},
		}
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/admin/accounts/681/test/batch", nil)

		summary, err := svc.BatchTestAccountConnections(c, acc.ID, BatchTestAccountInput{
			ModelIDs:    []string{"gemini-2.5-flash", "gemini-2.5-pro"},
			Concurrency: 1,
		})
		require.NoError(t, err)
		require.Equal(t, 2, summary.Failed)

		events := parseBatchSSEEvents(t, rec.Body.String())
		modelCompleteCount := 0
		batchCompleteCount := 0
		for _, ev := range events {
			switch ev["type"] {
			case "model_complete":
				modelCompleteCount++
				require.Equal(t, BatchModelStatusError, ev["status"])
				require.Equal(t, true, ev["account_level"])
				require.NotEqual(t, true, ev["removable_failure"])
			case "batch_complete":
				batchCompleteCount++
			}
		}
		require.Equal(t, 2, modelCompleteCount, "SSE output must contain all 2 failed model_complete events")
		require.Equal(t, 1, batchCompleteCount, "SSE output must contain exactly 1 batch_complete event")
	})
}

// R4-4 regression: Gemini read-only OAuth refresh must restore ALL discovered
// metadata fields (project_id, tier_id) in persisted credentials to their exact
// pre-refresh state (existing non-empty tier_id, empty-string tier_id, or absent
// tier_id), while non-read-only refresh still persists discovered values.
func TestBatchTestAccountConnections_GeminiReadOnlyRefreshPreservesOriginalTierIDState(t *testing.T) {
	gin.SetMode(gin.TestMode)

	type tierCase struct {
		name           string
		hasTierKey     bool
		initialTierVal string
		readOnly       bool
		wantHasTierKey bool
		wantTierVal    string
		wantProjectID  string
	}

	cases := []tierCase{
		{
			name:           "read-only preserves existing gcp_enterprise tier_id when discovery returns gcp_standard",
			hasTierKey:     true,
			initialTierVal: GeminiTierGCPEnterprise,
			readOnly:       true,
			wantHasTierKey: true,
			wantTierVal:    GeminiTierGCPEnterprise,
			wantProjectID:  "",
		},
		{
			name:           "read-only preserves explicit empty-string tier_id key",
			hasTierKey:     true,
			initialTierVal: "",
			readOnly:       true,
			wantHasTierKey: true,
			wantTierVal:    "",
			wantProjectID:  "",
		},
		{
			name:           "read-only keeps absent tier_id key absent",
			hasTierKey:     false,
			readOnly:       true,
			wantHasTierKey: false,
			wantTierVal:    "",
			wantProjectID:  "",
		},
		{
			name:           "non-read-only control persists discovered project_id and tier_id",
			hasTierKey:     true,
			initialTierVal: GeminiTierGCPEnterprise,
			readOnly:       false,
			wantHasTierKey: true,
			wantTierVal:    GeminiTierGCPStandard,
			wantProjectID:  "discovered-r4-proj",
		},
	}

	for idx, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			creds := map[string]any{
				"access_token":           "expired-r4-tok",
				"refresh_token":          "rt-r4-initial",
				"oauth_type":             "code_assist",
				"auto_detect_project_id": "true",
				"expires_at":             time.Now().Add(-15 * time.Minute).Format(time.RFC3339),
			}
			if tc.hasTierKey {
				creds["tier_id"] = tc.initialTierVal
			}
			accID := int64(690 + idx)
			acc := &Account{
				ID:          accID,
				Platform:    PlatformGemini,
				Type:        AccountTypeOAuth,
				Status:      StatusActive,
				Concurrency: 1,
				Credentials: creds,
			}
			casRepo := &casAwareBatchAccountRepo{batchTestAccountRepo: newBatchTestAccountRepo(acc)}
			cache := newInMemoryCountingTokenCache(true)
			oauthSvc := NewGeminiOAuthService(
				nil,
				&stubGeminiOAuthClientForR3{
					resp: &geminicli.TokenResponse{
						AccessToken:  "rotated-r4-tok",
						RefreshToken: "rt-r4-rotated",
						ExpiresIn:    3600,
						TokenType:    "Bearer",
					},
				},
				&stubGeminiCodeAssistClient{
					projectID: "discovered-r4-proj",
					tierID:    GeminiTierGCPStandard,
				},
				nil,
				&config.Config{},
			)
			defer oauthSvc.Stop()

			realRefresher := NewGeminiTokenRefresher(oauthSvc)
			geminiTP := NewGeminiTokenProvider(casRepo, cache, oauthSvc)
			geminiTP.SetRefreshAPI(NewOAuthRefreshAPI(casRepo, cache), realRefresher)

			var seenURL, seenBody string
			upstream := &funcHTTPUpstream{
				handler: func(req *http.Request) (*http.Response, error) {
					raw, _ := io.ReadAll(req.Body)
					seenURL = req.URL.String()
					seenBody = string(raw)
					return &http.Response{
						StatusCode: http.StatusOK,
						Header:     http.Header{"Content-Type": []string{"text/event-stream"}},
						Body:       io.NopCloser(strings.NewReader("data: {\"response\":{\"candidates\":[{\"content\":{\"parts\":[{\"text\":\"ok\"}]},\"finishReason\":\"STOP\"}]}}\n\n")),
					}, nil
				},
			}

			svc := &AccountTestService{
				accountRepo:         casRepo,
				geminiTokenProvider: geminiTP,
				httpUpstream:        upstream,
				cfg:                 &config.Config{},
			}
			rec := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(rec)
			c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/admin/accounts/test/batch", nil)
			summary, err := svc.BatchTestAccountConnections(c, accID, BatchTestAccountInput{
				ModelIDs:           []string{"gemini-2.5-flash"},
				Concurrency:        1,
				MutateAccountState: !tc.readOnly,
			})
			require.NoError(t, err)
			require.Equal(t, 1, summary.Succeeded)
			require.Contains(t, seenURL, "cloudcode-pa.googleapis.com")
			require.Contains(t, seenBody, `"project":"discovered-r4-proj"`)

			stored, err := casRepo.GetByID(context.Background(), accID)
			require.NoError(t, err)
			require.Equal(t, "rotated-r4-tok", stored.GetCredential("access_token"))
			require.Equal(t, "rt-r4-rotated", stored.GetCredential("refresh_token"))
			require.Equal(t, tc.wantProjectID, stored.GetCredential("project_id"))

			rawTier, hasTier := stored.Credentials["tier_id"]
			require.Equal(t, tc.wantHasTierKey, hasTier)
			if tc.wantHasTierKey {
				require.Equal(t, tc.wantTierVal, rawTier)
			}
		})
	}
}

var _ *tlsfingerprint.Profile
