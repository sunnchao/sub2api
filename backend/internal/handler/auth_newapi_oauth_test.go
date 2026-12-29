package handler

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/ent/authidentity"
	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/oauth"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type newAPIOAuthStateEntry struct {
	value     []byte
	expiresAt time.Time
}

type newAPIOAuthStateStoreStub struct {
	mu      sync.Mutex
	now     time.Time
	entries map[string]newAPIOAuthStateEntry
}

func newNewAPIOAuthStateStoreStub() *newAPIOAuthStateStoreStub {
	return &newAPIOAuthStateStoreStub{
		now:     time.Unix(1_700_000_000, 0),
		entries: make(map[string]newAPIOAuthStateEntry),
	}
}

func (s *newAPIOAuthStateStoreStub) Set(_ context.Context, key string, value []byte, ttl time.Duration) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	copied := append([]byte(nil), value...)
	s.entries[key] = newAPIOAuthStateEntry{
		value:     copied,
		expiresAt: s.now.Add(ttl),
	}
	return nil
}

func (s *newAPIOAuthStateStoreStub) GetDel(_ context.Context, key string) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	entry, ok := s.entries[key]
	if !ok {
		return nil, errors.New("state not found")
	}
	delete(s.entries, key)
	if !s.now.Before(entry.expiresAt) {
		return nil, errors.New("state expired")
	}
	return append([]byte(nil), entry.value...), nil
}

func (s *newAPIOAuthStateStoreStub) FastForward(d time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.now = s.now.Add(d)
}

func (s *newAPIOAuthStateStoreStub) Count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.entries)
}

const newAPITestBase = "https://app.example.com" + oauthPendingBrowserCookiePath

func setupNewAPIForTest(t *testing.T, h *AuthHandler) *newAPIOAuthStateStoreStub {
	t.Helper()
	store := newNewAPIOAuthStateStoreStub()
	h.oauthStateStore = store
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodPost, r.Method)
		assert.Equal(t, "/api/sso/sub2api/exchange", r.URL.RequestURI())
		assert.Equal(t, "application/x-www-form-urlencoded", r.Header.Get("Content-Type"))
		assert.Empty(t, r.Header.Get("Cookie"))
		assert.NoError(t, r.ParseForm())
		assert.Equal(t, "authorization_code", r.PostForm.Get("grant_type"))
		assert.Equal(t, "sub2api", r.PostForm.Get("client_id"))
		assert.Equal(t, "test-secret", r.PostForm.Get("client_secret"))
		assert.Equal(t, newAPITestBase+"/newapi/callback", r.PostForm.Get("redirect_uri"))
		issuer := "http://" + r.Host
		sub := "123"
		code := r.PostForm.Get("code")
		switch code {
		case "bad-issuer":
			issuer += "/"
		case "bad-sub":
			sub = "0123"
		case "redirect":
			http.Redirect(w, r, "/unexpected", http.StatusTemporaryRedirect)
			return
		case "malformed":
			_, _ = w.Write([]byte("{}{}"))
			return
		case "denied":
			w.WriteHeader(http.StatusUnauthorized)
			return
		default:
			// The fixture uses the challenge as a code to verify S256 end to end.
			verifier := r.PostForm.Get("code_verifier")
			assert.Len(t, verifier, 43)
			assert.Equal(t, code, oauth.GenerateCodeChallenge(verifier))
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{
			"iss": issuer, "sub": sub, "preferred_username": "Alice", "email": "owner@example.com",
		})
	}))
	t.Cleanup(server.Close)
	h.cfg = &config.Config{NewAPI: config.NewAPIConnectConfig{
		Enabled: true, IssuerURL: server.URL, ClientID: "sub2api", ClientSecret: "test-secret", RedirectURL: newAPITestBase + "/newapi/callback",
	}}
	return store
}

func newAPIRequest(fn gin.HandlerFunc, target, body string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	method := http.MethodGet
	if body != "" {
		method = http.MethodPost
	}
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(method, target, strings.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	for _, cookie := range cookies {
		c.Request.AddCookie(cookie)
	}
	fn(c)
	return rec
}

func startNewAPIForTest(t *testing.T, h *AuthHandler) (url.Values, *http.Cookie) {
	t.Helper()
	rec := newAPIRequest(h.NewAPIOAuthStart, newAPITestBase+"/newapi/start?redirect=/profile", "")
	require.Equal(t, http.StatusFound, rec.Code, rec.Body.String())
	u, err := url.Parse(rec.Header().Get("Location"))
	require.NoError(t, err)
	require.Equal(t, h.cfg.NewAPI.IssuerURL+"/sso/sub2api/authorize", u.Scheme+"://"+u.Host+u.Path)
	params := u.Query()
	require.Len(t, params, 6)
	require.Equal(t, "code", params.Get("response_type"))
	require.Equal(t, "sub2api", params.Get("client_id"))
	require.Equal(t, h.cfg.NewAPI.RedirectURL, params.Get("redirect_uri"))
	require.Equal(t, "S256", params.Get("code_challenge_method"))
	require.Len(t, params.Get("code_challenge"), 43)
	require.Len(t, params.Get("state"), 43)
	browser := findCookie(rec.Result().Cookies(), oauthPendingBrowserCookieName)
	require.NotNil(t, browser)
	require.True(t, browser.HttpOnly && browser.Secure)
	require.Equal(t, http.SameSiteLaxMode, browser.SameSite)
	return url.Values{"state": {params.Get("state")}, "code": {params.Get("code_challenge")}}, browser
}

func authorizeNewAPIForTest(t *testing.T, h *AuthHandler) []*http.Cookie {
	t.Helper()
	params, browser := startNewAPIForTest(t, h)
	target := h.cfg.NewAPI.RedirectURL + "?" + params.Encode()
	rec := newAPIRequest(h.NewAPIOAuthCallback, target, "", browser)
	require.Equal(t, newAPIFrontendCallback, rec.Header().Get("Location"))
	session := findCookie(rec.Result().Cookies(), oauthPendingSessionCookieName)
	require.NotNil(t, session)
	replay := newAPIRequest(h.NewAPIOAuthCallback, target, "", browser)
	assertOAuthRedirectError(t, replay.Header().Get("Location"), "invalid_state", "")
	return []*http.Cookie{browser, session}
}

func TestNewAPIVerifiedRegistrationAndRepeatLogin(t *testing.T) {
	h, db := newOAuthPendingFlowTestHandlerWithEmailVerification(t, false, "signup@example.com", "654321")
	setupNewAPIForTest(t, h)
	cookies := authorizeNewAPIForTest(t, h)
	rec := newAPIRequest(h.ExchangePendingOAuthCompletion, newAPITestBase+"/pending/exchange", "{}", cookies...)
	choice := decodeJSONResponseData(t, rec)
	require.Equal(t, oauthPendingChoiceStep, choice["step"])
	require.Equal(t, "Alice", choice["suggested_display_name"])
	require.Empty(t, choice["email"])
	require.Empty(t, choice["access_token"])
	rec = newAPIRequest(h.CreatePendingOAuthAccount, newAPITestBase+"/pending/create-account", `{"email":"signup@example.com","password":"testing123"}`, cookies...)
	require.NotEqual(t, http.StatusOK, rec.Code)
	rec = newAPIRequest(h.CreatePendingOAuthAccount, newAPITestBase+"/pending/create-account", `{"email":"signup@example.com","password":"testing123","verify_code":"654321","adopt_display_name":true}`, cookies...)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.NotEmpty(t, decodeJSONBody(t, rec)["access_token"])
	identity := db.AuthIdentity.Query().Where(authidentity.ProviderTypeEQ("newapi")).OnlyX(t.Context())
	require.Equal(t, h.cfg.NewAPI.IssuerURL, identity.ProviderKey)
	require.Equal(t, "123", identity.ProviderSubject)
	user := db.User.GetX(t.Context(), identity.UserID)
	require.Equal(t, "newapi", user.SignupSource)
	require.Equal(t, "Alice", user.Username)
	require.Equal(t, "signup@example.com", user.Email)

	cookies = authorizeNewAPIForTest(t, h)
	rec = newAPIRequest(h.ExchangePendingOAuthCompletion, newAPITestBase+"/pending/exchange", "{}", cookies...)
	data := decodeJSONResponseData(t, rec)
	require.NotEmpty(t, data["access_token"])
	require.NotEmpty(t, data["refresh_token"])
	require.Equal(t, "/profile", data["redirect"])
	require.Equal(t, 1, db.User.Query().CountX(t.Context()))
	replay := newAPIRequest(h.ExchangePendingOAuthCompletion, newAPITestBase+"/pending/exchange", "{}", cookies...)
	require.NotEqual(t, http.StatusOK, replay.Code)
}

func TestNewAPIBindWhenRegistrationClosedAndEnforceTOTP(t *testing.T) {
	h, db := newOAuthPendingFlowTestHandlerWithDependencies(t, oauthPendingFlowTestHandlerOptions{
		settingValues: map[string]string{service.SettingKeyRegistrationEnabled: "false", service.SettingKeyTotpEnabled: "true"},
		totpCache:     &oauthPendingFlowTotpCacheStub{},
	})
	setupNewAPIForTest(t, h)
	password, err := h.authService.HashPassword("testing123")
	require.NoError(t, err)
	user := db.User.Create().SetEmail("owner@example.com").SetUsername("Alice").SetPasswordHash(password).SetStatus(service.StatusActive).SaveX(t.Context())
	cookies := authorizeNewAPIForTest(t, h)
	rec := newAPIRequest(h.ExchangePendingOAuthCompletion, newAPITestBase+"/pending/exchange", "{}", cookies...)
	choice := decodeJSONResponseData(t, rec)
	require.Equal(t, "bind_login_required", choice["step"])
	require.Empty(t, choice["access_token"])
	require.Empty(t, choice["email"])
	rec = newAPIRequest(h.BindPendingOAuthLogin, newAPITestBase+"/pending/bind-login", `{"email":"owner@example.com","password":"incorrect"}`, cookies...)
	require.NotEqual(t, http.StatusOK, rec.Code)
	require.Zero(t, db.AuthIdentity.Query().CountX(t.Context()))
	rec = newAPIRequest(h.BindPendingOAuthLogin, newAPITestBase+"/pending/bind-login", `{"email":"owner@example.com","password":"testing123"}`, cookies...)
	require.NotEmpty(t, decodeJSONBody(t, rec)["access_token"])
	require.Equal(t, user.ID, db.AuthIdentity.Query().Where(authidentity.ProviderTypeEQ("newapi")).OnlyX(t.Context()).UserID)

	db.User.UpdateOneID(user.ID).SetTotpEnabled(true).SetTotpEnabledAt(time.Now()).ExecX(t.Context())
	cookies = authorizeNewAPIForTest(t, h)
	rec = newAPIRequest(h.ExchangePendingOAuthCompletion, newAPITestBase+"/pending/exchange", "{}", cookies...)
	challenge := decodeJSONResponseData(t, rec)
	require.Equal(t, true, challenge["requires_2fa"])
	require.NotEmpty(t, challenge["temp_token"])
	require.Empty(t, challenge["access_token"])
	db.User.UpdateOneID(user.ID).SetStatus(service.StatusDisabled).ExecX(t.Context())
	params, browser := startNewAPIForTest(t, h)
	rec = newAPIRequest(h.NewAPIOAuthCallback, h.cfg.NewAPI.RedirectURL+"?"+params.Encode(), "", browser)
	assertOAuthRedirectError(t, rec.Header().Get("Location"), "account_disabled", "")
}

func TestNewAPICallbackFailures(t *testing.T) {
	h, db := newOAuthPendingFlowTestHandler(t, false)
	store := setupNewAPIForTest(t, h)
	params, browser := startNewAPIForTest(t, h)
	target := h.cfg.NewAPI.RedirectURL + "?" + params.Encode()
	for _, badBrowser := range []*http.Cookie{encodedCookie(oauthPendingBrowserCookieName, "wrong"), encodedCookie(oauthPendingBrowserCookieName, "")} {
		rec := newAPIRequest(h.NewAPIOAuthCallback, target, "", badBrowser)
		assertOAuthRedirectError(t, rec.Header().Get("Location"), "invalid_state", "")
	}
	store.FastForward(11 * time.Minute)
	rec := newAPIRequest(h.NewAPIOAuthCallback, target, "", browser)
	assertOAuthRedirectError(t, rec.Header().Get("Location"), "invalid_state", "")
	for _, code := range []string{"bad-sub", "bad-issuer", "redirect", "malformed", "denied", "", "cancel"} {
		t.Run(fmt.Sprintf("code=%s", code), func(t *testing.T) {
			params, browser := startNewAPIForTest(t, h)
			params.Set("code", code)
			expected := "exchange_failed"
			if code == "" {
				expected = "missing_code"
			}
			if code == "cancel" {
				params.Set("error", "access_denied")
				expected = "access_denied"
			}
			target := h.cfg.NewAPI.RedirectURL + "?" + params.Encode()
			rec := newAPIRequest(h.NewAPIOAuthCallback, target, "", browser)
			assertOAuthRedirectError(t, rec.Header().Get("Location"), expected, "")
			replay := newAPIRequest(h.NewAPIOAuthCallback, target, "", browser)
			assertOAuthRedirectError(t, replay.Header().Get("Location"), "invalid_state", "")
		})
	}
	require.Zero(t, db.PendingAuthSession.Query().CountX(t.Context()))
	require.Zero(t, db.User.Query().CountX(t.Context()))
}

func TestNewAPIDisabledAndInvalidOrigin(t *testing.T) {
	h, _ := newOAuthPendingFlowTestHandler(t, false)
	setupNewAPIForTest(t, h)
	rec := newAPIRequest(h.NewAPIOAuthStart, "https://other.example.com"+oauthPendingBrowserCookiePath+"/newapi/start", "")
	require.Equal(t, http.StatusBadRequest, rec.Code)

	h.cfg.NewAPI.RedirectURL = "https://app.example.com:443" + oauthPendingBrowserCookiePath + "/newapi/callback"
	rec = newAPIRequest(h.NewAPIOAuthStart, newAPITestBase+"/newapi/start?redirect=/profile", "")
	require.Equal(t, http.StatusFound, rec.Code, rec.Body.String())
	h.cfg.NewAPI.RedirectURL = newAPITestBase + "/newapi/callback"

	cookies := authorizeNewAPIForTest(t, h)
	h.cfg.NewAPI.Enabled = false
	rec = newAPIRequest(h.NewAPIOAuthStart, newAPITestBase+"/newapi/start", "")
	require.Equal(t, http.StatusNotFound, rec.Code)
	rec = newAPIRequest(h.NewAPIOAuthCallback, h.cfg.NewAPI.RedirectURL, "")
	require.Equal(t, http.StatusNotFound, rec.Code)
	rec = newAPIRequest(h.ExchangePendingOAuthCompletion, newAPITestBase+"/pending/exchange", "{}", cookies...)
	require.NotEqual(t, http.StatusOK, rec.Code)
}

func TestNewAPIPromoCookieCleanupOnCallback(t *testing.T) {
	h, _ := newOAuthPendingFlowTestHandler(t, false)
	setupNewAPIForTest(t, h)
	params, browser := startNewAPIForTest(t, h)
	promo := encodedCookie(oauthPromoCodeCookieName, "PROMO123")
	target := h.cfg.NewAPI.RedirectURL + "?" + params.Encode()
	rec := newAPIRequest(h.NewAPIOAuthCallback, target, "", browser, promo)
	require.Equal(t, newAPIFrontendCallback, rec.Header().Get("Location"))
	clearedPromo := findCookie(rec.Result().Cookies(), oauthPromoCodeCookieName)
	require.NotNil(t, clearedPromo)
	require.Equal(t, -1, clearedPromo.MaxAge)
}
