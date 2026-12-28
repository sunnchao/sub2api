//go:build unit

package middleware

import (
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestAPIKeyAuthMultiSubFEFOConsumesFiniteBeforeUnlimited(t *testing.T) {
	now := time.Now()
	gid := int64(10)
	subGroup := &service.Group{
		ID:               gid,
		Name:             "SubGrp",
		Platform:         service.PlatformAnthropic,
		Status:           service.StatusActive,
		SubscriptionType: service.SubscriptionTypeSubscription,
	}
	apiKey := &service.APIKey{
		ID:      1,
		UserID:  100,
		Key:     "sk-unlimited-fefo",
		Status:  service.StatusActive,
		GroupID: &gid,
		Group:   subGroup,
		User:    &service.User{ID: 100, Status: service.StatusActive},
	}

	finiteSub := service.UserSubscription{
		ID:               101,
		UserID:           100,
		GroupID:          gid,
		Status:           service.SubscriptionStatusActive,
		ExpiresAt:        now.Add(7 * 24 * time.Hour),
		DailyWindowStart: &now,
		HasCustomLimits:  true,
		DailyLimitUSD:    f64(10),
		DailyUsageUSD:    2,
	}
	unlimitedSub := service.UserSubscription{
		ID:               102,
		UserID:           100,
		GroupID:          gid,
		Status:           service.SubscriptionStatusActive,
		ExpiresAt:        service.UnlimitedExpiresAt,
		IsUnlimited:      true,
		DailyWindowStart: &now,
		HasCustomLimits:  true,
		DailyLimitUSD:    f64(20),
		DailyUsageUSD:    0,
	}

	status, cands, chosen, _ := runAPIKeyAuthRequest(apiKey, []service.UserSubscription{unlimitedSub, finiteSub}, "/v1/messages")
	require.Equal(t, 200, status)
	require.Len(t, cands, 2)
	require.NotNil(t, chosen)
	require.Equal(t, int64(101), chosen.ID, "FEFO must pick finite-term subscription before unlimited")

	// When finite subscription exhausts quota, fall back seamlessly to unlimited subscription on the fast path.
	finiteSub.DailyUsageUSD = 10.01
	status, cands, chosen, _ = runAPIKeyAuthRequest(apiKey, []service.UserSubscription{unlimitedSub, finiteSub}, "/v1/messages")
	require.Equal(t, 200, status)
	require.Empty(t, cands)
	require.NotNil(t, chosen)
	require.Equal(t, int64(102), chosen.ID)
}
