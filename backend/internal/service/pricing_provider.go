package service

import (
	"context"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/domain"
)

func pricingProviderForRequest(ctx context.Context, apiKey *APIKey) string {
	return PricingProviderForPlatform(QuotaPlatform(ctx, apiKey))
}

// PricingProviderForPlatform 返回默认价查询应使用的 provider 命名空间。
//
// 只有自定义平台启用 provider 作用域：自定义平台可能复用第三方模型名，
// 若不按 provider 限定，裸模型名会命中原厂价格。内置平台的 LiteLLMProvider
// 主要用于模型列表同步，其定价目录存在跨 provider 的元数据差异（例如 Gemini
// 使用 vertex_ai-*、Zhipu 使用 zai、Antigravity 同时承载 Gemini/Claude），
// 因此继续沿用原有按模型名查询，避免回归。
func PricingProviderForPlatform(platform string) string {
	platform = strings.TrimSpace(platform)
	if platform == "" || platform == PlatformComposite {
		return ""
	}
	spec, ok := domain.LookupPlatform(platform)
	if !ok {
		spec, ok = domain.LookupPlatform(strings.ToLower(platform))
	}
	if !ok || !spec.Custom {
		return ""
	}
	return strings.TrimSpace(spec.LiteLLMProvider)
}

// modelPricingFamily 从模型名推断其原厂/价格目录所属系列。仅在 provider
// 作用域下用于阻止跨系列使用内置兜底价；无法识别的模型返回空字符串。
func modelPricingFamily(model string) string {
	model = strings.ToLower(strings.TrimSpace(model))
	if model == "" {
		return ""
	}
	switch {
	case strings.Contains(model, "claude"), strings.Contains(model, "opus"),
		strings.Contains(model, "sonnet"), strings.Contains(model, "haiku"):
		return "anthropic"
	case strings.HasPrefix(model, "gpt-"), strings.Contains(model, "codex"):
		return "openai"
	case strings.Contains(model, "gemini"):
		return "gemini"
	case strings.Contains(model, "grok"):
		return "xai"
	case strings.Contains(model, "glm"):
		return "zhipu"
	case strings.Contains(model, "kimi"), strings.Contains(model, "moonshot"):
		return "moonshot"
	case strings.Contains(model, "deepseek"):
		return "deepseek"
	case strings.Contains(model, "minimax"):
		return "minimax"
	case strings.Contains(model, "qwen"), strings.Contains(model, "dashscope"):
		return "qwen"
	case strings.Contains(model, "jev"):
		return "typesafe"
	case strings.Contains(model, "hunyuan"), isHunyuanModelName(model):
		return "tencent"
	default:
		return ""
	}
}

func isHunyuanModelName(model string) bool {
	if !strings.HasPrefix(model, "hy") || len(model) < 3 {
		return false
	}
	return model[2] >= '0' && model[2] <= '9'
}

func providerConflictsWithModel(provider, model string) bool {
	provider = strings.TrimSpace(provider)
	if provider == "" {
		return false
	}
	family := modelPricingFamily(model)
	if family == "" {
		return false
	}
	return pricingProviderFamily(provider) != family
}
