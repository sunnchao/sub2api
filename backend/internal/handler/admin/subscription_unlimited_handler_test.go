package admin

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/handler/dto"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type unlimitedAdminSubRepoStub struct {
	service.UserSubscriptionRepository
	subs             map[int64]*service.UserSubscription
	unlimitedMarkers map[int64]bool
}

func newUnlimitedAdminSubRepoStub(subs ...*service.UserSubscription) *unlimitedAdminSubRepoStub {
	r := &unlimitedAdminSubRepoStub{
		subs:             make(map[int64]*service.UserSubscription),
		unlimitedMarkers: make(map[int64]bool),
	}
	for _, s := range subs {
		cp := *s
		r.subs[s.ID] = &cp
		if s.IsUnlimited {
			r.unlimitedMarkers[s.ID] = true
		}
	}
	return r
}

func (r *unlimitedAdminSubRepoStub) GetByID(_ context.Context, id int64) (*service.UserSubscription, error) {
	s, ok := r.subs[id]
	if !ok {
		return nil, service.ErrSubscriptionNotFound
	}
	cp := *s
	cp.IsUnlimited = r.unlimitedMarkers[id] || service.IsUnlimitedExpiryTime(s.ExpiresAt)
	return &cp, nil
}

func (r *unlimitedAdminSubRepoStub) GetByIDForUpdate(ctx context.Context, id int64) (*service.UserSubscription, error) {
	return r.GetByID(ctx, id)
}

func (r *unlimitedAdminSubRepoStub) ExtendExpiry(_ context.Context, id int64, expiry time.Time) error {
	s, ok := r.subs[id]
	if !ok {
		return service.ErrSubscriptionNotFound
	}
	s.ExpiresAt = expiry
	return nil
}

func (r *unlimitedAdminSubRepoStub) UpdateStatus(_ context.Context, id int64, status string) error {
	s, ok := r.subs[id]
	if !ok {
		return service.ErrSubscriptionNotFound
	}
	s.Status = status
	return nil
}

func (r *unlimitedAdminSubRepoStub) SetSubscriptionUnlimited(_ context.Context, id int64, unlimited bool) error {
	if unlimited {
		r.unlimitedMarkers[id] = true
		if s, ok := r.subs[id]; ok {
			s.IsUnlimited = true
		}
	} else {
		delete(r.unlimitedMarkers, id)
		if s, ok := r.subs[id]; ok {
			s.IsUnlimited = false
		}
	}
	return nil
}

func (r *unlimitedAdminSubRepoStub) GetUnlimitedSubscriptionIDs(_ context.Context, ids []int64) (map[int64]bool, error) {
	out := make(map[int64]bool)
	for _, id := range ids {
		if r.unlimitedMarkers[id] {
			out[id] = true
		}
	}
	return out, nil
}

func TestSubscriptionHandlerExtendUnlimitedAndSwitchBack(t *testing.T) {
	gin.SetMode(gin.TestMode)
	previous := service.DefaultIdempotencyCoordinator()
	t.Cleanup(func() { service.SetDefaultIdempotencyCoordinator(previous) })
	service.SetDefaultIdempotencyCoordinator(service.NewIdempotencyCoordinator(newMemoryIdempotencyRepoStub(), service.DefaultIdempotencyConfig()))

	now := time.Now()
	repo := newUnlimitedAdminSubRepoStub(
		&service.UserSubscription{ID: 1, UserID: 10, GroupID: 2, Status: service.SubscriptionStatusExpired, ExpiresAt: now.Add(-24 * time.Hour)},
		&service.UserSubscription{ID: 2, UserID: 10, GroupID: 2, Status: service.SubscriptionStatusActive, ExpiresAt: now.Add(48 * time.Hour)},
	)
	svc := service.NewSubscriptionService(nil, repo, nil, nil, nil)
	t.Cleanup(svc.Stop)
	h := NewSubscriptionHandler(svc)
	router := gin.New()
	router.POST("/api/v1/admin/subscriptions/:id/extend", h.Extend)
	router.POST("/api/v1/admin/subscriptions/bulk-action", h.BulkAction)

	// Rejects unlimited=true with nonzero days.
	badRec := bulkActionHandlerRequest(router, "/api/v1/admin/subscriptions/1/extend", `{"unlimited":true,"days":10}`, "bad-unlim")
	require.Equal(t, http.StatusBadRequest, badRec.Code)

	// Sets expired subscription to unlimited -> active and expires_at is JSON null.
	rec := bulkActionHandlerRequest(router, "/api/v1/admin/subscriptions/1/extend", `{"unlimited":true}`, "set-unlim-1")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var resp struct {
		Data struct {
			Status    string     `json:"status"`
			ExpiresAt *time.Time `json:"expires_at"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp))
	require.Equal(t, service.SubscriptionStatusActive, resp.Data.Status)
	require.Nil(t, resp.Data.ExpiresAt)
	require.Contains(t, rec.Body.String(), `"expires_at":null`)

	// Switching unlimited back to finite rejects negative days.
	negRec := bulkActionHandlerRequest(router, "/api/v1/admin/subscriptions/1/extend", `{"days":-5}`, "neg-unlim-1")
	require.Equal(t, http.StatusBadRequest, negRec.Code, negRec.Body.String())

	// Switching unlimited back to finite accepts positive days and clears marker.
	finiteRec := bulkActionHandlerRequest(router, "/api/v1/admin/subscriptions/1/extend", `{"days":15}`, "fin-unlim-1")
	require.Equal(t, http.StatusOK, finiteRec.Code, finiteRec.Body.String())
	var finiteResp struct {
		Data dto.AdminUserSubscription `json:"data"`
	}
	require.NoError(t, json.Unmarshal(finiteRec.Body.Bytes(), &finiteResp))
	require.NotNil(t, finiteResp.Data.ExpiresAt)
	require.False(t, repo.unlimitedMarkers[1])

	// Bulk unlimited + mixed day skip.
	bulkUnlim := bulkActionHandlerRequest(router, "/api/v1/admin/subscriptions/bulk-action", `{"subscription_ids":[1],"action":"extend","unlimited":true}`, "bulk-unlim")
	require.Equal(t, http.StatusOK, bulkUnlim.Code, bulkUnlim.Body.String())
	require.True(t, repo.unlimitedMarkers[1])

	mixedReq := httptest.NewRequest(http.MethodPost, "/api/v1/admin/subscriptions/bulk-action", bytes.NewBufferString(`{"subscription_ids":[1,2],"action":"extend","days":7}`))
	mixedReq.Header.Set("Content-Type", "application/json")
	mixedReq.Header.Set("Idempotency-Key", "bulk-mixed")
	mixedRec := httptest.NewRecorder()
	router.ServeHTTP(mixedRec, mixedReq)
	require.Equal(t, http.StatusOK, mixedRec.Code, mixedRec.Body.String())
	var mixedResp struct {
		Data service.BulkSubscriptionActionResult `json:"data"`
	}
	require.NoError(t, json.Unmarshal(mixedRec.Body.Bytes(), &mixedResp))
	require.Equal(t, 1, mixedResp.Data.SuccessCount)
	require.Equal(t, 1, mixedResp.Data.SkippedCount)
	require.Equal(t, 0, mixedResp.Data.FailedCount)
	require.True(t, repo.unlimitedMarkers[1])
}
