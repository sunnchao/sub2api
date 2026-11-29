package service

import (
	"context"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/typesafe"
	"github.com/Wei-Shaw/sub2api/internal/pkg/xai"
)

var ErrAccountGroupPlatformMismatch = infraerrors.BadRequest("ACCOUNT_GROUP_PLATFORM_MISMATCH", "selected groups must match the target account platform or be composite groups")

func validateAccountPlatformChange(account *Account, platform, accountType string) error {
	if account.IsShadow() || account.Platform == PlatformAntigravity || account.Type != AccountTypeAPIKey ||
		(accountType != "" && accountType != AccountTypeAPIKey) {
		return infraerrors.BadRequest("ACCOUNT_PLATFORM_IMMUTABLE", "only non-shadow API key accounts outside Antigravity can change platforms")
	}
	if platform == PlatformAntigravity || !domain.IsEnabledConcretePlatform(platform) {
		return infraerrors.BadRequest("INVALID_ACCOUNT_PLATFORM", "target platform must be enabled and support API key accounts")
	}
	return nil
}

func (s *adminServiceImpl) validateAccountPlatformGroups(ctx context.Context, platform string, groupIDs []int64) error {
	for _, id := range groupIDs {
		group, err := s.groupRepo.GetByIDLite(ctx, id)
		if err != nil {
			return err
		}
		if group.Platform != platform && group.Platform != PlatformComposite {
			return ErrAccountGroupPlatformMismatch
		}
	}
	return nil
}

func apiKeyPlatformDefaultURL(platform string) string {
	switch platform {
	case PlatformAnthropic:
		return "https://api.anthropic.com"
	case PlatformOpenAI:
		return "https://api.openai.com"
	case PlatformGemini:
		return "https://generativelanguage.googleapis.com"
	case PlatformGrok:
		return xai.DefaultBaseURL
	case PlatformTypeSafe:
		return typesafe.DefaultBaseURL
	default:
		return ""
	}
}

func customPlatformChangeURL(platform, baseURL string) string {
	baseURL = strings.TrimSpace(baseURL)
	trimmed := strings.TrimRight(baseURL, "/")
	if profile := LookupProviderProfile(platform); profile != nil {
		for _, mode := range profile.Modes {
			for _, official := range mode.BaseURLs {
				if strings.TrimRight(official, "/") == trimmed {
					return ""
				}
			}
		}
	} else if official := apiKeyPlatformDefaultURL(platform); official != "" {
		root := strings.TrimSuffix(official, "/v1")
		if trimmed == root || trimmed == root+"/v1" || (platform == PlatformGemini && trimmed == root+"/v1beta") {
			return ""
		}
	}
	return baseURL
}

func accountPlatformCredentialAllowed(key, platform string) bool {
	switch key {
	case "account_mode", "api_protocol", "api_base_urls", protocolRulesCredentialKey:
		return IsMultiProtocolAPIKeyProvider(platform)
	case openAIEndpointCapabilitiesCredentialKey, "compact_model_mapping":
		return platform == PlatformOpenAI
	case "explicit_cache_upstream", "explicit_cache_upstream_max_ttl_seconds", "tier_id":
		return platform == PlatformGemini
	case "zhipu_organization", "zhipu_project":
		return platform == PlatformZhipu
	case "auth_mode", "openai_auth_mode", "plan_type", "project_id", "client_email", "location", "vertex_location", "aws_region", "aws_access_key_id", "aws_force_global", "antigravity_project_id":
		return false
	default:
		return key == "api_key" || !IsSensitiveCredentialKey(key)
	}
}

func credentialsForAccountPlatformChange(account *Account, platform string, incoming map[string]any) map[string]any {
	credentials := shallowCopyMap(account.Credentials)
	for key := range credentials {
		if key == "base_url" || !accountPlatformCredentialAllowed(key, "") {
			delete(credentials, key)
		}
	}
	if len(incoming) > 0 {
		credentials = MergePreservingSensitiveCreds(credentials, incoming)
	}
	for key := range credentials {
		if !accountPlatformCredentialAllowed(key, platform) {
			delete(credentials, key)
		}
	}
	target := Account{Platform: platform, Type: AccountTypeAPIKey, Credentials: credentials}
	if !target.IsHeaderOverrideEligible() {
		delete(credentials, credKeyHeaderOverrideEnabled)
		delete(credentials, credKeyHeaderOverrides)
	}

	sourceProtocol := account.GetAPIProtocol()
	if sourceProtocol == APIProtocolAdaptive {
		sourceProtocol = APIProtocolChatCompletions
		if endpoints := account.providerProfile().Endpoints(account.GetCredential("account_mode")); endpoints.BaseURLs[sourceProtocol] == "" {
			for _, protocol := range []string{APIProtocolAnthropic, APIProtocolResponses} {
				if endpoints.BaseURLs[protocol] != "" {
					sourceProtocol = protocol
					break
				}
			}
		}
	}
	if account.Platform == PlatformAnthropic {
		sourceProtocol = APIProtocolAnthropic
	}
	oldBaseURL := account.GetCredential("base_url")
	sourceURLs := map[string]string{}
	if account.IsMultiProtocolAPIKey() && account.IsAdaptiveAPIProtocol() {
		for protocol, baseURL := range stringMappingFromRaw(account.Credentials["api_base_urls"]) {
			sourceURLs[protocol] = customPlatformChangeURL(account.Platform, baseURL)
			if protocol == sourceProtocol && strings.TrimSpace(baseURL) != "" {
				oldBaseURL = baseURL
			}
		}
	}
	baseURL, provided := credentials["base_url"]
	primaryURL := customPlatformChangeURL(account.Platform, oldBaseURL)
	if provided {
		value, _ := baseURL.(string)
		primaryURL = strings.TrimSpace(value)
	}

	profile := target.providerProfile()
	if profile == nil {
		if primaryURL == "" {
			primaryURL = apiKeyPlatformDefaultURL(platform)
		}
		credentials["base_url"] = primaryURL
		return credentials
	}
	mode := strings.TrimSpace(target.GetCredential("account_mode"))
	if _, ok := profile.Modes[mode]; !ok {
		mode = profile.DefaultMode
	}
	credentials["account_mode"] = mode
	endpoints := profile.Endpoints(mode)
	protocol := strings.TrimSpace(target.GetCredential("api_protocol"))
	if endpoints.BaseURLs[protocol] == "" {
		protocol = APIProtocolAdaptive
	}
	credentials["api_protocol"] = protocol
	if protocol != APIProtocolAdaptive {
		if primaryURL == "" {
			primaryURL = endpoints.BaseURLs[protocol]
		}
		credentials["base_url"] = primaryURL
		delete(credentials, "api_base_urls")
		delete(credentials, protocolRulesCredentialKey)
		return credentials
	}
	baseURLs := stringMappingFromRaw(credentials["api_base_urls"])
	if len(baseURLs) == 0 {
		baseURLs = sourceURLs
		if endpoints.BaseURLs[sourceProtocol] == "" {
			for _, candidate := range []string{APIProtocolChatCompletions, APIProtocolAnthropic, APIProtocolResponses} {
				if endpoints.BaseURLs[candidate] != "" {
					sourceProtocol = candidate
					break
				}
			}
		}
		if primaryURL != "" {
			baseURLs[sourceProtocol] = primaryURL
		}
	}
	adaptiveURLs := make(map[string]any, len(endpoints.BaseURLs))
	for protocol, official := range endpoints.BaseURLs {
		if candidate := strings.TrimSpace(baseURLs[protocol]); candidate != "" {
			adaptiveURLs[protocol] = candidate
		} else {
			adaptiveURLs[protocol] = official
		}
	}
	credentials["api_base_urls"] = adaptiveURLs
	credentials["base_url"], _ = adaptiveURLs[APIProtocolChatCompletions].(string)
	if profile.Routing != ProviderRoutingByModel {
		delete(credentials, protocolRulesCredentialKey)
	}
	return credentials
}

func extraForAccountPlatformChange(extra map[string]any, platform string) map[string]any {
	if extra == nil {
		return nil
	}
	next := shallowCopyMap(extra)
	for key := range next {
		switch key {
		case UpstreamBillingProbeExtraKey, UpstreamModelMetadataExtraKey, grokObservedModelsExtraKey,
			grokBillingExtraKey, grokQuotaSnapshotExtraKey, OllamaCloudUsageSessionExtraKey,
			OllamaCloudUsageAutoRefreshExtraKey, OllamaCloudUsageSnapshotExtraKey,
			OpenCodeGoUsageAutoRefreshExtraKey, OpenCodeGoUsageSnapshotExtraKey,
			"openai_responses_supported", "openai_compact_supported", "openai_compact_checked_at", "openai_compact_last_status", "openai_compact_last_error",
			"codex_credits_snapshot", "codex_reset_credit_snapshot", "codex_referral_snapshot", "codex_usage_updated_at", OpenAIAutoResetCreditStateExtraKey,
			"model_rate_limits", "session_window_utilization", "cline_usage_limits", "command_code_usage", "command_code_usage_limit":
			delete(next, key)
			continue
		}
		switch {
		case strings.HasPrefix(key, "passive_usage_"), strings.HasPrefix(key, "grok_sched_"), strings.HasPrefix(key, "qwen_token_plan_exhausted"),
			strings.HasPrefix(key, "codex_primary_"), strings.HasPrefix(key, "codex_secondary_"), strings.HasPrefix(key, "codex_5h_"), strings.HasPrefix(key, "codex_7d_"):
			delete(next, key)
		case strings.HasPrefix(key, "openai_"), strings.HasPrefix(key, "codex_"), strings.HasPrefix(key, "auto_pause_"), strings.HasPrefix(key, "auto_reset_credit_"),
			key == "images_url_to_b64_json", key == "responses_websockets_v2_enabled":
			if platform != PlatformOpenAI {
				delete(next, key)
			}
		case strings.HasPrefix(key, "anthropic_"):
			if platform != PlatformAnthropic {
				delete(next, key)
			}
		case strings.HasPrefix(key, "grok_"):
			if platform != PlatformGrok {
				delete(next, key)
			}
		case key == "web_search_emulation":
			if platform != PlatformOpenAI && platform != PlatformAnthropic {
				delete(next, key)
			}
		}
	}
	return next
}

type accountProbeExtraRepository interface {
	UpdateExtraForAccountConnection(context.Context, *Account, map[string]any) error
}

func updateAccountProbeExtra(ctx context.Context, repo AccountRepository, account *Account, updates map[string]any) error {
	if guarded, ok := repo.(accountProbeExtraRepository); ok {
		return guarded.UpdateExtraForAccountConnection(ctx, account, updates)
	}
	return repo.UpdateExtra(ctx, account.ID, updates)
}
