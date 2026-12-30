package handler

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/oauth"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

const (
	newAPILinkPrefix      = "migration."
	newAPILinkCookie      = "newapi_migration_browser"
	newAPIMigrationReturn = "/new-api-migration"
)

type newAPILinkTransaction struct {
	UserID          int64
	Session         string
	Redirect        string
	Intent          string
	Link            bool
	ExpectedSubject string
	Verifier        string
	Code            string
}

func newAPISession(c *gin.Context) string {
	session := c.GetString(middleware.ContextKeySessionID)
	if session == "" {
		session = c.GetHeader("Authorization")
	}
	if session == "" {
		return ""
	}
	return fmt.Sprintf("%x", sha256.Sum256([]byte(session)))
}

func (h *AuthHandler) newAPILinkConnection(c *gin.Context) (service.NewAPIConnection, bool) {
	c.Header("Cache-Control", "no-store")
	c.Header("Referrer-Policy", "no-referrer")
	cfg, err := h.newAPIConnection(c.Request.Context())
	return cfg, err == nil && h.newAPI != nil && h.oauthStateStore != nil && (cfg.LinkEnabled || cfg.MigrationEnabled) && cfg.Validate() == nil && matchesNewAPIOrigin(c, cfg.RedirectURL)
}

func setNewAPILinkCookie(c *gin.Context, value string, age int) {
	http.SetCookie(c.Writer, &http.Cookie{Name: newAPILinkCookie, Value: value, Path: oauthPendingBrowserCookiePath + "/newapi", MaxAge: age, HttpOnly: true, Secure: isRequestHTTPS(c), SameSite: http.SameSiteLaxMode})
}

func (h *AuthHandler) NewAPILinkStart(c *gin.Context) {
	cfg, ok := h.newAPILinkConnection(c)
	if !ok {
		response.ErrorFrom(c, service.ErrNewAPIConnectionChanged)
		return
	}
	user, ok := middleware.GetAuthSubjectFromContext(c)
	session := newAPISession(c)
	if !ok || session == "" {
		response.Unauthorized(c, "Sign in again")
		return
	}
	var req struct {
		Intent string `json:"intent"`
	}
	if c.ShouldBindJSON(&req) != nil {
		response.BadRequest(c, "Invalid authorization intent")
		return
	}
	ctx := c.Request.Context()
	if req.Intent == "balance_migrate" && cfg.Version == "" && cfg.Enabled {
		var err error
		cfg, err = h.newAPI.ResolveNewAPIMigrationConnection(ctx)
		if err != nil {
			response.ErrorFrom(c, service.ErrNewAPIConnectionChanged)
			return
		}
	}
	account, err := h.newAPI.LinkedNewAPIAccount(ctx, cfg, user.UserID)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	tx := newAPILinkTransaction{UserID: user.UserID, Session: session, Redirect: newAPIMigrationReturn, Intent: req.Intent}
	var scope string
	switch {
	case req.Intent == "link" && cfg.LinkEnabled && account == nil:
		scope = "profile login"
		tx.Link = true
	case req.Intent == "balance_migrate" && cfg.MigrationEnabled && account != nil:
		scope = "profile balance:read balance:migrate"
		tx.ExpectedSubject = account.Subject
	case req.Intent == "balance_migrate" && cfg.MigrationEnabled && cfg.LinkEnabled && account == nil:
		scope = "profile balance:read balance:migrate"
		tx.Link = true
	default:
		response.ErrorFrom(c, service.ErrNewAPIConflict)
		return
	}
	state, err := oauth.GenerateState()
	if err != nil {
		response.ErrorFrom(c, service.ErrServiceUnavailable)
		return
	}
	state = newAPILinkPrefix + state
	browser, err := generateOAuthPendingBrowserSession()
	if err != nil {
		response.ErrorFrom(c, service.ErrServiceUnavailable)
		return
	}
	tx.Verifier, err = oauth.GenerateCodeVerifier()
	if err != nil {
		response.ErrorFrom(c, service.ErrServiceUnavailable)
		return
	}
	encoded, err := json.Marshal(tx)
	if err != nil || h.oauthStateStore.Set(ctx, newAPITransactionKey(cfg, state, browser), encoded, oauthPendingCookieMaxAgeSec*time.Second) != nil {
		response.ErrorFrom(c, service.ErrServiceUnavailable)
		return
	}
	setNewAPILinkCookie(c, browser, oauthPendingCookieMaxAgeSec)
	params := url.Values{"response_type": {"code"}, "client_id": {cfg.ClientID}, "redirect_uri": {cfg.RedirectURL}, "state": {state}, "code_challenge": {oauth.GenerateCodeChallenge(tx.Verifier)}, "code_challenge_method": {"S256"}, "intent": {tx.Intent}, "scope": {scope}, "prompt": {"consent"}}
	respondOAuthStart(c, cfg.IssuerURL+"/sso/sub2api/authorize?"+params.Encode())
}

// A top-level OAuth callback has no Authorization header. Stage the one-use
// code for the original browser and require a JWT-authenticated POST before
// exchanging the code or changing an identity. Never mint a local session.
func (h *AuthHandler) newAPILinkCallback(c *gin.Context) {
	redirect := func(status string) { c.Redirect(http.StatusSeeOther, newAPIMigrationReturn+"?oauth="+status) }
	cfg, ok := h.newAPILinkConnection(c)
	if !ok {
		redirect("disabled")
		return
	}
	q, err := url.ParseQuery(c.Request.URL.RawQuery)
	browser, _ := c.Cookie(newAPILinkCookie)
	if err != nil || len(q["state"]) != 1 || browser == "" {
		redirect("expired")
		return
	}
	ctx := c.Request.Context()
	raw, err := h.oauthStateStore.GetDel(ctx, newAPITransactionKey(cfg, q.Get("state"), browser))
	var tx newAPILinkTransaction
	if err != nil || json.Unmarshal(raw, &tx) != nil || tx.Redirect != newAPIMigrationReturn || tx.Verifier == "" {
		redirect("expired")
		return
	}
	if q.Has("error") {
		if q.Get("error") == "access_denied" {
			redirect("cancelled")
		} else {
			redirect("failed")
		}
		return
	}
	if len(q["code"]) != 1 || strings.TrimSpace(q.Get("code")) == "" {
		redirect("failed")
		return
	}
	tx.Code = q.Get("code")
	raw, err = json.Marshal(tx)
	if err != nil || h.oauthStateStore.Set(ctx, newAPITransactionKey(cfg, "finish", browser), raw, time.Minute) != nil {
		redirect("failed")
		return
	}
	redirect("complete")
}

func (h *AuthHandler) NewAPILinkFinish(c *gin.Context) {
	cfg, ok := h.newAPILinkConnection(c)
	if !ok {
		response.ErrorFrom(c, service.ErrNewAPIConnectionChanged)
		return
	}
	user, ok := middleware.GetAuthSubjectFromContext(c)
	browser, _ := c.Cookie(newAPILinkCookie)
	if !ok || browser == "" {
		response.ErrorFrom(c, service.ErrPendingAuthSessionNotFound)
		return
	}
	ctx := c.Request.Context()
	data, err := h.oauthStateStore.GetDel(ctx, newAPITransactionKey(cfg, "finish", browser))
	setNewAPILinkCookie(c, "", -1)
	var tx newAPILinkTransaction
	if err != nil || json.Unmarshal(data, &tx) != nil || tx.Redirect != newAPIMigrationReturn || tx.Code == "" || tx.UserID != user.UserID || tx.Session == "" || tx.Session != newAPISession(c) {
		response.ErrorFrom(c, service.ErrPendingAuthSessionNotFound)
		return
	}
	if tx.Intent == "balance_migrate" && cfg.Version == "" && cfg.Enabled {
		var err error
		cfg, err = h.newAPI.ResolveNewAPIMigrationConnection(ctx)
		if err != nil {
			response.ErrorFrom(c, service.ErrNewAPIConnectionChanged)
			return
		}
	}
	if !(tx.Intent == "link" && cfg.LinkEnabled || tx.Intent == "balance_migrate" && cfg.MigrationEnabled && (!tx.Link || cfg.LinkEnabled)) {
		response.ErrorFrom(c, service.ErrNewAPIConnectionChanged)
		return
	}
	identity, err := exchangeNewAPICode(ctx, cfg.NewAPIConnectConfig, tx.Code, tx.Verifier)
	if err != nil || identity.Intent != tx.Intent {
		response.ErrorFrom(c, service.ErrNewAPIAuthorization)
		return
	}
	if tx.Intent == "link" {
		if identity.Category != "identity" || !slices.Contains(identity.Scopes, "login") || slices.Contains(identity.Scopes, "balance:read") || slices.Contains(identity.Scopes, "balance:migrate") {
			response.ErrorFrom(c, service.ErrNewAPIAuthorization)
			return
		}
		err = h.newAPI.LinkNewAPIAccount(ctx, cfg, user.UserID, identity.Subject, identity.Username)
	} else {
		if identity.Category != "balance" || slices.Contains(identity.Scopes, "login") || !slices.Contains(identity.Scopes, "balance:read") || !slices.Contains(identity.Scopes, "balance:migrate") {
			service.RevokeNewAPIGrant(ctx, cfg, identity.Token)
			response.ErrorFrom(c, service.ErrNewAPIAuthorization)
			return
		}
		if tx.Link {
			err = h.newAPI.LinkAndAcceptBalanceGrant(ctx, cfg, user.UserID, identity.Subject, identity.Username, identity.Token)
		} else if identity.Subject != tx.ExpectedSubject {
			service.RevokeNewAPIGrant(ctx, cfg, identity.Token)
			err = service.ErrNewAPIConflict
		} else {
			err = h.newAPI.AcceptBalanceGrant(ctx, cfg, user.UserID, identity.Subject, identity.Token)
		}
	}
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"intent": tx.Intent, "linked": tx.Link})
}

func (h *AuthHandler) NewAPILogo(c *gin.Context) {
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Content-Security-Policy", "default-src 'none'; sandbox")
	c.Header("Cache-Control", "no-store")
	cfg, err := h.newAPIConnection(c.Request.Context())
	if err != nil || !(cfg.Enabled || cfg.LinkEnabled || cfg.MigrationEnabled) {
		c.Status(http.StatusNotFound)
		return
	}
	data, mime, err := cfg.Logo(c.Request.Context())
	if err != nil {
		c.Status(http.StatusNotFound)
		return
	}
	c.Data(http.StatusOK, mime, data)
}
