package service

import (
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestUpstreamRequestIDFromHeaders_AutoDetectsPlatformOfficialHeaders(t *testing.T) {
	allHeaders := http.Header{}
	allHeaders.Set("X-Client-Request-ID", "sub2api-client")
	allHeaders.Set("X-Oneapi-Request-Id", "oneapi-1")
	allHeaders.Set("X-Request-ID", "openai-req-1")
	allHeaders.Set("Request-Id", "anthropic-req-1")
	allHeaders.Set("x-goog-request-id", "goog-req-1")
	allHeaders.Set("xai-request-id", "xai-req-1")
	allHeaders.Set("x-amzn-requestid", "bedrock-req-1")

	require.Equal(t, "", UpstreamRequestIDFromHeaders(nil, allHeaders))
	require.Equal(t, "", UpstreamRequestIDFromHeaders(&Account{Platform: PlatformOpenAI, Type: AccountTypeOAuth}, nil))

	// Direct official accounts ignore relay headers and read their platform header.
	cases := []struct {
		name    string
		account *Account
		want    string
	}{
		{
			name:    "openai oauth direct",
			account: &Account{Platform: PlatformOpenAI, Type: AccountTypeOAuth},
			want:    "openai-req-1",
		},
		{
			name:    "anthropic oauth direct",
			account: &Account{Platform: PlatformAnthropic, Type: AccountTypeOAuth},
			want:    "anthropic-req-1",
		},
		{
			name:    "anthropic bedrock direct",
			account: &Account{Platform: PlatformAnthropic, Type: AccountTypeBedrock},
			want:    "bedrock-req-1",
		},
		{
			name:    "gemini service account direct",
			account: &Account{Platform: PlatformGemini, Type: AccountTypeServiceAccount},
			want:    "goog-req-1",
		},
		{
			name:    "antigravity oauth direct",
			account: &Account{Platform: PlatformAntigravity, Type: AccountTypeOAuth},
			want:    "goog-req-1",
		},
		{
			name:    "grok oauth direct",
			account: &Account{Platform: PlatformGrok, Type: AccountTypeOAuth},
			want:    "xai-req-1",
		},
		{
			name:    "blank header config falls back to auto detect",
			account: &Account{Platform: PlatformOpenAI, Type: AccountTypeOAuth, Extra: map[string]any{AccountExtraUpstreamRequestIDHeader: "   "}},
			want:    "openai-req-1",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, UpstreamRequestIDFromHeaders(tc.account, allHeaders))
		})
	}
}

func TestUpstreamRequestIDFromHeaders_AutoDetectsRelayHeadersFirst(t *testing.T) {
	relayAccounts := []struct {
		name    string
		account *Account
	}{
		{
			name:    "openai apikey",
			account: &Account{Platform: PlatformOpenAI, Type: AccountTypeAPIKey},
		},
		{
			name:    "anthropic apikey",
			account: &Account{Platform: PlatformAnthropic, Type: AccountTypeAPIKey},
		},
		{
			name:    "antigravity upstream",
			account: &Account{Platform: PlatformAntigravity, Type: AccountTypeUpstream},
		},
		{
			name: "anthropic oauth custom base url",
			account: &Account{
				Platform: PlatformAnthropic,
				Type:     AccountTypeOAuth,
				Extra: map[string]any{
					"custom_base_url_enabled": true,
					"custom_base_url":         "https://relay.example.com",
				},
			},
		},
		{
			name: "grok oauth custom base url",
			account: &Account{
				Platform:    PlatformGrok,
				Type:        AccountTypeOAuth,
				Credentials: map[string]any{"base_url": "https://relay.example.com/v1"},
			},
		},
	}

	for _, tc := range relayAccounts {
		t.Run(tc.name+" prefers sub2api X-Client-Request-ID", func(t *testing.T) {
			h := http.Header{}
			h.Set("X-Client-Request-ID", " sub2api-client-1 ")
			h.Set("X-Oneapi-Request-Id", "oneapi-1")
			h.Set("X-Request-ID", "openai-req-1")
			h.Set("Request-Id", "anthropic-req-1")
			h.Set("x-goog-request-id", "goog-req-1")
			h.Set("xai-request-id", "xai-req-1")
			require.Equal(t, "sub2api-client-1", UpstreamRequestIDFromHeaders(tc.account, h))
		})

		t.Run(tc.name+" prefers new-api X-Oneapi-Request-Id over official headers", func(t *testing.T) {
			h := http.Header{}
			h.Set("X-Oneapi-Request-Id", " oneapi-2 ")
			h.Set("X-Request-ID", "openai-req-1")
			h.Set("Request-Id", "anthropic-req-1")
			h.Set("x-goog-request-id", "goog-req-1")
			h.Set("xai-request-id", "xai-req-1")
			require.Equal(t, "oneapi-2", UpstreamRequestIDFromHeaders(tc.account, h))
		})
	}

	// API Key pointing to official endpoints without relay headers falls back to official headers.
	t.Run("apikey hitting official endpoints falls back to platform header", func(t *testing.T) {
		h := http.Header{}
		h.Set("X-Request-ID", "openai-official")
		require.Equal(t, "openai-official", UpstreamRequestIDFromHeaders(&Account{Platform: PlatformOpenAI, Type: AccountTypeAPIKey}, h))

		hAnthropic := http.Header{}
		hAnthropic.Set("Request-Id", "anthropic-official")
		require.Equal(t, "anthropic-official", UpstreamRequestIDFromHeaders(&Account{Platform: PlatformAnthropic, Type: AccountTypeAPIKey}, hAnthropic))

		hGemini := http.Header{}
		hGemini.Set("x-goog-request-id", "gemini-official")
		require.Equal(t, "gemini-official", UpstreamRequestIDFromHeaders(&Account{Platform: PlatformGemini, Type: AccountTypeAPIKey}, hGemini))

		hGrok := http.Header{}
		hGrok.Set("xai-request-id", "grok-official")
		require.Equal(t, "grok-official", UpstreamRequestIDFromHeaders(&Account{Platform: PlatformGrok, Type: AccountTypeAPIKey}, hGrok))

		hOther := http.Header{}
		hOther.Set("X-Request-ID", "deepseek-req")
		require.Equal(t, "deepseek-req", UpstreamRequestIDFromHeaders(&Account{Platform: PlatformDeepseek, Type: AccountTypeAPIKey}, hOther))
	})
}

func TestUpstreamRequestIDFromHeaders_ReadsOnlyConfiguredHeader(t *testing.T) {
	account := &Account{
		Platform: PlatformOpenAI,
		Type:     AccountTypeAPIKey,
		Extra:    map[string]any{AccountExtraUpstreamRequestIDHeader: " x-oneapi-request-id "},
	}
	h := http.Header{}
	h.Set("X-Client-Request-ID", "sub2api-should-not-match")
	h.Set("X-Request-ID", "passthrough-from-real-upstream")
	require.Equal(t, "", UpstreamRequestIDFromHeaders(account, h))

	h.Set("X-Oneapi-Request-Id", " oneapi-2 ")
	require.Equal(t, "oneapi-2", UpstreamRequestIDFromHeaders(account, h))
	require.Equal(t, "", UpstreamRequestIDFromHeaders(account, nil))

	official := &Account{Platform: PlatformAnthropic, Extra: map[string]any{AccountExtraUpstreamRequestIDHeader: "request-id"}}
	only := http.Header{}
	only.Set("Request-Id", "req_official")
	require.Equal(t, "req_official", UpstreamRequestIDFromHeaders(official, only))
}

func TestUsageUpstreamRequestIDPtr(t *testing.T) {
	account := &Account{Platform: PlatformOpenAI, Type: AccountTypeOAuth}
	h := http.Header{}
	h.Set("X-Request-ID", strings.Repeat("a", 200))
	require.Nil(t, usageUpstreamRequestIDPtr(account, h, true))
	require.Nil(t, usageUpstreamRequestIDPtr(account, http.Header{}, false))
	require.Nil(t, usageUpstreamRequestIDPtr(nil, h, false))
	require.Nil(t, usageUpstreamRequestIDPtr(account, http.Header{"X-Unrelated": {"v"}}, false))

	got := usageUpstreamRequestIDPtr(account, h, false)
	require.NotNil(t, got)
	require.Len(t, *got, maxUsageUpstreamRequestIDLen)

	// UTF-8 safe truncation
	utf8Headers := http.Header{}
	utf8Headers.Set("X-Request-ID", strings.Repeat("中", 60))
	truncated := usageUpstreamRequestIDPtr(account, utf8Headers, false)
	require.NotNil(t, truncated)
	require.LessOrEqual(t, len(*truncated), maxUsageUpstreamRequestIDLen)
}

func TestValidateUpstreamRequestIDHeaderExtra(t *testing.T) {
	require.NoError(t, ValidateUpstreamRequestIDHeaderExtra(nil))
	require.NoError(t, ValidateUpstreamRequestIDHeaderExtra(map[string]any{}))

	blank := map[string]any{AccountExtraUpstreamRequestIDHeader: "   "}
	require.NoError(t, ValidateUpstreamRequestIDHeaderExtra(blank))
	_, present := blank[AccountExtraUpstreamRequestIDHeader]
	require.False(t, present, "blank header name must be removed")

	valid := map[string]any{AccountExtraUpstreamRequestIDHeader: " X-Oneapi-Request-Id "}
	require.NoError(t, ValidateUpstreamRequestIDHeaderExtra(valid))
	require.Equal(t, "X-Oneapi-Request-Id", valid[AccountExtraUpstreamRequestIDHeader])

	require.Error(t, ValidateUpstreamRequestIDHeaderExtra(map[string]any{AccountExtraUpstreamRequestIDHeader: 1}))
	require.Error(t, ValidateUpstreamRequestIDHeaderExtra(map[string]any{AccountExtraUpstreamRequestIDHeader: "X Request Id"}))
	require.Error(t, ValidateUpstreamRequestIDHeaderExtra(map[string]any{AccountExtraUpstreamRequestIDHeader: "X-Request-Id:"}))
	require.Error(t, ValidateUpstreamRequestIDHeaderExtra(map[string]any{AccountExtraUpstreamRequestIDHeader: strings.Repeat("x", 65)}))
}
