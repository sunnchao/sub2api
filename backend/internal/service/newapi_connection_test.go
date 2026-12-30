package service

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type chirouTestStore struct {
	*inMemoryMigrationRepo
	settings    *stubMigrationSettingRepo
	retained    bool
	account     NewAPIAccount
	saves       int
	transfer    *NewAPITransfer
	complete    bool
	completeErr error
	failCalls   int
}

func (r *chirouTestStore) SaveNewAPIConnection(_ context.Context, _ string, raw string, retain bool) error {
	r.settings.data[SettingKeyNewAPIConnection] = raw
	r.retained = retain
	return nil
}

func (r *chirouTestStore) LinkedNewAPIAccount(context.Context, NewAPIConnection, int64) (*NewAPIAccount, error) {
	copy := r.account
	return &copy, nil
}

func (r *chirouTestStore) AuthorizeNewAPIAccount(_ context.Context, _ NewAPIConnection, _ int64, next NewAPIAccount, _ bool) error {
	r.saves++
	if r.saves == 1 {
		// Another callback won the compare-and-swap. The losing token must be
		// introspected again rather than replacing the newer grant.
		r.account.GrantCiphertext = "enc:current"
		return ErrNewAPIConnectionChanged
	}
	r.account = next
	return nil
}

func testChirou(t *testing.T) (*NewAPIMigrationService, *chirouTestStore) {
	t.Helper()
	svc, repo, settings, _, _, _, _ := newTestMigrationService(t)
	store := &chirouTestStore{inMemoryMigrationRepo: repo, settings: settings, account: NewAPIAccount{Subject: "42", IdentityID: 7}}
	svc.repo = store
	svc.cfg = &config.Config{NewAPI: config.NewAPIConnectConfig{
		Enabled: true, IssuerURL: "https://issuer.test", ClientID: "test-client", ClientSecret: "temporary", RedirectURL: "https://local.test" + config.NewAPICallbackPath,
	}}
	svc.settingService = NewSettingService(settings, svc.cfg)
	return svc, store
}

func TestNewAPIConfigurePreservesSecretOnlyForExactApplication(t *testing.T) {
	svc, store := testChirou(t)
	ctx := t.Context()
	store.settings.data[SettingKeyFrontendURL] = "https://local.test/"
	view, err := svc.ConnectionView(ctx, "https://ignored.test")
	require.NoError(t, err)
	require.Equal(t, "environment", view.Source)
	require.Equal(t, NewAPIDisplayName, view.DisplayName)
	require.Equal(t, svc.cfg.NewAPI.RedirectURL, view.Callback)
	require.True(t, view.SecretConfigured)
	encoded, err := json.Marshal(view)
	require.NoError(t, err)
	require.NotContains(t, string(encoded), svc.cfg.NewAPI.ClientSecret)
	input := NewAPIConnectionInput{NewAPIConnection: view.NewAPIConnection}
	input.Enabled = false
	input.LinkEnabled = false
	input.AppID = 888
	input.DisplayName = "Demo"
	saved, err := svc.SaveConnection(ctx, "", input)
	require.NoError(t, err)
	require.Equal(t, "database", saved.Source)
	require.False(t, saved.Enabled)
	require.Zero(t, saved.AppID)
	require.True(t, saved.SecretConfigured)
	require.Contains(t, store.settings.data[SettingKeyNewAPIConnection], "enc:temporary")
	require.NotEmpty(t, saved.Version)
	_, err = svc.SaveConnection(ctx, "", input)
	require.ErrorIs(t, err, ErrNewAPIConnectionChanged)
	public, err := svc.settingService.GetPublicSettings(ctx)
	require.NoError(t, err)
	require.False(t, public.NewAPIOAuthEnabled)
	require.False(t, public.NewAPIMigrationEnabled)
	require.Equal(t, "Demo", public.NewAPIProviderName)
	_, _, err = svc.loadActiveFromConfig(ctx)
	require.ErrorIs(t, err, ErrNewAPIMigrationDisabled)
	for _, mutate := range []func(*NewAPIConnectionInput){
		func(i *NewAPIConnectionInput) { i.IssuerURL = "https://changed.test" },
		func(i *NewAPIConnectionInput) { i.ClientID = "another" },
		func(i *NewAPIConnectionInput) { i.RedirectURL += "/" },
	} {
		in := NewAPIConnectionInput{NewAPIConnection: saved.NewAPIConnection}
		in.Enabled = true
		mutate(&in)
		_, err = svc.prepareConnection(ctx, "", in)
		require.ErrorIs(t, err, ErrNewAPIConnection)
	}
	reset, err := svc.SaveConnection(ctx, "", NewAPIConnectionInput{NewAPIConnection: saved.NewAPIConnection, Reset: true})
	require.NoError(t, err)
	require.False(t, reset.SecretConfigured)
	require.Empty(t, reset.IssuerURL)
	require.Equal(t, "database", reset.Source)
}

func TestNewAPIPairingAndDiagnostics(t *testing.T) {
	svc, store := testChirou(t)
	origin := "http://127.0.0.1:34880"
	callback := origin + config.NewAPICallbackPath
	mux := http.NewServeMux()
	srv := httptest.NewServer(mux)
	defer srv.Close()
	mux.HandleFunc(chirouAPIPath+"pairing/exchange", func(w http.ResponseWriter, r *http.Request) {
		assert.Empty(t, r.Header.Get("X-Chirou-Client-Secret"))
		var payload map[string]string
		assert.NoError(t, json.NewDecoder(r.Body).Decode(&payload))
		assert.Equal(t, map[string]string{"pairing_code": "single-use", "target_origin": origin, "redirect_uri": callback, "expected_issuer": srv.URL}, payload)
		_ = json.NewEncoder(w).Encode(map[string]any{"issuer": srv.URL, "app_id": 9, "client_id": "paired", "client_secret": "paired-value", "target_origin": origin, "redirect_uri": callback, "allowed_scopes": []string{"profile", "login", "balance:read", "balance:migrate"}})
	})
	mux.HandleFunc(chirouAPIPath+"metadata", func(w http.ResponseWriter, r *http.Request) {
		assert.Empty(t, r.Header.Get("X-Chirou-Client-Secret"))
		_ = json.NewEncoder(w).Encode(map[string]any{"issuer": srv.URL, "endpoints": map[string]string{"connection_test": "https://untrusted.invalid"}})
	})
	mux.HandleFunc(chirouAPIPath+"connection/test", func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "paired-value", r.Header.Get("X-Chirou-Client-Secret"))
		assert.Empty(t, r.Header.Get("Authorization"))
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "app_id": 9, "issuer": srv.URL, "target_origin": origin, "checks": map[string]bool{"credentials_valid": true, "app_enabled": true, "issuer_match": true, "target_origin_match": true, "redirect_uri_match": true, "scopes_satisfied": true}})
	})
	input := NewAPIConnectionInput{PairingCode: "single-use"}
	input.RedirectURL = callback
	input.IssuerURL = srv.URL
	input.Enabled, input.LinkEnabled, input.MigrationEnabled = true, true, true
	view, err := svc.SaveConnection(t.Context(), origin, input)
	require.NoError(t, err)
	require.False(t, store.retained)
	require.Equal(t, int64(9), view.AppID)
	require.Equal(t, "paired", view.ClientID)
	require.True(t, view.MigrationEnabled)
	require.True(t, view.LinkEnabled)
	require.True(t, view.Enabled)
	input = NewAPIConnectionInput{NewAPIConnection: view.NewAPIConnection}
	input.Enabled = false
	input.DisplayName = "My site"
	result, err := svc.DiagnoseConnection(t.Context(), origin, input)
	require.NoError(t, err)
	require.True(t, result.OK)
	view, err = svc.SaveConnection(t.Context(), origin, input)
	require.NoError(t, err)
	require.True(t, store.retained)
	store.settings.data[SettingKeyFrontendURL] = "https://changed.test"
	_, err = svc.NewAPIConnection(t.Context())
	require.ErrorIs(t, err, ErrNewAPIConnectionChanged)
	delete(store.settings.data, SettingKeyFrontendURL)
	input = NewAPIConnectionInput{NewAPIConnection: view.NewAPIConnection}
	input.MigrationEnabled = false
	_, err = svc.SaveConnection(t.Context(), origin, input)
	require.NoError(t, err)
	require.False(t, store.retained)
}

func TestNewAPIRestrictsOriginsAndRedirects(t *testing.T) {
	cfg := config.NewAPIConnectConfig{RedirectURL: "https://public.test" + config.NewAPICallbackPath}
	for _, issuer := range []string{"http://issuer.test", "https://169.254.169.254", "https://127.0.0.1", "https://localhost", "https://[::ffff:10.0.0.1]", "https://10.0.1.2", "https://100.64.1.1", "https://user@issuer.test", "https://issuer.test/path", "https://issuer.test?site=bad"} {
		cfg.IssuerURL = issuer
		require.Error(t, validateNewAPIOrigins(cfg), issuer)
	}
	var followed atomic.Bool
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { followed.Store(true) }))
	defer target.Close()
	issuer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusTemporaryRedirect)
	}))
	defer issuer.Close()
	cfg.IssuerURL = issuer.URL
	cfg.RedirectURL = "http://localhost" + config.NewAPICallbackPath
	require.NoError(t, validateNewAPIOrigins(cfg))
	err := chirouRequest(t.Context(), NewAPIConnection{NewAPIConnectConfig: cfg}, http.MethodPost, "grants/introspect", struct{}{}, nil, "test")
	require.Error(t, err)
	require.False(t, followed.Load())
}

func TestNewAPIBalanceGrantRotationAndIsolation(t *testing.T) {
	svc, store := testChirou(t)
	var attempts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, chirouAPIPath+"grants/introspect", r.URL.Path)
		category := "balance"
		active := true
		scopes := []string{"balance:read", "balance:migrate"}
		switch r.Header.Get("Authorization") {
		case "Bearer identity":
			category = "identity"
		case "Bearer mixed":
			scopes = append(scopes, "login")
		case "Bearer stale":
			active = attempts.Add(1) == 1
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"active": active, "iss": "http://" + r.Host, "sub": "42", "grant_category": category, "effective_scopes": scopes, "expires_at": time.Now().Add(time.Hour).Unix()})
	}))
	defer srv.Close()
	conn := NewAPIConnection{MigrationEnabled: true, NewAPIConnectConfig: config.NewAPIConnectConfig{IssuerURL: srv.URL, RedirectURL: "http://localhost" + config.NewAPICallbackPath}}
	require.ErrorIs(t, svc.AcceptBalanceGrant(t.Context(), conn, 10, "43", "valid"), ErrNewAPIConflict)
	for _, token := range []string{"identity", "mixed", "stale"} {
		require.ErrorIs(t, svc.AcceptBalanceGrant(t.Context(), conn, 10, "42", token), ErrNewAPIAuthorization)
	}
	require.Equal(t, "enc:current", store.account.GrantCiphertext)
	require.NoError(t, svc.AcceptBalanceGrant(t.Context(), conn, 10, "42", "valid"))
	require.Equal(t, "enc:valid", store.account.GrantCiphertext)
	require.Equal(t, "enc:current", store.account.PreviousCiphertext)
}

type envProbeTestStore struct {
	*inMemoryMigrationRepo
	settings *stubMigrationSettingRepo
	account  *NewAPIAccount
	conflict bool
	saved    NewAPIAccount
	linked   bool
}

func (r *envProbeTestStore) LinkedNewAPIAccount(context.Context, NewAPIConnection, int64) (*NewAPIAccount, error) {
	if r.account == nil {
		return nil, nil
	}
	cp := *r.account
	return &cp, nil
}

func (r *envProbeTestStore) PendingTransfer(context.Context, int64, string, string, string) (string, error) {
	return "", nil
}

func (r *envProbeTestStore) AuthorizeNewAPIAccount(_ context.Context, _ NewAPIConnection, _ int64, next NewAPIAccount, link bool) error {
	if r.conflict {
		return ErrNewAPIConflict
	}
	r.saved, r.linked = next, link
	cp := next
	r.account = &cp
	return nil
}

func TestNewAPIEnvConnectionStaysOAuthAndCachesProbe(t *testing.T) {
	var probes atomic.Int32
	var allowBalance atomic.Bool
	allowBalance.Store(true)
	origin := "http://127.0.0.1:34881"
	mux := http.NewServeMux()
	srv := httptest.NewServer(mux)
	defer srv.Close()
	mux.HandleFunc(chirouAPIPath+"metadata", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"issuer": srv.URL})
	})
	mux.HandleFunc(chirouAPIPath+"connection/test", func(w http.ResponseWriter, r *http.Request) {
		probes.Add(1)
		ok := allowBalance.Load()
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok": ok, "app_id": 15, "issuer": srv.URL, "target_origin": origin,
			"checks": map[string]bool{
				"credentials_valid": true, "app_enabled": true, "issuer_match": true,
				"target_origin_match": true, "redirect_uri_match": true, "scopes_satisfied": ok,
			},
		})
	})
	mux.HandleFunc(chirouAPIPath+"balance", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(NewAPIBalance{
			Category: "balance", Issuer: srv.URL, Subject: "42", Username: "alice",
			Available: 500000, AvailableUSD: "1.000000", Unit: "500000",
			Minimum: 1, Maximum: 500000, CanMigrate: true, Scopes: []string{"balance:read", "balance:migrate"},
		})
	})

	svc, _, settings, _, _, _, _ := newTestMigrationService(t)
	store := &envProbeTestStore{inMemoryMigrationRepo: svc.repo.(*inMemoryMigrationRepo), settings: settings}
	svc.repo = store
	svc.cfg = &config.Config{NewAPI: config.NewAPIConnectConfig{
		Enabled: true, IssuerURL: srv.URL, ClientID: "env-app", ClientSecret: "env-secret", RedirectURL: origin + config.NewAPICallbackPath,
	}}
	svc.settingService = NewSettingService(settings, svc.cfg)

	public, err := svc.settingService.GetPublicSettings(t.Context())
	require.NoError(t, err)
	require.True(t, public.NewAPIOAuthEnabled)
	require.True(t, public.NewAPIMigrationEnabled)

	// Legacy manual-token path is blocked when env OAuth is enabled.
	_, _, err = svc.loadActiveFromConfig(t.Context())
	require.ErrorIs(t, err, ErrNewAPIMigrationDisabled)

	// Unlinked password user gets OAuth mode + cached probe.
	info, err := svc.UserMigrationInfo(t.Context(), 10)
	require.NoError(t, err)
	require.True(t, info.OAuth)
	require.True(t, info.LinkEnabled)
	require.True(t, info.MigrateFromEnabled)
	require.Equal(t, "unlinked", info.State)
	require.Equal(t, int32(1), probes.Load())

	// Linked SSO user without balance grant sees state=authorize (no legacy token prompt).
	store.account = &NewAPIAccount{IdentityID: 7, Subject: "42", Username: "alice"}
	info, err = svc.UserMigrationInfo(t.Context(), 10)
	require.NoError(t, err)
	require.True(t, info.OAuth)
	require.Equal(t, "authorize", info.State)
	require.Equal(t, int32(1), probes.Load())

	// Linked SSO user with balance grant can quote using env-resolved AppID.
	store.account.GrantCiphertext = "enc:bal-token"
	quote, err := svc.QuoteNewAPI(t.Context(), 10, 500000)
	require.NoError(t, err)
	require.Equal(t, int64(15), quote.AppID)

	// When balance scopes are unavailable, env OAuth mode STILL stays OAuth (never falls back to legacy token).
	allowBalance.Store(false)
	svc.envProbe = envConnectionProbe{}
	info, err = svc.UserMigrationInfo(t.Context(), 10)
	require.NoError(t, err)
	require.True(t, info.OAuth)
	require.False(t, info.MigrateFromEnabled)
	require.Equal(t, "linked", info.State)
}

func TestNewAPILinkAndAcceptBalanceGrantIsolationAndConflict(t *testing.T) {
	var revokes atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == chirouAPIPath+"grants/revoke" {
			revokes.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{"revoked": true})
			return
		}
		assert.Equal(t, chirouAPIPath+"grants/introspect", r.URL.Path)
		category := "balance"
		scopes := []string{"balance:read", "balance:migrate"}
		if r.Header.Get("Authorization") == "Bearer identity" {
			category = "identity"
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"active": true, "iss": "http://" + r.Host, "sub": "42",
			"grant_category": category, "effective_scopes": scopes,
			"expires_at": time.Now().Add(time.Hour).Unix(),
		})
	}))
	defer srv.Close()
	svc, _, settings, _, _, _, _ := newTestMigrationService(t)
	store := &envProbeTestStore{inMemoryMigrationRepo: svc.repo.(*inMemoryMigrationRepo), settings: settings}
	svc.repo = store
	conn := NewAPIConnection{
		LinkEnabled: true, MigrationEnabled: true,
		NewAPIConnectConfig: config.NewAPIConnectConfig{IssuerURL: srv.URL, ClientID: "app", ClientSecret: "secret", RedirectURL: "http://localhost" + config.NewAPICallbackPath},
	}

	require.ErrorIs(t, svc.LinkAndAcceptBalanceGrant(t.Context(), conn, 10, "42", "alice", "identity"), ErrNewAPIAuthorization)
	require.Nil(t, store.account)

	store.conflict = true
	require.ErrorIs(t, svc.LinkAndAcceptBalanceGrant(t.Context(), conn, 10, "42", "alice", "valid"), ErrNewAPIConflict)
	require.Equal(t, int32(1), revokes.Load())

	store.conflict = false
	require.NoError(t, svc.LinkAndAcceptBalanceGrant(t.Context(), conn, 10, "42", "alice", "valid"))
	require.True(t, store.linked)
	require.Equal(t, "enc:valid", store.saved.GrantCiphertext)

	// Already linked -> conflict + revoke.
	require.ErrorIs(t, svc.LinkAndAcceptBalanceGrant(t.Context(), conn, 10, "43", "bob", "valid"), ErrNewAPIConflict)
	require.Equal(t, int32(2), revokes.Load())
}
