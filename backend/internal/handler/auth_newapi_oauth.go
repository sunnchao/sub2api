package handler

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/oauth"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

const newAPIFrontendCallback = "/auth/newapi/callback"

type newAPITransaction struct {
	Verifier   string
	RedirectTo string
}

type newAPIIdentity struct {
	Issuer   string   `json:"iss"`
	Subject  string   `json:"sub"`
	Username string   `json:"preferred_username"`
	Intent   string   `json:"intent"`
	Token    string   `json:"access_token"`
	Scopes   []string `json:"scopes"`
	Category string   `json:"grant_category"`
}

// Bind the one-time state to the browser and the exact client configuration.
// A callback from a different browser cannot consume the real transaction.
func newAPITransactionKey(cfg service.NewAPIConnection, state, browser string) string {
	key := strings.Join([]string{cfg.IssuerURL, cfg.ClientID, cfg.RedirectURL, cfg.Version, state, browser}, "\x00")
	return fmt.Sprintf("oauth:newapi:%x", sha256.Sum256([]byte(key)))
}

func (h *AuthHandler) newAPIConnection(ctx context.Context) (service.NewAPIConnection, error) {
	if h.newAPI != nil {
		return h.newAPI.NewAPIConnection(ctx)
	}
	var cfg service.NewAPIConnection
	if h.cfg != nil {
		cfg.NewAPIConnectConfig = h.cfg.NewAPI
		cfg.LinkEnabled = cfg.Enabled
	}
	return cfg, nil
}

func (h *AuthHandler) allowNewAPIRequest(c *gin.Context) (service.NewAPIConnection, bool) {
	c.Header("Cache-Control", "no-store")
	c.Header("Referrer-Policy", "no-referrer")
	cfg, err := h.newAPIConnection(c.Request.Context())
	if err != nil {
		response.ErrorFrom(c, service.ErrServiceUnavailable)
		return cfg, false
	}
	if !cfg.Enabled {
		response.NotFound(c, "Sign-in is disabled")
		return cfg, false
	}
	if h.oauthStateStore == nil || cfg.Validate() != nil {
		response.ErrorFrom(c, service.ErrServiceUnavailable)
		return cfg, false
	}
	if !matchesNewAPIOrigin(c, cfg.RedirectURL) {
		response.BadRequest(c, "Invalid callback origin")
		return cfg, false
	}
	return cfg, true
}

func matchesNewAPIOrigin(c *gin.Context, redirect string) bool {
	callback, err := url.Parse(redirect)
	if err != nil {
		return false
	}
	scheme := "http"
	if isRequestHTTPS(c) {
		scheme = "https"
	}
	return scheme == callback.Scheme && strings.EqualFold(normalizeHostForScheme(c.Request.Host, scheme), normalizeHostForScheme(callback.Host, callback.Scheme))
}

func normalizeHostForScheme(host, scheme string) string {
	host = strings.TrimSpace(host)
	defaultPort := ""
	switch scheme {
	case "https":
		defaultPort = "443"
	case "http":
		defaultPort = "80"
	}
	if defaultPort != "" {
		if h, p, err := net.SplitHostPort(host); err == nil && p == defaultPort {
			if strings.Contains(h, ":") {
				return "[" + h + "]"
			}
			return h
		}
	}
	return host
}

func (h *AuthHandler) NewAPIOAuthStart(c *gin.Context) {
	cfg, ok := h.allowNewAPIRequest(c)
	if !ok || !h.requireActionCaptchaForOAuthLoginStart(c) {
		return
	}
	state, err := oauth.GenerateState()
	if err != nil {
		response.ErrorFrom(c, service.ErrServiceUnavailable)
		return
	}
	browser, err := generateOAuthPendingBrowserSession()
	if err != nil {
		response.ErrorFrom(c, service.ErrServiceUnavailable)
		return
	}
	verifier, err := oauth.GenerateCodeVerifier()
	if err != nil {
		response.ErrorFrom(c, service.ErrServiceUnavailable)
		return
	}
	redirectTo := sanitizeFrontendRedirectPath(c.Query("redirect"))
	if redirectTo == "" || strings.Contains(redirectTo, "\\") {
		redirectTo = "/dashboard"
	}
	transaction, err := json.Marshal(newAPITransaction{Verifier: verifier, RedirectTo: redirectTo})
	if err != nil {
		response.ErrorFrom(c, service.ErrServiceUnavailable)
		return
	}
	key := newAPITransactionKey(cfg, state, browser)
	if err := h.oauthStateStore.Set(c.Request.Context(), key, transaction, oauthPendingCookieMaxAgeSec*time.Second); err != nil {
		response.ErrorFrom(c, service.ErrServiceUnavailable)
		return
	}
	secure := isRequestHTTPS(c)
	captureOAuthPromoCode(c, secure)
	setOAuthPendingBrowserCookie(c, browser, secure)
	clearOAuthPendingSessionCookie(c, secure)
	params := url.Values{
		"response_type":         {"code"},
		"client_id":             {cfg.ClientID},
		"redirect_uri":          {cfg.RedirectURL},
		"state":                 {state},
		"code_challenge":        {oauth.GenerateCodeChallenge(verifier)},
		"code_challenge_method": {"S256"},
	}
	if cfg.Version != "" {
		params.Set("intent", "login")
		params.Set("scope", "profile login")
	}
	respondOAuthStart(c, cfg.IssuerURL+"/sso/sub2api/authorize?"+params.Encode())
}

func (h *AuthHandler) NewAPIOAuthCallback(c *gin.Context) {
	if strings.HasPrefix(c.Query("state"), newAPILinkPrefix) {
		h.newAPILinkCallback(c)
		return
	}
	cfg, ok := h.allowNewAPIRequest(c)
	if !ok {
		return
	}
	clearPromo := func() { clearOAuthPromoCodeCookie(c, isRequestHTTPS(c)) }
	redirectErr := func(reason string) {
		clearPromo()
		redirectOAuthError(c, newAPIFrontendCallback, reason, "", "")
	}
	query, err := url.ParseQuery(c.Request.URL.RawQuery)
	if err != nil || len(query["state"]) != 1 || query.Get("state") == "" {
		redirectErr("invalid_state")
		return
	}
	browser, err := readOAuthPendingBrowserCookie(c)
	if err != nil || browser == "" {
		redirectErr("invalid_state")
		return
	}
	key := newAPITransactionKey(cfg, query.Get("state"), browser)
	data, err := h.oauthStateStore.GetDel(c.Request.Context(), key)
	var transaction newAPITransaction
	if err != nil || json.Unmarshal(data, &transaction) != nil || transaction.Verifier == "" {
		redirectErr("invalid_state")
		return
	}
	if query.Has("error") {
		reason := "authorization_failed"
		if query.Get("error") == "access_denied" {
			reason = "access_denied"
		}
		redirectErr(reason)
		return
	}
	code := query.Get("code")
	if len(query["code"]) != 1 || strings.TrimSpace(code) == "" {
		redirectErr("missing_code")
		return
	}
	identity, err := exchangeNewAPICode(c.Request.Context(), cfg.NewAPIConnectConfig, code, transaction.Verifier)
	if err != nil {
		redirectErr("exchange_failed")
		return
	}
	if slices.Contains(identity.Scopes, "balance:read") || slices.Contains(identity.Scopes, "balance:migrate") || (identity.Category != "" && identity.Category != "identity") {
		redirectErr("exchange_failed")
		return
	}
	if cfg.Version != "" && (identity.Category != "identity" || identity.Intent != "login" || !slices.Contains(identity.Scopes, "login") || slices.Contains(identity.Scopes, "balance:read") || slices.Contains(identity.Scopes, "balance:migrate")) {
		redirectErr("exchange_failed")
		return
	}
	if err := h.continueNewAPILogin(c, identity, browser, transaction.RedirectTo, cfg); err != nil {
		reason := "login_failed"
		if errors.Is(err, service.ErrUserNotActive) {
			reason = "account_disabled"
		}
		redirectErr(reason)
		return
	}
	clearPromo()
	redirectToFrontendCallback(c, newAPIFrontendCallback)
}

func exchangeNewAPICode(ctx context.Context, cfg config.NewAPIConnectConfig, code, verifier string) (*newAPIIdentity, error) {
	form := url.Values{
		"grant_type":    {"authorization_code"},
		"client_id":     {cfg.ClientID},
		"client_secret": {cfg.ClientSecret},
		"redirect_uri":  {cfg.RedirectURL},
		"code":          {code},
		"code_verifier": {verifier},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, cfg.IssuerURL+"/api/sso/sub2api/exchange", strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	client := service.NewChirouHTTPClient(cfg)
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("newapi exchange failed with HTTP %d", resp.StatusCode)
	}
	const limit = 16 << 10
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil || len(data) > limit {
		return nil, errors.New("invalid New API response")
	}
	var identity newAPIIdentity
	if err := json.Unmarshal(data, &identity); err != nil {
		return nil, err
	}
	id, err := strconv.ParseInt(identity.Subject, 10, 64)
	if identity.Issuer != cfg.IssuerURL || err != nil || id <= 0 || strconv.FormatInt(id, 10) != identity.Subject {
		return nil, errors.New("invalid New API identity")
	}
	return &identity, nil
}

func (h *AuthHandler) continueNewAPILogin(c *gin.Context, identity *newAPIIdentity, browser, redirectTo string, cfg service.NewAPIConnection) error {
	ctx := c.Request.Context()
	payload := oauthPendingSessionPayload{
		Intent: oauthIntentLogin,
		Identity: service.PendingAuthIdentityKey{
			ProviderType:    "newapi",
			ProviderKey:     identity.Issuer,
			ProviderSubject: identity.Subject,
		},
		BrowserSessionKey:      browser,
		RedirectTo:             redirectTo,
		UpstreamIdentityClaims: map[string]any{"issuer": identity.Issuer, "connection_version": cfg.Version},
		CompletionResponse:     map[string]any{"redirect": redirectTo},
	}
	user, err := h.findOAuthIdentityUser(ctx, payload.Identity)
	if err != nil {
		return err
	}
	if user != nil {
		payload.TargetUserID = &user.ID
		payload.ResolvedEmail = user.Email
	} else {
		// New API supplies no verified email. Only local registration with email
		// verification or an authenticated bind may establish the first link.
		if h.settingSvc.IsRegistrationEnabled(ctx) && !h.settingSvc.IsBackendModeEnabled(ctx) {
			payload.CompletionResponse["step"] = oauthPendingChoiceStep
			payload.CompletionResponse["create_account_allowed"] = true
		} else {
			payload.CompletionResponse["step"] = "bind_login_required"
		}
		if name := normalizeAdoptedOAuthDisplayName(identity.Username); name != "" {
			payload.UpstreamIdentityClaims["suggested_display_name"] = name
			payload.CompletionResponse["adoption_required"] = true
		}
	}
	return h.createOAuthPendingSession(c, payload)
}

func (h *AuthHandler) validatePendingNewAPISession(ctx context.Context, session *dbent.PendingAuthSession) error {
	if session.ProviderType != "newapi" {
		return nil
	}
	cfg, err := h.newAPIConnection(ctx)
	version, _ := session.UpstreamIdentityClaims["connection_version"].(string)
	if err != nil || !cfg.Enabled || session.ProviderKey != cfg.IssuerURL || cfg.Version != version {
		return service.ErrPendingAuthSessionNotFound
	}
	return nil
}
