package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/typesafe"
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

const (
	BatchErrorCategoryModelError          = "model_error"
	BatchErrorCategoryAuthError           = "auth_error"
	BatchErrorCategoryQuotaError          = "quota_error"
	BatchErrorCategoryUpstreamServerError = "upstream_server_error"
	BatchErrorCategoryTransportError      = "transport_error"
	BatchErrorCategoryTimeout             = "timeout"
	BatchErrorCategoryCanceled            = "canceled"
	BatchErrorCategoryAccountError        = "account_error"
	BatchErrorCategoryUnknownError        = "unknown_error"
)

var (
	batchHTTPStatusPattern        = regexp.MustCompile(`(?i)(?:api\s+returned|api\s*返回|endpoint\s+returned|upstream\s+returned|returned\s+status|http)\s+(\d{3})\b|\((\d{3})\)`)
	batchHTTPMessagePrefixPattern = regexp.MustCompile(`(?i)^(?:api\s+returned|api\s*返回|endpoint\s+returned|upstream\s+returned|returned\s+status|http)\s+\d{3}\s*[:：-]\s*`)

	// Strict Anthropic 404 model-not-found pattern: entire message must be
	// "model: <id>" with no trailing failure clause (e.g. ", project not found"),
	// and <id> must match the tested/resolved model ID with exact case.
	batchAnthropicModelPrefixPattern = regexp.MustCompile(`(?i)^model:\s*(['"\x60]?[^\s,;'"\x60()\[\]{}<>]+['"\x60]?)\s*$`)

	// Strict model-ID-bound rejection patterns (R5-1 + R5-3 + R6 P0-1/P1-2):
	// Each token capture group reads a complete contiguous non-whitespace,
	// non-delimiter token whose right boundary (\s or $) is completely disjoint
	// from the token class so RE2 can NEVER backtrack at an internal dot (such
	// as "jev-a.v2"). Captured tokens preserve original case and are matched
	// case-sensitively against the tested/resolved model IDs after trimming only
	// trailing sentence punctuation.
	batchModelIDCapturePatterns = []*regexp.Regexp{
		regexp.MustCompile(`(?i)\b(?:the\s+)?(?:model|deployment|engine)\s+(['"\x60]?[^\s,;'"\x60()\[\]{}<>]+['"\x60]?)\s+(?:does not exist|is not found|was not found|cannot be found|could not be found|not found|is not supported|not supported|is unsupported|is not available|not available|is unavailable|is invalid|is not valid|is not permitted|not permitted|is not allowed|not allowed|is not enabled|is not authorized|has been deprecated|is deprecated|has been retired|is retired|has been decommissioned|is decommissioned|not in whitelist)\b`),
		regexp.MustCompile(`(?i)\b(?:unknown|invalid|unsupported|unrecognized|no such|deprecated|retired|decommissioned)\s+(?:model|deployment|engine)(?:\s*[:=]\s*|\s+)(['"\x60]?[^\s,;'"\x60()\[\]{}<>]+['"\x60]?[.!?]?)\s*$`),
		regexp.MustCompile(`(?i)\b(?:do not have access to|does not have access to|not authorized to use|no access to|permission denied for|no available channel for)\s+(?:the\s+)?(?:model|deployment|engine)\s+(['"\x60]?[^\s,;'"\x60()\[\]{}<>]+['"\x60]?[.!?]?)\s*$`),
		regexp.MustCompile(`(?i)\b(models/[^\s,;'"\x60()\[\]{}<>]+)\s+is\s+not\s+found\b`),
		regexp.MustCompile(`(?i)\bunsupported\s+bedrock\s+model:\s*(['"\x60]?[^\s,;'"\x60()\[\]{}<>]+['"\x60]?[.!?]?)\s*$`),
	}

	// Standalone minimal model rejection phrases (entire trimmed message with
	// trailing punctuation stripped) when no model identifier is echoed back.
	batchStandaloneModelErrorPhrases = map[string]struct{}{
		"unknown model":             {},
		"invalid model":             {},
		"unsupported model":         {},
		"model not found":           {},
		"model does not exist":      {},
		"model is not found":        {},
		"model is not supported":    {},
		"model not supported":       {},
		"model not permitted":       {},
		"model not allowed":         {},
		"model not available":       {},
		"model is not available":    {},
		"model is invalid":          {},
		"no such model":             {},
		"deprecated model":          {},
		"model has been deprecated": {},
		"model is deprecated":       {},
		"deployment not found":      {},
		"unknown deployment":        {},
		"invalid deployment":        {},
	}

	batchAllowedModelParamNames = map[string]struct{}{
		"model":         {},
		"model_id":      {},
		"modelid":       {},
		"deployment":    {},
		"deployment_id": {},
		"engine":        {},
		"engine_id":     {},
	}

	batchExplicitModelErrorCodes = map[string]struct{}{
		"model_not_found":      {},
		"invalid_model":        {},
		"unsupported_model":    {},
		"model_not_supported":  {},
		"unknown_model":        {},
		"model_not_available":  {},
		"model_unavailable":    {},
		"model_decommissioned": {},
		"model_deprecated":     {},
		"model_retired":        {},
		"deployment_not_found": {},
		"deploymentnotfound":   {},
		"engine_not_found":     {},
		"model_access_denied":  {},
		"model_not_allowed":    {},
		"model_not_permitted":  {},
	}

	// Known generic HTTP/protocol container error codes that require inspecting
	// the message body to determine whether a model itself was rejected. Any
	// other specific non-empty structured error code (e.g. project_not_found,
	// endpoint_not_found, unsupported_parameter, resource_not_found) is
	// fail-closed and NEVER allowed to fall through to text regexes.
	batchGenericContainerErrorCodes = map[string]struct{}{
		"invalid_request_error": {},
		"not_found_error":       {},
		"not_found":             {},
		"invalid_argument":      {},
		"permission_denied":     {},
		"bad_request":           {},
		"forbidden":             {},
		"unprocessable_entity":  {},
		"failed_precondition":   {},
	}

	// Non-model subject/parameter/route/account nouns that unconditionally block
	// text-fallback removable classification (evaluated BEFORE Anthropic model:
	// prefix and BEFORE any positive text patterns).
	batchNonModelBlockerWordPattern = regexp.MustCompile(`(?i)\b(?:project|organization|org|workspace|tenant|account|subscription|billing|endpoint|parameter|parameters|param|params|route|path|url|uri|quota|rate[\s_-]?limit|api[\s_-]?key|token|credential|credentials|cookie|session|header|headers|consumer)\b`)

	batchNonModelAccountCodeHintPattern = regexp.MustCompile(`(?i)(?:project|org|organization|workspace|tenant|account|endpoint|route|resource|billing|subscription|auth|credential|permission|key|token)`)
)

type structuredUpstreamError struct {
	code           string
	errType        string
	message        string
	params         []string
	isJSON         bool
	multiItemArray bool
}

func extractStructuredUpstreamError(errMsg string) structuredUpstreamError {
	var out structuredUpstreamError
	trimmed := strings.TrimSpace(errMsg)
	if trimmed == "" {
		return out
	}

	startObj := strings.IndexByte(trimmed, '{')
	startArr := strings.IndexByte(trimmed, '[')
	var start int
	switch {
	case startObj >= 0 && startArr >= 0:
		if startObj < startArr {
			start = startObj
		} else {
			start = startArr
		}
	case startObj >= 0:
		start = startObj
	case startArr >= 0:
		start = startArr
	default:
		return out
	}

	candidate := strings.TrimSpace(trimmed[start:])
	var raw any
	if err := json.Unmarshal([]byte(candidate), &raw); err != nil {
		return out
	}

	extractParamsFromMap := func(m map[string]any) {
		if m == nil {
			return
		}
		// Collect ALL parameter alias values across both nested and top-level
		// objects (R6 P1-1) so a conflicting param=model + field=messages is
		// never masked by keeping only the first seen field.
		for _, paramKey := range []string{"param", "field", "parameter"} {
			if p, ok := m[paramKey].(string); ok && strings.TrimSpace(p) != "" {
				out.params = append(out.params, strings.TrimSpace(p))
			}
		}
	}

	extractFromMap := func(m map[string]any) {
		if m == nil {
			return
		}
		if code, ok := m["code"].(string); ok && strings.TrimSpace(code) != "" && out.code == "" {
			out.code = strings.TrimSpace(code)
		}
		if typ, ok := m["type"].(string); ok && strings.TrimSpace(typ) != "" && out.errType == "" {
			out.errType = strings.TrimSpace(typ)
		}
		if status, ok := m["status"].(string); ok && strings.TrimSpace(status) != "" && out.errType == "" {
			out.errType = strings.TrimSpace(status)
		}
		if msg, ok := m["message"].(string); ok && strings.TrimSpace(msg) != "" && out.message == "" {
			out.message = strings.TrimSpace(msg)
		}
		if detail, ok := m["detail"].(string); ok && strings.TrimSpace(detail) != "" && out.message == "" {
			out.message = strings.TrimSpace(detail)
		}
		extractParamsFromMap(m)
	}

	extractParamsFromObject := func(obj map[string]any) {
		if obj == nil {
			return
		}
		out.isJSON = true
		if errField, exists := obj["error"]; exists {
			if nested, ok := errField.(map[string]any); ok {
				extractParamsFromMap(nested)
			}
		}
		extractParamsFromMap(obj)
	}

	extractFromObject := func(obj map[string]any) {
		if obj == nil {
			return
		}
		out.isJSON = true
		if errField, exists := obj["error"]; exists {
			switch typed := errField.(type) {
			case map[string]any:
				extractFromMap(typed)
			case string:
				if strings.TrimSpace(typed) != "" && out.message == "" {
					out.message = strings.TrimSpace(typed)
				}
			}
		}
		extractFromMap(obj)
	}

	switch typed := raw.(type) {
	case map[string]any:
		extractFromObject(typed)
	case []any:
		if len(typed) == 1 {
			if obj, ok := typed[0].(map[string]any); ok {
				extractFromObject(obj)
			}
		} else if len(typed) > 1 {
			// R7 P1: never merge code/type/message across distinct array elements.
			// Keep the first element isolated for primary attribution (e.g.
			// account_error) while still scanning all elements for param vetoes.
			out.multiItemArray = true
			out.isJSON = true
			if obj, ok := typed[0].(map[string]any); ok {
				extractFromObject(obj)
			}
			for _, elem := range typed[1:] {
				if obj, ok := elem.(map[string]any); ok {
					extractParamsFromObject(obj)
				}
			}
		}
	}
	return out
}

func stripModelsPrefixCaseInsensitive(s string) (string, bool) {
	const prefix = "models/"
	if len(s) > len(prefix) && strings.EqualFold(s[:len(prefix)], prefix) {
		return s[len(prefix):], true
	}
	return s, false
}

// buildTestedModelIDSet preserves exact original case of requested/resolved
// model IDs (matching account model_mapping lookup/removal semantics) while
// permitting optional case-insensitive stripping of the "models/" prefix.
func buildTestedModelIDSet(testedModelIDs []string) map[string]struct{} {
	out := make(map[string]struct{}, len(testedModelIDs)*2)
	for _, raw := range testedModelIDs {
		id := strings.TrimSpace(raw)
		if id == "" {
			continue
		}
		out[id] = struct{}{}
		if stripped, ok := stripModelsPrefixCaseInsensitive(id); ok && stripped != "" {
			out[stripped] = struct{}{}
		}
	}
	return out
}

func matchesTestedModelID(candidate string, testedSet map[string]struct{}) bool {
	if len(testedSet) == 0 {
		return false
	}
	clean := strings.TrimSpace(candidate)
	// Strip only trailing sentence punctuation (e.g. "jev-a." or "gpt-4.5." or "'jev-a'.")
	// while keeping internal version dots intact (e.g. "jev-a.v2").
	clean = strings.TrimRight(clean, ".,;:!?")
	clean = strings.Trim(clean, "'\"`()[]{}")
	clean = strings.TrimSpace(clean)
	if clean == "" {
		return false
	}
	if _, ok := testedSet[clean]; ok {
		return true
	}
	if stripped, ok := stripModelsPrefixCaseInsensitive(clean); ok && stripped != "" {
		if _, ok := testedSet[stripped]; ok {
			return true
		}
	}
	return false
}

type responseWriterUnwrapper interface {
	Unwrap() http.ResponseWriter
}

type flushErrorWriter interface {
	FlushError() error
}

// flushResponseWriter walks any ResponseWriter wrapper chain (such as Gin's
// responseWriter, which implements http.Flusher without returning errors) so
// an underlying FlushError() error implementation is always invoked.
func flushResponseWriter(w http.ResponseWriter) error {
	if w == nil {
		return nil
	}
	for cur := w; cur != nil; {
		if fe, ok := cur.(flushErrorWriter); ok {
			return fe.FlushError()
		}
		unwrapper, ok := cur.(responseWriterUnwrapper)
		if !ok {
			break
		}
		next := unwrapper.Unwrap()
		if next == nil || next == cur {
			break
		}
		cur = next
	}
	if flusher, ok := w.(http.Flusher); ok {
		flusher.Flush()
	}
	return nil
}

func extractBatchErrorHTTPStatus(errMsg string) int {
	matches := batchHTTPStatusPattern.FindStringSubmatch(errMsg)
	for i := 1; i < len(matches); i++ {
		if matches[i] == "" {
			continue
		}
		if code, err := strconv.Atoi(matches[i]); err == nil && code >= 400 && code <= 599 {
			return code
		}
	}
	return 0
}

// classifyBatchTestError applies a strict, fail-closed whitelist for removable
// model failures. HTML pages, generic 404/Not Found responses, wrong routes,
// project/organization/account/auth/quota/5xx/transport/timeout/canceled/unknown
// errors ALWAYS keep removableFailure=false. Only explicit structured model
// error codes or unambiguous model-subject rejections under HTTP 400/403/404/422
// (or local whitelist checks) set removableFailure=true.
func classifyBatchTestError(httpStatus int, errCode string, explicitAccountLevel bool, errMsg string, testedModelIDs ...string) (category string, accountLevel bool, removableFailure bool) {
	codeLower := strings.ToLower(strings.TrimSpace(errCode))
	msgLower := strings.ToLower(strings.TrimSpace(errMsg))

	switch codeLower {
	case "canceled":
		return BatchErrorCategoryCanceled, false, false
	case "timeout":
		return BatchErrorCategoryTimeout, false, false
	case "account_credential_error", "agent_identity_task_missing", "agent_identity_task_invalid":
		return BatchErrorCategoryAuthError, true, false
	case "internal_panic":
		return BatchErrorCategoryAccountError, true, false
	}
	if explicitAccountLevel {
		return BatchErrorCategoryAccountError, true, false
	}

	if httpStatus == 0 {
		httpStatus = extractBatchErrorHTTPStatus(errMsg)
	}

	structured := extractStructuredUpstreamError(errMsg)
	structCodeLower := strings.ToLower(strings.TrimSpace(structured.code))
	structTypeLower := strings.ToLower(strings.TrimSpace(structured.errType))

	// 0. Unconditional HTML / reverse-proxy / wrong-route guard (never removable,
	// even if the request URL path contains "model", e.g. Cannot POST /models/stream).
	if containsAnySubstring(msgLower,
		"<!doctype",
		"<html",
		"<head>",
		"<body",
		"</html>",
		"cannot post ",
		"cannot get ",
		"cannot put ",
		"cannot delete ",
		"404 page not found",
	) {
		return BatchErrorCategoryAccountError, true, false
	}

	// 1. Account-level authentication / credential / configuration failures (never removable).
	if httpStatus == http.StatusUnauthorized ||
		structCodeLower == "invalid_api_key" ||
		structCodeLower == "authentication_error" ||
		structTypeLower == "authentication_error" ||
		structTypeLower == "unauthenticated" ||
		containsAnySubstring(msgLower,
			"no api key available",
			"no access token available",
			"api key is missing",
			"failed to get access token",
			"failed to get grok access token",
			"failed to get service account access token",
			"failed to get gemini access token",
			"failed to get antigravity access token",
			"failed to build agent identity",
			"failed to resolve account credentials",
			"failed to authenticate vertex",
			"获取 access_token 失败",
			"invalid api key",
			"invalid_api_key",
			"incorrect api key",
			"authentication failed",
			"authentication_error",
			"invalid credential",
			"invalid_grant",
			"unauthorized",
			"unauthenticated",
			"token expired",
			"token is expired",
			"invalid token",
			"bad credentials",
			"invalid base url",
			"unsupported account type",
			"not configured",
			"account not found",
			"host is not allowed",
		) {
		return BatchErrorCategoryAuthError, true, false
	}

	// 2. Account-level quota / billing / rate limit failures (never removable).
	if httpStatus == http.StatusPaymentRequired ||
		httpStatus == http.StatusTooManyRequests ||
		structTypeLower == "rate_limit_error" ||
		structTypeLower == "resource_exhausted" ||
		containsAnySubstring(msgLower,
			"insufficient_quota",
			"insufficient balance",
			"credit balance",
			"payment required",
			"billing",
			"quota exceeded",
			"rate limit",
			"rate_limit",
			"too many requests",
			"resource_exhausted",
			"当前限流中",
		) {
		return BatchErrorCategoryQuotaError, true, false
	}

	// 3. Upstream server errors (never removable).
	if httpStatus >= 500 ||
		containsAnySubstring(msgLower,
			"internal server error",
			"bad gateway",
			"service unavailable",
			"gateway timeout",
			"overloaded",
		) {
		return BatchErrorCategoryUpstreamServerError, false, false
	}

	// 4. Transport / network / truncated or malformed stream errors (never removable).
	if containsAnySubstring(msgLower,
		"request failed:",
		"stream read error",
		"stream ended",
		"ended without valid output",
		"finished without",
		"invalid system one response",
		"ws dial failed",
		"ws handshake failed",
		"connection refused",
		"connection reset",
		"broken pipe",
		"no such host",
		"i/o timeout",
		"tls:",
		"context deadline exceeded",
		"context canceled",
		"unexpected eof",
	) {
		return BatchErrorCategoryTransportError, false, false
	}

	// 5. Strict model-level failure whitelist (HTTP 0 / 400 / 403 / 404 / 422 only).
	statusAllowsModelError := httpStatus == 0 ||
		httpStatus == http.StatusBadRequest ||
		httpStatus == http.StatusForbidden ||
		httpStatus == http.StatusNotFound ||
		httpStatus == http.StatusUnprocessableEntity
	if !statusAllowsModelError {
		return BatchErrorCategoryUnknownError, false, false
	}

	// 5a. Structured non-model parameter gate (R5-1 + R6 P1-1): check ALL
	// collected param/field/parameter values across both nested error and
	// top-level objects. If ANY value points to a non-model request field (e.g.
	// param="model" + field="messages"), unconditionally reject removable_failure.
	for _, rawParam := range structured.params {
		paramLower := strings.ToLower(strings.TrimSpace(rawParam))
		if paramLower == "" {
			continue
		}
		if _, ok := batchAllowedModelParamNames[paramLower]; !ok {
			return BatchErrorCategoryUnknownError, false, false
		}
	}

	// 5b. Explicit structured model error code whitelist.
	if !structured.multiItemArray {
		if _, ok := batchExplicitModelErrorCodes[codeLower]; ok {
			return BatchErrorCategoryModelError, false, true
		}
		if _, ok := batchExplicitModelErrorCodes[structCodeLower]; ok {
			return BatchErrorCategoryModelError, false, true
		}
	}

	// 5c. Fail-closed structured non-model code gate: if the probe or upstream
	// returned a specific business error code (not in the explicit model-code
	// whitelist and not a generic protocol container code), NEVER fall through
	// to text matching (e.g. project_not_found, endpoint_not_found,
	// unsupported_parameter, resource_not_found).
	if codeLower != "" {
		_, isGeneric := batchGenericContainerErrorCodes[codeLower]
		_, isExplicitModel := batchExplicitModelErrorCodes[codeLower]
		if !isGeneric && !isExplicitModel {
			if batchNonModelAccountCodeHintPattern.MatchString(codeLower) {
				return BatchErrorCategoryAccountError, true, false
			}
			return BatchErrorCategoryUnknownError, false, false
		}
	}
	if structCodeLower != "" {
		_, isGeneric := batchGenericContainerErrorCodes[structCodeLower]
		_, isExplicitModel := batchExplicitModelErrorCodes[structCodeLower]
		if !isGeneric && !isExplicitModel {
			if batchNonModelAccountCodeHintPattern.MatchString(structCodeLower) {
				return BatchErrorCategoryAccountError, true, false
			}
			return BatchErrorCategoryUnknownError, false, false
		}
	}

	// Preserve original casing on evalMsgRaw so captured model IDs are matched
	// case-sensitively (R6 P1-2) while English keywords remain case-insensitive.
	evalMsgRaw := strings.TrimSpace(errMsg)
	if structured.multiItemArray {
		// Multi-element error arrays only evaluate the isolated first element's
		// message so later elements cannot bleed into primary classification.
		evalMsgRaw = strings.TrimSpace(structured.message)
	} else if structured.isJSON && strings.TrimSpace(structured.message) != "" {
		evalMsgRaw = strings.TrimSpace(structured.message)
	} else {
		evalMsgRaw = strings.TrimSpace(batchHTTPMessagePrefixPattern.ReplaceAllString(evalMsgRaw, ""))
	}

	// 5d. Non-model subject/parameter/route blocker evaluated BEFORE Anthropic
	// model: prefix and BEFORE any text fallback so messages mentioning project,
	// organization, workspace, endpoint, parameter, route, etc. can never be
	// misclassified as removable model errors.
	if batchNonModelBlockerWordPattern.MatchString(evalMsgRaw) {
		if batchNonModelAccountCodeHintPattern.MatchString(evalMsgRaw) {
			return BatchErrorCategoryAccountError, true, false
		}
		return BatchErrorCategoryUnknownError, false, false
	}

	// R7 P1: multi-element error arrays cannot be unambiguously attributed to
	// the single tested model; keep non-model classification above and
	// unconditionally deny removable_failure.
	if structured.multiItemArray {
		return BatchErrorCategoryUnknownError, false, false
	}

	testedSet := buildTestedModelIDSet(testedModelIDs)

	// 5e. Strict Anthropic 404: {"type":"error","error":{"type":"not_found_error","message":"model: <id>"}}
	// Entire message must strictly equal "model: <id>" where <id> matches the
	// tested/resolved model ID with exact case.
	if httpStatus == http.StatusNotFound && structTypeLower == "not_found_error" {
		if m := batchAnthropicModelPrefixPattern.FindStringSubmatch(evalMsgRaw); len(m) == 2 {
			if matchesTestedModelID(m[1], testedSet) {
				return BatchErrorCategoryModelError, false, true
			}
		}
	}

	// 5f. Model-ID-bound text fallback (R5-1 + R5-3 + R6 P0-1/P1-2): capture
	// full non-whitespace tokens preserving original case without internal-dot
	// backtracking, and require exact case-sensitive match against testedSet.
	for _, pat := range batchModelIDCapturePatterns {
		if m := pat.FindStringSubmatch(evalMsgRaw); len(m) == 2 {
			if matchesTestedModelID(m[1], testedSet) {
				return BatchErrorCategoryModelError, false, true
			}
		}
	}

	// 5g. Standalone minimal model rejection phrase (entire message, no extra nouns).
	minimalPhrase := strings.TrimSpace(strings.TrimRight(strings.ToLower(evalMsgRaw), ".!?;:"))
	if _, ok := batchStandaloneModelErrorPhrases[minimalPhrase]; ok {
		return BatchErrorCategoryModelError, false, true
	}

	return BatchErrorCategoryUnknownError, false, false
}

func containsAnySubstring(haystack string, needles ...string) bool {
	for _, needle := range needles {
		if needle != "" && strings.Contains(haystack, needle) {
			return true
		}
	}
	return false
}

type accountTestReadOnlyContextKey struct{}
type accountTestBatchContextKey struct{}
type batchPrewarmedTokenContextKey struct{}

type batchPrewarmedToken struct {
	accountID int64
	token     string
}

// withAccountTestReadOnly marks a test context as read-only diagnostic mode so
// platform probes skip mutating account status, rate limits, temp-unschedulable
// state, Agent Identity task registration, or extra snapshots.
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

func withAccountTestBatch(ctx context.Context) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, accountTestBatchContextKey{}, true)
}

func isAccountTestBatch(ctx context.Context) bool {
	if ctx == nil {
		return false
	}
	isBatch, _ := ctx.Value(accountTestBatchContextKey{}).(bool)
	return isBatch
}

func withBatchPrewarmedToken(ctx context.Context, accountID int64, token string) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	trimmed := strings.TrimSpace(token)
	if accountID <= 0 || trimmed == "" {
		return ctx
	}
	return context.WithValue(ctx, batchPrewarmedTokenContextKey{}, batchPrewarmedToken{
		accountID: accountID,
		token:     trimmed,
	})
}

func batchPrewarmedTokenFromContext(ctx context.Context, accountID int64) (string, bool) {
	if ctx == nil || accountID <= 0 {
		return "", false
	}
	entry, ok := ctx.Value(batchPrewarmedTokenContextKey{}).(batchPrewarmedToken)
	if !ok || entry.accountID != accountID || strings.TrimSpace(entry.token) == "" {
		return "", false
	}
	return entry.token, true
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
		if !event.SkipTTFT && event.Text != "" && !st.hasFirstToken {
			st.hasFirstToken = true
			st.firstTokenAt = now
		}
	case "image", "audio", "video":
		if !event.SkipTTFT && !st.hasFirstToken {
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

func (st *accountTestRunState) metrics() (ttftMs *int64, latencyMs int64, hasFirstToken bool) {
	if st == nil {
		return nil, 0, false
	}
	now := time.Now()
	st.mu.Lock()
	defer st.mu.Unlock()
	latencyMs = now.Sub(st.startedAt).Milliseconds()
	if latencyMs < 0 {
		latencyMs = 0
	}
	if st.hasFirstToken {
		ttft := st.firstTokenAt.Sub(st.startedAt).Milliseconds()
		if ttft < 0 {
			ttft = 0
		}
		ttftMs = &ttft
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
	Type             string `json:"type"`
	ModelID          string `json:"model_id"`
	ResolvedModel    string `json:"resolved_model,omitempty"`
	Index            int    `json:"index"`
	Status           string `json:"status"`
	Success          bool   `json:"success"`
	Error            string `json:"error,omitempty"`
	ErrorCode        string `json:"error_code,omitempty"`
	ErrorCategory    string `json:"error_category,omitempty"`
	AccountLevel     bool   `json:"account_level,omitempty"`
	RemovableFailure bool   `json:"removable_failure,omitempty"`
	TextPreview      string `json:"text_preview,omitempty"`
	TTFTMs           *int64 `json:"ttft_ms,omitempty"`
	LatencyMs        int64  `json:"latency_ms"`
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

	if account != nil && account.IsTypeSafe() {
		resolved, ok := resolveTypeSafeBatchTestModel(account, modelID)
		if !ok {
			job.skipCode = "unsupported_model"
			if len(account.GetModelMapping()) > 0 {
				job.skipReason = fmt.Sprintf("Model %q is not configured in this TypeSafe account's model_mapping", modelID)
			} else if len(account.GetConfiguredAllowedModels()) > 0 {
				job.skipReason = fmt.Sprintf("Model %q is not in this TypeSafe account's allowed_models", modelID)
			} else {
				job.skipReason = fmt.Sprintf("Model %q is not supported by this TypeSafe account (default supported model is %s)", modelID, typesafe.JevLatestModel)
			}
			return job
		}
		if resolved != "" && resolved != modelID {
			job.resolvedModel = resolved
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

func resolveEffectiveBatchConcurrency(account *Account, requested int, runnable []batchModelJob, mutateAccountState bool) int {
	if len(runnable) == 0 {
		return 1
	}
	if mutateAccountState {
		// Never run concurrent probes when caller explicitly requested state mutation.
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
// concurrent batch workers never share Credentials/Extra maps, nested slices,
// Proxy pointers, or probe-irrelevant relation pointers.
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
		proxyCopy.ExpiresAt = batchCloneTimePtr(src.Proxy.ExpiresAt)
		proxyCopy.BackupProxyID = batchCloneInt64Ptr(src.Proxy.BackupProxyID)
		cp.Proxy = &proxyCopy
	}
	if src.GroupIDs != nil {
		cp.GroupIDs = append([]int64(nil), src.GroupIDs...)
	}
	// Clear probe-irrelevant relation slices so workers never share mutable *Group pointers.
	cp.AccountGroups = nil
	cp.Groups = nil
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
	case map[string]int:
		cp := make(map[string]int, len(typed))
		for k, val := range typed {
			cp[k] = val
		}
		return cp
	case map[string]int64:
		cp := make(map[string]int64, len(typed))
		for k, val := range typed {
			cp[k] = val
		}
		return cp
	case map[string]float64:
		cp := make(map[string]float64, len(typed))
		for k, val := range typed {
			cp[k] = val
		}
		return cp
	case map[string]bool:
		cp := make(map[string]bool, len(typed))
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
	case []map[string]any:
		cp := make([]map[string]any, len(typed))
		for i, item := range typed {
			cp[i] = deepCopyAnyMap(item)
		}
		return cp
	case []map[string]string:
		cp := make([]map[string]string, len(typed))
		for i, item := range typed {
			if item == nil {
				continue
			}
			m := make(map[string]string, len(item))
			for k, val := range item {
				m[k] = val
			}
			cp[i] = m
		}
		return cp
	case []string:
		return append([]string(nil), typed...)
	case []int:
		return append([]int(nil), typed...)
	case []int64:
		return append([]int64(nil), typed...)
	case []float64:
		return append([]float64(nil), typed...)
	case []byte:
		return append([]byte(nil), typed...)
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
// once before spawning concurrent workers so:
//   - concurrent workers reuse the prewarmed token instead of duplicating refreshes
//     (e.g. Grok LockHeld races or repeated Vertex JWT exchanges);
//   - account-level credential failures short-circuit the batch instead of fanning
//     out N redundant refresh attempts;
//   - Gemini OAuth read-only auto-detected project_id/tier_id is kept in memory on
//     the returned snapshot without persisting to DB.
func (s *AccountTestService) prewarmBatchAccountCredentials(
	ctx context.Context,
	account *Account,
	readOnly bool,
) (warmedAccount *Account, prewarmedToken string, prewarmErr error) {
	warmedAccount = account
	if s == nil || account == nil || account.IsSyntheticUITest() {
		return account, "", nil
	}

	defer func() {
		if r := recover(); r != nil {
			warmedAccount = account
			prewarmedToken = ""
			prewarmErr = fmt.Errorf("credential prewarm panic: %v", r)
		}
	}()

	prewarmCtx, cancel := context.WithTimeout(ctx, batchTestPrewarmTimeout)
	defer cancel()
	if readOnly {
		prewarmCtx = withAccountTestReadOnly(prewarmCtx)
	}

	probeAccount := cloneAccountForBatchTest(account)
	refreshedOAuth := false

	switch {
	case probeAccount.Platform == PlatformGrok && probeAccount.Type == AccountTypeOAuth && s.grokTokenProvider != nil:
		token, err := s.grokTokenProvider.GetAccessTokenForManualTest(prewarmCtx, probeAccount)
		if err != nil {
			return account, "", fmt.Errorf("failed to get grok access token: %w", err)
		}
		prewarmedToken = token
		refreshedOAuth = true

	case probeAccount.IsGemini() && (probeAccount.Type == AccountTypeOAuth || probeAccount.Type == AccountTypeServiceAccount) && s.geminiTokenProvider != nil:
		token, err := s.geminiTokenProvider.GetAccessToken(prewarmCtx, probeAccount)
		if err != nil {
			return account, "", fmt.Errorf("failed to get gemini access token: %w", err)
		}
		prewarmedToken = token
		refreshedOAuth = probeAccount.Type == AccountTypeOAuth

	case probeAccount.Platform == PlatformAntigravity && probeAccount.Type == AccountTypeOAuth && s.antigravityGatewayService != nil:
		if tp := s.antigravityGatewayService.GetTokenProvider(); tp != nil {
			token, err := tp.GetAccessToken(prewarmCtx, probeAccount)
			if err != nil {
				return account, "", fmt.Errorf("failed to get antigravity access token: %w", err)
			}
			prewarmedToken = token
			refreshedOAuth = true
		}

	case probeAccount.Platform == PlatformAnthropic && probeAccount.Type == AccountTypeServiceAccount && s.claudeTokenProvider != nil:
		token, err := s.claudeTokenProvider.GetAccessToken(prewarmCtx, probeAccount)
		if err != nil {
			return account, "", fmt.Errorf("failed to get service account access token: %w", err)
		}
		prewarmedToken = token

	case probeAccount.IsOpenAI() && probeAccount.IsOAuth():
		credAccount := probeAccount
		if probeAccount.IsCredentialShadow() && s.accountRepo != nil {
			resolved, err := resolveCredentialAccount(prewarmCtx, s.accountRepo, probeAccount)
			if err != nil {
				return account, "", err
			}
			credAccount = resolved
		}
		if credAccount != nil && credAccount.IsOpenAIAgentIdentity() {
			if err := ensureAgentIdentityTaskForAccount(prewarmCtx, s.accountRepo, s.agentIdentityWS, &s.agentIdentityTaskMu, credAccount, ""); err != nil {
				return account, "", err
			}
		}
	}

	if refreshedOAuth && s.accountRepo != nil {
		if latest, err := s.accountRepo.GetByID(prewarmCtx, account.ID); err == nil && latest != nil {
			warmedAccount = cloneAccountForBatchTest(latest)
		}
	} else {
		warmedAccount = cloneAccountForBatchTest(account)
	}

	// Preserve read-only in-memory Gemini project_id / tier_id discovery on the
	// batch base snapshot when DB persistence was skipped in read-only mode.
	if probeAccount.IsGemini() && probeAccount.Type == AccountTypeOAuth {
		detectedProjectID := strings.TrimSpace(probeAccount.GetCredential("project_id"))
		if detectedProjectID != "" && strings.TrimSpace(warmedAccount.GetCredential("project_id")) == "" {
			if warmedAccount.Credentials == nil {
				warmedAccount.Credentials = make(map[string]any)
			}
			warmedAccount.Credentials["project_id"] = detectedProjectID
			if tierID := strings.TrimSpace(probeAccount.GetCredential("tier_id")); tierID != "" {
				warmedAccount.Credentials["tier_id"] = tierID
			}
		}
	}

	return warmedAccount, prewarmedToken, nil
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

	effectiveConcurrency := resolveEffectiveBatchConcurrency(account, input.Concurrency, runnable, input.MutateAccountState)
	batchStartedAt := time.Now()
	readOnly := !input.MutateAccountState

	batchCtx, batchCancel := context.WithCancel(reqCtx)
	defer batchCancel()

	// Commit SSE headers and emit batch_start synchronously before spawning
	// workers so an immediate write or FlushError failure cancels batchCtx
	// deterministically before any prewarm or model probe starts.
	initWriteFailed := false
	c.Writer.Header().Set("Content-Type", "text/event-stream")
	c.Writer.Header().Set("Cache-Control", "no-cache")
	c.Writer.Header().Set("Connection", "keep-alive")
	c.Writer.Header().Set("X-Accel-Buffering", "no")
	c.Writer.WriteHeaderNow()
	if initFlushErr := flushResponseWriter(c.Writer); initFlushErr != nil {
		initWriteFailed = true
		batchCancel()
	} else if startPayload, marshalErr := json.Marshal(batchStartSSEEvent{
		Type:        "batch_start",
		Total:       len(models),
		Concurrency: effectiveConcurrency,
		Models:      models,
	}); marshalErr == nil {
		if _, writeErr := fmt.Fprintf(c.Writer, "data: %s\n\n", startPayload); writeErr != nil {
			initWriteFailed = true
			batchCancel()
		} else if flushErr := flushResponseWriter(c.Writer); flushErr != nil {
			initWriteFailed = true
			batchCancel()
		}
	}

	keepaliveInterval := s.batchKeepaliveInterval
	if keepaliveInterval <= 0 {
		keepaliveInterval = DefaultBatchKeepaliveInterval
	}

	flushWriter := func() error {
		c.Writer.WriteHeaderNow()
		return flushResponseWriter(c.Writer)
	}

	// Single writer goroutine owns c.Writer exclusively and emits keepalive comments.
	// Any write/flush error or panic cancels batchCtx immediately so in-flight and
	// queued worker probes stop without executing remaining models. Normal completion
	// closes eventCh and waits for writerWg to flush every queued event (including
	// batch_complete) BEFORE calling batchCancel(), preventing GOMAXPROCS=1 races.
	eventCh := make(chan any, max(32, len(models)*4))
	writerDone := make(chan struct{})
	var writerWg sync.WaitGroup
	if initWriteFailed {
		close(writerDone)
	} else {
		writerWg.Add(1)
		go func() {
			defer writerWg.Done()
			defer close(writerDone)
			defer func() {
				if r := recover(); r != nil {
					log.Printf("batch SSE writer recovered from panic: %v", r)
					batchCancel()
					for range eventCh {
					}
				}
			}()

			ticker := time.NewTicker(keepaliveInterval)
			defer ticker.Stop()

			abortWriter := func() {
				batchCancel()
				for range eventCh {
				}
			}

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
						abortWriter()
						return
					}
					if flushErr := flushWriter(); flushErr != nil {
						abortWriter()
						return
					}
				case <-ticker.C:
					if _, writeErr := fmt.Fprint(c.Writer, ": keepalive\n\n"); writeErr != nil {
						abortWriter()
						return
					}
					if flushErr := flushWriter(); flushErr != nil {
						abortWriter()
						return
					}
				}
			}
		}()
	}

	var workersWg sync.WaitGroup
	var cleanupOnce sync.Once
	finishStream := func(cancelWorkersFirst bool) {
		cleanupOnce.Do(func() {
			if cancelWorkersFirst {
				batchCancel()
			}
			workersWg.Wait()
			close(eventCh)
			writerWg.Wait()
			batchCancel()
		})
	}
	// Abnormal exits (panic / early return) cancel workers first, then drain writer.
	defer finishStream(true)

	emitEvent := func(ev any) {
		select {
		case eventCh <- ev:
		case <-writerDone:
		}
	}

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
			LatencyMs:     0,
		})
	}

	if len(runnable) > 0 {
		prewarmStartedAt := time.Now()
		var prewarmedToken string
		var prewarmErr error
		if batchCtx.Err() == nil {
			account, prewarmedToken, prewarmErr = s.prewarmBatchAccountCredentials(batchCtx, account, readOnly)
		}
		prewarmDurationMs := time.Since(prewarmStartedAt).Milliseconds()
		if prewarmDurationMs < 0 {
			prewarmDurationMs = 0
		}

		if prewarmErr != nil {
			if batchCtx.Err() != nil {
				for _, job := range runnable {
					summary.Canceled++
					emitEvent(batchModelCompleteSSEEvent{
						Type:             "model_complete",
						ModelID:          job.modelID,
						ResolvedModel:    job.resolvedModel,
						Index:            job.index,
						Status:           BatchModelStatusCanceled,
						Success:          false,
						Error:            "Test canceled",
						ErrorCode:        "canceled",
						ErrorCategory:    BatchErrorCategoryCanceled,
						RemovableFailure: false,
						LatencyMs:        prewarmDurationMs,
					})
				}
			} else {
				errCode := "account_credential_error"
				if errors.Is(prewarmErr, errAgentIdentityReadOnlyTaskUnavailable) {
					errCode = "agent_identity_task_missing"
				}
				errMsg := truncateString(logredact.RedactText(prewarmErr.Error(), "api_key", "authorization"), 2048)
				for _, job := range runnable {
					summary.Failed++
					emitEvent(batchModelCompleteSSEEvent{
						Type:             "model_complete",
						ModelID:          job.modelID,
						ResolvedModel:    job.resolvedModel,
						Index:            job.index,
						Status:           BatchModelStatusError,
						Success:          false,
						Error:            errMsg,
						ErrorCode:        errCode,
						ErrorCategory:    BatchErrorCategoryAuthError,
						AccountLevel:     true,
						RemovableFailure: false,
						LatencyMs:        prewarmDurationMs,
					})
				}
			}
		} else {
			workerBaseCtx := withAccountTestBatch(batchCtx)
			if prewarmedToken != "" {
				workerBaseCtx = withBatchPrewarmedToken(workerBaseCtx, account.ID, prewarmedToken)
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
			for w := 0; w < effectiveConcurrency; w++ {
				workersWg.Add(1)
				go func() {
					defer workersWg.Done()
					for job := range jobCh {
						if batchCtx.Err() != nil {
							countsMu.Lock()
							summary.Canceled++
							countsMu.Unlock()
							emitEvent(batchModelCompleteSSEEvent{
								Type:             "model_complete",
								ModelID:          job.modelID,
								ResolvedModel:    job.resolvedModel,
								Index:            job.index,
								Status:           BatchModelStatusCanceled,
								Success:          false,
								Error:            "Test canceled",
								ErrorCode:        "canceled",
								ErrorCategory:    BatchErrorCategoryCanceled,
								RemovableFailure: false,
								LatencyMs:        0,
							})
							continue
						}

						emitEvent(batchModelStartSSEEvent{
							Type:          "model_start",
							ModelID:       job.modelID,
							ResolvedModel: job.resolvedModel,
							Index:         job.index,
						})

						resultEvent := s.runSingleBatchModelTestSafe(
							workerBaseCtx,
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

	// Normal completion: close eventCh and wait for writerWg to flush every
	// queued event (including batch_complete) BEFORE canceling batchCtx.
	finishStream(false)

	return summary, nil
}

func (s *AccountTestService) runSingleBatchModelTestSafe(
	batchCtx context.Context,
	accountSnapshot *Account,
	job batchModelJob,
	prompt string,
	mode string,
	perModelTimeout time.Duration,
	readOnly bool,
) (result batchModelCompleteSSEEvent) {
	startedAt := time.Now()
	defer func() {
		if r := recover(); r != nil {
			latency := time.Since(startedAt).Milliseconds()
			if latency < 0 {
				latency = 0
			}
			result = batchModelCompleteSSEEvent{
				Type:             "model_complete",
				ModelID:          job.modelID,
				ResolvedModel:    job.resolvedModel,
				Index:            job.index,
				Status:           BatchModelStatusError,
				Success:          false,
				Error:            truncateString(fmt.Sprintf("Internal error during model test: %v", r), 2048),
				ErrorCode:        "internal_panic",
				ErrorCategory:    BatchErrorCategoryAccountError,
				AccountLevel:     true,
				RemovableFailure: false,
				LatencyMs:        latency,
			}
		}
	}()
	return s.runSingleBatchModelTest(batchCtx, accountSnapshot, job, prompt, mode, perModelTimeout, readOnly)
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
	modelCtx = withAccountTestBatch(modelCtx)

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
		lastErrorCode   string
		lastHTTPStatus  int
		accountLevel    bool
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
				_, _ = textBuilder.WriteString(ev.Text)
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
				if ev.Code != "" {
					lastErrorCode = ev.Code
				}
				if ev.HTTPStatus > 0 {
					lastHTTPStatus = ev.HTTPStatus
				}
				if ev.AccountLevel {
					accountLevel = true
				}
			}
		case "error":
			if ev.Error != "" {
				lastError = ev.Error
			}
			if ev.Code != "" {
				lastErrorCode = ev.Code
			}
			if ev.HTTPStatus > 0 {
				lastHTTPStatus = ev.HTTPStatus
			}
			if ev.AccountLevel {
				accountLevel = true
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
	errCode := lastErrorCode
	httpStatus := lastHTTPStatus
	isAccountLevel := accountLevel
	isSuccess := succeeded && testErr == nil && errText == ""
	captureMu.Unlock()

	if finalResolved == job.modelID {
		finalResolved = ""
	}

	if batchCtx.Err() != nil && !isSuccess {
		return batchModelCompleteSSEEvent{
			Type:             "model_complete",
			ModelID:          job.modelID,
			ResolvedModel:    finalResolved,
			Index:            job.index,
			Status:           BatchModelStatusCanceled,
			Success:          false,
			Error:            "Test canceled",
			ErrorCode:        "canceled",
			ErrorCategory:    BatchErrorCategoryCanceled,
			RemovableFailure: false,
			TTFTMs:           ttftMs,
			LatencyMs:        latencyMs,
		}
	}

	if !isSuccess && errors.Is(modelCtx.Err(), context.DeadlineExceeded) {
		return batchModelCompleteSSEEvent{
			Type:             "model_complete",
			ModelID:          job.modelID,
			ResolvedModel:    finalResolved,
			Index:            job.index,
			Status:           BatchModelStatusError,
			Success:          false,
			Error:            fmt.Sprintf("Model test timed out after %ds", int(perModelTimeout.Seconds())),
			ErrorCode:        "timeout",
			ErrorCategory:    BatchErrorCategoryTimeout,
			RemovableFailure: false,
			TTFTMs:           ttftMs,
			LatencyMs:        latencyMs,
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
	errCategory, classifiedAccountLevel, removableFailure := classifyBatchTestError(httpStatus, errCode, isAccountLevel, errText, job.modelID, finalResolved)
	errText = logredact.RedactText(errText, "api_key", "authorization")
	errText = truncateString(errText, 2048)

	return batchModelCompleteSSEEvent{
		Type:             "model_complete",
		ModelID:          job.modelID,
		ResolvedModel:    finalResolved,
		Index:            job.index,
		Status:           BatchModelStatusError,
		Success:          false,
		Error:            errText,
		ErrorCode:        errCode,
		ErrorCategory:    errCategory,
		AccountLevel:     classifiedAccountLevel,
		RemovableFailure: removableFailure,
		TTFTMs:           ttftMs,
		LatencyMs:        latencyMs,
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
