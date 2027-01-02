package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"time"
)

// OAuthRefreshExecutor 各平台实现的 OAuth 刷新执行器
// TokenRefresher 接口的超集：增加了 CacheKey 方法用于分布式锁
type OAuthRefreshExecutor interface {
	TokenRefresher

	// CacheKey 返回用于分布式锁的缓存键（与 TokenProvider 使用的一致）
	CacheKey(account *Account) string
}

// GrokOAuthRefreshSuccessRepository is the persistence boundary for a
// provider-issued Grok credential rotation. Implementations must compare the
// complete credential document and proxy used by the upstream attempt, and
// atomically publish scheduler invalidation with a successful update.
type GrokOAuthRefreshSuccessRepository interface {
	UpdateGrokOAuthCredentialsIfUnchanged(
		ctx context.Context,
		id int64,
		expectedCredentials map[string]any,
		expectedProxyID *int64,
		credentials map[string]any,
	) (bool, error)
}

type OpenAIOAuthRefreshSuccessRepository interface {
	UpdateOpenAIOAuthCredentialsIfUnchanged(ctx context.Context, id int64, expectedCredentials map[string]any, expectedProxyID *int64, credentials map[string]any) (bool, error)
}

// OAuthRefreshCredentialsCASRepository conditionally updates OAuth/setup-token
// credentials for non-Grok/non-OpenAI OAuth platforms (Gemini, Antigravity,
// Anthropic oauth/setup-token, etc.) only while platform, type, credentials,
// and proxy match the expected snapshot, so concurrent model_mapping edits are
// never overwritten or resurrected and account types are never crossed.
type OAuthRefreshCredentialsCASRepository interface {
	UpdateOAuthCredentialsIfUnchanged(
		ctx context.Context,
		id int64,
		platform string,
		expectedType string,
		expectedCredentials map[string]any,
		expectedProxyID *int64,
		credentials map[string]any,
	) (bool, error)
}

// AccountProjectIDBackfillRepository conditionally patches missing project_id
// (and optional tier_id) inside accounts.credentials via jsonb_set while
// verifying the stored OAuth identity/token version did not change concurrently.
type AccountProjectIDBackfillRepository interface {
	BackfillOAuthProjectIDIfMissing(
		ctx context.Context,
		id int64,
		platform string,
		expectedAccessToken string,
		expectedRefreshToken string,
		expectedTokenVersion int64,
		projectID string,
		tierID string,
	) (bool, error)
}

func isAllowedOAuthRefreshCASPlatformType(platform, accountType string) bool {
	switch platform {
	case PlatformAnthropic:
		return accountType == AccountTypeOAuth || accountType == AccountTypeSetupToken
	case PlatformOpenAI, PlatformGemini, PlatformAntigravity, PlatformGrok:
		return accountType == AccountTypeOAuth
	default:
		return false
	}
}

const (
	defaultRefreshLockTTL                   = 60 * time.Second
	defaultRefreshLockReleaseTimeout        = 2 * time.Second
	defaultRefreshPostPersistCleanupTimeout = 2 * time.Second
	defaultOpenAIRefreshPersistTimeout      = 10 * time.Second
	// Repository snapshot propagation uses its own detached timeout after CAS.
	defaultRefreshRepositorySyncTimeout = 2 * time.Second
)

var (
	errOAuthRefreshAccountRereadFailed = errors.New("oauth refresh account reread failed")
	errOAuthRefreshAccountStateChanged = errors.New("oauth refresh account state changed")
	errOAuthRefreshCredentialPersist   = errors.New("oauth refresh credential persistence failed")
)

type oauthRefreshRequestPathKey struct{}

func withOAuthRefreshRequestPath(ctx context.Context) context.Context {
	return context.WithValue(ctx, oauthRefreshRequestPathKey{}, true)
}

func isOAuthRefreshRequestPath(ctx context.Context) bool {
	requestPath, _ := ctx.Value(oauthRefreshRequestPathKey{}).(bool)
	return requestPath
}

type contextMutex struct {
	token chan struct{}
}

// Keep the request-path credential mutation lock API introduced by #4212
// while sharing the context-aware mutex implementation used by pool refresh.
type oauthRefreshLocalLock = contextMutex

func newOAuthRefreshLocalLock() *oauthRefreshLocalLock {
	return newContextMutex()
}

type oauthRefreshStateUnavailableError struct {
	err error
}

func (e *oauthRefreshStateUnavailableError) Error() string {
	return "OAuth refresh account state is unavailable"
}

func (e *oauthRefreshStateUnavailableError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.err
}

func newContextMutex() *contextMutex {
	return &contextMutex{token: make(chan struct{}, 1)}
}

func (m *contextMutex) Lock(ctx context.Context) error {
	select {
	case m.token <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (m *contextMutex) Unlock() {
	<-m.token
}

// OAuthRefreshResult 统一刷新结果
type OAuthRefreshResult struct {
	Refreshed      bool           // 实际执行了刷新
	NewCredentials map[string]any // 刷新后的 credentials（nil 表示未刷新）
	Account        *Account       // 成功时为最新 account；刷新错误时为实际尝试的凭据快照
	LockHeld       bool           // 锁被其他 worker 持有（未执行刷新）
}

func snapshotOAuthRefreshAccount(account *Account) *Account {
	if account == nil {
		return nil
	}
	snapshot := *account
	snapshot.Credentials = deepCopyAnyMap(account.Credentials)
	if account.ProxyID != nil {
		proxyID := *account.ProxyID
		snapshot.ProxyID = &proxyID
	}
	return &snapshot
}

// mergeOAuthCredentialDiff applies only keys added, modified, or removed by
// rotatedCreds relative to attemptedCreds onto currentCreds, preserving any
// concurrent edits to unrelated business fields such as model_mapping.
func mergeOAuthCredentialDiff(attemptedCreds, currentCreds, rotatedCreds map[string]any) map[string]any {
	merged := deepCopyAnyMap(currentCreds)
	if merged == nil {
		merged = make(map[string]any, len(rotatedCreds))
	}
	for key, value := range rotatedCreds {
		previous, exists := attemptedCreds[key]
		if !exists || !reflect.DeepEqual(previous, value) {
			merged[key] = deepCopyAnyValue(value)
		}
	}
	for key := range attemptedCreds {
		if _, exists := rotatedCreds[key]; !exists {
			// Never delete business config like model_mapping or any field modified
			// concurrently when an executor only returns rotated auth fields.
			if key == "model_mapping" {
				continue
			}
			if curVal, curExists := currentCreds[key]; curExists && !reflect.DeepEqual(curVal, attemptedCreds[key]) {
				continue
			}
			delete(merged, key)
		}
	}
	return merged
}

func grokOAuthIdentityUnchanged(attempted, current *Account) bool {
	if attempted == nil || current == nil {
		return false
	}
	if current.Platform != PlatformGrok || current.Type != AccountTypeOAuth {
		return false
	}
	if !reflect.DeepEqual(current.ProxyID, attempted.ProxyID) {
		return false
	}
	return current.GetGrokRefreshToken() == attempted.GetGrokRefreshToken() &&
		current.GetGrokAccessToken() == attempted.GetGrokAccessToken() &&
		current.GetCredentialAsInt64("_token_version") == attempted.GetCredentialAsInt64("_token_version") &&
		current.GetCredential("sso") == attempted.GetCredential("sso") &&
		current.GetCredential("sso_token") == attempted.GetCredential("sso_token") &&
		current.GetCredential("xai_user_id") == attempted.GetCredential("xai_user_id") &&
		current.GetCredential("client_id") == attempted.GetCredential("client_id") &&
		current.GetCredential("sub") == attempted.GetCredential("sub") &&
		current.GetCredential("team_id") == attempted.GetCredential("team_id") &&
		current.GetCredential("email") == attempted.GetCredential("email") &&
		current.GetCredential("user_id") == attempted.GetCredential("user_id")
}

func genericOAuthIdentityUnchanged(attempted, current *Account) bool {
	if attempted == nil || current == nil {
		return false
	}
	if attempted.IsGrokOAuth() {
		return grokOAuthIdentityUnchanged(attempted, current)
	}
	if current.Platform != attempted.Platform || current.Type != attempted.Type ||
		current.IsCredentialShadow() != attempted.IsCredentialShadow() {
		return false
	}
	return current.GetCredential("refresh_token") == attempted.GetCredential("refresh_token") &&
		current.GetCredential("access_token") == attempted.GetCredential("access_token") &&
		current.GetCredentialAsInt64("_token_version") == attempted.GetCredentialAsInt64("_token_version") &&
		current.GetCredential("email") == attempted.GetCredential("email") &&
		current.GetCredential("sub") == attempted.GetCredential("sub") &&
		current.GetCredential("oauth_type") == attempted.GetCredential("oauth_type") &&
		current.GetCredential("client_id") == attempted.GetCredential("client_id") &&
		current.GetCredential("client_secret") == attempted.GetCredential("client_secret")
}

// stripReadOnlyDiscoveredGeminiMetadata restores all auto-discovered Gemini
// metadata fields (project_id, tier_id, drive_*) in the persisted payload to
// their exact pre-refresh state (preserving existing values, empty strings, or
// absent keys) when a Gemini refresh runs inside a read-only diagnostic test
// context. Discovered values are returned in overlay so the caller's in-memory
// request snapshot still uses them for routing without mutating the DB row.
func stripReadOnlyDiscoveredGeminiMetadata(
	ctx context.Context,
	attempted *Account,
	rotated map[string]any,
) (persistCreds map[string]any, overlay map[string]any) {
	if !isAccountTestReadOnly(ctx) || attempted == nil || attempted.Platform != PlatformGemini || rotated == nil {
		return rotated, nil
	}
	discoveryKeys := []string{
		"project_id",
		"tier_id",
		"drive_storage_limit",
		"drive_storage_usage",
		"drive_tier_updated_at",
	}
	for _, key := range discoveryKeys {
		origVal, origExists := attempted.Credentials[key]
		rotVal, rotExists := rotated[key]
		if origExists == rotExists && reflect.DeepEqual(origVal, rotVal) {
			continue
		}
		if persistCreds == nil {
			persistCreds = deepCopyAnyMap(rotated)
		}
		if origExists {
			persistCreds[key] = deepCopyAnyValue(origVal)
		} else {
			delete(persistCreds, key)
		}
		if rotExists && rotVal != nil {
			if str, isStr := rotVal.(string); !isStr || strings.TrimSpace(str) != "" {
				if overlay == nil {
					overlay = make(map[string]any)
				}
				overlay[key] = deepCopyAnyValue(rotVal)
			}
		}
	}
	if persistCreds == nil {
		return rotated, nil
	}
	return persistCreds, overlay
}

// OAuthRefreshAPI 统一的 OAuth Token 刷新入口
// 封装分布式锁、进程内互斥锁、DB 重读、已刷新检查、竞争恢复等通用逻辑
type OAuthRefreshAPI struct {
	accountRepo AccountRepository
	tokenCache  GeminiTokenCache // 可选，nil = 无分布式锁
	lockTTL     time.Duration
	localLocks  sync.Map // key: cacheKey string -> value: *contextMutex
}

// NewOAuthRefreshAPI 创建统一刷新 API
// 可选传入 lockTTL 覆盖默认的 60s 分布式锁 TTL
func NewOAuthRefreshAPI(accountRepo AccountRepository, tokenCache GeminiTokenCache, lockTTL ...time.Duration) *OAuthRefreshAPI {
	ttl := defaultRefreshLockTTL
	if len(lockTTL) > 0 && lockTTL[0] > 0 {
		ttl = lockTTL[0]
	}
	return &OAuthRefreshAPI{
		accountRepo: accountRepo,
		tokenCache:  tokenCache,
		lockTTL:     ttl,
	}
}

// getLocalLock 返回指定 cacheKey 的进程内互斥锁
func (api *OAuthRefreshAPI) getLocalLock(cacheKey string) *contextMutex {
	actual, _ := api.localLocks.LoadOrStore(cacheKey, newContextMutex())
	mu, ok := actual.(*contextMutex)
	if !ok {
		mu = newContextMutex()
		api.localLocks.Store(cacheKey, mu)
	}
	return mu
}

// RefreshIfNeeded 在分布式锁保护下按需刷新 OAuth token
//
// 流程:
//  1. 获取分布式锁
//  2. 从 DB 重读最新 account（防止使用过时的 refresh_token）
//  3. 二次检查是否仍需刷新
//  4. 调用 executor.Refresh() 执行平台特定刷新逻辑
//  5. 设置 _token_version + 更新 DB
//  6. 释放锁
func (api *OAuthRefreshAPI) RefreshIfNeeded(
	ctx context.Context,
	account *Account,
	executor OAuthRefreshExecutor,
	refreshWindow time.Duration,
) (*OAuthRefreshResult, error) {
	if api == nil || api.accountRepo == nil {
		return nil, errors.New("oauth refresh account repository is not configured")
	}
	if account == nil {
		return nil, errors.New("oauth refresh account is nil")
	}
	if executor == nil {
		return nil, errors.New("oauth refresh executor is nil")
	}
	requestPath := isOAuthRefreshRequestPath(ctx)
	cacheKey := executor.CacheKey(account)

	// 0. 获取进程内互斥锁（防止同一进程内的并发刷新竞争）
	localMu := api.getLocalLock(cacheKey)
	if err := localMu.Lock(ctx); err != nil {
		return nil, fmt.Errorf("oauth refresh local lock: %w", err)
	}
	defer localMu.Unlock()

	// 1. 获取分布式锁
	if api.tokenCache != nil {
		acquired, lockErr := api.tokenCache.AcquireRefreshLock(ctx, cacheKey, api.lockTTL)
		if lockErr != nil {
			// Redis 错误，降级为无锁刷新（进程内互斥锁仍生效）
			slog.Warn("oauth_refresh_lock_failed_degraded",
				"account_id", account.ID,
				"cache_key", cacheKey,
				"error", lockErr,
			)
		} else if !acquired {
			// 锁被其他 worker 持有
			return &OAuthRefreshResult{LockHeld: true}, nil
		} else {
			defer api.releaseRefreshLock(ctx, cacheKey)
			if account.Platform == PlatformOpenAI && account.Type == AccountTypeOAuth {
				// Reserve lease time for the irreversible rotation's detached save,
				// cache invalidation and lock release, including request-path calls.
				budget := api.lockTTL - defaultOpenAIRefreshPersistTimeout - defaultRefreshRepositorySyncTimeout - defaultRefreshPostPersistCleanupTimeout - defaultRefreshLockReleaseTimeout - maxTokenRefreshLockSafetyMargin
				if budget <= 0 {
					return nil, &providerConfigurationRefreshError{err: errors.New("OpenAI OAuth refresh lock lease is too short for credential persistence")}
				}
				var cancel context.CancelFunc
				ctx, cancel = context.WithTimeout(ctx, budget)
				defer cancel()
			}
		}
	}

	// 2. 从 DB 重读最新 account（锁保护下，确保使用最新的 refresh_token）
	freshAccount, err := api.accountRepo.GetByID(ctx, account.ID)
	if err != nil {
		if requestPath {
			return nil, fmt.Errorf("%w: %v", errOAuthRefreshAccountRereadFailed, err)
		}
		return nil, &oauthRefreshStateUnavailableError{err: err}
	}
	if freshAccount == nil {
		if requestPath {
			return nil, fmt.Errorf("%w: account not found", errOAuthRefreshAccountStateChanged)
		}
		return nil, &oauthRefreshStateUnavailableError{err: fmt.Errorf("account not found")}
	}
	if freshAccount.ID != account.ID {
		return nil, fmt.Errorf("%w: account identity mismatch", errOAuthRefreshAccountRereadFailed)
	}
	if !freshAccount.IsActive() {
		if requestPath {
			return nil, fmt.Errorf("%w: account is not active", errOAuthRefreshAccountStateChanged)
		}
		return &OAuthRefreshResult{Account: freshAccount}, nil
	}
	if requestPath && freshAccount.Platform == PlatformGrok {
		if eligibilityErr := grokOAuthRequestAccountEligibilityError(freshAccount); eligibilityErr != nil {
			return nil, withGrokCredentialFailureSnapshot(eligibilityErr, freshAccount)
		}
	}
	if !executor.CanRefresh(freshAccount) {
		if requestPath && freshAccount.IsGrokOAuth() && strings.TrimSpace(freshAccount.GetGrokRefreshToken()) == "" {
			return nil, withGrokCredentialFailureSnapshot(errGrokOAuthRefreshTokenMissing, freshAccount)
		}
		if requestPath {
			return nil, fmt.Errorf("%w: account is no longer refreshable", errOAuthRefreshAccountStateChanged)
		}
		return &OAuthRefreshResult{Account: freshAccount}, nil
	}

	// 3. 二次检查是否仍需刷新（另一条路径可能已刷新）
	if !executor.NeedsRefresh(freshAccount, refreshWindow) {
		return &OAuthRefreshResult{
			Account: freshAccount,
		}, nil
	}

	// 4. 执行平台特定刷新逻辑
	attemptedAccount := snapshotOAuthRefreshAccount(freshAccount)
	newCredentials, refreshErr := executor.Refresh(ctx, freshAccount)
	if refreshErr == nil && hasOpenAIRefreshCredentials(attemptedAccount, newCredentials) {
		// The upstream rotation is irreversible. Cancellation of optional
		// enrichment must not discard its result or cause an old-token retry.
		durableAccount, applied, persistErr := persistOpenAIRefreshCredentials(ctx, api.accountRepo, attemptedAccount, newCredentials)
		if applied && api.tokenCache != nil {
			cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), defaultRefreshPostPersistCleanupTimeout)
			defer cancel()
			if err := api.tokenCache.DeleteAccessToken(cleanupCtx, cacheKey); err != nil {
				slog.Warn("oauth_refresh_post_persist_cache_delete_failed", "account_id", account.ID, "error", err)
			}
		}
		if persistErr != nil {
			return nil, persistErr
		}
		result := &OAuthRefreshResult{Refreshed: applied, Account: durableAccount}
		if applied {
			result.NewCredentials = newCredentials
		}
		return result, nil
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		// A provider implementation may ignore cancellation and return late
		// credentials. Never persist them after the attempt/cycle boundary.
		return nil, ctxErr
	}
	if refreshErr != nil {
		// 竞争恢复：invalid_grant 可能是另一个 worker 已消费了旧 refresh_token
		// 重新读取 DB，如果 refresh_token 已更新则说明是竞争，返回成功
		if isInvalidGrantError(refreshErr) {
			if recoveredAccount, recovered := api.tryRecoverFromRefreshRace(ctx, freshAccount); recovered {
				if requestPath && recoveredAccount.Platform == PlatformGrok {
					if eligibilityErr := grokOAuthRequestAccountEligibilityError(recoveredAccount); eligibilityErr != nil {
						return nil, withGrokCredentialFailureSnapshot(eligibilityErr, recoveredAccount)
					}
				}
				slog.Info("oauth_refresh_race_recovered",
					"account_id", freshAccount.ID,
					"platform", freshAccount.Platform,
				)
				return &OAuthRefreshResult{
					Account: recoveredAccount,
				}, nil
			}
		}
		// Preserve the exact account snapshot used by the failed upstream call.
		// Callers can then conditionally mutate only that credential version and
		// avoid quarantining a concurrently reauthorized account.
		result := &OAuthRefreshResult{Account: attemptedAccount}
		if requestPath && attemptedAccount.Platform == PlatformGrok {
			return result, withGrokCredentialFailureSnapshot(refreshErr, attemptedAccount)
		}
		return result, refreshErr
	}

	// 5. 设置版本号 + 更新 DB
	if newCredentials != nil {
		newCredentials["_token_version"] = time.Now().UnixMilli()
		if freshAccount.IsGrokOAuth() {
			conditionalRepo, ok := api.accountRepo.(GrokOAuthRefreshSuccessRepository)
			if !ok {
				return nil, &providerConfigurationRefreshError{
					err: fmt.Errorf("grok OAuth refresh success CAS repository is not configured"),
				}
			}
			expected := attemptedAccount
			replacement := newCredentials
			persisted := false
			for saveAttempt := 0; saveAttempt < 3; saveAttempt++ {
				applied, updateErr := conditionalRepo.UpdateGrokOAuthCredentialsIfUnchanged(
					ctx,
					freshAccount.ID,
					expected.Credentials,
					expected.ProxyID,
					replacement,
				)
				if updateErr != nil {
					slog.Error("oauth_refresh_update_failed",
						"account_id", freshAccount.ID,
						"platform", freshAccount.Platform,
						"error", updateErr,
					)
					// The provider may have rotated and consumed the refresh token.
					// Retrying after an ambiguous local persistence result can turn a
					// healthy account into invalid_grant, so contain this provider cycle.
					return nil, &providerCycleContainmentRefreshError{
						err: fmt.Errorf("OAuth refresh succeeded but credential persistence failed: %w", updateErr),
					}
				}
				if applied {
					persisted = true
					newCredentials = replacement
					break
				}
				currentAccount, readErr := api.accountRepo.GetByID(ctx, freshAccount.ID)
				if readErr != nil || currentAccount == nil {
					if readErr == nil {
						readErr = fmt.Errorf("account not found after Grok OAuth success CAS miss")
					}
					return nil, &providerCycleContainmentRefreshError{
						err: fmt.Errorf("grok OAuth success CAS lost and current state is unavailable: %w", readErr),
					}
				}
				if !grokOAuthIdentityUnchanged(attemptedAccount, currentAccount) {
					slog.Info("oauth_refresh_success_cas_skipped_stale_credentials",
						"account_id", freshAccount.ID,
						"platform", freshAccount.Platform,
					)
					return &OAuthRefreshResult{Account: currentAccount}, nil
				}
				// Non-auth settings (such as model_mapping) changed concurrently while
				// upstream rotated the token. Merge only this rotation's credential
				// delta onto the latest row and retry CAS so the fresh token is kept
				// without resurrecting removed models.
				expected = snapshotOAuthRefreshAccount(currentAccount)
				replacement = mergeOAuthCredentialDiff(attemptedAccount.Credentials, currentAccount.Credentials, newCredentials)
			}
			if !persisted {
				return nil, &providerCycleContainmentRefreshError{
					err: fmt.Errorf("grok OAuth credentials changed repeatedly during persistence"),
				}
			}
			durableAccount, readErr := api.loadGrokDurableAccountAfterPersist(ctx, cacheKey, freshAccount.ID)
			if readErr != nil || durableAccount == nil {
				if readErr == nil {
					readErr = fmt.Errorf("account not found after Grok OAuth success CAS")
				}
				return nil, &providerCycleContainmentRefreshError{
					err: fmt.Errorf("grok OAuth success persisted but durable account state is unavailable: %w", readErr),
				}
			}
			// The CAS changes credentials only. A concurrent admin or scheduler
			// mutation may have changed status, schedulability, or cooldown fields
			// while the provider call was in flight. Return the durable row so
			// post-refresh cache publication cannot restore that stale snapshot.
			freshAccount = durableAccount
		} else {
			persistCreds, readOnlyOverlay := stripReadOnlyDiscoveredGeminiMetadata(ctx, attemptedAccount, newCredentials)
			durableAccount, mergedCreds, applied, updateErr := persistGenericOAuthRefreshCredentials(ctx, api.accountRepo, attemptedAccount, persistCreds)
			if updateErr != nil {
				slog.Error("oauth_refresh_update_failed",
					"account_id", freshAccount.ID,
					"error", updateErr,
				)
				return nil, fmt.Errorf("%w: %v", errOAuthRefreshCredentialPersist, updateErr)
			}
			if !applied {
				return &OAuthRefreshResult{Account: durableAccount}, nil
			}
			if len(readOnlyOverlay) > 0 {
				freshAccount = snapshotOAuthRefreshAccount(durableAccount)
				if freshAccount.Credentials == nil {
					freshAccount.Credentials = make(map[string]any, len(readOnlyOverlay))
				}
				mergedCreds = deepCopyAnyMap(mergedCreds)
				if mergedCreds == nil {
					mergedCreds = make(map[string]any, len(readOnlyOverlay))
				}
				for k, v := range readOnlyOverlay {
					freshAccount.Credentials[k] = deepCopyAnyValue(v)
					mergedCreds[k] = deepCopyAnyValue(v)
				}
			} else {
				freshAccount = durableAccount
			}
			newCredentials = mergedCreds
		}
	}

	if requestPath && freshAccount.Platform == PlatformGrok {
		if eligibilityErr := grokOAuthRequestAccountEligibilityError(freshAccount); eligibilityErr != nil {
			return nil, withGrokCredentialFailureSnapshot(eligibilityErr, freshAccount)
		}
	}

	return &OAuthRefreshResult{
		Refreshed:      true,
		NewCredentials: newCredentials,
		Account:        freshAccount,
	}, nil
}

func hasOpenAIRefreshCredentials(account *Account, credentials map[string]any) bool {
	if account == nil || account.Platform != PlatformOpenAI || account.Type != AccountTypeOAuth ||
		account.IsCredentialShadow() || account.IsOpenAIPersonalAccessToken() {
		return false
	}
	accessToken, _ := credentials["access_token"].(string)
	refreshToken, _ := credentials["refresh_token"].(string)
	return strings.TrimSpace(accessToken) != "" && strings.TrimSpace(refreshToken) != ""
}

func persistOpenAIRefreshCredentials(parent context.Context, repo AccountRepository, attempted *Account, credentials map[string]any) (*Account, bool, error) {
	conditionalRepo, ok := repo.(OpenAIOAuthRefreshSuccessRepository)
	if !ok {
		return nil, false, &providerConfigurationRefreshError{err: errors.New("OpenAI OAuth refresh success CAS repository is not configured")}
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(parent), defaultOpenAIRefreshPersistTimeout)
	defer cancel()
	credentials["_token_version"] = time.Now().UnixMilli()
	expected := attempted
	replacement := credentials
	for saveAttempt := 0; saveAttempt < 3; saveAttempt++ {
		applied, err := conditionalRepo.UpdateOpenAIOAuthCredentialsIfUnchanged(ctx, attempted.ID, expected.Credentials, expected.ProxyID, replacement)
		if err != nil {
			return nil, false, &providerCycleContainmentRefreshError{err: fmt.Errorf("%w: %v", errOAuthRefreshCredentialPersist, err)}
		}
		// Read the durable row rather than publishing the pre-refresh scheduling
		// snapshot; an administrator may have changed the account while we waited.
		current, err := repo.GetByID(ctx, attempted.ID)
		if err != nil || current == nil || current.ID != attempted.ID {
			return nil, applied, &providerCycleContainmentRefreshError{err: fmt.Errorf("%w: durable account unavailable after OpenAI refresh", errOAuthRefreshCredentialPersist)}
		}
		if applied {
			return current, true, nil
		}
		if current.Platform != PlatformOpenAI || current.Type != AccountTypeOAuth ||
			current.IsCredentialShadow() || current.IsOpenAIPersonalAccessToken() ||
			current.GetCredential("refresh_token") != attempted.GetCredential("refresh_token") ||
			current.GetCredential("access_token") != attempted.GetCredential("access_token") ||
			current.GetCredentialAsInt64("_token_version") != attempted.GetCredentialAsInt64("_token_version") {
			return current, false, nil
		}
		// A proxy or non-token setting edit must not discard a completed rotation.
		// Reapply only this refresh's credential changes to the newest snapshot.
		expected = snapshotOAuthRefreshAccount(current)
		replacement = mergeOAuthCredentialDiff(attempted.Credentials, current.Credentials, credentials)
	}
	return nil, false, &providerCycleContainmentRefreshError{err: fmt.Errorf("%w: OpenAI credentials changed repeatedly during persistence", errOAuthRefreshCredentialPersist)}
}

// persistGenericOAuthRefreshCredentials persists OAuth refresh output for
// platforms such as Gemini, Antigravity, and Anthropic without resurrecting
// concurrently modified non-auth fields (e.g., removed model_mapping entries).
func persistGenericOAuthRefreshCredentials(
	ctx context.Context,
	repo AccountRepository,
	attempted *Account,
	rotated map[string]any,
) (*Account, map[string]any, bool, error) {
	if repo == nil || attempted == nil {
		return attempted, rotated, true, nil
	}
	if attempted.IsCredentialShadow() {
		return attempted, nil, false, nil
	}
	if conditionalRepo, ok := repo.(OAuthRefreshCredentialsCASRepository); ok {
		if !isAllowedOAuthRefreshCASPlatformType(attempted.Platform, attempted.Type) {
			return nil, nil, false, fmt.Errorf("unsupported OAuth CAS platform/type combination: %s/%s", attempted.Platform, attempted.Type)
		}
		expected := attempted
		replacement := rotated
		for saveAttempt := 0; saveAttempt < 3; saveAttempt++ {
			applied, err := conditionalRepo.UpdateOAuthCredentialsIfUnchanged(
				ctx,
				attempted.ID,
				attempted.Platform,
				expected.Type,
				expected.Credentials,
				expected.ProxyID,
				replacement,
			)
			if err != nil {
				return nil, nil, false, err
			}
			current, readErr := repo.GetByID(ctx, attempted.ID)
			if applied {
				if readErr == nil && current != nil {
					return current, replacement, true, nil
				}
				updated := snapshotOAuthRefreshAccount(expected)
				updated.Credentials = deepCopyAnyMap(replacement)
				return updated, replacement, true, nil
			}
			if readErr != nil || current == nil {
				if readErr == nil {
					readErr = ErrAccountNotFound
				}
				return nil, nil, false, readErr
			}
			if !genericOAuthIdentityUnchanged(attempted, current) {
				return current, nil, false, nil
			}
			expected = snapshotOAuthRefreshAccount(current)
			replacement = mergeOAuthCredentialDiff(attempted.Credentials, current.Credentials, rotated)
		}
		return nil, nil, false, errors.New("OAuth credentials changed repeatedly during persistence")
	}

	// Fallback for repositories that do not expose conditional CAS (e.g.,
	// lightweight unit-test stubs): fail closed if rereading the latest row
	// fails instead of blindly writing back the stale snapshot.
	current, err := repo.GetByID(ctx, attempted.ID)
	if err != nil {
		return nil, nil, false, fmt.Errorf("failed to reread account before credential persistence: %w", err)
	}
	if current == nil {
		return nil, nil, false, ErrAccountNotFound
	}
	if !genericOAuthIdentityUnchanged(attempted, current) {
		return current, nil, false, nil
	}
	merged := mergeOAuthCredentialDiff(attempted.Credentials, current.Credentials, rotated)
	if err := persistAccountCredentials(ctx, repo, current, merged); err != nil {
		return nil, nil, false, err
	}
	return current, merged, true, nil
}

func (api *OAuthRefreshAPI) releaseRefreshLock(parent context.Context, cacheKey string) {
	cleanupParent := context.Background()
	if parent != nil {
		cleanupParent = context.WithoutCancel(parent)
	}
	ctx, cancel := context.WithTimeout(cleanupParent, defaultRefreshLockReleaseTimeout)
	defer cancel()
	if err := api.tokenCache.ReleaseRefreshLock(ctx, cacheKey); err != nil {
		slog.Warn("oauth_refresh_lock_release_failed", "cache_key", cacheKey, "error", err)
	}
}

func (api *OAuthRefreshAPI) loadGrokDurableAccountAfterPersist(parent context.Context, cacheKey string, accountID int64) (*Account, error) {
	cleanupParent := context.Background()
	if parent != nil {
		cleanupParent = context.WithoutCancel(parent)
	}
	ctx, cancel := context.WithTimeout(cleanupParent, defaultRefreshPostPersistCleanupTimeout)
	defer cancel()

	// A successful rotation can revoke the access token still cached from the
	// pre-rotation credential document. Trigger deletion at the commit boundary,
	// even if the attempt/parent context was canceled immediately after CAS.
	if api.tokenCache != nil {
		if err := api.tokenCache.DeleteAccessToken(ctx, cacheKey); err != nil {
			slog.Warn("oauth_refresh_post_persist_cache_delete_failed",
				"account_id", accountID,
				"cache_key", cacheKey,
				"error", err,
			)
		}
	}

	return api.accountRepo.GetByID(ctx, accountID)
}

// isInvalidGrantError 检查错误是否为 invalid_grant
func isInvalidGrantError(err error) bool {
	return err != nil && strings.Contains(strings.ToLower(err.Error()), "invalid_grant")
}

// tryRecoverFromRefreshRace 在 invalid_grant 错误后尝试竞争恢复
// 重新读取 DB，如果 refresh_token 已改变（说明另一个 worker 成功刷新），则返回更新后的 account
func (api *OAuthRefreshAPI) tryRecoverFromRefreshRace(ctx context.Context, usedAccount *Account) (*Account, bool) {
	if api.accountRepo == nil {
		return nil, false
	}
	reReadAccount, err := api.accountRepo.GetByID(ctx, usedAccount.ID)
	if err != nil || reReadAccount == nil {
		return nil, false
	}
	usedRT := usedAccount.GetCredential("refresh_token")
	currentRT := reReadAccount.GetCredential("refresh_token")
	if usedRT == "" || currentRT == "" {
		return nil, false
	}
	// refresh_token 不同 → 另一个 worker 已成功刷新
	if usedRT != currentRT {
		return reReadAccount, true
	}
	return nil, false
}

// MergeCredentials 将旧 credentials 中不存在于新 map 的字段保留到新 map 中
func MergeCredentials(oldCreds, newCreds map[string]any) map[string]any {
	if newCreds == nil {
		newCreds = make(map[string]any)
	}
	for k, v := range oldCreds {
		if _, exists := newCreds[k]; !exists {
			newCreds[k] = v
		}
	}
	return newCreds
}

// BuildClaudeAccountCredentials 为 Claude 平台构建 OAuth credentials map
// 消除 Claude 平台没有 BuildAccountCredentials 方法的问题
func BuildClaudeAccountCredentials(tokenInfo *TokenInfo) map[string]any {
	creds := map[string]any{
		"access_token": tokenInfo.AccessToken,
		"token_type":   tokenInfo.TokenType,
		"expires_in":   strconv.FormatInt(tokenInfo.ExpiresIn, 10),
		"expires_at":   strconv.FormatInt(tokenInfo.ExpiresAt, 10),
	}
	if tokenInfo.RefreshToken != "" {
		creds["refresh_token"] = tokenInfo.RefreshToken
	}
	if tokenInfo.Scope != "" {
		creds["scope"] = tokenInfo.Scope
	}
	return creds
}
