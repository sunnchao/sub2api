package service

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/typesafe"
	"github.com/gin-gonic/gin"
)

const (
	typeSafeTestDefaultState    = "Sub2API connection test"
	typeSafeTestQuestionID      = "connection_test"
	typeSafeTestMaxPreviewBytes = 2000
)

// testTypeSafeAccountConnection probes a TypeSafe account with a minimal native
// System One request. TypeSafe accounts never speak the Claude protocol, so
// they must not fall through to testClaudeAccountConnection (which would send
// the key to /v1/messages and could misclassify the account).
func (s *AccountTestService) testTypeSafeAccountConnection(c *gin.Context, account *Account, modelID string, prompt string) error {
	ctx := c.Request.Context()
	if account.Type != AccountTypeAPIKey {
		return s.sendErrorAndEnd(c, fmt.Sprintf("Unsupported account type: %s", account.Type))
	}
	apiKey := account.GetTypeSafeAPIKey()
	if apiKey == "" {
		return s.sendErrorAndEnd(c, "No API key available")
	}
	baseURL, err := s.validateUpstreamBaseURL(account.GetTypeSafeBaseURL())
	if err != nil {
		return s.sendErrorAndEnd(c, fmt.Sprintf("Invalid base URL: %s", err.Error()))
	}

	state := strings.TrimSpace(prompt)
	if state == "" {
		state = typeSafeTestDefaultState
	}
	requestedModel := strings.TrimSpace(modelID)
	var model string
	if isAccountTestBatch(ctx) && requestedModel != "" {
		resolved, ok := resolveTypeSafeBatchTestModel(account, requestedModel)
		if !ok {
			return s.sendErrorAndEnd(c, fmt.Sprintf("Model %q is not configured for this TypeSafe account", requestedModel))
		}
		model = resolved
	} else {
		model = resolveTypeSafeTestModel(account, requestedModel)
	}
	payload, err := json.Marshal(map[string]any{
		"model": model,
		"state": state,
		"questions": map[string]any{
			typeSafeTestQuestionID: map[string]any{
				"type":         "noul",
				"instructions": "Is this text a connection test?",
			},
		},
	})
	if err != nil {
		return s.sendErrorAndEnd(c, "Failed to create test payload")
	}

	c.Writer.Header().Set("Content-Type", "text/event-stream")
	c.Writer.Header().Set("Cache-Control", "no-cache")
	c.Writer.Header().Set("Connection", "keep-alive")
	c.Writer.Header().Set("X-Accel-Buffering", "no")
	c.Writer.Flush()

	s.sendEvent(c, TestEvent{Type: "test_start", Model: model})

	req, err := typesafe.NewSystemOneRequest(ctx, baseURL, apiKey, payload)
	if err != nil {
		return s.sendErrorAndEnd(c, "Failed to create request")
	}
	proxyURL := ""
	if account.ProxyID != nil && account.Proxy != nil {
		proxyURL = account.Proxy.URL()
	}
	resp, err := s.httpUpstream.Do(req, proxyURL, account.ID, account.Concurrency)
	if err != nil {
		return s.sendErrorAndEnd(c, fmt.Sprintf("Request failed: %s", sanitizeUpstreamErrorMessage(err.Error())))
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		errMsg := fmt.Sprintf("API returned %d: %s", resp.StatusCode, truncateString(string(body), typeSafeTestMaxPreviewBytes))
		// 401/403 表示 API Key 无效或被上游拒绝，标记为 error 状态。
		if (resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden) && s.accountRepo != nil && !isAccountTestReadOnly(ctx) {
			_ = s.accountRepo.SetError(ctx, account.ID, errMsg)
		}
		return s.sendHTTPErrorAndEnd(c, resp.StatusCode, errMsg)
	}

	decoded, err := typesafe.DecodeSystemOneResponse(resp.Body)
	if err != nil {
		return s.sendErrorAndEnd(c, fmt.Sprintf("Invalid System One response: %s", err.Error()))
	}
	s.sendEvent(c, TestEvent{Type: "content", Text: truncateString(string(decoded.Body), typeSafeTestMaxPreviewBytes), SkipTTFT: true})
	s.sendEvent(c, TestEvent{Type: "test_complete", Success: true})
	return nil
}

// resolveTypeSafeBatchTestModel strictly resolves an explicit model ID for
// batch testing without silently falling back to jev-latest for unknown IDs.
func resolveTypeSafeBatchTestModel(account *Account, requestedModel string) (string, bool) {
	if account == nil || strings.TrimSpace(requestedModel) == "" {
		return "", false
	}
	requestedModel = strings.TrimSpace(requestedModel)
	mapping := account.GetModelMapping()
	if len(mapping) > 0 {
		if mapped, matched := account.ResolveMappedModel(requestedModel); matched && strings.TrimSpace(mapped) != "" {
			return strings.TrimSpace(mapped), true
		}
		return "", false
	}
	allowed := account.GetConfiguredAllowedModels()
	if len(allowed) > 0 {
		for _, item := range allowed {
			if strings.TrimSpace(item) == requestedModel {
				return requestedModel, true
			}
		}
		return "", false
	}
	if requestedModel == typesafe.JevLatestModel {
		return typesafe.JevLatestModel, true
	}
	return "", false
}

// resolveTypeSafeTestModel picks the outbound System One model for connection
// testing: when the caller selects a model present in the account's explicit
// model_mapping or extra.allowed_models, that model (or its mapped target) is
// probed; otherwise unrelated fallback IDs (such as a generic Claude default)
// fall back to jev-latest (or its mapping) to preserve legacy compatibility.
func resolveTypeSafeTestModel(account *Account, requestedModel string) string {
	if account != nil && requestedModel != "" {
		if mapped, matched := account.ResolveMappedModel(requestedModel); matched && strings.TrimSpace(mapped) != "" {
			return strings.TrimSpace(mapped)
		}
		for _, allowed := range account.GetConfiguredAllowedModels() {
			if allowed == requestedModel {
				return requestedModel
			}
		}
	}
	if account != nil {
		return firstNonEmpty(account.GetMappedModel(typesafe.JevLatestModel), typesafe.JevLatestModel)
	}
	return typesafe.JevLatestModel
}
