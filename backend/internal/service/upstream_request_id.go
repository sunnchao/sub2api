package service

import (
	"net/http"
	"strings"
	"unicode/utf8"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"golang.org/x/net/http/httpguts"
)

// AccountExtraUpstreamRequestIDHeader 是账户 extra 中的键，值为直接上游声明请求标识的响应头名。
// 显式指定时仅读取该头；留空时按常见中转上游与平台官方响应头自动识别。
const AccountExtraUpstreamRequestIDHeader = "upstream_request_id_header"

const (
	maxUpstreamRequestIDHeaderNameLen = 64
	// maxUsageUpstreamRequestIDLen 与 usage_logs.upstream_request_id VARCHAR(128) 对齐。
	maxUsageUpstreamRequestIDLen = 128
)

var defaultRelayUpstreamRequestIDHeaders = []string{
	"X-Client-Request-ID",
	"X-Oneapi-Request-Id",
}

// UpstreamRequestIDHeaderName 返回账户指定的上游请求标识头名，未指定时为空串。
func UpstreamRequestIDHeaderName(account *Account) string {
	if account == nil {
		return ""
	}
	return strings.TrimSpace(account.GetExtraString(AccountExtraUpstreamRequestIDHeader))
}

func accountMayUseRelayUpstream(account *Account) bool {
	if account == nil {
		return false
	}
	switch account.Type {
	case AccountTypeAPIKey, AccountTypeUpstream:
		return true
	}
	if account.IsCustomBaseURLEnabled() && strings.TrimSpace(account.GetCustomBaseURL()) != "" {
		return true
	}
	return strings.TrimSpace(account.GetCredential("base_url")) != ""
}

func defaultUpstreamRequestIDHeaders(account *Account) []string {
	if account == nil {
		return nil
	}
	headers := make([]string, 0, 5)
	if accountMayUseRelayUpstream(account) {
		headers = append(headers, defaultRelayUpstreamRequestIDHeaders...)
	}
	if account.Type == AccountTypeBedrock {
		headers = append(headers, "x-amzn-requestid")
	}
	switch strings.ToLower(strings.TrimSpace(account.Platform)) {
	case PlatformOpenAI:
		headers = append(headers, "x-request-id")
	case PlatformAnthropic:
		headers = append(headers, "request-id", "x-request-id")
	case PlatformGemini, PlatformAntigravity:
		headers = append(headers, "x-goog-request-id", "x-request-id")
	case PlatformGrok:
		headers = append(headers, "xai-request-id", "x-request-id")
	default:
		headers = append(headers, "x-request-id", "request-id")
	}
	return headers
}

// UpstreamRequestIDFromHeaders 从直接上游的响应头解析请求标识。
// 账户显式指定头名时仅读该头；未指定时按默认识别链依次尝试（可能走中转的账号优先匹配
// X-Client-Request-ID / X-Oneapi-Request-Id，再按平台官方响应头及通用头兜底）。
func UpstreamRequestIDFromHeaders(account *Account, h http.Header) string {
	if account == nil || len(h) == 0 {
		return ""
	}
	if name := UpstreamRequestIDHeaderName(account); name != "" {
		return strings.TrimSpace(h.Get(name))
	}
	for _, candidate := range defaultUpstreamRequestIDHeaders(account) {
		if id := strings.TrimSpace(h.Get(candidate)); id != "" {
			return id
		}
	}
	return ""
}

// usageUpstreamRequestIDPtr 生成落库到 usage_logs.upstream_request_id 的值。
// WS 轮次没有 HTTP 响应头，保持 nil；超长时截断到列宽而不是让整条用量行失败。
func usageUpstreamRequestIDPtr(account *Account, h http.Header, wsMode bool) *string {
	if wsMode {
		return nil
	}
	id := UpstreamRequestIDFromHeaders(account, h)
	if id == "" {
		return nil
	}
	if len(id) > maxUsageUpstreamRequestIDLen {
		id = id[:maxUsageUpstreamRequestIDLen]
		for len(id) > 0 && !utf8.ValidString(id) {
			id = id[:len(id)-1]
		}
	}
	if id == "" {
		return nil
	}
	return &id
}

// ValidateUpstreamRequestIDHeaderExtra 校验并规范化 extra 中的上游请求标识头名：
// 必须是合法的 HTTP 头字段名且不超过 64 字节；空白值视为未指定并从 extra 中移除。
func ValidateUpstreamRequestIDHeaderExtra(extra map[string]any) error {
	if extra == nil {
		return nil
	}
	raw, ok := extra[AccountExtraUpstreamRequestIDHeader]
	if !ok || raw == nil {
		return nil
	}
	name, ok := raw.(string)
	if !ok {
		return infraerrors.BadRequest("INVALID_UPSTREAM_REQUEST_ID_HEADER",
			"upstream_request_id_header must be a string")
	}
	name = strings.TrimSpace(name)
	if name == "" {
		delete(extra, AccountExtraUpstreamRequestIDHeader)
		return nil
	}
	if len(name) > maxUpstreamRequestIDHeaderNameLen || !httpguts.ValidHeaderFieldName(name) {
		return infraerrors.BadRequest("INVALID_UPSTREAM_REQUEST_ID_HEADER",
			"upstream_request_id_header must be a valid HTTP header name of at most 64 bytes")
	}
	extra[AccountExtraUpstreamRequestIDHeader] = name
	return nil
}
