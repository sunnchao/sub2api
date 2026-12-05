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
		"moonshot":    {"kimi-k3", "kimi-k2.7-code"},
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
			name: "explicit mapping key fuzzy case insensitive",
			account: Account{Platform: PlatformAnthropic, Type: AccountTypeAPIKey, Credentials: map[string]any{
				"model_mapping": map[string]any{"Claude-Opus-4-6": "claude-opus-4-6-2025"},
			}},
			query: "OPUS",
			want:  true,
		},
		{
			name: "explicit mapping does not match target value",
			account: Account{Platform: PlatformAnthropic, Type: AccountTypeAPIKey, Credentials: map[string]any{
				"model_mapping": map[string]any{"client-alias": "claude-opus-4-6"},
			}},
			query: "claude-opus",
			want:  false,
		},
		{
			name: "explicit wildcard mapping matches full model",
			account: Account{Platform: PlatformAnthropic, Type: AccountTypeAPIKey, Credentials: map[string]any{
				"model_mapping": map[string]any{"claude-*": "claude-sonnet-4-6"},
			}},
			query: "claude-opus-4-6",
			want:  true,
		},
		{
			name: "explicit wildcard mapping matches fuzzy family fragment",
			account: Account{Platform: PlatformAnthropic, Type: AccountTypeAPIKey, Credentials: map[string]any{
				"model_mapping": map[string]any{"claude-*": "claude-sonnet-4-6"},
			}},
			query: "opus",
			want:  true,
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
			name:    "anthropic defaults match fuzzy model family",
			account: Account{Platform: PlatformAnthropic, Type: AccountTypeAPIKey},
			query:   "opus",
			want:    true,
		},
		{
			name:    "anthropic defaults include pricing catalog",
			account: Account{Platform: PlatformAnthropic, Type: AccountTypeAPIKey},
			query:   "catalog-only",
			want:    true,
		},
		{
			name:    "anthropic defaults reject unrelated fragment",
			account: Account{Platform: PlatformAnthropic, Type: AccountTypeAPIKey},
			query:   "totally-unrelated",
			want:    false,
		},
		{
			name: "bedrock resolves raw model id",
			account: Account{Platform: PlatformAnthropic, Type: AccountTypeBedrock, Credentials: map[string]any{
				"aws_region": "us-east-1",
			}},
			query: "us.anthropic.claude-opus-4-6-v1",
			want:  true,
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
			name:    "openai oauth accepts new family model not yet in catalog",
			account: Account{Platform: PlatformOpenAI, Type: AccountTypeOAuth},
			query:   "gpt-6.9-orbit",
			want:    true,
		},
		{
			name:    "openai api key keeps retired model support",
			account: Account{Platform: PlatformOpenAI, Type: AccountTypeAPIKey},
			query:   "gpt-5.5",
			want:    true,
		},
		{
			name: "openai passthrough without model filter ignores residual mapping",
			account: Account{Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Extra: map[string]any{
				"openai_passthrough": true,
			}, Credentials: map[string]any{
				"model_mapping": map[string]any{"claude-opus": "gpt-5.4"},
			}},
			query: "gpt-5.4",
			want:  true,
		},
		{
			name: "openai passthrough without model filter ignores residual mapping key",
			account: Account{Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Extra: map[string]any{
				"openai_passthrough": true,
			}, Credentials: map[string]any{
				"model_mapping": map[string]any{"claude-opus": "gpt-5.4"},
			}},
			query: "claude-opus",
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
			name:    "antigravity includes default mapping",
			account: Account{Platform: PlatformAntigravity, Type: AccountTypeOAuth},
			query:   "gemini-3.1-pro",
			want:    true,
		},
		{
			name:    "grok default mapping",
			account: Account{Platform: PlatformGrok, Type: AccountTypeOAuth},
			query:   "grok-4.7",
			want:    true,
		},
		{
			name:    "deepseek normalizes long context suffix",
			account: Account{Platform: PlatformDeepseek, Type: AccountTypeAPIKey},
			query:   "deepseek-v4-pro[1m]",
			want:    true,
		},
		{
			name:    "deepseek rejects unknown model",
			account: Account{Platform: PlatformDeepseek, Type: AccountTypeAPIKey},
			query:   "gpt-5.4",
			want:    false,
		},
		{
			name:    "opencode go defaults",
			account: Account{Platform: PlatformOpenCodeGo, Type: AccountTypeAPIKey},
			query:   "kimi-k3",
			want:    true,
		},
		{
			name:    "typesafe only supports jev latest",
			account: Account{Platform: PlatformTypeSafe, Type: AccountTypeAPIKey},
			query:   "jev-latest",
			want:    true,
		},
		{
			name:    "typesafe does not match other catalog entries",
			account: Account{Platform: PlatformTypeSafe, Type: AccountTypeAPIKey},
			query:   "claude-opus",
			want:    false,
		},
		{
			name:    "kimi uses pricing catalog",
			account: Account{Platform: PlatformKimi, Type: AccountTypeAPIKey},
			query:   "kimi-k2.7",
			want:    true,
		},
		{
			name:    "qwen uses pricing catalog",
			account: Account{Platform: PlatformQwen, Type: AccountTypeAPIKey},
			query:   "qwen3.8",
			want:    true,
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
			query:   "claude-opus",
			want:    false,
		},
		{
			name: "custom wildcard mapping still matches without fixed list",
			account: Account{Platform: PlatformCline, Type: AccountTypeAPIKey, Credentials: map[string]any{
				"model_mapping": map[string]any{"vendor/*": "upstream-model"},
			}},
			query: "vendor/model",
			want:  true,
		},
		{
			name: "inactive account still matches static capability",
			account: Account{Platform: PlatformAnthropic, Type: AccountTypeAPIKey, Status: StatusDisabled, Credentials: map[string]any{
				"model_mapping": map[string]any{"claude-opus-4-6": "claude-opus-4-6"},
			}},
			query: "opus",
			want:  true,
		},
		{
			name: "per-model cooldown does not remove static capability",
			account: Account{Platform: PlatformAnthropic, Type: AccountTypeAPIKey, Status: StatusActive, Extra: map[string]any{
				"model_rate_limits": map[string]any{"claude-opus-4-6": map[string]any{"limit": 1}},
			}, Credentials: map[string]any{
				"model_mapping": map[string]any{"claude-opus-4-6": "claude-opus-4-6"},
			}},
			query: "claude-opus",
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
	}, "custom-model", catalog))
	require.False(t, accountMatchesModelFilter(&Account{
		Platform: "custom-no-provider", Type: AccountTypeAPIKey,
	}, "custom-model", catalog))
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
	}}
	svc := &adminServiceImpl{accountRepo: repo}

	accounts, total, err := svc.ListAccounts(
		context.Background(), 2, 1, "", "", StatusActive, "match", "gpt", 0, "", "name", "asc",
	)
	require.NoError(t, err)
	require.Equal(t, int64(2), total)
	require.Len(t, accounts, 1)
	require.Equal(t, int64(3), accounts[0].ID, "page 2 must contain the second model-matched, name-filtered row")
	require.Equal(t, 1, repo.listAllCalls)
	require.Zero(t, repo.listWithFiltersCalls)
	require.Equal(t, "match", repo.lastListAllSearch)
	require.Equal(t, StatusActive, repo.lastListAllStatus)
}

func TestAdminService_ListAccounts_ModelFilterFallbackSortsBeforePaging(t *testing.T) {
	repo := &modelFilterRepoStub{accounts: []Account{
		{ID: 1, Name: "charlie", Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Status: StatusActive},
		{ID: 2, Name: "alpha", Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Status: StatusActive},
		{ID: 3, Name: "bravo", Platform: PlatformAnthropic, Type: AccountTypeAPIKey, Status: StatusActive},
	}}
	svc := &adminServiceImpl{accountRepo: repo}

	accounts, total, err := svc.ListAccounts(
		context.Background(), 2, 1, "", "", "", "", "gpt", 0, "", "name", "asc",
	)
	require.NoError(t, err)
	require.Equal(t, int64(2), total)
	require.Len(t, accounts, 1)
	require.Equal(t, int64(1), accounts[0].ID)
}

func TestAdminService_ListAccounts_EmptyModelKeepsOriginalSQLPath(t *testing.T) {
	repo := &modelFilterRepoStub{}
	svc := &adminServiceImpl{accountRepo: repo}

	accounts, total, err := svc.ListAccounts(context.Background(), 2, 10, "", "", "", "name", "", 0, "", "id", "desc")
	require.NoError(t, err)
	require.Empty(t, accounts)
	require.Zero(t, total)
	require.Zero(t, repo.listAllCalls)
	require.Equal(t, 1, repo.listWithFiltersCalls)
	require.Equal(t, pagination.PaginationParams{Page: 2, PageSize: 10, SortBy: "id", SortOrder: "desc"}, repo.lastListWithFiltersAt)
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
}
