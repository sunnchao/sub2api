package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/Wei-Shaw/sub2api/internal/config"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/oauth"
)

const NewAPIDisplayName = "Chirou API"

var (
	ErrNewAPIConnection        = infraerrors.BadRequest("NEWAPI_CONNECTION_INVALID", "Check the issuer, credentials and public callback URL")
	ErrNewAPIConnectionChanged = infraerrors.Conflict("NEWAPI_CONNECTION_CHANGED", "The connection changed. Reload and try again")
)

// NewAPIMigrationEncryptor distinguishes the persistent migration key from a
// process-local TOTP key when the operator has not configured one.
type NewAPIMigrationEncryptor struct{ SecretEncryptor }

// A saved disabled connection deliberately shadows environment defaults.
// Every save invalidates unfinished OAuth flows and unconfirmed quotes.
type NewAPIConnection struct {
	config.NewAPIConnectConfig
	AppID            int64  `json:"app_id"`
	DisplayName      string `json:"display_name"`
	LinkEnabled      bool   `json:"link_enabled"`
	MigrationEnabled bool   `json:"migration_enabled"`
	Version          string `json:"version"`
}

type storedNewAPIConnection struct {
	NewAPIConnection
	EncryptedSecret string `json:"encrypted_secret"`
}

type NewAPIConnectionInput struct {
	NewAPIConnection
	Secret      string `json:"client_secret"`
	PairingCode string `json:"pairing_code"`
	Reset       bool   `json:"reset"`
}

type NewAPIConnectionView struct {
	NewAPIConnection
	SecretConfigured bool   `json:"client_secret_configured"`
	Callback         string `json:"callback"`
	Source           string `json:"source"`
}

func parseNewAPIConnection(raw string, configured bool, cfg *config.Config) (storedNewAPIConnection, error) {
	var stored storedNewAPIConnection
	if configured {
		if json.Unmarshal([]byte(raw), &stored) != nil || stored.Version == "" {
			return storedNewAPIConnection{}, ErrNewAPIConnection
		}
	} else if cfg != nil {
		stored.NewAPIConnectConfig = cfg.NewAPI
		stored.LinkEnabled = cfg.NewAPI.Enabled
	}
	if stored.DisplayName == "" {
		stored.DisplayName = NewAPIDisplayName
	}
	return stored, nil
}

func (s *NewAPIMigrationService) storedConnection(ctx context.Context) (storedNewAPIConnection, error) {
	raw, err := s.settingRepo.GetValue(ctx, SettingKeyNewAPIConnection)
	if err != nil && !errors.Is(err, ErrSettingNotFound) {
		return storedNewAPIConnection{}, err
	}
	return parseNewAPIConnection(raw, err == nil, s.cfg)
}

func (s *NewAPIMigrationService) NewAPIConnection(ctx context.Context) (NewAPIConnection, error) {
	stored, err := s.storedConnection(ctx)
	if err != nil {
		return NewAPIConnection{}, err
	}
	if stored.Version != "" && (stored.Enabled || stored.LinkEnabled || stored.MigrationEnabled) {
		frontend := strings.TrimSuffix(s.settingService.GetFrontendURL(ctx), "/")
		if frontend != "" && frontend != stored.targetOrigin() {
			return NewAPIConnection{}, ErrNewAPIConnectionChanged
		}
	}
	if stored.EncryptedSecret != "" {
		if s.encryptor == nil {
			return NewAPIConnection{}, ErrNewAPIConnection
		}
		stored.ClientSecret, err = s.encryptor.Decrypt(stored.EncryptedSecret)
		if err != nil {
			return NewAPIConnection{}, ErrNewAPIConnection
		}
	}
	return stored.NewAPIConnection, nil
}

type envConnectionProbe struct {
	key              string
	appID            int64
	migrationEnabled bool
	expiresAt        time.Time
}

func envNewAPIConnectionKey(cfg config.NewAPIConnectConfig) string {
	sum := sha256.Sum256([]byte(strings.Join([]string{cfg.IssuerURL, cfg.ClientID, cfg.ClientSecret, cfg.RedirectURL}, "\x00")))
	return hex.EncodeToString(sum[:])
}

func (s *NewAPIMigrationService) ResolveNewAPIMigrationConnection(ctx context.Context) (NewAPIConnection, error) {
	conn, err := s.NewAPIConnection(ctx)
	if err != nil || conn.Version != "" || !conn.Enabled || conn.Validate() != nil {
		return conn, err
	}
	key := envNewAPIConnectionKey(conn.NewAPIConnectConfig)
	now := time.Now()
	s.envProbeMu.Lock()
	if s.envProbe.key == key && now.Before(s.envProbe.expiresAt) {
		conn.AppID = s.envProbe.appID
		conn.MigrationEnabled = s.envProbe.migrationEnabled
		s.envProbeMu.Unlock()
		return conn, nil
	}
	s.envProbeMu.Unlock()

	probe := conn
	probe.MigrationEnabled = true
	diagnostic := diagnoseNewAPI(ctx, probe)
	entry := envConnectionProbe{
		key:       key,
		expiresAt: time.Now().Add(15 * time.Second),
	}
	if diagnostic.OK && diagnostic.AppID > 0 {
		entry.appID = diagnostic.AppID
		entry.migrationEnabled = true
		entry.expiresAt = time.Now().Add(60 * time.Second)
	}
	s.envProbeMu.Lock()
	s.envProbe = entry
	s.envProbeMu.Unlock()
	conn.AppID = entry.appID
	conn.MigrationEnabled = entry.migrationEnabled
	return conn, nil
}

func (s *NewAPIMigrationService) ConnectionView(ctx context.Context, origin string) (*NewAPIConnectionView, error) {
	// An administrator can replace or reset a damaged secret without decrypting it.
	stored, err := s.storedConnection(ctx)
	if err != nil {
		return nil, err
	}
	conn := stored.NewAPIConnection
	configured := stored.EncryptedSecret != "" || conn.ClientSecret != ""
	conn.ClientSecret = ""
	if frontend := s.settingService.GetFrontendURL(ctx); frontend != "" {
		origin = frontend
	}
	origin = strings.TrimSuffix(origin, "/")
	callback := origin + config.NewAPICallbackPath
	if err := validateNewAPIOrigins(config.NewAPIConnectConfig{IssuerURL: origin, RedirectURL: callback}); err != nil {
		return nil, err
	}
	source := "database"
	if conn.Version == "" {
		source = "environment"
		if conn.IssuerURL == "" {
			source = "default"
		}
	}
	return &NewAPIConnectionView{NewAPIConnection: conn, SecretConfigured: configured, Callback: callback, Source: source}, nil
}

func (s *NewAPIMigrationService) prepareConnection(ctx context.Context, origin string, input NewAPIConnectionInput) (NewAPIConnection, error) {
	view, err := s.ConnectionView(ctx, origin)
	if err != nil {
		return NewAPIConnection{}, err
	}
	if input.Version != view.Version {
		return NewAPIConnection{}, ErrNewAPIConnectionChanged
	}
	if input.Reset {
		return NewAPIConnection{DisplayName: NewAPIDisplayName, NewAPIConnectConfig: config.NewAPIConnectConfig{RedirectURL: view.Callback}}, nil
	}
	next := input.NewAPIConnection
	next.AppID = 0 // Never trust the browser for the remote application identity.
	next.DisplayName = strings.TrimSpace(next.DisplayName)
	if next.DisplayName == "" {
		next.DisplayName = NewAPIDisplayName
	}
	next.IssuerURL = strings.TrimSuffix(strings.TrimSpace(next.IssuerURL), "/")
	next.ClientID = strings.TrimSpace(next.ClientID)
	next.ClientSecret = strings.TrimSpace(input.Secret)
	if next.RedirectURL != view.Callback || len(next.IssuerURL) > 512 || len(next.ClientID) > 256 || len(next.ClientSecret) > 4096 || utf8.RuneCountInString(next.DisplayName) > 64 || strings.IndexFunc(next.DisplayName, unicode.IsControl) >= 0 {
		return NewAPIConnection{}, ErrNewAPIConnection
	}
	if err := validateNewAPIOrigins(next.NewAPIConnectConfig); err != nil {
		return NewAPIConnection{}, err
	}
	if input.PairingCode != "" {
		if next.ClientSecret != "" {
			return NewAPIConnection{}, ErrNewAPIConnection
		}
		if s.encryptor == nil {
			return NewAPIConnection{}, ErrNewAPIConnection
		}
		if err := pairNewAPI(ctx, &next, strings.TrimSpace(input.PairingCode)); err != nil {
			return NewAPIConnection{}, err
		}
	} else if next.ClientSecret == "" && view.IssuerURL == next.IssuerURL && view.ClientID == next.ClientID && view.RedirectURL == next.RedirectURL {
		current, err := s.NewAPIConnection(ctx)
		if err != nil || current.Version != view.Version {
			return NewAPIConnection{}, ErrNewAPIConnectionChanged
		}
		next.ClientSecret = current.ClientSecret
		if view.MigrationEnabled && next.MigrationEnabled {
			next.AppID = view.AppID
		}
	}
	if next.Enabled || next.LinkEnabled || next.MigrationEnabled || next.ClientSecret != "" {
		if next.Validate() != nil {
			return NewAPIConnection{}, ErrNewAPIConnection
		}
	}
	return next, nil
}

func (s *NewAPIMigrationService) SaveConnection(ctx context.Context, origin string, input NewAPIConnectionInput) (*NewAPIConnectionView, error) {
	conn, err := s.prepareConnection(ctx, origin, input)
	if err != nil {
		return nil, err
	}
	retainGrants := conn.AppID > 0 && input.PairingCode == ""
	if conn.MigrationEnabled && conn.AppID == 0 {
		diagnostic := diagnoseNewAPI(ctx, conn)
		if !diagnostic.OK || diagnostic.AppID <= 0 {
			return nil, ErrNewAPIConnection
		}
		conn.AppID = diagnostic.AppID
	}
	stored := storedNewAPIConnection{NewAPIConnection: conn}
	if conn.ClientSecret != "" {
		if s.encryptor == nil {
			return nil, ErrNewAPIConnection
		}
		stored.EncryptedSecret, err = s.encryptor.Encrypt(conn.ClientSecret)
		if err != nil {
			return nil, ErrNewAPIConnection
		}
	}
	stored.Version, err = oauth.GenerateState()
	if err != nil {
		return nil, err
	}
	encoded, err := json.Marshal(stored)
	if err != nil {
		return nil, err
	}
	if err = s.repo.SaveNewAPIConnection(ctx, input.Version, string(encoded), retainGrants); err != nil {
		return nil, err
	}
	s.envProbeMu.Lock()
	s.envProbe = envConnectionProbe{}
	s.envProbeMu.Unlock()
	s.settingService.NotifySettingsUpdated()
	return s.ConnectionView(ctx, origin)
}

func newAPILoopback(host string) bool {
	addr, err := netip.ParseAddr(host)
	return strings.EqualFold(host, "localhost") || (err == nil && addr.IsLoopback())
}

func validateNewAPIOrigins(cfg config.NewAPIConnectConfig) error {
	cfg.ClientID, cfg.ClientSecret = "validate", "validate"
	if cfg.Validate() != nil {
		return ErrNewAPIConnection
	}
	issuer, _ := url.Parse(cfg.IssuerURL)
	callback, _ := url.Parse(cfg.RedirectURL)
	// Explicit loopback on both sides is reserved for local development.
	if newAPILoopback(issuer.Hostname()) && !newAPILoopback(callback.Hostname()) {
		return ErrNewAPIConnection
	}
	for _, u := range []*url.URL{issuer, callback} {
		if addr, err := netip.ParseAddr(u.Hostname()); err == nil && !addr.IsLoopback() && !newAPIPublicAddress(addr) {
			return ErrNewAPIConnection
		}
	}
	return nil
}

var newAPIReserved = []netip.Prefix{
	netip.MustParsePrefix("100.64.0.0/10"), netip.MustParsePrefix("192.0.0.0/24"), netip.MustParsePrefix("198.18.0.0/15"), netip.MustParsePrefix("64:ff9b::/96"), netip.MustParsePrefix("2002::/16"),
}

func newAPIPublicAddress(addr netip.Addr) bool {
	addr = addr.Unmap()
	if !addr.IsGlobalUnicast() || addr.IsPrivate() || addr.Zone() != "" {
		return false
	}
	for _, prefix := range newAPIReserved {
		if prefix.Contains(addr) {
			return false
		}
	}
	return true
}

// Resolve in DialContext and dial the checked IP. The request URL continues to
// supply the original HTTP Host and TLS server name. Never proxy or redirect.
func NewChirouHTTPClient(cfg config.NewAPIConnectConfig) *http.Client {
	cfg.ClientID, cfg.ClientSecret = "validate", "validate"
	transport := &http.Transport{DisableKeepAlives: true, MaxResponseHeaderBytes: 32 << 10}
	transport.DialContext = func(ctx context.Context, network, target string) (net.Conn, error) {
		if cfg.Validate() != nil {
			return nil, ErrNewAPIConnection
		}
		issuer, _ := url.Parse(cfg.IssuerURL)
		host, port, err := net.SplitHostPort(target)
		if err != nil || !strings.EqualFold(host, issuer.Hostname()) {
			return nil, ErrNewAPIConnection
		}
		ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
		if err != nil || len(ips) == 0 {
			return nil, ErrNewAPIConnection
		}
		for _, addr := range ips {
			if !newAPIPublicAddress(addr) && !(newAPILoopback(host) && addr.IsLoopback()) {
				return nil, ErrNewAPIConnection
			}
		}
		dialer := net.Dialer{Timeout: 4 * time.Second}
		for _, addr := range ips {
			conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(addr.String(), port))
			if err == nil {
				return conn, nil
			}
		}
		return nil, ErrNewAPIUpstreamUnavailable
	}
	return &http.Client{Timeout: 10 * time.Second, Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}
