package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/oauth"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type testNewAPILinker struct {
	handlerTestMigrationRepo
	owner    int64
	identity service.NewAPIAccount
}

func (r *testNewAPILinker) LinkedNewAPIAccount(context.Context, service.NewAPIConnection, int64) (*service.NewAPIAccount, error) {
	return nil, nil
}
func (r *testNewAPILinker) AuthorizeNewAPIAccount(_ context.Context, _ service.NewAPIConnection, uid int64, account service.NewAPIAccount, link bool) error {
	if !link || r.owner != 0 {
		return service.ErrNewAPIConflict
	}
	r.owner, r.identity = uid, account
	return nil
}

func TestNewAPILinkRequiresOriginalBrowserUserAndSession(t *testing.T) {
	gin.SetMode(gin.TestMode)
	const site = "http://localhost:3210"
	var exchanges atomic.Int32
	var challenge atomic.Value
	issuer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		exchanges.Add(1)
		assert.Equal(t, "/api/sso/sub2api/exchange", r.URL.Path)
		assert.Equal(t, challenge.Load(), oauth.GenerateCodeChallenge(r.FormValue("code_verifier")))
		assert.Equal(t, site+config.NewAPICallbackPath, r.FormValue("redirect_uri"))
		_ = json.NewEncoder(w).Encode(map[string]any{"iss": "http://" + r.Host, "sub": "42", "preferred_username": "alice", "intent": "link", "scopes": []string{"profile", "login"}, "grant_category": "identity"})
	}))
	defer issuer.Close()
	cfg := &config.Config{NewAPI: config.NewAPIConnectConfig{Enabled: true, IssuerURL: issuer.URL, RedirectURL: site + config.NewAPICallbackPath, ClientID: "demo", ClientSecret: "test"}}
	repo := &testNewAPILinker{}
	store := newNewAPIOAuthStateStoreStub()
	h := &AuthHandler{cfg: cfg, oauthStateStore: store, newAPI: service.NewNewAPIMigrationService(repo, &handlerTestSettingRepo{}, nil, nil, nil, nil, nil, nil, nil, cfg)}
	auth := func(uid int64, session string, fn gin.HandlerFunc) gin.HandlerFunc {
		return func(c *gin.Context) {
			c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: uid})
			c.Set(middleware.ContextKeySessionID, session)
			fn(c)
		}
	}
	start := func() (string, *http.Cookie) {
		rec := newAPIRequest(auth(8, "original", h.NewAPILinkStart), site+oauthPendingBrowserCookiePath+"/newapi/link/start", `{"intent":"link","redirect":"https://ignored.invalid"}`)
		require.Equal(t, http.StatusOK, rec.Code)
		var envelope struct {
			Data oauthStartResponse `json:"data"`
		}
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &envelope))
		uri, err := url.Parse(envelope.Data.AuthorizeURL)
		require.NoError(t, err)
		query := uri.Query()
		require.Equal(t, "profile login", query.Get("scope"))
		require.Equal(t, "link", query.Get("intent"))
		require.Equal(t, "S256", query.Get("code_challenge_method"))
		challenge.Store(query.Get("code_challenge"))
		return cfg.NewAPI.RedirectURL + "?state=" + query.Get("state"), rec.Result().Cookies()[0]
	}
	finish := func(uid int64, session string, cookie *http.Cookie) *httptest.ResponseRecorder {
		return newAPIRequest(auth(uid, session, h.NewAPILinkFinish), site+oauthPendingBrowserCookiePath+"/newapi/link/finish", "{}", cookie)
	}
	target, cookie := start()
	cancelled := newAPIRequest(h.NewAPIOAuthCallback, target+"&error=access_denied", "", cookie)
	require.Equal(t, newAPIMigrationReturn+"?oauth=cancelled", cancelled.Header().Get("Location"))
	expired := newAPIRequest(h.NewAPIOAuthCallback, target+"&code=used", "", cookie)
	require.Equal(t, newAPIMigrationReturn+"?oauth=expired", expired.Header().Get("Location"))
	target, cookie = start()
	store.FastForward(24 * time.Hour)
	expired = newAPIRequest(h.NewAPIOAuthCallback, target+"&code=late", "", cookie)
	require.Equal(t, newAPIMigrationReturn+"?oauth=expired", expired.Header().Get("Location"))
	for _, tc := range []struct {
		user    int64
		session string
	}{{9, "original"}, {8, "switched"}, {8, "original"}} {
		target, cookie = start()
		noCookie := newAPIRequest(h.NewAPIOAuthCallback, target+"&code=once", "")
		require.Equal(t, newAPIMigrationReturn+"?oauth=expired", noCookie.Header().Get("Location"))
		callback := newAPIRequest(h.NewAPIOAuthCallback, target+"&code=once", "", cookie)
		require.Equal(t, newAPIMigrationReturn+"?oauth=complete", callback.Header().Get("Location"))
		require.Zero(t, exchanges.Load())
		result := finish(tc.user, tc.session, cookie)
		if tc.user != 8 || tc.session != "original" {
			require.NotEqual(t, http.StatusOK, result.Code)
			require.Zero(t, repo.owner)
			continue
		}
		require.Equal(t, http.StatusOK, result.Code)
		require.Equal(t, int64(8), repo.owner)
		require.Equal(t, "42", repo.identity.Subject)
		require.Empty(t, repo.identity.GrantCiphertext)
		require.NotContains(t, result.Body.String(), "access_token")
		require.NotEqual(t, http.StatusOK, finish(tc.user, tc.session, cookie).Code)
		require.Equal(t, int32(1), exchanges.Load())
	}
}

type testNewAPIEncryptor struct{}

func (testNewAPIEncryptor) Encrypt(plaintext string) (string, error) { return "enc:" + plaintext, nil }
func (testNewAPIEncryptor) Decrypt(ciphertext string) (string, error) {
	return strings.TrimPrefix(ciphertext, "enc:"), nil
}

type testNewAPIBalanceLinker struct {
	handlerTestMigrationRepo
	account  *service.NewAPIAccount
	conflict bool
	saved    []struct {
		uid     int64
		account service.NewAPIAccount
		link    bool
	}
}

func (r *testNewAPIBalanceLinker) LinkedNewAPIAccount(context.Context, service.NewAPIConnection, int64) (*service.NewAPIAccount, error) {
	if r.account == nil {
		return nil, nil
	}
	cp := *r.account
	return &cp, nil
}

func (r *testNewAPIBalanceLinker) AuthorizeNewAPIAccount(_ context.Context, _ service.NewAPIConnection, uid int64, account service.NewAPIAccount, link bool) error {
	if r.conflict {
		return service.ErrNewAPIConflict
	}
	r.saved = append(r.saved, struct {
		uid     int64
		account service.NewAPIAccount
		link    bool
	}{uid: uid, account: account, link: link})
	cp := account
	r.account = &cp
	return nil
}

func newBalanceLinkTestServer(t *testing.T, exchangePayload func(host string) map[string]any, introspectSub string, revokes *atomic.Int32) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/api/sso/sub2api/metadata", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"issuer": "http://" + r.Host})
	})
	mux.HandleFunc("/api/sso/sub2api/connection/test", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok": true, "app_id": 9, "issuer": "http://" + r.Host, "target_origin": "http://localhost:3210",
			"checks": map[string]bool{
				"credentials_valid": true, "app_enabled": true, "issuer_match": true,
				"target_origin_match": true, "redirect_uri_match": true, "scopes_satisfied": true,
			},
		})
	})
	mux.HandleFunc("/api/sso/sub2api/exchange", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(exchangePayload(r.Host))
	})
	mux.HandleFunc("/api/sso/sub2api/grants/introspect", func(w http.ResponseWriter, r *http.Request) {
		sub := introspectSub
		if sub == "" {
			sub = "42"
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"active": true, "grant_category": "balance", "iss": "http://" + r.Host, "sub": sub,
			"effective_scopes": []string{"balance:read", "balance:migrate", "profile"},
			"expires_at":       time.Now().Add(time.Hour).Unix(),
		})
	})
	mux.HandleFunc("/api/sso/sub2api/grants/revoke", func(w http.ResponseWriter, r *http.Request) {
		if revokes != nil {
			revokes.Add(1)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"revoked": true})
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func runNewAPILinkRoundTrip(t *testing.T, h *AuthHandler, site, redirectURL string, uid int64, session, intent, expectedScope string) *httptest.ResponseRecorder {
	t.Helper()
	auth := func(fn gin.HandlerFunc) gin.HandlerFunc {
		return func(c *gin.Context) {
			c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: uid})
			c.Set(middleware.ContextKeySessionID, session)
			fn(c)
		}
	}
	startRec := newAPIRequest(auth(h.NewAPILinkStart), site+oauthPendingBrowserCookiePath+"/newapi/link/start", `{"intent":"`+intent+`"}`)
	require.Equal(t, http.StatusOK, startRec.Code, startRec.Body.String())
	var envelope struct {
		Data oauthStartResponse `json:"data"`
	}
	require.NoError(t, json.Unmarshal(startRec.Body.Bytes(), &envelope))
	uri, err := url.Parse(envelope.Data.AuthorizeURL)
	require.NoError(t, err)
	query := uri.Query()
	require.Equal(t, intent, query.Get("intent"))
	require.Equal(t, expectedScope, query.Get("scope"))
	cookie := startRec.Result().Cookies()[0]
	callback := newAPIRequest(h.NewAPIOAuthCallback, redirectURL+"?state="+query.Get("state")+"&code=code-1", "", cookie)
	require.Equal(t, newAPIMigrationReturn+"?oauth=complete", callback.Header().Get("Location"))
	return newAPIRequest(auth(h.NewAPILinkFinish), site+oauthPendingBrowserCookiePath+"/newapi/link/finish", "{}", cookie)
}

func TestNewAPIBalanceMigrateUnlinkedSingleRoundTripAndConflict(t *testing.T) {
	gin.SetMode(gin.TestMode)
	const site = "http://localhost:3210"
	const redirect = site + config.NewAPICallbackPath
	var revokes atomic.Int32
	issuer := newBalanceLinkTestServer(t, func(host string) map[string]any {
		return map[string]any{
			"iss": "http://" + host, "sub": "42", "preferred_username": "alice",
			"intent": "balance_migrate", "access_token": "chgt_bal",
			"scopes": []string{"balance:migrate", "balance:read", "profile"}, "grant_category": "balance",
		}
	}, "42", &revokes)
	cfg := &config.Config{NewAPI: config.NewAPIConnectConfig{Enabled: true, IssuerURL: issuer.URL, RedirectURL: redirect, ClientID: "demo", ClientSecret: "test"}}

	t.Run("unlinked user atomically links and stores balance grant in one round trip", func(t *testing.T) {
		repo := &testNewAPIBalanceLinker{}
		h := &AuthHandler{cfg: cfg, settingSvc: service.NewSettingService(&handlerTestSettingRepo{data: map[string]string{}}, cfg), oauthStateStore: newNewAPIOAuthStateStoreStub(), newAPI: service.NewNewAPIMigrationService(repo, &handlerTestSettingRepo{data: map[string]string{}}, nil, nil, nil, nil, nil, testNewAPIEncryptor{}, nil, cfg)}
		res := runNewAPILinkRoundTrip(t, h, site, redirect, 8, "sess-1", "balance_migrate", "profile balance:read balance:migrate")
		require.Equal(t, http.StatusOK, res.Code, res.Body.String())
		require.Contains(t, res.Body.String(), `"linked":true`)
		require.Len(t, repo.saved, 1)
		require.True(t, repo.saved[0].link)
		require.Equal(t, "42", repo.saved[0].account.Subject)
		require.Equal(t, "alice", repo.saved[0].account.Username)
		require.Equal(t, "enc:chgt_bal", repo.saved[0].account.GrantCiphertext)
		require.Zero(t, revokes.Load())
	})

	t.Run("conflict returns 409 and revokes issued grant", func(t *testing.T) {
		repo := &testNewAPIBalanceLinker{conflict: true}
		h := &AuthHandler{cfg: cfg, settingSvc: service.NewSettingService(&handlerTestSettingRepo{data: map[string]string{}}, cfg), oauthStateStore: newNewAPIOAuthStateStoreStub(), newAPI: service.NewNewAPIMigrationService(repo, &handlerTestSettingRepo{data: map[string]string{}}, nil, nil, nil, nil, nil, testNewAPIEncryptor{}, nil, cfg)}
		res := runNewAPILinkRoundTrip(t, h, site, redirect, 9, "sess-2", "balance_migrate", "profile balance:read balance:migrate")
		require.Equal(t, http.StatusConflict, res.Code, res.Body.String())
		require.Contains(t, res.Body.String(), "NEWAPI_IDENTITY_CONFLICT")
		require.Empty(t, repo.saved)
		require.Equal(t, int32(1), revokes.Load())
	})
}

func TestNewAPIBalanceMigrateLinkedUserAndCategoryIsolation(t *testing.T) {
	gin.SetMode(gin.TestMode)
	const site = "http://localhost:3210"
	const redirect = site + config.NewAPICallbackPath

	t.Run("linked user rejects mismatched sub and accepts matching sub", func(t *testing.T) {
		var sub atomic.Value
		sub.Store("99")
		var revokes atomic.Int32
		issuer := newBalanceLinkTestServer(t, func(host string) map[string]any {
			return map[string]any{
				"iss": "http://" + host, "sub": sub.Load(), "preferred_username": "alice",
				"intent": "balance_migrate", "access_token": "chgt_bal",
				"scopes": []string{"balance:migrate", "balance:read", "profile"}, "grant_category": "balance",
			}
		}, "42", &revokes)
		cfg := &config.Config{NewAPI: config.NewAPIConnectConfig{Enabled: true, IssuerURL: issuer.URL, RedirectURL: redirect, ClientID: "demo", ClientSecret: "test"}}
		repo := &testNewAPIBalanceLinker{account: &service.NewAPIAccount{IdentityID: 3, Subject: "42", Username: "alice"}}
		h := &AuthHandler{cfg: cfg, settingSvc: service.NewSettingService(&handlerTestSettingRepo{data: map[string]string{}}, cfg), oauthStateStore: newNewAPIOAuthStateStoreStub(), newAPI: service.NewNewAPIMigrationService(repo, &handlerTestSettingRepo{data: map[string]string{}}, nil, nil, nil, nil, nil, testNewAPIEncryptor{}, nil, cfg)}

		mismatch := runNewAPILinkRoundTrip(t, h, site, redirect, 8, "sess-1", "balance_migrate", "profile balance:read balance:migrate")
		require.Equal(t, http.StatusConflict, mismatch.Code, mismatch.Body.String())
		require.Equal(t, int32(1), revokes.Load())
		require.Empty(t, repo.saved)

		sub.Store("42")
		okRes := runNewAPILinkRoundTrip(t, h, site, redirect, 8, "sess-1", "balance_migrate", "profile balance:read balance:migrate")
		require.Equal(t, http.StatusOK, okRes.Code, okRes.Body.String())
		require.Contains(t, okRes.Body.String(), `"linked":false`)
		require.Len(t, repo.saved, 1)
		require.False(t, repo.saved[0].link)
	})

	t.Run("category isolation rejects wrong grant categories on balance link and env login", func(t *testing.T) {
		var revokes atomic.Int32
		var mode atomic.Value
		mode.Store("identity_on_balance")
		issuer := newBalanceLinkTestServer(t, func(host string) map[string]any {
			switch mode.Load() {
			case "identity_on_balance":
				return map[string]any{"iss": "http://" + host, "sub": "42", "intent": "balance_migrate", "access_token": "tok", "scopes": []string{"profile", "login"}, "grant_category": "identity"}
			case "balance_on_link":
				return map[string]any{"iss": "http://" + host, "sub": "42", "intent": "link", "access_token": "tok", "scopes": []string{"profile", "login", "balance:read"}, "grant_category": "identity"}
			default:
				return map[string]any{"iss": "http://" + host, "sub": "42", "intent": "login", "access_token": "tok", "scopes": []string{"profile", "balance:read"}, "grant_category": "balance"}
			}
		}, "42", &revokes)
		cfg := &config.Config{NewAPI: config.NewAPIConnectConfig{Enabled: true, IssuerURL: issuer.URL, RedirectURL: redirect, ClientID: "demo", ClientSecret: "test"}}
		repo := &testNewAPIBalanceLinker{}
		h := &AuthHandler{cfg: cfg, settingSvc: service.NewSettingService(&handlerTestSettingRepo{data: map[string]string{}}, cfg), oauthStateStore: newNewAPIOAuthStateStoreStub(), newAPI: service.NewNewAPIMigrationService(repo, &handlerTestSettingRepo{data: map[string]string{}}, nil, nil, nil, nil, nil, testNewAPIEncryptor{}, nil, cfg)}

		res := runNewAPILinkRoundTrip(t, h, site, redirect, 8, "sess-1", "balance_migrate", "profile balance:read balance:migrate")
		require.Equal(t, http.StatusForbidden, res.Code)
		require.Equal(t, int32(1), revokes.Load())

		mode.Store("balance_on_link")
		res = runNewAPILinkRoundTrip(t, h, site, redirect, 8, "sess-1", "link", "profile login")
		require.Equal(t, http.StatusForbidden, res.Code)

		mode.Store("balance_on_login")
		lh, _ := newOAuthPendingFlowTestHandler(t, false)
		lh.cfg = cfg
		lh.oauthStateStore = newNewAPIOAuthStateStoreStub()
		lh.newAPI = h.newAPI
		startRec := newAPIRequest(lh.NewAPIOAuthStart, site+oauthPendingBrowserCookiePath+"/newapi/start?redirect=/dashboard", "")
		require.Equal(t, http.StatusFound, startRec.Code, startRec.Body.String())
		u, err := url.Parse(startRec.Header().Get("Location"))
		require.NoError(t, err)
		browser := findCookie(startRec.Result().Cookies(), oauthPendingBrowserCookieName)
		cb := newAPIRequest(lh.NewAPIOAuthCallback, redirect+"?state="+u.Query().Get("state")+"&code=code-login", "", browser)
		assertOAuthRedirectError(t, cb.Header().Get("Location"), "exchange_failed", "")
		require.Empty(t, repo.saved)
	})
}
