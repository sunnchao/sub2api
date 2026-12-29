package config

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestNewAPIConnectConfig(t *testing.T) {
	resetViperWithJWTSecret(t)
	cfg, err := Load()
	require.NoError(t, err)
	require.False(t, cfg.NewAPI.Enabled)

	t.Setenv("NEWAPI_CONNECT_ENABLED", "true")
	t.Setenv("NEWAPI_CONNECT_ISSUER_URL", "https://new.example.com/")
	t.Setenv("NEWAPI_CONNECT_CLIENT_ID", "sub2api")
	t.Setenv("NEWAPI_CONNECT_CLIENT_SECRET", "test-secret")
	t.Setenv("NEWAPI_CONNECT_REDIRECT_URL", "https://sub.example.com/api/v1/auth/oauth/newapi/callback")
	cfg, err = Load()
	require.NoError(t, err)
	require.True(t, cfg.NewAPI.Enabled)
	require.Equal(t, "https://new.example.com", cfg.NewAPI.IssuerURL)

	for _, issuer := range []string{"http://new.example.com", "https://issuer.example.com/a", "https://example.com?foo", "https://user:pass@example.com", "https://example.com#x", ""} {
		bad := cfg.NewAPI
		bad.IssuerURL = issuer
		require.Error(t, bad.Validate(), issuer)
	}
	for _, redirect := range []string{"https://sub.example.com/auth/newapi/callback", "https://sub.example.com/api/v1/auth/newapi/callback", cfg.NewAPI.RedirectURL + "/", cfg.NewAPI.RedirectURL + "?redirect=x", "http://sub.example.com/api/v1/auth/oauth/newapi/callback"} {
		bad := cfg.NewAPI
		bad.RedirectURL = redirect
		require.Error(t, bad.Validate(), redirect)
	}
	cfg.NewAPI.IssuerURL = "http://127.0.0.1:3000"
	cfg.NewAPI.RedirectURL = "http://localhost:8080/api/v1/auth/oauth/newapi/callback"
	require.NoError(t, cfg.NewAPI.Validate())
	cfg.NewAPI.RedirectURL = "http://LOCALHOST:8080/api/v1/auth/oauth/newapi/callback"
	require.NoError(t, cfg.NewAPI.Validate())
	cfg.NewAPI.ClientSecret = ""
	require.Error(t, cfg.NewAPI.Validate())
}
