//go:build unit

package service

import (
	"context"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/stretchr/testify/require"
)

type platformChangeAccountRepo struct {
	AccountRepository
	account       Account
	groupAccounts []Account
	settings      AccountBillingSettingsUpdate
}

func (r *platformChangeAccountRepo) GetByID(context.Context, int64) (*Account, error) {
	account := r.account
	return &account, nil
}

func (r *platformChangeAccountRepo) ListByGroup(context.Context, int64) ([]Account, error) {
	return r.groupAccounts, nil
}

func (r *platformChangeAccountRepo) UpdateWithAccountBillingSettings(_ context.Context, account *Account, settings AccountBillingSettingsUpdate) error {
	r.settings = settings
	r.account = *account
	if settings.GroupIDs != nil {
		r.account.GroupIDs = *settings.GroupIDs
	}
	return nil
}

func TestUpdateAccountPlatformClearsBindingsAndKeepsPortableSettings(t *testing.T) {
	mapping := map[string]any{"public-model": "upstream-model", "allowed-model": "allowed-model"}
	repo := &platformChangeAccountRepo{account: Account{
		ID: 17, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Schedulable: true,
		GroupIDs: []int64{1, 2},
		Credentials: map[string]any{
			"api_key": "test-key", "base_url": "https://api.openai.com/v1/", "model_mapping": mapping,
			"pool_mode": true, "account_scheduling_threshold": 80, "intercept_warmup_requests": true,
			credKeyHeaderOverrideEnabled: true, credKeyHeaderOverrides: map[string]any{"x-relay": "test"},
			openAIEndpointCapabilitiesCredentialKey: []any{"embeddings"},
		},
		Extra: map[string]any{
			"openai_passthrough": true, "openai_responses_supported": false, "quota_limit": 300.0,
			UpstreamModelMetadataExtraKey: map[string]any{}, UpstreamBillingProbeExtraKey: map[string]any{},
		},
	}}
	svc := &adminServiceImpl{accountRepo: repo}
	account, err := svc.UpdateAccount(context.Background(), 17, &UpdateAccountInput{Platform: ptrString(PlatformGemini)})
	require.NoError(t, err)
	require.Equal(t, PlatformOpenAI, repo.settings.ExpectedPlatform)
	require.NotNil(t, repo.settings.GroupIDs)
	require.Empty(t, account.GroupIDs)
	require.True(t, account.Schedulable)
	require.Equal(t, PlatformGemini, account.Platform)
	require.Equal(t, AccountTypeAPIKey, account.Type)
	require.Equal(t, map[string]any{
		"api_key": "test-key", "base_url": "https://generativelanguage.googleapis.com", "model_mapping": mapping,
		"pool_mode": true, "account_scheduling_threshold": 80, "intercept_warmup_requests": true,
	}, account.Credentials)
	require.Equal(t, map[string]any{"quota_limit": 300.0}, account.Extra)
}

func TestUpdateAccountPlatformValidatesBindingsAgainstTarget(t *testing.T) {
	ctx := context.Background()
	repo := &platformChangeAccountRepo{
		account:       Account{ID: 17, Platform: PlatformOpenAI, Type: AccountTypeAPIKey},
		groupAccounts: []Account{{ID: 18, Platform: PlatformAntigravity}},
	}
	svc := &adminServiceImpl{accountRepo: repo, groupRepo: &groupRepoStubForAdmin{getByIDByID: map[int64]*Group{
		1: {ID: 1, Platform: PlatformOpenAI},
		2: {ID: 2, Platform: PlatformComposite},
	}}}
	input := &UpdateAccountInput{Platform: ptrString(PlatformAnthropic), GroupIDs: &[]int64{1}}
	_, err := svc.UpdateAccount(ctx, 17, input)
	require.Equal(t, "ACCOUNT_GROUP_PLATFORM_MISMATCH", infraerrors.Reason(err))
	require.Equal(t, PlatformOpenAI, repo.account.Platform)

	input.GroupIDs = &[]int64{2}
	_, err = svc.UpdateAccount(ctx, 17, input)
	var mixedErr *MixedChannelError
	require.ErrorAs(t, err, &mixedErr)
	require.Equal(t, "Anthropic", mixedErr.CurrentPlatform)
	input.SkipMixedChannelCheck = true
	account, err := svc.UpdateAccount(ctx, 17, input)
	require.NoError(t, err)
	require.Equal(t, []int64{2}, account.GroupIDs)
}

func TestUpdateAccountPlatformRejectsUnsupportedSourcesAndTargets(t *testing.T) {
	require.NoError(t, domain.SetDynamicPlatforms([]domain.PlatformSpec{
		{ID: "disabled_relay", DisplayName: "Disabled relay", Disabled: true},
		{ID: "enabled_relay", DisplayName: "Enabled relay"},
	}))
	t.Cleanup(domain.ResetDynamicPlatforms)
	parentID := int64(9)
	for _, account := range []Account{
		{Platform: PlatformOpenAI, Type: AccountTypeOAuth},
		{Platform: PlatformAntigravity, Type: AccountTypeAPIKey},
		{Platform: PlatformOpenAI, Type: AccountTypeAPIKey, ParentAccountID: &parentID},
	} {
		require.Error(t, validateAccountPlatformChange(&account, PlatformGemini, ""))
	}
	account := &Account{Platform: PlatformOpenAI, Type: AccountTypeAPIKey}
	for _, platform := range []string{"", "unknown", PlatformAntigravity, PlatformComposite, "disabled_relay"} {
		require.Error(t, validateAccountPlatformChange(account, platform, ""), platform)
	}
	require.Error(t, validateAccountPlatformChange(account, PlatformGemini, AccountTypeServiceAccount))
	require.NoError(t, validateAccountPlatformChange(account, "enabled_relay", ""))
}

func TestAccountPlatformChangeCarriesRelayIntoNativeProtocol(t *testing.T) {
	source := &Account{Platform: PlatformAnthropic, Type: AccountTypeAPIKey, Credentials: map[string]any{
		"base_url": "https://relay.example/claude", "api_key": "test-key",
		credKeyHeaderOverrides: map[string]any{"x-relay": "test"},
	}}
	credentials := credentialsForAccountPlatformChange(source, PlatformKimi, nil)
	require.Equal(t, AccountModePayG, credentials["account_mode"])
	require.Equal(t, APIProtocolAdaptive, credentials["api_protocol"])
	require.Equal(t, "test-key", credentials["api_key"])
	require.Contains(t, credentials, credKeyHeaderOverrides)
	require.Equal(t, map[string]any{
		APIProtocolAnthropic:       "https://relay.example/claude",
		APIProtocolChatCompletions: DefaultKimiPayGBaseURL,
		APIProtocolResponses:       DefaultKimiPayGBaseURL,
	}, credentials["api_base_urls"])
}
