//go:build unit

package service

import (
	"context"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/stretchr/testify/require"
)

type fakePlatformModelCatalog struct {
	modelsByProvider map[string][]string
}

func (f fakePlatformModelCatalog) ListModelNamesForPlatform(spec domain.PlatformSpec) []string {
	return f.modelsByProvider[spec.LiteLLMProvider]
}

func TestAccountMatchesModelFilter(t *testing.T) {
	catalog := fakePlatformModelCatalog{modelsByProvider: map[string][]string{
		"moonshot":    {"moonshot/kimi-k3", "kimi-k2.7-code"},
		"dashscope":   {"qwen3.8-max"},
		"zhipu":       {"glm-5.3"},
		"minimax":     {"minimax-m3"},
		"openai":      {"gpt-catalog-only"},
		"anthropic":   {"claude-catalog-only"},
		"gemini":      {"gemini-catalog-only"},
		"opencode-go": {"opencode-catalog-only"},
	}}

	tests := []struct {
		name    string
		account Account
		query   string
		want    bool
	}{
		{
			name:    "empty query matches any account",
			account: Account{Platform: PlatformAnthropic, Type: AccountTypeAPIKey},
			query:   "",
			want:    true,
		},
		{
			name:    "whitespace only query matches any account",
			account: Account{Platform: PlatformAnthropic, Type: AccountTypeAPIKey},
			query:   "   \t\n  ",
			want:    true,
		},
		{
			name: "explicit mapping key exact match case insensitive and trimmed",
			account: Account{Platform: PlatformAnthropic, Type: AccountTypeAPIKey, Credentials: map[string]any{
				"model_mapping": map[string]any{"Claude-Opus-4-6": "claude-opus-4-6-2025"},
			}},
			query: "  claude-opus-4-6  ",
			want:  true,
		},
		{
			name: "explicit mapping rejects fuzzy substring",
			account: Account{Platform: PlatformAnthropic, Type: AccountTypeAPIKey, Credentials: map[string]any{
				"model_mapping": map[string]any{"Claude-Opus-4-6": "claude-opus-4-6-2025"},
			}},
			query: "OPUS",
			want:  false,
		},
		{
			name: "explicit mapping rejects prefix substring",
			account: Account{Platform: PlatformAnthropic, Type: AccountTypeAPIKey, Credentials: map[string]any{
				"model_mapping": map[string]any{"Claude-Opus-4-6": "claude-opus-4-6-2025"},
			}},
			query: "claude-opus",
			want:  false,
		},
		{
			name: "explicit mapping distinguishes sibling model suffix",
			account: Account{Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Credentials: map[string]any{
				"model_mapping": map[string]any{"gpt-5.4-mini": "gpt-5.4-mini"},
			}},
			query: "gpt-5.4",
			want:  false,
		},
		{
			name: "explicit mapping does not expand user wildcard query",
			account: Account{Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Credentials: map[string]any{
				"model_mapping": map[string]any{"gpt-5.4": "gpt-5.4"},
			}},
			query: "gpt-5*",
			want:  false,
		},
		{
			name: "explicit mapping does not match target value",
			account: Account{Platform: PlatformAnthropic, Type: AccountTypeAPIKey, Credentials: map[string]any{
				"model_mapping": map[string]any{"client-alias": "claude-opus-4-6"},
			}},
			query: "claude-opus-4-6",
			want:  false,
		},
		{
			name: "explicit wildcard mapping matches full concrete model",
			account: Account{Platform: PlatformAnthropic, Type: AccountTypeAPIKey, Credentials: map[string]any{
				"model_mapping": map[string]any{"claude-*": "claude-sonnet-4-6"},
			}},
			query: "claude-opus-4-6",
			want:  true,
		},
		{
			name: "explicit wildcard mapping matches exact literal wildcard key",
			account: Account{Platform: PlatformAnthropic, Type: AccountTypeAPIKey, Credentials: map[string]any{
				"model_mapping": map[string]any{"claude-*": "claude-sonnet-4-6"},
			}},
			query: "claude-*",
			want:  true,
		},
		{
			name: "explicit wildcard mapping rejects different wildcard query",
			account: Account{Platform: PlatformAnthropic, Type: AccountTypeAPIKey, Credentials: map[string]any{
				"model_mapping": map[string]any{"claude-*": "claude-sonnet-4-6"},
			}},
			query: "claude-opus-*",
			want:  false,
		},
		{
			name: "explicit wildcard mapping rejects fuzzy family fragment",
			account: Account{Platform: PlatformAnthropic, Type: AccountTypeAPIKey, Credentials: map[string]any{
				"model_mapping": map[string]any{"claude-*": "claude-sonnet-4-6"},
			}},
			query: "opus",
			want:  false,
		},
		{
			name: "explicit wildcard mapping rejects prefix fragment",
			account: Account{Platform: PlatformAnthropic, Type: AccountTypeAPIKey, Credentials: map[string]any{
				"model_mapping": map[string]any{"claude-*": "claude-sonnet-4-6"},
			}},
			query: "claude",
			want:  false,
		},
		{
			name: "explicit wildcard mapping rejects unrelated family model",
			account: Account{Platform: PlatformAnthropic, Type: AccountTypeAPIKey, Credentials: map[string]any{
				"model_mapping": map[string]any{"claude-*": "claude-sonnet-4-6"},
			}},
			query: "gpt-5.4",
			want:  false,
		},
		{
			name: "explicit slash prefixed key matches exact vendor prefix only",
			account: Account{Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Credentials: map[string]any{
				"model_mapping": map[string]any{"openai/gpt-5.4": "gpt-5.4"},
			}},
			query: "openai/gpt-5.4",
			want:  true,
		},
		{
			name: "explicit slash prefixed key rejects bare model name",
			account: Account{Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Credentials: map[string]any{
				"model_mapping": map[string]any{"openai/gpt-5.4": "gpt-5.4"},
			}},
			query: "gpt-5.4",
			want:  false,
		},
		{
			name: "explicit slash prefixed key rejects different vendor prefix",
			account: Account{Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Credentials: map[string]any{
				"model_mapping": map[string]any{"openai/gpt-5.4": "gpt-5.4"},
			}},
			query: "azure/gpt-5.4",
			want:  false,
		},
		{
			name: "compact mapping is ignored",
			account: Account{Platform: PlatformCommandCode, Type: AccountTypeAPIKey, Credentials: map[string]any{
				"compact_model_mapping": map[string]any{"compact-only": "gpt-5.4"},
			}},
			query: "compact-only",
			want:  false,
		},
		{
			name:    "anthropic defaults match exact model case insensitively",
			account: Account{Platform: PlatformAnthropic, Type: AccountTypeAPIKey},
			query:   "CLAUDE-OPUS-4-6",
			want:    true,
		},
		{
			name:    "anthropic defaults reject fuzzy model family",
			account: Account{Platform: PlatformAnthropic, Type: AccountTypeAPIKey},
			query:   "opus",
			want:    false,
		},
		{
			name:    "anthropic defaults include exact pricing catalog entry",
			account: Account{Platform: PlatformAnthropic, Type: AccountTypeAPIKey},
			query:   "claude-catalog-only",
			want:    true,
		},
		{
			name:    "anthropic defaults reject pricing catalog substring",
			account: Account{Platform: PlatformAnthropic, Type: AccountTypeAPIKey},
			query:   "catalog-only",
			want:    false,
		},
		{
			name:    "anthropic defaults do not expand user wildcard query",
			account: Account{Platform: PlatformAnthropic, Type: AccountTypeAPIKey},
			query:   "claude-*",
			want:    false,
		},
		{
			name:    "anthropic defaults reject unrelated fragment",
			account: Account{Platform: PlatformAnthropic, Type: AccountTypeAPIKey},
			query:   "totally-unrelated",
			want:    false,
		},
		{
			name: "bedrock resolves exact raw model id",
			account: Account{Platform: PlatformAnthropic, Type: AccountTypeBedrock, Credentials: map[string]any{
				"aws_region": "us-east-1",
			}},
			query: "us.anthropic.claude-opus-4-6-v1",
			want:  true,
		},
		{
			name: "bedrock rejects partial raw model id",
			account: Account{Platform: PlatformAnthropic, Type: AccountTypeBedrock, Credentials: map[string]any{
				"aws_region": "us-east-1",
			}},
			query: "anthropic.claude-opus",
			want:  false,
		},
		{
			name:    "openai oauth defaults match exact model",
			account: Account{Platform: PlatformOpenAI, Type: AccountTypeOAuth},
			query:   "gpt-5.4",
			want:    true,
		},
		{
			name:    "openai oauth defaults exclude retired gpt 5.5",
			account: Account{Platform: PlatformOpenAI, Type: AccountTypeOAuth},
			query:   "gpt-5.5",
			want:    false,
		},
		{
			name:    "openai oauth defaults reject foreign model",
			account: Account{Platform: PlatformOpenAI, Type: AccountTypeOAuth},
			query:   "claude-opus-4-6",
			want:    false,
		},
		{
			name:    "openai oauth defaults reject partial prefix query",
			account: Account{Platform: PlatformOpenAI, Type: AccountTypeOAuth},
			query:   "gpt-5",
			want:    false,
		},
		{
			name:    "openai oauth defaults reject uncataloged family model",
			account: Account{Platform: PlatformOpenAI, Type: AccountTypeOAuth},
			query:   "gpt-6.9-orbit",
			want:    false,
		},
		{
			name:    "openai api key keeps exact retired model support",
			account: Account{Platform: PlatformOpenAI, Type: AccountTypeAPIKey},
			query:   "gpt-5.5",
			want:    true,
		},
		{
			name:    "openai api key rejects partial family prefix",
			account: Account{Platform: PlatformOpenAI, Type: AccountTypeAPIKey},
			query:   "gpt-5",
			want:    false,
		},
		{
			name: "openai passthrough without model filter ignores residual mapping",
			account: Account{Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Extra: map[string]any{
				"openai_passthrough": true,
			}, Credentials: map[string]any{
				"model_mapping": map[string]any{"claude-opus-4-6": "gpt-5.4"},
			}},
			query: "gpt-5.4",
			want:  true,
		},
		{
			name: "openai passthrough without model filter ignores residual mapping key",
			account: Account{Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Extra: map[string]any{
				"openai_passthrough": true,
			}, Credentials: map[string]any{
				"model_mapping": map[string]any{"claude-opus-4-6": "gpt-5.4"},
			}},
			query: "claude-opus-4-6",
			want:  false,
		},
		{
			name: "openai passthrough with model filter uses source mapping only",
			account: Account{Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Extra: map[string]any{
				"openai_passthrough":              true,
				"openai_passthrough_model_filter": true,
			}, Credentials: map[string]any{
				"model_mapping": map[string]any{"client-alias": "gpt-5.4"},
			}},
			query: "client-alias",
			want:  true,
		},
		{
			name: "openai passthrough with model filter rejects source substring",
			account: Account{Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Extra: map[string]any{
				"openai_passthrough":              true,
				"openai_passthrough_model_filter": true,
			}, Credentials: map[string]any{
				"model_mapping": map[string]any{"client-alias": "gpt-5.4"},
			}},
			query: "alias",
			want:  false,
		},
		{
			name: "openai passthrough model filter does not match target",
			account: Account{Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Extra: map[string]any{
				"openai_passthrough":              true,
				"openai_passthrough_model_filter": true,
			}, Credentials: map[string]any{
				"model_mapping": map[string]any{"client-alias": "gpt-5.4"},
			}},
			query: "gpt-5.4",
			want:  false,
		},
		{
			name: "openai passthrough model filter with empty mapping matches nothing",
			account: Account{Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Extra: map[string]any{
				"openai_passthrough":              true,
				"openai_passthrough_model_filter": true,
			}},
			query: "gpt-5.4",
			want:  false,
		},
		{
			name: "gemini ordinary oauth uses broad defaults",
			account: Account{Platform: PlatformGemini, Type: AccountTypeOAuth, Credentials: map[string]any{
				"oauth_type": "code_assist",
			}},
			query: "gemini-3.8-flash",
			want:  true,
		},
		{
			name: "gemini normalizes models prefix",
			account: Account{Platform: PlatformGemini, Type: AccountTypeOAuth, Credentials: map[string]any{
				"oauth_type": "code_assist",
			}},
			query: "models/gemini-3.8-flash",
			want:  true,
		},
		{
			name: "gemini normalizes customtools suffix",
			account: Account{Platform: PlatformGemini, Type: AccountTypeAPIKey, Credentials: map[string]any{
				"model_mapping": map[string]any{"gemini-3.1-pro-preview": "gemini-3.1-pro-preview"},
			}},
			query: "models/GEMINI-3.1-PRO-PREVIEW-CUSTOMTOOLS",
			want:  true,
		},
		{
			name: "gemini google one uses conservative model set",
			account: Account{Platform: PlatformGemini, Type: AccountTypeOAuth, Credentials: map[string]any{
				"oauth_type": "google_one",
			}},
			query: "gemini-2.5-pro",
			want:  true,
		},
		{
			name: "gemini google one excludes newer models",
			account: Account{Platform: PlatformGemini, Type: AccountTypeOAuth, Credentials: map[string]any{
				"oauth_type": "google_one",
			}},
			query: "gemini-3.8-flash",
			want:  false,
		},
		{
			name:    "antigravity includes exact default mapping",
			account: Account{Platform: PlatformAntigravity, Type: AccountTypeOAuth},
			query:   "gemini-3.1-pro",
			want:    true,
		},
		{
			name:    "antigravity rejects prefix substring",
			account: Account{Platform: PlatformAntigravity, Type: AccountTypeOAuth},
			query:   "gemini-3.1",
			want:    false,
		},
		{
			name:    "grok exact default mapping",
			account: Account{Platform: PlatformGrok, Type: AccountTypeOAuth},
			query:   "grok-4.7",
			want:    true,
		},
		{
			name:    "grok rejects partial prefix",
			account: Account{Platform: PlatformGrok, Type: AccountTypeOAuth},
			query:   "grok-4",
			want:    false,
		},
		{
			name:    "deepseek normalizes long context suffix",
			account: Account{Platform: PlatformDeepseek, Type: AccountTypeAPIKey},
			query:   "deepseek-v4-pro[1m]",
			want:    true,
		},
		{
			name:    "deepseek rejects partial prefix",
			account: Account{Platform: PlatformDeepseek, Type: AccountTypeAPIKey},
			query:   "deepseek-v4",
			want:    false,
		},
		{
			name:    "deepseek rejects unknown model",
			account: Account{Platform: PlatformDeepseek, Type: AccountTypeAPIKey},
			query:   "gpt-5.4",
			want:    false,
		},
		{
			name:    "opencode go defaults exact match",
			account: Account{Platform: PlatformOpenCodeGo, Type: AccountTypeAPIKey},
			query:   "kimi-k3",
			want:    true,
		},
		{
			name:    "typesafe only supports exact jev latest",
			account: Account{Platform: PlatformTypeSafe, Type: AccountTypeAPIKey},
			query:   "jev-latest",
			want:    true,
		},
		{
			name:    "typesafe rejects partial name",
			account: Account{Platform: PlatformTypeSafe, Type: AccountTypeAPIKey},
			query:   "jev",
			want:    false,
		},
		{
			name:    "typesafe does not match other catalog entries",
			account: Account{Platform: PlatformTypeSafe, Type: AccountTypeAPIKey},
			query:   "claude-opus-4-6",
			want:    false,
		},
		{
			name:    "kimi uses exact pricing catalog entry",
			account: Account{Platform: PlatformKimi, Type: AccountTypeAPIKey},
			query:   "kimi-k2.7-code",
			want:    true,
		},
		{
			name:    "kimi rejects substring of pricing catalog entry",
			account: Account{Platform: PlatformKimi, Type: AccountTypeAPIKey},
			query:   "kimi-k2.7",
			want:    false,
		},
		{
			name:    "kimi matches bare name from provider prefixed catalog entry",
			account: Account{Platform: PlatformKimi, Type: AccountTypeAPIKey},
			query:   "kimi-k3",
			want:    true,
		},
		{
			name:    "kimi matches provider prefixed catalog entry directly",
			account: Account{Platform: PlatformKimi, Type: AccountTypeAPIKey},
			query:   "moonshot/kimi-k3",
			want:    true,
		},
		{
			name:    "kimi rejects unrelated vendor prefix for catalog entry",
			account: Account{Platform: PlatformKimi, Type: AccountTypeAPIKey},
			query:   "other/kimi-k3",
			want:    false,
		},
		{
			name:    "qwen uses exact pricing catalog entry",
			account: Account{Platform: PlatformQwen, Type: AccountTypeAPIKey},
			query:   "qwen3.8-max",
			want:    true,
		},
		{
			name:    "qwen rejects pricing catalog substring",
			account: Account{Platform: PlatformQwen, Type: AccountTypeAPIKey},
			query:   "qwen3.8",
			want:    false,
		},
		{
			name:    "zhipu uses pricing catalog",
			account: Account{Platform: PlatformZhipu, Type: AccountTypeAPIKey},
			query:   "glm-5.3",
			want:    true,
		},
		{
			name:    "minimax uses pricing catalog",
			account: Account{Platform: PlatformMiniMax, Type: AccountTypeAPIKey},
			query:   "minimax-m3",
			want:    true,
		},
		{
			name:    "platform without fixed model list does not match empty mapping",
			account: Account{Platform: PlatformCommandCode, Type: AccountTypeAPIKey},
			query:   "gpt-5.4",
			want:    false,
		},
		{
			name:    "cline does not match empty mapping",
			account: Account{Platform: PlatformCline, Type: AccountTypeAPIKey},
			query:   "claude-opus-4-6",
			want:    false,
		},
		{
			name: "custom wildcard mapping matches concrete prefixed model",
			account: Account{Platform: PlatformCline, Type: AccountTypeAPIKey, Credentials: map[string]any{
				"model_mapping": map[string]any{"vendor/*": "upstream-model"},
			}},
			query: "vendor/model",
			want:  true,
		},
		{
			name: "custom wildcard mapping does not strip vendor prefix to catch all",
			account: Account{Platform: PlatformCline, Type: AccountTypeAPIKey, Credentials: map[string]any{
				"model_mapping": map[string]any{"vendor/*": "upstream-model"},
			}},
			query: "model",
			want:  false,
		},
		{
			name: "inactive account still matches exact static capability",
			account: Account{Platform: PlatformAnthropic, Type: AccountTypeAPIKey, Status: StatusDisabled, Credentials: map[string]any{
				"model_mapping": map[string]any{"claude-opus-4-6": "claude-opus-4-6"},
			}},
			query: "claude-opus-4-6",
			want:  true,
		},
		{
			name: "per-model cooldown does not remove exact static capability",
			account: Account{Platform: PlatformAnthropic, Type: AccountTypeAPIKey, Status: StatusActive, Extra: map[string]any{
				"model_rate_limits": map[string]any{"claude-opus-4-6": map[string]any{"limit": 1}},
			}, Credentials: map[string]any{
				"model_mapping": map[string]any{"claude-opus-4-6": "claude-opus-4-6"},
			}},
			query: "claude-opus-4-6",
			want:  true,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			require.Equal(t, test.want, accountMatchesModelFilter(&test.account, test.query, catalog))
		})
	}
}

func TestAccountMatchesModelFilter_CustomPlatformCatalog(t *testing.T) {
	t.Cleanup(domain.ResetDynamicPlatforms)
	require.NoError(t, domain.SetDynamicPlatforms([]domain.PlatformSpec{
		{ID: "custom-provider", DisplayName: "Custom Provider", Gateway: domain.PlatformGatewayOpenAI, LiteLLMProvider: "customp"},
		{ID: "custom-no-provider", DisplayName: "Custom No Provider", Gateway: domain.PlatformGatewayOpenAI},
	}))
	catalog := fakePlatformModelCatalog{modelsByProvider: map[string][]string{
		"customp": {"custom-model-v1"},
	}}

	require.True(t, accountMatchesModelFilter(&Account{
		Platform: "custom-provider", Type: AccountTypeAPIKey,
	}, "custom-model-v1", catalog))
	require.False(t, accountMatchesModelFilter(&Account{
		Platform: "custom-provider", Type: AccountTypeAPIKey,
	}, "custom-model", catalog))
	require.False(t, accountMatchesModelFilter(&Account{
		Platform: "custom-no-provider", Type: AccountTypeAPIKey,
	}, "custom-model-v1", catalog))
	require.True(t, accountMatchesModelFilter(&Account{
		Platform: "custom-no-provider", Type: AccountTypeAPIKey,
		Credentials: map[string]any{"model_mapping": map[string]any{"custom-model": "upstream"}},
	}, "custom-model", catalog))
}

type modelFilterRepoStub struct {
	accountRepoStub
	accounts              []Account
	listAllCalls          int
	listWithFiltersCalls  int
	lastListAllSearch     string
	lastListAllPlatform   string
	lastListAllStatus     string
	lastListAllGroupID    int64
	lastListAllPrivacy    string
	lastListWithFiltersAt pagination.PaginationParams
}

func (s *modelFilterRepoStub) ListAllWithFilters(_ context.Context, platform, accountType, status, search string, groupID int64, privacyMode string) ([]Account, error) {
	s.listAllCalls++
	s.lastListAllPlatform = platform
	s.lastListAllSearch = search
	s.lastListAllStatus = status
	s.lastListAllGroupID = groupID
	s.lastListAllPrivacy = privacyMode
	out := make([]Account, 0, len(s.accounts))
	for _, account := range s.accounts {
		if search != "" && !containsFold(account.Name, search) {
			continue
		}
		out = append(out, account)
	}
	return out, nil
}

func (s *modelFilterRepoStub) ListWithFilters(_ context.Context, params pagination.PaginationParams, platform, accountType, status, search string, groupID int64, privacyMode string) ([]Account, *pagination.PaginationResult, error) {
	s.listWithFiltersCalls++
	s.lastListWithFiltersAt = params
	return nil, &pagination.PaginationResult{Total: 0}, nil
}

func containsFold(value, needle string) bool {
	return strings.Contains(strings.ToLower(value), strings.ToLower(needle))
}

func TestAdminService_ListAccounts_ModelFilterPaginationAndANDWithName(t *testing.T) {
	repo := &modelFilterRepoStub{accounts: []Account{
		{ID: 1, Name: "b-match", Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Status: StatusActive},
		{ID: 2, Name: "a-match", Platform: PlatformAnthropic, Type: AccountTypeAPIKey, Status: StatusActive},
		{ID: 3, Name: "c-match", Platform: PlatformOpenAI, Type: AccountTypeOAuth, Status: StatusActive},
		{ID: 4, Name: "unrelated", Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Status: StatusActive},
		{
			ID: 5, Name: "d-match", Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Status: StatusActive,
			Credentials: map[string]any{"model_mapping": map[string]any{"gpt-5.4-mini": "gpt-5.4-mini"}},
		},
	}}
	svc := &adminServiceImpl{accountRepo: repo}

	accounts, total, err := svc.ListAccounts(
		context.Background(), 2, 1, "", "", StatusActive, "match", "  gpt-5.4  ", 0, "", "name", "asc",
	)
	require.NoError(t, err)
	require.Equal(t, int64(2), total)
	require.Len(t, accounts, 1)
	require.Equal(t, int64(3), accounts[0].ID, "page 2 must contain the second exact model-matched, name-filtered row")
	require.Equal(t, 1, repo.listAllCalls)
	require.Zero(t, repo.listWithFiltersCalls)
	require.Equal(t, "match", repo.lastListAllSearch)
	require.Equal(t, StatusActive, repo.lastListAllStatus)

	fuzzyAccounts, fuzzyTotal, err := svc.ListAccounts(
		context.Background(), 1, 10, "", "", StatusActive, "match", "gpt", 0, "", "name", "asc",
	)
	require.NoError(t, err)
	require.Zero(t, fuzzyTotal)
	require.Empty(t, fuzzyAccounts)
}

func TestAdminService_ListAccounts_ModelFilterFallbackSortsBeforePaging(t *testing.T) {
	repo := &modelFilterRepoStub{accounts: []Account{
		{ID: 1, Name: "charlie", Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Status: StatusActive},
		{ID: 2, Name: "alpha", Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Status: StatusActive},
		{ID: 3, Name: "bravo", Platform: PlatformAnthropic, Type: AccountTypeAPIKey, Status: StatusActive},
	}}
	svc := &adminServiceImpl{accountRepo: repo}

	accounts, total, err := svc.ListAccounts(
		context.Background(), 2, 1, "", "", "", "", "gpt-5.4", 0, "", "name", "asc",
	)
	require.NoError(t, err)
	require.Equal(t, int64(2), total)
	require.Len(t, accounts, 1)
	require.Equal(t, int64(1), accounts[0].ID)
}

func TestAdminService_ListAccounts_EmptyAndWhitespaceModelKeepsOriginalSQLPath(t *testing.T) {
	for _, model := range []string{"", "   \t  "} {
		repo := &modelFilterRepoStub{}
		svc := &adminServiceImpl{accountRepo: repo}

		accounts, total, err := svc.ListAccounts(context.Background(), 2, 10, "", "", "", "name", model, 0, "", "id", "desc")
		require.NoError(t, err)
		require.Empty(t, accounts)
		require.Zero(t, total)
		require.Zero(t, repo.listAllCalls)
		require.Equal(t, 1, repo.listWithFiltersCalls)
		require.Equal(t, pagination.PaginationParams{Page: 2, PageSize: 10, SortBy: "id", SortOrder: "desc"}, repo.lastListWithFiltersAt)
	}
}

func TestAdminService_ListAccountsForSchedulerScoreFilter_ModelFilter(t *testing.T) {
	repo := &modelFilterRepoStub{accounts: []Account{
		{ID: 1, Name: "gpt", Platform: PlatformOpenAI, Type: AccountTypeOAuth, Status: StatusActive},
		{ID: 2, Name: "claude", Platform: PlatformAnthropic, Type: AccountTypeOAuth, Status: StatusActive},
	}}
	svc := &adminServiceImpl{accountRepo: repo}

	accounts, err := svc.ListAccountsForSchedulerScoreFilter(
		context.Background(), PlatformOpenAI, AccountTypeOAuth, StatusActive, "", "gpt-5.4", 0, "",
	)
	require.NoError(t, err)
	require.Len(t, accounts, 1)
	require.Equal(t, int64(1), accounts[0].ID)
	require.Equal(t, 1, repo.listAllCalls)
	require.Equal(t, PlatformOpenAI, repo.lastListAllPlatform)

	fuzzyAccounts, err := svc.ListAccountsForSchedulerScoreFilter(
		context.Background(), PlatformOpenAI, AccountTypeOAuth, StatusActive, "", "gpt-5", 0, "",
	)
	require.NoError(t, err)
	require.Empty(t, fuzzyAccounts)
}
