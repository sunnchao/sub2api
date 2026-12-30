package service

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	_ "golang.org/x/image/webp"
)

const chirouAPIPath = "/api/sso/sub2api/"

// Only protocol error codes are used locally. Never log the upstream body,
// redirect target, request headers or a credential-bearing URL.
type chirouError struct {
	Code        string `json:"error"`
	Reauthorize bool   `json:"reauthorize_required"`
	Status      int    `json:"-"`
}

func (e *chirouError) Error() string { return "Chirou API request rejected" }

func chirouRequest(ctx context.Context, conn NewAPIConnection, method, path string, input, output any, token string) error {
	var body io.Reader
	if input != nil {
		encoded, err := json.Marshal(input)
		if err != nil {
			return err
		}
		body = bytes.NewReader(encoded)
	}
	req, err := http.NewRequestWithContext(ctx, method, conn.IssuerURL+chirouAPIPath+path, body)
	if err != nil {
		return ErrNewAPIConnection
	}
	req.Header.Set("Accept", "application/json")
	if input != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if path != "metadata" && path != "pairing/exchange" {
		req.Header.Set("X-Chirou-Client-Id", conn.ClientID)
		req.Header.Set("X-Chirou-Client-Secret", conn.ClientSecret)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
	}
	resp, err := NewChirouHTTPClient(conn.NewAPIConnectConfig).Do(req)
	if err != nil {
		return ErrNewAPIUpstreamUnavailable
	}
	defer func() { _ = resp.Body.Close() }()
	const limit = 64 << 10
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil || len(data) > limit {
		return ErrNewAPIUpstreamUnavailable
	}
	if resp.StatusCode != http.StatusOK {
		var failure chirouError
		if json.Unmarshal(data, &failure) != nil {
			return ErrNewAPIUpstreamUnavailable
		}
		failure.Status = resp.StatusCode
		return &failure
	}
	if json.Unmarshal(data, output) != nil {
		return ErrNewAPIUpstreamUnavailable
	}
	return nil
}

func chirouRequestError(err error) error {
	var upstream *chirouError
	if !errors.As(err, &upstream) || upstream.Status >= 500 {
		return ErrNewAPIUpstreamUnavailable
	}
	switch upstream.Code {
	case "invalid_client", "app_disabled", "unauthorized_client", "site_mismatch", "redirect_uri_mismatch", "issuer_mismatch":
		return ErrNewAPIConnection
	case "invalid_pairing_code", "pairing_code_expired", "pairing_code_used":
		return infraerrors.BadRequest("NEWAPI_PAIRING_INVALID", "Request a new pairing code")
	case "subject_mismatch":
		return ErrNewAPIConflict
	case "quota_rate_changed":
		return ErrNewAPIConnectionChanged
	case "invalid_amount":
		return ErrNewAPIAmount
	case "insufficient_balance":
		return ErrNewAPIQuotaEmpty
	case "invalid_token", "grant_expired", "grant_revoked", "insufficient_scope", "user_auth_invalidated", "app_config_changed":
		return ErrNewAPIAuthorization
	}
	if upstream.Reauthorize {
		return ErrNewAPIAuthorization
	}
	return ErrNewAPIUpstreamUnavailable
}

func RevokeNewAPIGrant(ctx context.Context, conn NewAPIConnection, token string) {
	if token == "" || conn.Validate() != nil {
		return
	}
	revokeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()
	var out struct {
		Revoked bool `json:"revoked"`
	}
	_ = chirouRequest(revokeCtx, conn, http.MethodPost, "grants/revoke", struct{}{}, &out, token)
}

func (conn NewAPIConnection) targetOrigin() string {
	return strings.TrimSuffix(conn.RedirectURL, config.NewAPICallbackPath)
}

func (conn NewAPIConnection) requestedScopes() []string {
	scopes := []string{"profile"}
	if conn.Enabled || conn.LinkEnabled {
		scopes = append(scopes, "login")
	}
	if conn.MigrationEnabled {
		scopes = append(scopes, "balance:read", "balance:migrate")
	}
	return scopes
}

func pairNewAPI(ctx context.Context, conn *NewAPIConnection, code string) error {
	if code == "" || len(code) > 512 {
		return ErrNewAPIConnection
	}
	payload := map[string]string{"pairing_code": code, "target_origin": conn.targetOrigin(), "redirect_uri": conn.RedirectURL, "expected_issuer": conn.IssuerURL}
	var out struct {
		AppID        int64    `json:"app_id"`
		Issuer       string   `json:"issuer"`
		TargetOrigin string   `json:"target_origin"`
		RedirectURI  string   `json:"redirect_uri"`
		ClientID     string   `json:"client_id"`
		ClientSecret string   `json:"client_secret"`
		Scopes       []string `json:"allowed_scopes"`
	}
	if err := chirouRequest(ctx, *conn, http.MethodPost, "pairing/exchange", payload, &out, ""); err != nil {
		return chirouRequestError(err)
	}
	if out.AppID <= 0 || out.Issuer != conn.IssuerURL || out.TargetOrigin != conn.targetOrigin() || out.RedirectURI != conn.RedirectURL || out.ClientID == "" || out.ClientSecret == "" || len(out.ClientID) > 256 || len(out.ClientSecret) > 4096 {
		return ErrNewAPIConnection
	}
	conn.AppID = out.AppID
	conn.ClientID = out.ClientID
	conn.ClientSecret = out.ClientSecret
	// A pairing code is single-use. Persist the credentials even if an optional
	// permission was not granted, and leave that local switch off.
	conn.Enabled = conn.Enabled && slices.Contains(out.Scopes, "login")
	conn.LinkEnabled = conn.LinkEnabled && slices.Contains(out.Scopes, "login")
	conn.MigrationEnabled = conn.MigrationEnabled && slices.Contains(out.Scopes, "balance:read") && slices.Contains(out.Scopes, "balance:migrate")
	return nil
}

type NewAPIDiagnostics struct {
	AppID  int64           `json:"-"`
	OK     bool            `json:"ok"`
	Checks map[string]bool `json:"checks"`
}

func (s *NewAPIMigrationService) DiagnoseConnection(ctx context.Context, origin string, input NewAPIConnectionInput) (*NewAPIDiagnostics, error) {
	conn, err := s.prepareConnection(ctx, origin, input)
	if err != nil || conn.Validate() != nil {
		return nil, ErrNewAPIConnection
	}
	return diagnoseNewAPI(ctx, conn), nil
}

func diagnoseNewAPI(ctx context.Context, conn NewAPIConnection) *NewAPIDiagnostics {
	checks := map[string]bool{"site": false, "credentials_valid": false, "app_enabled": false, "issuer_match": false, "target_origin_match": false, "redirect_uri_match": false, "scopes_satisfied": false}
	result := &NewAPIDiagnostics{Checks: checks}
	if _, err := newAPIMetadata(ctx, conn); err != nil {
		return result
	}
	checks["site"] = true
	payload := map[string]any{"redirect_uri": conn.RedirectURL, "target_origin": conn.targetOrigin(), "expected_issuer": conn.IssuerURL, "required_scopes": conn.requestedScopes()}
	var out struct {
		AppID        int64           `json:"app_id"`
		OK           bool            `json:"ok"`
		Issuer       string          `json:"issuer"`
		TargetOrigin string          `json:"target_origin"`
		Checks       map[string]bool `json:"checks"`
	}
	if err := chirouRequest(ctx, conn, http.MethodPost, "connection/test", payload, &out, ""); err != nil {
		var failure *chirouError
		if errors.As(err, &failure) && failure.Code == "app_disabled" {
			checks["credentials_valid"] = true
		}
		return result
	}
	result.AppID = out.AppID
	result.OK = out.OK
	for key := range checks {
		if key == "site" {
			continue
		}
		checks[key] = out.Checks[key]
		if key == "credentials_valid" {
			checks[key] = checks[key] && out.AppID > 0 && (conn.AppID == 0 || out.AppID == conn.AppID)
		}
		if key == "issuer_match" {
			checks[key] = checks[key] && out.Issuer == conn.IssuerURL
		}
		if key == "target_origin_match" {
			checks[key] = checks[key] && out.TargetOrigin == conn.targetOrigin()
		}
		result.OK = result.OK && checks[key]
	}
	return result
}

func newAPIMetadata(ctx context.Context, conn NewAPIConnection) (string, error) {
	var out struct {
		Issuer  string `json:"issuer"`
		LogoURL string `json:"logo_url"`
	}
	if err := chirouRequest(ctx, conn, http.MethodGet, "metadata", nil, &out, ""); err != nil || out.Issuer != conn.IssuerURL {
		return "", ErrNewAPIConnection
	}
	return out.LogoURL, nil
}

func (s *NewAPIMigrationService) PreviewLogo(ctx context.Context, origin, issuer string) (string, error) {
	view, err := s.ConnectionView(ctx, origin)
	if err != nil {
		return "", err
	}
	conn := NewAPIConnection{NewAPIConnectConfig: config.NewAPIConnectConfig{IssuerURL: strings.TrimSuffix(strings.TrimSpace(issuer), "/"), RedirectURL: view.Callback}}
	if err = validateNewAPIOrigins(conn.NewAPIConnectConfig); err != nil {
		return "", err
	}
	data, mime, err := conn.Logo(ctx)
	if err != nil {
		return "", err
	}
	return "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(data), nil
}

func (conn NewAPIConnection) Logo(ctx context.Context) ([]byte, string, error) {
	raw, err := newAPIMetadata(ctx, conn)
	if err != nil {
		return nil, "", err
	}
	u, err := url.Parse(raw)
	if err != nil || u.User != nil || u.Fragment != "" || u.Hostname() == "" {
		return nil, "", ErrNewAPIConnection
	}
	logoOrigin := u.Scheme + "://" + u.Host
	if logoOrigin != conn.IssuerURL && (u.Scheme != "https" || newAPILoopback(u.Hostname())) {
		return nil, "", ErrNewAPIConnection
	}
	cfg := config.NewAPIConnectConfig{IssuerURL: logoOrigin, RedirectURL: conn.RedirectURL}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, "", ErrNewAPIConnection
	}
	resp, err := NewChirouHTTPClient(cfg).Do(req)
	if err != nil {
		return nil, "", ErrNewAPIUpstreamUnavailable
	}
	defer func() { _ = resp.Body.Close() }()
	const limit = 512 << 10
	if resp.StatusCode != http.StatusOK || resp.ContentLength > limit {
		return nil, "", ErrNewAPIConnection
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil || len(data) > limit {
		return nil, "", ErrNewAPIConnection
	}
	dimensions, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || dimensions.Width < 1 || dimensions.Height < 1 || dimensions.Width > 2048 || dimensions.Height > 2048 || !slices.Contains([]string{"png", "jpeg", "gif", "webp"}, format) {
		return nil, "", ErrNewAPIConnection
	}
	return data, "image/" + format, nil
}
