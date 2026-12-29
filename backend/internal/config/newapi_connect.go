package config

import (
	"fmt"
	"net/netip"
	"net/url"
	"strings"
)

// NewAPIConnectConfig connects to a single trusted New API sign-in service.
type NewAPIConnectConfig struct {
	Enabled      bool   `mapstructure:"enabled"`
	IssuerURL    string `mapstructure:"issuer_url"`
	ClientID     string `mapstructure:"client_id"`
	ClientSecret string `mapstructure:"client_secret" json:"-"`
	RedirectURL  string `mapstructure:"redirect_url"`
}

func (cfg NewAPIConnectConfig) Validate() error {
	if strings.TrimSpace(cfg.ClientID) == "" || strings.TrimSpace(cfg.ClientSecret) == "" {
		return fmt.Errorf("newapi_connect.client_id and client_secret are required")
	}
	if err := validateNewAPIURL(cfg.IssuerURL, ""); err != nil {
		return fmt.Errorf("newapi_connect.issuer_url invalid: %w", err)
	}
	if err := validateNewAPIURL(cfg.RedirectURL, "/api/v1/auth/oauth/newapi/callback"); err != nil {
		return fmt.Errorf("newapi_connect.redirect_url invalid: %w", err)
	}
	return nil
}

func validateNewAPIURL(raw, path string) error {
	if _, err := ValidateFrontendBaseURL(raw); err != nil {
		return err
	}
	u, err := url.Parse(raw)
	if err != nil || u.EscapedPath() != path {
		return fmt.Errorf("expected exact URL path %q", path)
	}
	addr, _ := netip.ParseAddr(u.Hostname())
	if u.Scheme != "https" && !addr.IsLoopback() && !strings.EqualFold(u.Hostname(), "localhost") {
		return fmt.Errorf("HTTPS is required outside loopback")
	}
	return nil
}
