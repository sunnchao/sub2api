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
				"auth_mode":        OpenAIAuthModeAgentIdentity,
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
				"auth_mode":        OpenAIAuthModeAgentIdentity,
				"agent_runtime_id":  "runtime-ro-2",
				"agent_private_key": privKeyB64,
				"task_id":          "existing-task-id",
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
// 1. Prewarm failure short-circuits the batch cleanly with account_level: true
//    instead of repeating N failing refreshes across workers.
// 2. Gemini OAuth read-only auto_detect_project_id discovers project_id in memory
//    so workers target Code Assist instead of misrouting to AI Studio, with zero DB writes.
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
// 1. Single-model TestAccountConnection initializes initAccountTestLogger only once
//    (producing a single test_id field, never duplicated).
// 2. OpenAI Compact probe omits ttft_ms because its completion message is local/synthetic.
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

var _ *tlsfingerprint.Profile
