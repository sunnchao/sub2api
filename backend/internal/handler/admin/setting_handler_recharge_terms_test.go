package admin

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestSettingHandler_PaymentRechargeTermsRequiredRoundTrip(t *testing.T) {
	gin.SetMode(gin.TestMode)
	repo := &settingHandlerRepoStub{values: map[string]string{}}
	settingSvc := service.NewSettingService(repo, &config.Config{Default: config.DefaultConfig{UserConcurrency: 5}})
	paymentCfgSvc := service.NewPaymentConfigService(nil, repo, nil)
	h := NewSettingHandler(settingSvc, nil, nil, nil, paymentCfgSvc, nil, nil)

	// Default GET returns false.
	{
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodGet, "/api/v1/admin/settings", nil)
		h.GetSettings(c)

		require.Equal(t, http.StatusOK, rec.Code)
		var resp struct {
			Data struct {
				PaymentRechargeTermsRequired bool `json:"payment_recharge_terms_required"`
			} `json:"data"`
		}
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp))
		require.False(t, resp.Data.PaymentRechargeTermsRequired)
	}

	// PUT enables payment_recharge_terms_required and persists setting key.
	{
		rec := doUpdateSettings(t, h, map[string]any{
			"payment_recharge_terms_required": true,
		}, func(c *gin.Context) {
			c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 1})
		})
		require.Equal(t, http.StatusOK, rec.Code)
		require.Equal(t, "true", repo.values[service.SettingRechargeTermsRequired])

		var resp struct {
			Data struct {
				PaymentRechargeTermsRequired bool `json:"payment_recharge_terms_required"`
			} `json:"data"`
		}
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp))
		require.True(t, resp.Data.PaymentRechargeTermsRequired)
	}

	// Unrelated partial PUT preserves payment_recharge_terms_required=true.
	{
		rec := doUpdateSettings(t, h, map[string]any{
			"site_name": "CloudShadow API",
		}, func(c *gin.Context) {
			c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 1})
		})
		require.Equal(t, http.StatusOK, rec.Code)
		require.Equal(t, "true", repo.values[service.SettingRechargeTermsRequired])

		var resp struct {
			Data struct {
				PaymentRechargeTermsRequired bool `json:"payment_recharge_terms_required"`
			} `json:"data"`
		}
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp))
		require.True(t, resp.Data.PaymentRechargeTermsRequired)
	}
}
