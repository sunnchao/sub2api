package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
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
