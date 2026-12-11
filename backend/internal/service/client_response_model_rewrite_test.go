//go:build unit

package service

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestClientResponseModelHelpers_SafetyAndPrecedence(t *testing.T) {
	ctx := context.Background()
	require.Equal(t, "", clientResponseTargetModel(ctx, "model-a", "model-a"))
	require.Equal(t, "model-a", clientResponseTargetModel(ctx, "model-a", "model-b"))

	chCtx := WithChannelOriginalModel(ctx, "channel-a", "channel-b")
	require.Equal(t, "channel-a", clientResponseTargetModel(chCtx, "channel-b", "channel-b"))
	require.Equal(t, "channel-a", clientResponseTargetModel(chCtx, "channel-b", "account-c"))
	// Earliest channel original model wins if called again.
	chCtx2 := WithChannelOriginalModel(chCtx, "later-x", "later-y")
	require.Equal(t, "channel-a", clientResponseTargetModel(chCtx2, "later-y", "later-y"))

	// Composite route public model takes precedence over channel original model.
	compCtx, _ := routeCompositeBody(t, publicModelRoute(), CompositeRouteEndpointMessages, []byte(`{"model":"public-model"}`))
	compWithCh := WithChannelOriginalModel(compCtx, "claude-opus-5-5", "channel-b")
	require.Equal(t, "public-model", clientResponseTargetModel(compWithCh, "channel-b", "account-c"))

	// Gemini payload rewriting preserves tool arguments, non-string types, and invalid JSON.
	geminiPayload := `{"candidates":[{"content":{"parts":[{"text":"{\"modelVersion\":\"keep\"}"}]}}],"modelVersion":"[ais]gemini-4-neon"}`
	wantGemini := `{"candidates":[{"content":{"parts":[{"text":"{\"modelVersion\":\"keep\"}"}]}}],"modelVersion":"gemini-4-neon-c"}`
	require.Equal(t, wantGemini, string(rewriteGeminiResponseModelVersionBytes([]byte(geminiPayload), "gemini-4-neon-c")))
	require.Equal(t, "data: "+wantGemini+"\r\n", rewriteGeminiSSELineModelVersion("data: "+geminiPayload+"\r\n", "gemini-4-neon-c"))
	require.Equal(t, "data: [DONE]\n", rewriteGeminiSSELineModelVersion("data: [DONE]\n", "gemini-4-neon-c"))
	for _, untouched := range []string{
		`{"candidates":[]}`,
		`{"modelVersion":42}`,
		`{"modelVersion":null}`,
		`{"modelVersion":{}}`,
		`{"modelVersion":"[ais]gemini-4-neon",`,
	} {
		require.Equal(t, untouched, string(rewriteGeminiResponseModelVersionBytes([]byte(untouched), "gemini-4-neon-c")))
		require.Equal(t, "data: "+untouched, rewriteGeminiSSELineModelVersion("data: "+untouched, "gemini-4-neon-c"))
	}

	// Anthropic payload & SSE rewriting only touch string model / message_start.message.model.
	require.Equal(t, `{"id":"msg_1","model":"model-a"}`, string(rewriteAnthropicResponseModelBytes([]byte(`{"id":"msg_1","model":"model-b"}`), "model-a")))
	require.Equal(t, `{"id":"msg_1"}`, string(rewriteAnthropicResponseModelBytes([]byte(`{"id":"msg_1"}`), "model-a")))
	require.Equal(t,
		`data: {"type":"message_start","message":{"model":"model-a"}}`,
		rewriteAnthropicSSELineMessageStartModel(`data: {"type":"message_start","message":{"model":"model-b"}}`, "model-a"),
	)
	require.Equal(t,
		`data: {"type":"ping","message":{"model":"other"}}`,
		rewriteAnthropicSSELineMessageStartModel(`data: {"type":"ping","message":{"model":"other"}}`, "model-a"),
	)
}

func TestGeminiNative_HidesMappedModelVersion(t *testing.T) {
	gin.SetMode(gin.TestMode)

	for _, isOAuth := range []bool{false, true} {
		for _, stream := range []bool{false, true} {
			name := "apikey"
			if isOAuth {
				name = "oauth"
			}
			name += "/stream=" + strconv.FormatBool(stream)
			t.Run(name, func(t *testing.T) {
				account := &Account{
					ID:          173,
					Name:        "gemini-mapped-test",
					Platform:    PlatformGemini,
					Type:        AccountTypeAPIKey,
					Concurrency: 1,
					Credentials: map[string]any{
						"api_key":  "test-gemini-key",
						"base_url": "http://gemini.example",
						"model_mapping": map[string]any{
							"gemini-4-neon-c": "[ais]gemini-4-neon",
						},
					},
				}
				action := "generateContent"
				respBody := `{"candidates":[{"content":{"parts":[{"text":"ok"}]},"finishReason":"STOP"}],"modelVersion":"[ais]gemini-4-neon","usageMetadata":{"promptTokenCount":5,"candidatesTokenCount":3}}`
				contentType := "application/json"
				ctx := context.Background()
				forwardModel := "gemini-4-neon-c"
				expectedUpstreamModel := "[ais]gemini-4-neon"
				if isOAuth {
					account.Type = AccountTypeOAuth
					account.Credentials = map[string]any{
						"access_token": "ya29.test-token",
						"project_id":   "proj-1",
					}
					// Gemini OAuth uses channel/composite mapping rather than account model_mapping.
					forwardModel = "gemini-4-upstream"
					expectedUpstreamModel = "gemini-4-upstream"
					ctx = WithChannelOriginalModel(ctx, "gemini-4-neon-c", "gemini-4-upstream")
					respBody = strings.ReplaceAll(respBody, "[ais]gemini-4-neon", "gemini-4-upstream")
					respBody = "data: {\"response\":" + respBody + "}\n\n"
					contentType = "text/event-stream"
				} else if stream {
					respBody = "data: " + respBody + "\n\n"
					contentType = "text/event-stream"
				}
				if stream {
					action = "streamGenerateContent"
				}

				httpStub := &geminiCompatHTTPUpstreamStub{
					response: &http.Response{
						StatusCode: http.StatusOK,
						Header:     http.Header{"Content-Type": []string{contentType}},
						Body:       io.NopCloser(strings.NewReader(respBody)),
					},
				}
				svc := &GeminiMessagesCompatService{
					tokenProvider: &GeminiTokenProvider{},
					httpUpstream:  httpStub,
					cfg:           rawChatCompletionsTestConfig(),
				}

				rec := httptest.NewRecorder()
				c, _ := gin.CreateTestContext(rec)
				reqBody := []byte(`{"contents":[{"role":"user","parts":[{"text":"hi"}]}]}`)
				c.Request = httptest.NewRequest(http.MethodPost, "/v1beta/models/gemini-4-neon-c:"+action, bytes.NewReader(reqBody)).WithContext(ctx)

				result, err := svc.ForwardNative(ctx, c, account, forwardModel, action, stream, reqBody)
				require.NoError(t, err)
				require.NotNil(t, result)
				require.Equal(t, forwardModel, result.Model)
				require.Equal(t, expectedUpstreamModel, result.UpstreamModel)
				require.Equal(t, expectedUpstreamModel, result.UpstreamResponseModel)
				require.NotContains(t, rec.Body.String(), expectedUpstreamModel)
				require.Contains(t, rec.Body.String(), `"modelVersion":"gemini-4-neon-c"`)
			})
		}
	}

	t.Run("unmapped preserves upstream modelVersion", func(t *testing.T) {
		account := &Account{
			ID:          138,
			Name:        "gemini-unmapped-test",
			Platform:    PlatformGemini,
			Type:        AccountTypeAPIKey,
			Concurrency: 1,
			Credentials: map[string]any{
				"api_key":  "test-gemini-key",
				"base_url": "http://gemini.example",
				"model_mapping": map[string]any{
					"gemini-4-hydrogen": "gemini-4-hydrogen",
				},
			},
		}
		httpStub := &geminiCompatHTTPUpstreamStub{
			response: &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": []string{"application/json"}},
				Body:       io.NopCloser(strings.NewReader(`{"candidates":[{"content":{"parts":[{"text":"ok"}]},"finishReason":"STOP"}],"modelVersion":"gemini-4-hydrogen-001","usageMetadata":{"promptTokenCount":5,"candidatesTokenCount":3}}`)),
			},
		}
		svc := &GeminiMessagesCompatService{
			httpUpstream: httpStub,
			cfg:          rawChatCompletionsTestConfig(),
		}
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		reqBody := []byte(`{"contents":[{"role":"user","parts":[{"text":"hi"}]}]}`)
		c.Request = httptest.NewRequest(http.MethodPost, "/v1beta/models/gemini-4-hydrogen:generateContent", bytes.NewReader(reqBody))

		result, err := svc.ForwardNative(context.Background(), c, account, "gemini-4-hydrogen", "generateContent", false, reqBody)
		require.NoError(t, err)
		require.NotNil(t, result)
		require.Equal(t, "gemini-4-hydrogen-001", gjson.GetBytes(rec.Body.Bytes(), "modelVersion").String())
	})
}

func TestAntigravityGemini_HidesMappedModelVersion(t *testing.T) {
	gin.SetMode(gin.TestMode)

	for _, stream := range []bool{false, true} {
		t.Run("stream="+strconv.FormatBool(stream), func(t *testing.T) {
			rec := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(rec)
			reqBody := []byte(`{"contents":[{"role":"user","parts":[{"text":"hello"}]}]}`)
			c.Request = httptest.NewRequest(http.MethodPost, "/v1beta/models/gemini-3.6-flash:generateContent", bytes.NewReader(reqBody))

			sse := strings.Join([]string{
				`data: {"response":{"candidates":[{"content":{"role":"model","parts":[{"text":"hi"}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":10,"candidatesTokenCount":5},"modelVersion":"gemini-3.6-flash-tiered"}}`,
				"",
			}, "\n")
			upstream := &queuedHTTPUpstreamStub{
				responses: []*http.Response{{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": []string{"text/event-stream"}},
					Body:       io.NopCloser(strings.NewReader(sse)),
				}},
			}
			svc := &AntigravityGatewayService{
				settingService: NewSettingService(&antigravitySettingRepoStub{}, &config.Config{Gateway: config.GatewayConfig{MaxLineSize: defaultMaxLineSize}}),
				tokenProvider:  &AntigravityTokenProvider{},
				httpUpstream:   upstream,
			}
			account := &Account{
				ID:          13,
				Name:        "ag-gemini-mapped",
				Platform:    PlatformAntigravity,
				Type:        AccountTypeOAuth,
				Status:      StatusActive,
				Concurrency: 1,
				Credentials: map[string]any{
					"access_token": "test-access-token",
					"project_id":   "test-project",
					"model_mapping": map[string]any{
						"gemini-3.6-flash": "gemini-3.6-flash-tiered",
					},
				},
			}

			result, err := svc.ForwardGemini(context.Background(), c, account, "gemini-3.6-flash", "generateContent", stream, reqBody, false)
			require.NoError(t, err)
			require.NotNil(t, result)
			require.Equal(t, "gemini-3.6-flash", result.Model)
			require.Equal(t, "gemini-3.6-flash-tiered", result.UpstreamModel)
			require.Equal(t, "gemini-3.6-flash-tiered", result.UpstreamResponseModel)
			require.NotContains(t, rec.Body.String(), "gemini-3.6-flash-tiered")
			require.Contains(t, rec.Body.String(), `"modelVersion":"gemini-3.6-flash"`)
		})
	}
}

func TestNativeAnthropicEndpoint_HidesMappedModel(t *testing.T) {
	gin.SetMode(gin.TestMode)

	for _, stream := range []bool{false, true} {
		t.Run("stream="+strconv.FormatBool(stream), func(t *testing.T) {
			account := &Account{
				ID:          163,
				Name:        "magpie-minimax",
				Platform:    PlatformMiniMax,
				Type:        AccountTypeAPIKey,
				Concurrency: 1,
				Credentials: map[string]any{
					"api_key":      "sk-test",
					"api_protocol": APIProtocolAnthropic,
					"api_base_urls": map[string]any{
						APIProtocolAnthropic: "http://anthropic.example",
					},
					"model_mapping": map[string]any{
						"minimax-m4": "trae-cn/minimax-m4",
					},
				},
			}

			respBody := `{"id":"msg_1","type":"message","role":"assistant","model":"trae-cn/minimax-m4","content":[{"type":"text","text":"pong"}],"stop_reason":"end_turn","usage":{"input_tokens":10,"output_tokens":4}}`
			contentType := "application/json"
			if stream {
				respBody = strings.Join([]string{
					`event: message_start`,
					`data: {"type":"message_start","message":{"id":"msg_1","type":"message","role":"assistant","model":"trae-cn/minimax-m4","content":[],"usage":{"input_tokens":10}}}`,
					"",
					`event: ping`,
					`data: {"type":"ping","message":{"model":"keep-other"}}`,
					"",
					`event: message_delta`,
					`data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":4}}`,
					"",
					`event: message_stop`,
					`data: {"type":"message_stop"}`,
					"",
					"",
				}, "\n")
				contentType = "text/event-stream"
			}

			upstream := &httpUpstreamRecorder{
				resp: &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": []string{contentType}},
					Body:       io.NopCloser(strings.NewReader(respBody)),
				},
			}
			svc := &OpenAIGatewayService{cfg: rawChatCompletionsTestConfig(), httpUpstream: upstream}
			reqBody := []byte(`{"model":"minimax-m4","max_tokens":16,"stream":` + strconv.FormatBool(stream) + `,"messages":[{"role":"user","content":"hi"}]}`)
			rec := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(rec)
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", bytes.NewReader(reqBody))

			result, err := svc.ForwardAsAnthropic(context.Background(), c, account, reqBody, "", "")
			require.NoError(t, err)
			require.NotNil(t, result)
			require.Equal(t, "minimax-m4", result.Model)
			require.Equal(t, "trae-cn/minimax-m4", result.UpstreamModel)
			require.Equal(t, "trae-cn/minimax-m4", result.UpstreamResponseModel)
			require.NotContains(t, rec.Body.String(), "trae-cn/minimax-m4")
			if stream {
				require.Equal(t, "minimax-m4", gjson.Get(anthropicStreamEventData(t, rec.Body.String(), "message_start"), "message.model").String())
				require.Equal(t, "keep-other", gjson.Get(anthropicStreamEventData(t, rec.Body.String(), "ping"), "message.model").String())
			} else {
				require.Equal(t, "minimax-m4", gjson.GetBytes(rec.Body.Bytes(), "model").String())
			}
		})
	}
}

func TestAnthropicForward_HidesMappedModelInPassthroughAndStandard(t *testing.T) {
	gin.SetMode(gin.TestMode)

	for _, passthrough := range []bool{false, true} {
		for _, stream := range []bool{false, true} {
			t.Run("passthrough="+strconv.FormatBool(passthrough)+"/stream="+strconv.FormatBool(stream), func(t *testing.T) {
				upstreamBody := `{"id":"msg_1","type":"message","role":"assistant","model":"model-b-20260101","content":[{"type":"text","text":"ok"}],"stop_reason":"end_turn","usage":{"input_tokens":5,"output_tokens":2}}`
				contentType := "application/json"
				if stream {
					upstreamBody = strings.Join([]string{
						`event: message_start`,
						`data: {"type":"message_start","message":{"id":"msg_1","type":"message","role":"assistant","model":"model-b-20260101","content":[],"usage":{"input_tokens":5}}}`,
						"",
						`event: message_delta`,
						`data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":2}}`,
						"",
						`event: message_stop`,
						`data: {"type":"message_stop"}`,
						"",
						"",
					}, "\n")
					contentType = "text/event-stream"
				}
				upstream := &anthropicHTTPUpstreamRecorder{
					resp: &http.Response{
						StatusCode: http.StatusOK,
						Header:     http.Header{"Content-Type": []string{contentType}},
						Body:       io.NopCloser(strings.NewReader(upstreamBody)),
					},
				}
				svc := newForwardPartialUsageServiceForTest(upstream)

				account := newAnthropicAPIKeyAccountForTest()
				account.Credentials["model_mapping"] = map[string]any{
					"model-a": "model-b",
				}
				account.Extra["anthropic_passthrough"] = passthrough

				reqBody := []byte(`{"model":"model-a","max_tokens":16,"stream":` + strconv.FormatBool(stream) + `,"messages":[{"role":"user","content":"hi"}]}`)
				parsed, err := ParseGatewayRequest(NewRequestBodyRef(reqBody), PlatformAnthropic)
				require.NoError(t, err)

				rec := httptest.NewRecorder()
				c, _ := gin.CreateTestContext(rec)
				c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", nil)

				result, err := svc.Forward(context.Background(), c, account, parsed)
				require.NoError(t, err)
				require.NotNil(t, result)
				require.Equal(t, "model-a", result.Model)
				require.Equal(t, "model-b", result.UpstreamModel)
				require.Equal(t, "model-b-20260101", result.UpstreamResponseModel)
				require.NotContains(t, rec.Body.String(), "model-b")
				if stream {
					require.Equal(t, "model-a", gjson.Get(anthropicStreamEventData(t, rec.Body.String(), "message_start"), "message.model").String())
				} else {
					require.Equal(t, "model-a", gjson.GetBytes(rec.Body.Bytes(), "model").String())
				}
			})
		}
	}

	t.Run("unmapped standard preserves dated upstream model", func(t *testing.T) {
		upstream := &anthropicHTTPUpstreamRecorder{
			resp: &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": []string{"application/json"}},
				Body:       io.NopCloser(strings.NewReader(`{"id":"msg_1","type":"message","role":"assistant","model":"model-a-20260101","content":[{"type":"text","text":"ok"}],"stop_reason":"end_turn","usage":{"input_tokens":5,"output_tokens":2}}`)),
			},
		}
		svc := newForwardPartialUsageServiceForTest(upstream)
		account := newAnthropicAPIKeyAccountForTest()
		account.Extra["anthropic_passthrough"] = false

		reqBody := []byte(`{"model":"model-a","max_tokens":16,"stream":false,"messages":[{"role":"user","content":"hi"}]}`)
		parsed, err := ParseGatewayRequest(NewRequestBodyRef(reqBody), PlatformAnthropic)
		require.NoError(t, err)
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", nil)

		_, err = svc.Forward(context.Background(), c, account, parsed)
		require.NoError(t, err)
		require.Equal(t, "model-a-20260101", gjson.GetBytes(rec.Body.Bytes(), "model").String())
	})
}

func TestChannelOriginalModel_RestoresClientModelAcrossProtocols(t *testing.T) {
	gin.SetMode(gin.TestMode)

	t.Run("openai chat completions raw", func(t *testing.T) {
		account := rawChatCompletionsTestAccount()
		account.Platform = PlatformDeepseek
		account.Credentials["api_protocol"] = APIProtocolChatCompletions
		account.Credentials["api_base_urls"] = map[string]any{
			APIProtocolChatCompletions: "http://upstream.example",
		}
		upstream := &httpUpstreamRecorder{
			resp: &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": []string{"application/json"}},
				Body:       io.NopCloser(strings.NewReader(`{"id":"chatcmpl_1","object":"chat.completion","model":"model-b","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":3,"completion_tokens":2,"total_tokens":5}}`)),
			},
		}
		svc := &OpenAIGatewayService{cfg: rawChatCompletionsTestConfig(), httpUpstream: upstream}
		ctx := WithChannelOriginalModel(context.Background(), "model-a", "model-b")
		reqBody := []byte(`{"model":"model-b","messages":[{"role":"user","content":"hi"}],"stream":false}`)
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", bytes.NewReader(reqBody)).WithContext(ctx)

		result, err := svc.ForwardAsChatCompletions(ctx, c, account, reqBody, "", "")
		require.NoError(t, err)
		require.NotNil(t, result)
		require.Equal(t, "model-b", result.Model)
		require.Equal(t, "model-b", result.UpstreamResponseModel)
		require.Equal(t, "model-a", gjson.GetBytes(rec.Body.Bytes(), "model").String())
	})

	t.Run("openai chat completions responses bridge", func(t *testing.T) {
		account := rawChatCompletionsTestAccount()
		upstream := &httpUpstreamRecorder{
			resp: openAICompatSSECompletedResponse("resp_cc_bridge", "model-b"),
		}
		svc := &OpenAIGatewayService{cfg: rawChatCompletionsTestConfig(), httpUpstream: upstream}
		ctx := WithChannelOriginalModel(context.Background(), "model-a", "model-b")
		reqBody := []byte(`{"model":"model-b","messages":[{"role":"user","content":"hi"}],"stream":false}`)
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", bytes.NewReader(reqBody)).WithContext(ctx)

		result, err := svc.ForwardAsChatCompletions(ctx, c, account, reqBody, "", "")
		require.NoError(t, err)
		require.NotNil(t, result)
		require.Equal(t, "model-b", result.Model)
		require.Equal(t, "model-b", result.UpstreamResponseModel)
		require.Equal(t, "model-a", gjson.GetBytes(rec.Body.Bytes(), "model").String())
	})

	t.Run("openai responses", func(t *testing.T) {
		account := rawChatCompletionsTestAccount()
		upstream := &httpUpstreamRecorder{
			resp: &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": []string{"application/json"}},
				Body:       io.NopCloser(strings.NewReader(`{"id":"resp_1","object":"response","created_at":1700000000,"model":"model-b","output":[],"usage":{"input_tokens":3,"output_tokens":2}}`)),
			},
		}
		svc := &OpenAIGatewayService{cfg: rawChatCompletionsTestConfig(), httpUpstream: upstream}
		ctx := WithChannelOriginalModel(context.Background(), "model-a", "model-b")
		reqBody := []byte(`{"model":"model-b","input":"hi","stream":false}`)
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", bytes.NewReader(reqBody)).WithContext(ctx)

		result, err := svc.Forward(ctx, c, account, reqBody)
		require.NoError(t, err)
		require.NotNil(t, result)
		require.Equal(t, "model-b", result.Model)
		require.Equal(t, "model-b", result.UpstreamResponseModel)
		require.Equal(t, "model-a", gjson.GetBytes(rec.Body.Bytes(), "model").String())
	})

	t.Run("openai responses passthrough", func(t *testing.T) {
		account := rawChatCompletionsTestAccount()
		account.Extra = map[string]any{"openai_passthrough": true}
		upstream := &httpUpstreamRecorder{
			resp: &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": []string{"application/json"}},
				Body:       io.NopCloser(strings.NewReader(`{"id":"resp_1","object":"response","created_at":1700000000,"model":"model-b","output":[],"usage":{"input_tokens":3,"output_tokens":2}}`)),
			},
		}
		svc := &OpenAIGatewayService{cfg: rawChatCompletionsTestConfig(), httpUpstream: upstream}
		ctx := WithChannelOriginalModel(context.Background(), "model-a", "model-b")
		reqBody := []byte(`{"model":"model-b","input":"hi","stream":false}`)
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", bytes.NewReader(reqBody)).WithContext(ctx)

		result, err := svc.Forward(ctx, c, account, reqBody)
		require.NoError(t, err)
		require.NotNil(t, result)
		require.Equal(t, "model-b", result.Model)
		require.Equal(t, "model-b", result.UpstreamResponseModel)
		require.Equal(t, "model-a", gjson.GetBytes(rec.Body.Bytes(), "model").String())
	})

	t.Run("anthropic messages", func(t *testing.T) {
		upstream := &anthropicHTTPUpstreamRecorder{
			resp: &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": []string{"application/json"}},
				Body:       io.NopCloser(strings.NewReader(`{"id":"msg_1","type":"message","role":"assistant","model":"model-b","content":[{"type":"text","text":"ok"}],"stop_reason":"end_turn","usage":{"input_tokens":5,"output_tokens":2}}`)),
			},
		}
		svc := newForwardPartialUsageServiceForTest(upstream)
		account := newAnthropicAPIKeyAccountForTest()
		account.Extra["anthropic_passthrough"] = false

		ctx := WithChannelOriginalModel(context.Background(), "model-a", "model-b")
		reqBody := []byte(`{"model":"model-b","max_tokens":16,"stream":false,"messages":[{"role":"user","content":"hi"}]}`)
		parsed, err := ParseGatewayRequest(NewRequestBodyRef(reqBody), PlatformAnthropic)
		require.NoError(t, err)
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", nil).WithContext(ctx)

		result, err := svc.Forward(ctx, c, account, parsed)
		require.NoError(t, err)
		require.NotNil(t, result)
		require.Equal(t, "model-b", result.Model)
		require.Equal(t, "model-b", result.UpstreamResponseModel)
		require.Equal(t, "model-a", gjson.GetBytes(rec.Body.Bytes(), "model").String())
	})

	t.Run("gemini v1beta native", func(t *testing.T) {
		account := &Account{
			ID:          201,
			Name:        "gemini-channel-mapped",
			Platform:    PlatformGemini,
			Type:        AccountTypeAPIKey,
			Concurrency: 1,
			Credentials: map[string]any{
				"api_key":  "test-gemini-key",
				"base_url": "http://gemini.example",
			},
		}
		httpStub := &geminiCompatHTTPUpstreamStub{
			response: &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": []string{"application/json"}},
				Body:       io.NopCloser(strings.NewReader(`{"candidates":[{"content":{"parts":[{"text":"ok"}]},"finishReason":"STOP"}],"modelVersion":"model-b","usageMetadata":{"promptTokenCount":5,"candidatesTokenCount":3}}`)),
			},
		}
		svc := &GeminiMessagesCompatService{httpUpstream: httpStub, cfg: rawChatCompletionsTestConfig()}
		ctx := WithChannelOriginalModel(WithTrustedMappedGeminiModel(context.Background()), "model-a", "model-b")
		reqBody := []byte(`{"contents":[{"role":"user","parts":[{"text":"hi"}]}]}`)
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodPost, "/v1beta/models/model-b:generateContent", bytes.NewReader(reqBody)).WithContext(ctx)

		result, err := svc.ForwardNative(ctx, c, account, "model-b", "generateContent", false, reqBody)
		require.NoError(t, err)
		require.NotNil(t, result)
		require.Equal(t, "model-b", result.Model)
		require.Equal(t, "model-b", result.UpstreamResponseModel)
		require.Equal(t, "model-a", gjson.GetBytes(rec.Body.Bytes(), "modelVersion").String())
	})
}
