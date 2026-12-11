package service

import (
	"bytes"
	"context"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

// WithChannelOriginalModel records the client-requested model before channel
// model mapping rewrote it, unless the context already carries an earlier one.
func WithChannelOriginalModel(ctx context.Context, originalModel, mappedModel string) context.Context {
	originalModel = strings.TrimSpace(originalModel)
	mappedModel = strings.TrimSpace(mappedModel)
	if ctx == nil || originalModel == "" || mappedModel == "" || originalModel == mappedModel {
		return ctx
	}
	if _, exists := channelOriginalModelFromContext(ctx); exists {
		return ctx
	}
	return context.WithValue(ctx, ctxkey.ChannelOriginalModel, originalModel)
}

func channelOriginalModelFromContext(ctx context.Context) (string, bool) {
	if ctx == nil {
		return "", false
	}
	model, ok := ctx.Value(ctxkey.ChannelOriginalModel).(string)
	model = strings.TrimSpace(model)
	if !ok || model == "" {
		return "", false
	}
	return model, true
}

// clientResponseTargetModel resolves the public client model name to restore in
// outbound responses when any mapping layer (composite route, channel mapping,
// or account/service mapping) rewrote the model. It returns "" when no layer
// rewrote the model so unmapped upstream snapshots stay untouched.
func clientResponseTargetModel(ctx context.Context, serviceOriginalModel, upstreamSentModel string) string {
	if publicModel := compositeClientModel(ctx, ""); publicModel != "" {
		return publicModel
	}
	if channelOrig, ok := channelOriginalModelFromContext(ctx); ok {
		return channelOrig
	}
	serviceOriginalModel = strings.TrimSpace(serviceOriginalModel)
	upstreamSentModel = strings.TrimSpace(upstreamSentModel)
	if serviceOriginalModel != "" && upstreamSentModel != "" && serviceOriginalModel != upstreamSentModel {
		return serviceOriginalModel
	}
	return ""
}

func clientResponseModelOr(ctx context.Context, serviceOriginalModel, upstreamSentModel string) string {
	if target := clientResponseTargetModel(ctx, serviceOriginalModel, upstreamSentModel); target != "" {
		return target
	}
	return serviceOriginalModel
}

func rewriteGeminiResponseModelVersionBytes(payload []byte, targetModel string) []byte {
	if targetModel == "" || len(payload) == 0 || !bytes.Contains(payload, []byte("modelVersion")) || !gjson.ValidBytes(payload) {
		return payload
	}
	updated := payload
	for _, path := range []string{"modelVersion", "response.modelVersion"} {
		if m := gjson.GetBytes(updated, path); m.Type == gjson.String && m.Str != targetModel {
			next, err := sjson.SetBytes(updated, path, targetModel)
			if err != nil {
				return payload
			}
			updated = next
		}
	}
	return updated
}

func rewriteGeminiSSELineModelVersion(line, targetModel string) string {
	if targetModel == "" {
		return line
	}
	trimmed := strings.TrimRight(line, "\r\n")
	suffix := line[len(trimmed):]
	data, ok := extractOpenAISSEDataLine(trimmed)
	if !ok || data == "" || data == "[DONE]" {
		return line
	}
	rewritten := rewriteGeminiResponseModelVersionBytes([]byte(data), targetModel)
	if bytes.Equal(rewritten, []byte(data)) {
		return line
	}
	prefix := trimmed[:len(trimmed)-len(data)]
	return prefix + string(rewritten) + suffix
}

func rewriteAnthropicResponseModelBytes(body []byte, targetModel string) []byte {
	if targetModel == "" || len(body) == 0 || !gjson.ValidBytes(body) {
		return body
	}
	if m := gjson.GetBytes(body, "model"); m.Type == gjson.String && m.Str != targetModel {
		rewritten, err := sjson.SetBytes(body, "model", targetModel)
		if err != nil {
			return body
		}
		return rewritten
	}
	return body
}

func rewriteAnthropicSSELineMessageStartModel(line, targetModel string) string {
	if targetModel == "" {
		return line
	}
	data, ok := extractAnthropicSSEDataLine(line)
	if !ok || !gjson.Valid(data) {
		return line
	}
	if gjson.Get(data, "type").String() != "message_start" {
		return line
	}
	m := gjson.Get(data, "message.model")
	if m.Type != gjson.String || m.Str == targetModel {
		return line
	}
	rewritten, err := sjson.Set(data, "message.model", targetModel)
	if err != nil {
		return line
	}
	return "data: " + rewritten
}
