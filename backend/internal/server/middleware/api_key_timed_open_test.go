package middleware

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

// Cases 6, 11, 12:
//   - Single-group blind-box closed -> 403 GROUP_TIMED_OPEN_CLOSED with zero timestamp leak.
//   - Gemini /v1beta returns Google error envelope with 403 GROUP_TIMED_OPEN_CLOSED.
//   - Multi-group [timed_open_closed, fallback_public] skips closed timed-open group and routes to fallback.
//   - When timed-open window opens, multi-group selects group 1 with TimedOpenGrant attached.
func TestTimedOpenMiddlewareSingleMultiAndGemini(t *testing.T) {
	gin.SetMode(gin.TestMode)
	now := time.Now().UTC().Truncate(time.Second)
	secretStart := now.Add(2 * time.Hour)
	secretEnd := now.Add(4 * time.Hour)
	allowPrebind := true

	timedGroup := &service.Group{
		ID:               10,
		Name:             "VIP Timed",
		Platform:         service.PlatformOpenAI,
		SubscriptionType: service.SubscriptionTypeStandard,
		IsExclusive:      true,
		Status:           service.StatusActive,
	}
	fallbackGroup := &service.Group{
		ID:               20,
		Name:             "Public Fallback",
		Platform:         service.PlatformOpenAI,
		SubscriptionType: service.SubscriptionTypeStandard,
		IsExclusive:      false,
		Status:           service.StatusActive,
	}
	user := &service.User{
		ID:            99,
		Status:        service.StatusActive,
		Balance:       100,
		AllowedGroups: []int64{}, // Not permanently allowed for group 10
	}
	cfg := &config.Config{RunMode: config.RunModeStandard}

	t.Run("blind_box_closed_no_time_leak_http_and_gemini", func(t *testing.T) {
		eval := service.NewTimedOpenRuntimeCache(nil, nil)
		eval.ReplaceSnapshotForTest(map[int64]service.TimedOpenCampaignSpec{
			7: {
				Name:           "Mystery",
				GroupID:        10,
				StartsAt:       now.Add(-time.Hour),
				EndsAt:         now.Add(24 * time.Hour),
				Timezone:       "Asia/Shanghai",
				VisibilityMode: service.TimedOpenVisibilityBlindBox,
				AllowPrebind:   &allowPrebind,
				Audience:       service.TimedOpenAudienceRule{Mode: service.TimedOpenAudienceModeAll},
			},
		}, []service.TimedOpenWindowDTO{
			{ID: 701, CampaignID: 7, GroupID: 10, StartsAt: secretStart, EndsAt: secretEnd, Status: service.TimedOpenWindowStatusScheduled},
		})
		key := &service.APIKey{ID: 1, UserID: 99, User: user, GroupID: &timedGroup.ID, Group: timedGroup, Status: service.StatusActive}

		// Standard HTTP abort
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
		_, _, mgErr := expandGroupCandidates(c.Request.Context(), key, timedGroup, eval, nil, cfg, false, false)
		require.NotNil(t, mgErr)
		require.Equal(t, IngressRejectGroupTimedOpenClosed, mgErr.Ingress)
		require.Equal(t, "GROUP_TIMED_OPEN_CLOSED", mgErr.Code)
		abortWithMultiGroupAuthError(c, mgErr, false)
		require.Equal(t, http.StatusForbidden, w.Code)
		body := w.Body.String()
		require.Contains(t, body, "GROUP_TIMED_OPEN_CLOSED")
		require.NotContains(t, body, secretStart.Format("15:04"))
		require.NotContains(t, body, "2026-")
		require.NotContains(t, body, "2027-")

		// Gemini /v1beta Google envelope (preserves PERMISSION_DENIED status & zero timestamp leak)
		wg := httptest.NewRecorder()
		cg, _ := gin.CreateTestContext(wg)
		cg.Request = httptest.NewRequest(http.MethodPost, "/v1beta/models/gemini:generateContent", nil)
		abortWithMultiGroupAuthError(cg, mgErr, true)
		require.Equal(t, http.StatusForbidden, wg.Code)
		require.Contains(t, wg.Body.String(), `"PERMISSION_DENIED"`)
		require.Contains(t, wg.Body.String(), "今日将随机限时开放")
		require.NotContains(t, wg.Body.String(), secretStart.Format("15:04"))
		require.NotContains(t, wg.Body.String(), "2026-")
		require.NotContains(t, wg.Body.String(), "2027-")
	})

	t.Run("advance_preview_uses_campaign_timezone", func(t *testing.T) {
		eval := service.NewTimedOpenRuntimeCache(nil, nil)
		start := time.Date(2027, 1, 1, 4, 15, 0, 0, time.UTC)
		eval.ReplaceSnapshotForTest(map[int64]service.TimedOpenCampaignSpec{
			7: {
				GroupID:  10,
				StartsAt: start.Add(-2 * time.Hour),
				EndsAt:   start.Add(3 * time.Hour),
				Timezone: "Pacific/Kiritimati",
			},
		}, []service.TimedOpenWindowDTO{
			{ID: 77, CampaignID: 7, GroupID: 10, StartsAt: start, EndsAt: start.Add(75 * time.Minute)},
		})
		result := eval.EvaluateAccess(context.Background(), user, 10, start.Add(-time.Hour), nil)
		require.Equal(t, service.TimedOpenDecisionClosedWindow, result.Decision)
		message := timedOpenClosedAuthError(result.Info).Message
		require.Contains(t, message, "18:15–19:30")
		require.Contains(t, message, "Pacific/Kiritimati")
	})

	t.Run("multi_group_skips_closed_timed_open_and_switches_back_when_open", func(t *testing.T) {
		key := &service.APIKey{
			ID:       2,
			UserID:   99,
			User:     user,
			GroupID:  &timedGroup.ID,
			Group:    timedGroup,
			GroupIDs: []int64{10, 20},
			Groups:   []*service.Group{timedGroup, fallbackGroup},
			Status:   service.StatusActive,
		}

		// Closed -> skips group 10, selects group 20 with nil TimedOpenGrant.
		closedEval := service.NewTimedOpenRuntimeCache(nil, nil)
		closedEval.ReplaceSnapshotForTest(map[int64]service.TimedOpenCampaignSpec{
			7: {
				Name:           "Timed",
				GroupID:        10,
				StartsAt:       now.Add(-time.Hour),
				EndsAt:         now.Add(24 * time.Hour),
				Timezone:       "Asia/Shanghai",
				VisibilityMode: service.TimedOpenVisibilityAdvancePreview,
				AllowPrebind:   &allowPrebind,
				Audience:       service.TimedOpenAudienceRule{Mode: service.TimedOpenAudienceModeAll},
			},
		}, []service.TimedOpenWindowDTO{
			{ID: 77, CampaignID: 7, GroupID: 10, StartsAt: secretStart, EndsAt: secretEnd, Status: service.TimedOpenWindowStatusScheduled},
		})
		cands, mgErr := resolveMultiGroupCandidates(context.Background(), key, closedEval, nil, cfg, false, false)
		require.Nil(t, mgErr)
		require.Len(t, cands, 1)
		require.EqualValues(t, 20, cands[0].Group.ID)
		require.Nil(t, cands[0].TimedOpenGrant)

		// Open -> selects group 10 first with TimedOpenGrant attached, fallback group 20 second.
		openEval := service.NewTimedOpenRuntimeCache(nil, nil)
		openEval.ReplaceSnapshotForTest(map[int64]service.TimedOpenCampaignSpec{
			7: {
				Name:           "Timed",
				GroupID:        10,
				StartsAt:       now.Add(-time.Hour),
				EndsAt:         now.Add(24 * time.Hour),
				Timezone:       "Asia/Shanghai",
				VisibilityMode: service.TimedOpenVisibilityAdvancePreview,
				AllowPrebind:   &allowPrebind,
				Audience:       service.TimedOpenAudienceRule{Mode: service.TimedOpenAudienceModeAll},
			},
		}, []service.TimedOpenWindowDTO{
			{ID: 77, CampaignID: 7, GroupID: 10, StartsAt: now.Add(-time.Minute), EndsAt: now.Add(time.Hour), Status: service.TimedOpenWindowStatusScheduled},
		})
		candsOpen, mgErrOpen := resolveMultiGroupCandidates(context.Background(), key, openEval, nil, cfg, false, false)
		require.Nil(t, mgErrOpen)
		require.Len(t, candsOpen, 2)
		require.EqualValues(t, 10, candsOpen[0].Group.ID)
		require.NotNil(t, candsOpen[0].TimedOpenGrant)
		require.EqualValues(t, 7, candsOpen[0].TimedOpenGrant.CampaignID)
		require.EqualValues(t, 77, candsOpen[0].TimedOpenGrant.WindowID)
		require.EqualValues(t, 20, candsOpen[1].Group.ID)
		require.Nil(t, candsOpen[1].TimedOpenGrant)
	})
}
