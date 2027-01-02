package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/util/logredact"
	"github.com/gin-gonic/gin"
)

const (
	DefaultBatchTestConcurrency    = 2
	MaxBatchTestConcurrency        = 3
	DefaultBatchTestTimeoutSeconds = 45
	MinBatchTestTimeoutSeconds     = 10
	MaxBatchTestTimeoutSeconds     = 180
	MaxBatchTestModels             = 50
	DefaultBatchKeepaliveInterval  = 10 * time.Second
	batchTestTextPreviewMaxRunes   = 400
	batchTestPrewarmTimeout        = 15 * time.Second
)

const (
	BatchModelStatusSuccess  = "success"
	BatchModelStatusError    = "error"
	BatchModelStatusSkipped  = "skipped"
	BatchModelStatusCanceled = "canceled"
)

type accountTestReadOnlyContextKey struct{}

// withAccountTestReadOnly marks a test context as read-only diagnostic mode so
// platform probes skip mutating account status, rate limits, temp-unschedulable
// state, or extra snapshots.
func withAccountTestReadOnly(ctx context.Context) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, accountTestReadOnlyContextKey{}, true)
}

func isAccountTestReadOnly(ctx context.Context) bool {
	if ctx == nil {
		return false
	}
	readOnly, _ := ctx.Value(accountTestReadOnlyContextKey{}).(bool)
	return readOnly
}

// accountTestEmitter decouples TestEvent emission from *gin.Context so single
// HTTP SSE streams, background tests, and concurrent batch workers can share
// the exact same platform probe implementations without touching shared HTTP
// writers from multiple goroutines.
type accountTestEmitter interface {
	Emit(event TestEvent)
}

type accountTestEmitterFunc func(event TestEvent)

func (f accountTestEmitterFunc) Emit(event TestEvent) {
	f(event)
}

type accountTestRunStateKey struct{}

type accountTestRunState struct {
	mu            sync.Mutex
	emitter       accountTestEmitter
	startedAt     time.Time
	firstTokenAt  time.Time
	hasFirstToken bool
}

func newAccountTestRunState(emitter accountTestEmitter) *accountTestRunState {
	return &accountTestRunState{
		emitter:   emitter,
		startedAt: time.Now(),
	}
}

func withAccountTestRunState(ctx context.Context, state *accountTestRunState) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, accountTestRunStateKey{}, state)
}

func accountTestRunStateFromContext(ctx context.Context) *accountTestRunState {
	if ctx == nil {
		return nil
	}
	state, _ := ctx.Value(accountTestRunStateKey{}).(*accountTestRunState)
	return state
}

func (st *accountTestRunState) emit(event TestEvent) {
	if st == nil {
		return
	}
	now := time.Now()
	st.mu.Lock()
	switch event.Type {
	case "content":
		if event.Text != "" && !st.hasFirstToken {
			st.hasFirstToken = true
			st.firstTokenAt = now
		}
	case "image", "audio", "video":
		if !st.hasFirstToken {
			st.hasFirstToken = true
			st.firstTokenAt = now
		}
	case "test_complete", "error":
		latency := now.Sub(st.startedAt).Milliseconds()
		if latency < 0 {
			latency = 0
		}
		if event.LatencyMs == nil {
			event.LatencyMs = &latency
		}
		if st.hasFirstToken && event.TTFTMs == nil {
			ttft := st.firstTokenAt.Sub(st.startedAt).Milliseconds()
			if ttft < 0 {
				ttft = 0
			}
			event.TTFTMs = &ttft
		}
	}
	emitter := st.emitter
	st.mu.Unlock()

	if emitter != nil {
		emitter.Emit(event)
	}
}

func (st *accountTestRunState) metrics() (ttftMs int64, latencyMs int64, hasFirstToken bool) {
	if st == nil {
		return 0, 0, false
	}
	now := time.Now()
	st.mu.Lock()
	defer st.mu.Unlock()
	latencyMs = now.Sub(st.startedAt).Milliseconds()
	if latencyMs < 0 {
		latencyMs = 0
	}
	if st.hasFirstToken {
		ttftMs = st.firstTokenAt.Sub(st.startedAt).Milliseconds()
		if ttftMs < 0 {
			ttftMs = 0
		}
	}
	return ttftMs, latencyMs, st.hasFirstToken
}

func newGinSSEAccountTestEmitter(c *gin.Context) accountTestEmitter {
	return accountTestEmitterFunc(func(event TestEvent) {
		eventJSON, _ := json.Marshal(event)
		if _, err := fmt.Fprintf(c.Writer, "data: %s\n\n", eventJSON); err != nil {
			log.Printf("failed to write SSE event: %v", err)
			return
		}
		c.Writer.Flush()
	})
}

func ensureAccountTestRunState(c *gin.Context) *accountTestRunState {
	if c == nil || c.Request == nil {
		return nil
	}
	if state := accountTestRunStateFromContext(c.Request.Context()); state != nil {
		return state
	}
	state := newAccountTestRunState(newGinSSEAccountTestEmitter(c))
	c.Request = c.Request.WithContext(withAccountTestRunState(c.Request.Context(), state))
	return state
}

// BatchTestAccountInput configures a single-account batch model test run.
type BatchTestAccountInput struct {
	ModelIDs           []string
	Concurrency        int
	TimeoutSeconds     int
	Mode               string
	Prompt             string
	MutateAccountState bool
}

// BatchTestSummary summarizes the final counts of a batch model test.
type BatchTestSummary struct {
	Total              int
	EffectiveWorkers   int
	Succeeded          int
	Failed             int
	Skipped            int
	Canceled           int
	DurationMs         int64
	MutateAccountState bool
}

type batchStartSSEEvent struct {
	Type        string   `json:"type"`
	Total       int      `json:"total"`
	Concurrency int      `json:"concurrency"`
	Models      []string `json:"models"`
}

type batchModelStartSSEEvent struct {
	Type          string `json:"type"`
	ModelID       string `json:"model_id"`
	ResolvedModel string `json:"resolved_model,omitempty"`
	Index         int    `json:"index"`
}

type batchModelCompleteSSEEvent struct {
	Type          string `json:"type"`
	ModelID       string `json:"model_id"`
	ResolvedModel string `json:"resolved_model,omitempty"`
	Index         int    `json:"index"`
	Status        string `json:"status"`
	Success       bool   `json:"success"`
	Error         string `json:"error,omitempty"`
	ErrorCode     string `json:"error_code,omitempty"`
	TextPreview   string `json:"text_preview,omitempty"`
	TTFTMs        int64  `json:"ttft_ms"`
	LatencyMs     int64  `json:"latency_ms"`
}

type batchCompleteSSEEvent struct {
	Type       string `json:"type"`
	Total      int    `json:"total"`
	Succeeded  int    `json:"succeeded"`
	Failed     int    `json:"failed"`
	Skipped    int    `json:"skipped"`
	Canceled   int    `json:"canceled"`
	DurationMs int64  `json:"duration_ms"`
}

// NormalizeBatchTestModelIDs trims whitespace, drops empty strings, and
// deduplicates while preserving the caller's original ordering.
func NormalizeBatchTestModelIDs(raw []string) []string {
	if len(raw) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(raw))
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		trimmed := strings.TrimSpace(item)
		if trimmed == "" {
			continue
		}
		if _, exists := seen[trimmed]; exists {
			continue
		}
		seen[trimmed] = struct{}{}
		out = append(out, trimmed)
	}
	return out
}

func validateBatchTestInput(input BatchTestAccountInput) (models []string, timeout time.Duration, err error) {
	models = NormalizeBatchTestModelIDs(input.ModelIDs)
	if len(models) == 0 {
		return nil, 0, infraerrors.BadRequest("BATCH_TEST_MODELS_REQUIRED", "model_ids must contain at least one non-empty model ID")
	}
	if len(models) > MaxBatchTestModels {
		return nil, 0, infraerrors.BadRequest("BATCH_TEST_MODELS_LIMIT_EXCEEDED", fmt.Sprintf("model_ids cannot exceed %d models per batch", MaxBatchTestModels))
	}
	timeoutSec := input.TimeoutSeconds
	if timeoutSec == 0 {
		timeoutSec = DefaultBatchTestTimeoutSeconds
	} else if timeoutSec < MinBatchTestTimeoutSeconds || timeoutSec > MaxBatchTestTimeoutSeconds {
		return nil, 0, infraerrors.BadRequest(
			"BATCH_TEST_INVALID_TIMEOUT",
			fmt.Sprintf("timeout_seconds must be between %d and %d", MinBatchTestTimeoutSeconds, MaxBatchTestTimeoutSeconds),
		)
	}
	return models, time.Duration(timeoutSec) * time.Second, nil
}

type batchModelJob struct {
	index         int
	modelID       string
	resolvedModel string
	skipReason    string
	skipCode      string
}

func classifyBatchModelJob(account *Account, index int, modelID, mode string) batchModelJob {
	job := batchModelJob{
		index:   index,
		modelID: modelID,
	}
	if strings.Contains(modelID, "*") {
		job.skipCode = "unsupported_wildcard_model"
		job.skipReason = "Wildcard model mapping cannot be tested directly"
		return job
	}

	if account != nil && account.Platform == PlatformGrok {
		normalizedMode := strings.ToLower(strings.TrimSpace(mode))
		if normalizedMode != "" && normalizedMode != AccountTestModeDefault && normalizedMode != AccountTestModeGrokText {
			job.skipCode = "unsupported_batch_mode"
			job.skipReason = "Batch test for Grok accounts only supports text mode"
			return job
		}
		mapped := strings.TrimSpace(account.GetMappedModel(modelID))
		if mapped != "" && mapped != modelID {
			job.resolvedModel = mapped
		}
		effectiveModel := modelID
		if mapped != "" {
			effectiveModel = mapped
		}
		if isGrokImageGenerationModel(effectiveModel) || isGrokVideoGenerationModel(effectiveModel) {
			job.skipCode = "unsupported_media_model"
			job.skipReason = "Media generation models are skipped in Grok batch text tests"
			return job
		}
		return job
	}

	if account != nil {
		if mapped := resolvePreviewMappedModel(account, modelID); mapped != "" && mapped != modelID {
			job.resolvedModel = mapped
		}
	}
	return job
}

func resolvePreviewMappedModel(account *Account, modelID string) string {
	if account == nil {
		return ""
	}
	if account.IsOpenAI() && account.IsOpenAIPassthroughEnabled() {
		return ""
	}
	mapped := strings.TrimSpace(account.GetMappedModel(modelID))
	if mapped == "" || mapped == modelID {
		return ""
	}
	return mapped
}

func isHeavyMediaBatchModel(account *Account, modelID string) bool {
	lower := strings.ToLower(strings.TrimSpace(modelID))
	if isOpenAIImageModel(lower) || isGrokImageGenerationModel(lower) || isGrokVideoGenerationModel(lower) {
		return true
	}
	if account != nil && (account.IsGemini() || account.Platform == PlatformAntigravity) && isImageGenerationModel(lower) {
		return true
	}
	return false
}

func resolveEffectiveBatchConcurrency(account *Account, requested int, runnable []batchModelJob) int {
	if len(runnable) == 0 {
		return 1
	}
	effective := requested
	if effective <= 0 {
		effective = DefaultBatchTestConcurrency
	}
	if effective > MaxBatchTestConcurrency {
		effective = MaxBatchTestConcurrency
	}
	if account != nil {
		if account.Concurrency > 0 && effective > account.Concurrency {
			effective = account.Concurrency
		}
		// CN / Ollama Cloud adaptive mode probes 2~3 endpoints per model serially;
		// cap concurrency to 1 to avoid multiplying upstream bursts.
		if (account.RoutesProtocolByInbound() || account.IsOllamaCloud()) && account.GetAPIProtocol() == APIProtocolAdaptive {
			effective = 1
		}
		// Grok enforces strict quota/rate windows; keep batch tests serial.
		if account.Platform == PlatformGrok {
			effective = 1
		}
		if account.Platform == PlatformAntigravity && effective > 2 {
			effective = 2
		}
	}
	for _, job := range runnable {
		target := job.resolvedModel
		if target == "" {
			target = job.modelID
		}
		if isHeavyMediaBatchModel(account, target) {
			effective = 1
			break
		}
	}
	if effective > len(runnable) {
		effective = len(runnable)
	}
	if effective < 1 {
		effective = 1
	}
	return effective
}

// cloneAccountForBatchTest creates an isolated deep copy of an Account so
// concurrent batch workers never share Credentials/Extra maps or pointer fields.
func cloneAccountForBatchTest(src *Account) *Account {
	if src == nil {
		return nil
	}
	cp := *src
	cp.Credentials = deepCopyAnyMap(src.Credentials)
	cp.Extra = deepCopyAnyMap(src.Extra)
	cp.Notes = batchCloneStringPtr(src.Notes)
	cp.ProxyID = batchCloneInt64Ptr(src.ProxyID)
	cp.ProxyFallbackOriginID = batchCloneInt64Ptr(src.ProxyFallbackOriginID)
	cp.ProxyFallbackOriginName = batchCloneStringPtr(src.ProxyFallbackOriginName)
	cp.RateMultiplier = batchCloneFloat64Ptr(src.RateMultiplier)
	cp.LoadFactor = batchCloneIntPtr(src.LoadFactor)
	cp.LastUsedAt = batchCloneTimePtr(src.LastUsedAt)
	cp.ExpiresAt = batchCloneTimePtr(src.ExpiresAt)
	cp.RateLimitedAt = batchCloneTimePtr(src.RateLimitedAt)
	cp.RateLimitResetAt = batchCloneTimePtr(src.RateLimitResetAt)
	cp.OverloadUntil = batchCloneTimePtr(src.OverloadUntil)
	cp.TempUnschedulableUntil = batchCloneTimePtr(src.TempUnschedulableUntil)
	cp.SessionWindowStart = batchCloneTimePtr(src.SessionWindowStart)
	cp.SessionWindowEnd = batchCloneTimePtr(src.SessionWindowEnd)
	cp.ParentAccountID = batchCloneInt64Ptr(src.ParentAccountID)
	if src.Proxy != nil {
		proxyCopy := *src.Proxy
		cp.Proxy = &proxyCopy
	}
	if src.GroupIDs != nil {
		cp.GroupIDs = append([]int64(nil), src.GroupIDs...)
	}
	if src.AccountGroups != nil {
		cp.AccountGroups = append([]AccountGroup(nil), src.AccountGroups...)
	}
	if src.Groups != nil {
		cp.Groups = append([]*Group(nil), src.Groups...)
	}
	cp.preparedMapping = nil
	cp.modelMappingCache = nil
	cp.headerOverrideCache = nil
	return &cp
}

func deepCopyAnyMap(src map[string]any) map[string]any {
	if src == nil {
		return nil
	}
	dst := make(map[string]any, len(src))
	for k, v := range src {
		dst[k] = deepCopyAnyValue(v)
	}
	return dst
}

func deepCopyAnyValue(v any) any {
	switch typed := v.(type) {
	case map[string]any:
		return deepCopyAnyMap(typed)
	case map[string]string:
		cp := make(map[string]string, len(typed))
		for k, val := range typed {
			cp[k] = val
		}
		return cp
	case []any:
		cp := make([]any, len(typed))
		for i, item := range typed {
			cp[i] = deepCopyAnyValue(item)
		}
		return cp
	case []string:
		return append([]string(nil), typed...)
	case []int64:
		return append([]int64(nil), typed...)
	default:
		return v
	}
}

func batchCloneStringPtr(p *string) *string {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func batchCloneInt64Ptr(p *int64) *int64 {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func batchCloneIntPtr(p *int) *int {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func batchCloneFloat64Ptr(p *float64) *float64 {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func batchCloneTimePtr(p *time.Time) *time.Time {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

// prewarmBatchAccountCredentials warms/refreshes OAuth or service-account tokens
// once before spawning concurrent workers to avoid concurrent refresh races
// (e.g. Grok LockHeld errors) and reloads the latest account snapshot if needed.
func (s *AccountTestService) prewarmBatchAccountCredentials(ctx context.Context, account *Account, readOnly bool) *Account {
	if s == nil || account == nil || account.IsSyntheticUITest() {
		return account
	}
	prewarmCtx, cancel := context.WithTimeout(ctx, batchTestPrewarmTimeout)
	defer cancel()
	if readOnly {
		prewarmCtx = withAccountTestReadOnly(prewarmCtx)
	}

	probeAccount := cloneAccountForBatchTest(account)
	refreshedOAuth := false

	switch {
	case probeAccount.Platform == PlatformGrok && probeAccount.Type == AccountTypeOAuth && s.grokTokenProvider != nil:
		_, _ = s.grokTokenProvider.GetAccessTokenForManualTest(prewarmCtx, probeAccount)
		refreshedOAuth = true
	case probeAccount.IsGemini() && (probeAccount.Type == AccountTypeOAuth || probeAccount.Type == AccountTypeServiceAccount) && s.geminiTokenProvider != nil:
		_, _ = s.geminiTokenProvider.GetAccessToken(prewarmCtx, probeAccount)
		refreshedOAuth = true
	case probeAccount.Platform == PlatformAntigravity && probeAccount.Type == AccountTypeOAuth && s.antigravityGatewayService != nil:
		if tp := s.antigravityGatewayService.GetTokenProvider(); tp != nil {
			_, _ = tp.GetAccessToken(prewarmCtx, probeAccount)
			refreshedOAuth = true
		}
	case probeAccount.Platform == PlatformAnthropic && probeAccount.Type == AccountTypeServiceAccount && s.claudeTokenProvider != nil:
		_, _ = s.claudeTokenProvider.GetAccessToken(prewarmCtx, probeAccount)
	}

	if refreshedOAuth && s.accountRepo != nil {
		if latest, err := s.accountRepo.GetByID(prewarmCtx, account.ID); err == nil && latest != nil {
			return latest
		}
	}
	return account
}

// BatchTestAccountConnections runs a bounded-concurrency, multiplexed SSE batch
// model connectivity test for a single account.
//
// Validation and account lookup happen BEFORE SSE headers are committed so
// invalid requests and missing accounts return standard HTTP 400/404 JSON.
func (s *AccountTestService) BatchTestAccountConnections(
	c *gin.Context,
	accountID int64,
	input BatchTestAccountInput,
) (*BatchTestSummary, error) {
	if s == nil || s.accountRepo == nil {
		return nil, infraerrors.ServiceUnavailable("ACCOUNT_TEST_SERVICE_UNAVAILABLE", "Account test service is unavailable")
	}

	models, perModelTimeout, err := validateBatchTestInput(input)
	if err != nil {
		return nil, err
	}

	reqCtx := c.Request.Context()
	account, err := s.accountRepo.GetByID(reqCtx, accountID)
	if err != nil {
		return nil, infraerrors.NotFound("ACCOUNT_NOT_FOUND", "Account not found")
	}

	jobs := make([]batchModelJob, len(models))
	runnable := make([]batchModelJob, 0, len(models))
	skippedJobs := make([]batchModelJob, 0)
	for i, modelID := range models {
		job := classifyBatchModelJob(account, i, modelID, input.Mode)
		jobs[i] = job
		if job.skipCode != "" {
			skippedJobs = append(skippedJobs, job)
		} else {
			runnable = append(runnable, job)
		}
	}

	effectiveConcurrency := resolveEffectiveBatchConcurrency(account, input.Concurrency, runnable)
	batchStartedAt := time.Now()
	readOnly := !input.MutateAccountState

	// Commit SSE headers only after request validation and account lookup succeed.
	c.Writer.Header().Set("Content-Type", "text/event-stream")
	c.Writer.Header().Set("Cache-Control", "no-cache")
	c.Writer.Header().Set("Connection", "keep-alive")
	c.Writer.Header().Set("X-Accel-Buffering", "no")
	c.Writer.Flush()

	keepaliveInterval := s.batchKeepaliveInterval
	if keepaliveInterval <= 0 {
		keepaliveInterval = DefaultBatchKeepaliveInterval
	}

	// Single writer goroutine owns c.Writer exclusively and emits keepalive comments.
	eventCh := make(chan any, max(32, len(models)*4))
	writerDone := make(chan struct{})
	var writerWg sync.WaitGroup
	writerWg.Add(1)
	go func() {
		defer writerWg.Done()
		defer close(writerDone)
		ticker := time.NewTicker(keepaliveInterval)
		defer ticker.Stop()
		for {
			select {
			case ev, ok := <-eventCh:
				if !ok {
					return
				}
				payload, marshalErr := json.Marshal(ev)
				if marshalErr != nil {
					continue
				}
				if _, writeErr := fmt.Fprintf(c.Writer, "data: %s\n\n", payload); writeErr != nil {
					// Drain remaining queued events without writing after client disconnects.
					for range eventCh {
					}
					return
				}
				c.Writer.Flush()
			case <-ticker.C:
				if _, writeErr := fmt.Fprint(c.Writer, ": keepalive\n\n"); writeErr != nil {
					for range eventCh {
					}
					return
				}
				c.Writer.Flush()
			}
		}
	}()

	emitEvent := func(ev any) {
		select {
		case eventCh <- ev:
		case <-writerDone:
		}
	}

	emitEvent(batchStartSSEEvent{
		Type:        "batch_start",
		Total:       len(models),
		Concurrency: effectiveConcurrency,
		Models:      models,
	})

	summary := &BatchTestSummary{
		Total:              len(models),
		EffectiveWorkers:   effectiveConcurrency,
		Skipped:            len(skippedJobs),
		MutateAccountState: input.MutateAccountState,
	}

	for _, job := range skippedJobs {
		emitEvent(batchModelCompleteSSEEvent{
			Type:          "model_complete",
			ModelID:       job.modelID,
			ResolvedModel: job.resolvedModel,
			Index:         job.index,
			Status:        BatchModelStatusSkipped,
			Success:       false,
			Error:         job.skipReason,
			ErrorCode:     job.skipCode,
			TTFTMs:        0,
			LatencyMs:     0,
		})
	}

	if len(runnable) > 0 {
		if reqCtx.Err() == nil {
			account = s.prewarmBatchAccountCredentials(reqCtx, account, readOnly)
		}

		effectiveMode := input.Mode
		if account.Platform == PlatformGrok {
			effectiveMode = AccountTestModeGrokText
		}

		jobCh := make(chan batchModelJob, len(runnable))
		for _, job := range runnable {
			jobCh <- job
		}
		close(jobCh)

		var countsMu sync.Mutex
		var workersWg sync.WaitGroup
		for w := 0; w < effectiveConcurrency; w++ {
			workersWg.Add(1)
			go func() {
				defer workersWg.Done()
				for job := range jobCh {
					if reqCtx.Err() != nil {
						countsMu.Lock()
						summary.Canceled++
						countsMu.Unlock()
						emitEvent(batchModelCompleteSSEEvent{
							Type:          "model_complete",
							ModelID:       job.modelID,
							ResolvedModel: job.resolvedModel,
							Index:         job.index,
							Status:        BatchModelStatusCanceled,
							Success:       false,
							Error:         "Test canceled",
							ErrorCode:     "canceled",
							TTFTMs:        0,
							LatencyMs:     0,
						})
						continue
					}

					emitEvent(batchModelStartSSEEvent{
						Type:          "model_start",
						ModelID:       job.modelID,
						ResolvedModel: job.resolvedModel,
						Index:         job.index,
					})

					resultEvent := s.runSingleBatchModelTest(
						reqCtx,
						cloneAccountForBatchTest(account),
						job,
						input.Prompt,
						effectiveMode,
						perModelTimeout,
						readOnly,
					)

					countsMu.Lock()
					switch resultEvent.Status {
					case BatchModelStatusSuccess:
						summary.Succeeded++
					case BatchModelStatusCanceled:
						summary.Canceled++
					case BatchModelStatusSkipped:
						summary.Skipped++
					default:
						summary.Failed++
					}
					countsMu.Unlock()

					emitEvent(resultEvent)
				}
			}()
		}
		workersWg.Wait()
	}

	summary.DurationMs = time.Since(batchStartedAt).Milliseconds()
	if summary.DurationMs < 0 {
		summary.DurationMs = 0
	}

	emitEvent(batchCompleteSSEEvent{
		Type:       "batch_complete",
		Total:      summary.Total,
		Succeeded:  summary.Succeeded,
		Failed:     summary.Failed,
		Skipped:    summary.Skipped,
		Canceled:   summary.Canceled,
		DurationMs: summary.DurationMs,
	})

	close(eventCh)
	writerWg.Wait()
	return summary, nil
}

func (s *AccountTestService) runSingleBatchModelTest(
	batchCtx context.Context,
	accountSnapshot *Account,
	job batchModelJob,
	prompt string,
	mode string,
	perModelTimeout time.Duration,
	readOnly bool,
) batchModelCompleteSSEEvent {
	modelCtx, cancel := context.WithTimeout(batchCtx, perModelTimeout)
	defer cancel()
	if readOnly {
		modelCtx = withAccountTestReadOnly(modelCtx)
	}

	var (
		captureMu       sync.Mutex
		resolvedModel   = job.resolvedModel
		textBuilder     strings.Builder
		textPreviewFull bool
		imageCount      int
		audioCount      int
		videoCount      int
		succeeded       bool
		lastError       string
	)

	captureEmitter := accountTestEmitterFunc(func(ev TestEvent) {
		captureMu.Lock()
		defer captureMu.Unlock()
		switch ev.Type {
		case "test_start":
			if trimmed := strings.TrimSpace(ev.Model); trimmed != "" {
				resolvedModel = trimmed
			}
		case "content":
			if ev.Text != "" && !textPreviewFull {
				textBuilder.WriteString(ev.Text)
				if len([]rune(textBuilder.String())) >= batchTestTextPreviewMaxRunes {
					textPreviewFull = true
				}
			}
		case "image":
			imageCount++
		case "audio":
			audioCount++
		case "video":
			videoCount++
		case "test_complete":
			if ev.Success {
				succeeded = true
			} else if ev.Error != "" {
				lastError = ev.Error
			}
		case "error":
			if ev.Error != "" {
				lastError = ev.Error
			}
		}
	})

	runState := newAccountTestRunState(captureEmitter)
	modelCtx = withAccountTestRunState(modelCtx, runState)

	recorder := httptest.NewRecorder()
	ginCtx, _ := gin.CreateTestContext(recorder)
	ginCtx.Request = (&http.Request{}).WithContext(modelCtx)

	testErr := s.testAccountConnectionWithAccount(ginCtx, accountSnapshot, job.modelID, prompt, mode, AccountTestOptions{})

	ttftMs, latencyMs, _ := runState.metrics()

	captureMu.Lock()
	finalResolved := resolvedModel
	preview := truncateRunes(strings.TrimSpace(textBuilder.String()), batchTestTextPreviewMaxRunes)
	if preview == "" {
		switch {
		case imageCount > 0:
			preview = fmt.Sprintf("[image x%d]", imageCount)
		case audioCount > 0:
			preview = fmt.Sprintf("[audio x%d]", audioCount)
		case videoCount > 0:
			preview = fmt.Sprintf("[video x%d]", videoCount)
		}
	}
	errText := lastError
	isSuccess := succeeded && testErr == nil && errText == ""
	captureMu.Unlock()

	if finalResolved == job.modelID {
		finalResolved = ""
	}

	if batchCtx.Err() != nil && !isSuccess {
		return batchModelCompleteSSEEvent{
			Type:          "model_complete",
			ModelID:       job.modelID,
			ResolvedModel: finalResolved,
			Index:         job.index,
			Status:        BatchModelStatusCanceled,
			Success:       false,
			Error:         "Test canceled",
			ErrorCode:     "canceled",
			TTFTMs:        ttftMs,
			LatencyMs:     latencyMs,
		}
	}

	if !isSuccess && errors.Is(modelCtx.Err(), context.DeadlineExceeded) {
		return batchModelCompleteSSEEvent{
			Type:          "model_complete",
			ModelID:       job.modelID,
			ResolvedModel: finalResolved,
			Index:         job.index,
			Status:        BatchModelStatusError,
			Success:       false,
			Error:         fmt.Sprintf("Model test timed out after %ds", int(perModelTimeout.Seconds())),
			ErrorCode:     "timeout",
			TTFTMs:        ttftMs,
			LatencyMs:     latencyMs,
		}
	}

	if isSuccess {
		return batchModelCompleteSSEEvent{
			Type:          "model_complete",
			ModelID:       job.modelID,
			ResolvedModel: finalResolved,
			Index:         job.index,
			Status:        BatchModelStatusSuccess,
			Success:       true,
			TextPreview:   preview,
			TTFTMs:        ttftMs,
			LatencyMs:     latencyMs,
		}
	}

	if errText == "" && testErr != nil {
		errText = testErr.Error()
	}
	if errText == "" {
		errText = "Test failed"
	}
	errText = logredact.RedactText(errText, "api_key", "authorization")
	errText = truncateString(errText, 2048)

	return batchModelCompleteSSEEvent{
		Type:          "model_complete",
		ModelID:       job.modelID,
		ResolvedModel: finalResolved,
		Index:         job.index,
		Status:        BatchModelStatusError,
		Success:       false,
		Error:         errText,
		TTFTMs:        ttftMs,
		LatencyMs:     latencyMs,
	}
}

func truncateRunes(s string, maxRunes int) string {
	if maxRunes <= 0 || s == "" {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= maxRunes {
		return s
	}
	return string(runes[:maxRunes]) + "..."
}
