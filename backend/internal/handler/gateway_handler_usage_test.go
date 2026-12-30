package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/usagestats"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestKeyUsageBenefitVisibility(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, tc := range []struct{ keyMode, responseMode string }{
		{"benefit_only", "benefit_only"},
		{"", "quota_limited"},
	} {
		t.Run(tc.responseMode, func(t *testing.T) {
			repo := &userUsageRepoCapture{modelStats: []usagestats.ModelStat{{
				Model: "example", AccountCost: 0.05, Cost: 0.1,
				Benefit: &usagestats.BenefitSummary{Tokens: 25, OriginalUSD: 0.1, SavedUSD: 0.1, OnlyRequests: 1},
			}}}
			handler := &GatewayHandler{usageService: service.NewUsageService(repo, nil, nil, nil)}
			recorder := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(recorder)
			c.Request = httptest.NewRequest(http.MethodGet, "/v1/usage", nil)
			c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 7})
			c.Set(string(middleware.ContextKeyAPIKey), &service.APIKey{
				ID: 5, UserID: 7, Status: service.StatusActive, BenefitMode: tc.keyMode, Quota: 1,
			})
			c.Set(string(middleware.ContextKeySubscription), &service.UserSubscription{ID: 9})
			handler.Usage(c)
			require.Equal(t, http.StatusOK, recorder.Code)
			var response map[string]any
			require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &response))
			require.Equal(t, tc.responseMode, response["mode"])
			require.NotContains(t, recorder.Body.String(), "account_cost")
			require.Contains(t, recorder.Body.String(), `"benefit":{"tokens":25`)
			require.Equal(t, int64(7), repo.trendFilters.UserID)
			require.Equal(t, int64(5), repo.trendFilters.APIKeyID)
			if tc.keyMode == "benefit_only" {
				for _, field := range []string{"quota", "balance", "remaining", "subscription", "subscriptions", "planName"} {
					require.NotContains(t, response, field)
				}
			} else {
				require.Contains(t, response, "quota")
			}
		})
	}
}

func TestUsageUnrestrictedIncludesWeeklyWindowStart(t *testing.T) {
	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodGet, "/v1/usage", nil)

	weeklyWindowStart := time.Date(2026, time.July, 13, 0, 30, 0, 0, time.FixedZone("UTC+8", 8*60*60))
	c.Set(string(middleware.ContextKeySubscription), &service.UserSubscription{
		WeeklyWindowStart: &weeklyWindowStart,
	})

	handler := &GatewayHandler{}
	handler.usageUnrestricted(
		c,
		context.Background(),
		&service.APIKey{Group: &service.Group{
			Name:             "Weekly plan",
			SubscriptionType: service.SubscriptionTypeSubscription,
		}},
		middleware.AuthSubject{},
		nil,
		nil,
		nil,
	)

	require.Equal(t, http.StatusOK, recorder.Code)
	var response struct {
		Subscription struct {
			WeeklyWindowStart *time.Time `json:"weekly_window_start"`
		} `json:"subscription"`
	}
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &response))
	require.NotNil(t, response.Subscription.WeeklyWindowStart)
	require.True(t, weeklyWindowStart.Equal(*response.Subscription.WeeklyWindowStart))
}
