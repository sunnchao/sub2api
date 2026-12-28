package service

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type unlimitedSubRepoStub struct {
	UserSubscriptionRepository
	subs             map[int64]*UserSubscription
	unlimitedMarkers map[int64]bool
	setFlagCalls     []struct {
		id        int64
		unlimited bool
	}
	extendCalls []struct {
		id     int64
		expiry time.Time
	}
	statusCalls []struct {
		id     int64
		status string
	}
	notesCalls []struct {
		id    int64
		notes string
	}
}

func newUnlimitedSubRepoStub(subs ...*UserSubscription) *unlimitedSubRepoStub {
	r := &unlimitedSubRepoStub{
		subs:             make(map[int64]*UserSubscription),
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

func (r *unlimitedSubRepoStub) GetByID(_ context.Context, id int64) (*UserSubscription, error) {
	s, ok := r.subs[id]
	if !ok {
		return nil, ErrSubscriptionNotFound
	}
	cp := *s
	cp.IsUnlimited = r.unlimitedMarkers[id] || IsUnlimitedExpiryTime(s.ExpiresAt)
	return &cp, nil
}

func (r *unlimitedSubRepoStub) GetByIDForUpdate(ctx context.Context, id int64) (*UserSubscription, error) {
	return r.GetByID(ctx, id)
}

func (r *unlimitedSubRepoStub) GetByIDIncludeDeleted(ctx context.Context, id int64) (*UserSubscription, error) {
	return r.GetByID(ctx, id)
}

func (r *unlimitedSubRepoStub) ExtendExpiry(_ context.Context, id int64, expiry time.Time) error {
	s, ok := r.subs[id]
	if !ok {
		return ErrSubscriptionNotFound
	}
	s.ExpiresAt = expiry
	r.extendCalls = append(r.extendCalls, struct {
		id     int64
		expiry time.Time
	}{id: id, expiry: expiry})
	return nil
}

func (r *unlimitedSubRepoStub) UpdateStatus(_ context.Context, id int64, status string) error {
	s, ok := r.subs[id]
	if !ok {
		return ErrSubscriptionNotFound
	}
	s.Status = status
	r.statusCalls = append(r.statusCalls, struct {
		id     int64
		status string
	}{id: id, status: status})
	return nil
}

func (r *unlimitedSubRepoStub) UpdateNotes(_ context.Context, id int64, notes string) error {
	s, ok := r.subs[id]
	if !ok {
		return ErrSubscriptionNotFound
	}
	s.Notes = notes
	r.notesCalls = append(r.notesCalls, struct {
		id    int64
		notes string
	}{id: id, notes: notes})
	return nil
}

func (r *unlimitedSubRepoStub) Restore(ctx context.Context, id int64, restoredStatus string) (*UserSubscription, error) {
	s, ok := r.subs[id]
	if !ok {
		return nil, ErrSubscriptionNotFound
	}
	s.DeletedAt = nil
	s.Status = restoredStatus
	return r.GetByID(ctx, id)
}

func (r *unlimitedSubRepoStub) ExistsActiveByUserIDAndGroupID(_ context.Context, _, _ int64) (bool, error) {
	return false, nil
}

func (r *unlimitedSubRepoStub) SetSubscriptionUnlimited(_ context.Context, id int64, unlimited bool) error {
	r.setFlagCalls = append(r.setFlagCalls, struct {
		id        int64
		unlimited bool
	}{id: id, unlimited: unlimited})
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

func (r *unlimitedSubRepoStub) GetUnlimitedSubscriptionIDs(_ context.Context, ids []int64) (map[int64]bool, error) {
	out := make(map[int64]bool)
	for _, id := range ids {
		if r.unlimitedMarkers[id] {
			out[id] = true
		}
	}
	return out, nil
}

type unlimitedMultiSubRepoStub struct {
	*unlimitedSubRepoStub
}

func (r *unlimitedMultiSubRepoStub) ListActiveByUserIDAndGroupID(context.Context, int64, int64) ([]UserSubscription, error) {
	return nil, nil
}
func (r *unlimitedMultiSubRepoStub) ListActiveByUserIDAndTemplateID(context.Context, int64, int64) ([]UserSubscription, error) {
	return nil, nil
}
func (r *unlimitedMultiSubRepoStub) FindLatestByUserIDAndTemplateID(context.Context, int64, int64) (*UserSubscription, error) {
	return nil, ErrSubscriptionNotFound
}
func (r *unlimitedMultiSubRepoStub) UpsertSnapshot(context.Context, *UserSubscriptionSnapshot) error {
	return nil
}
func (r *unlimitedMultiSubRepoStub) GetSnapshotsBySubscriptionIDs(context.Context, []int64) (map[int64]*UserSubscriptionSnapshot, error) {
	return nil, nil
}

func TestUserSubscriptionUnlimitedDomainGuards(t *testing.T) {
	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	startsAt := now.Add(-40 * 24 * time.Hour)
	sub := &UserSubscription{
		ID:                 1,
		Status:             SubscriptionStatusActive,
		StartsAt:           startsAt,
		ExpiresAt:          UnlimitedExpiresAt,
		IsUnlimited:        true,
		HourlyWindowStart:  ptrTime(now.Add(-6 * time.Hour)),
		WeeklyWindowStart:  ptrTime(now.Add(-8 * 24 * time.Hour)),
		MonthlyWindowStart: ptrTime(now.Add(-31 * 24 * time.Hour)),
	}

	require.True(t, sub.IsUnlimitedExpiry())
	require.Nil(t, sub.EffectiveExpiresAtPtr())
	require.True(t, sub.IsActive())
	require.False(t, sub.IsExpired())
	require.Equal(t, 0, sub.daysRemainingAt(now))
	require.False(t, sub.HasOneTimeDailyQuota())

	// Even with only far-future ExpiresAt (direct Ent load without sidecar), guards still apply.
	entOnly := &UserSubscription{Status: SubscriptionStatusActive, ExpiresAt: UnlimitedExpiresAt}
	require.True(t, entOnly.IsUnlimitedExpiry())
	require.Nil(t, entOnly.EffectiveExpiresAtPtr())
	require.Equal(t, 0, entOnly.daysRemainingAt(now))

	// Rolling windows advance normally without being truncated by 9999-12-31 duration overflow.
	nextHourly, ok := sub.automaticWindowStartAt(sub.HourlyWindowStart, 5*time.Hour, now)
	require.True(t, ok)
	require.Equal(t, sub.HourlyWindowStart.Add(5*time.Hour), nextHourly)

	nextWeekly, ok := sub.automaticWindowStartAt(sub.WeeklyWindowStart, 7*24*time.Hour, now)
	require.True(t, ok)
	require.Equal(t, sub.WeeklyWindowStart.Add(7*24*time.Hour), nextWeekly)

	nextMonthly, ok := sub.automaticWindowStartAt(sub.MonthlyWindowStart, 30*24*time.Hour, now)
	require.True(t, ok)
	require.Equal(t, sub.MonthlyWindowStart.Add(30*24*time.Hour), nextMonthly)

	// ValidateAndCheckLimits accepts active unlimited subscription.
	svc := NewSubscriptionService(nil, nil, nil, nil, nil)
	t.Cleanup(svc.Stop)
	svc.now = func() time.Time { return now }
	_, err := svc.ValidateAndCheckLimits(sub, &Group{ID: 1})
	require.NoError(t, err)
}

func TestSubscriptionServiceSetUnlimitedAndSwitchBackToFinite(t *testing.T) {
	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	expiredSub := &UserSubscription{
		ID:        10,
		UserID:    1,
		GroupID:   5,
		Status:    SubscriptionStatusExpired,
		StartsAt:  now.Add(-60 * 24 * time.Hour),
		ExpiresAt: now.Add(-5 * 24 * time.Hour),
	}
	realtimeExpired := &UserSubscription{
		ID:        11,
		UserID:    1,
		GroupID:   5,
		Status:    SubscriptionStatusActive,
		StartsAt:  now.Add(-60 * 24 * time.Hour),
		ExpiresAt: now.Add(-2 * time.Hour),
	}
	repo := newUnlimitedSubRepoStub(expiredSub, realtimeExpired)
	svc := NewSubscriptionService(nil, repo, nil, nil, nil)
	t.Cleanup(svc.Stop)
	svc.now = func() time.Time { return now }

	// Expired -> unlimited automatically restores status to active and sets anchor + marker.
	got, err := svc.SetSubscriptionUnlimited(context.Background(), 10)
	require.NoError(t, err)
	require.True(t, got.IsUnlimitedExpiry())
	require.Equal(t, SubscriptionStatusActive, got.Status)
	require.True(t, repo.unlimitedMarkers[10])
	require.Equal(t, UnlimitedExpiresAt, repo.subs[10].ExpiresAt)
	require.Equal(t, SubscriptionStatusActive, repo.subs[10].Status)

	// Active but past-expiry -> unlimited keeps status active and removes expiry.
	gotRT, err := svc.SetSubscriptionUnlimited(context.Background(), 11)
	require.NoError(t, err)
	require.True(t, gotRT.IsUnlimitedExpiry())
	require.Equal(t, SubscriptionStatusActive, gotRT.Status)
	require.True(t, repo.unlimitedMarkers[11])

	// Switching unlimited back to finite rejects zero/negative days.
	_, err = svc.ExtendSubscription(context.Background(), 10, 0)
	require.ErrorIs(t, err, ErrCannotShortenUnlimited)
	_, err = svc.ExtendSubscription(context.Background(), 10, -7)
	require.ErrorIs(t, err, ErrCannotShortenUnlimited)
	require.True(t, repo.unlimitedMarkers[10])

	// Switching unlimited back to finite with positive days sets now + days and clears marker.
	finite, err := svc.ExtendSubscription(context.Background(), 10, 30)
	require.NoError(t, err)
	require.False(t, finite.IsUnlimitedExpiry())
	require.False(t, repo.unlimitedMarkers[10])
	require.Equal(t, now.AddDate(0, 0, 30), finite.ExpiresAt)
}

func TestSubscriptionServiceBulkActionUnlimitedAndMixedDaySkip(t *testing.T) {
	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	finiteSub := &UserSubscription{
		ID:        1,
		UserID:    1,
		GroupID:   5,
		Status:    SubscriptionStatusActive,
		ExpiresAt: now.AddDate(0, 0, 10),
	}
	unlimitedSub := &UserSubscription{
		ID:          2,
		UserID:      2,
		GroupID:     5,
		Status:      SubscriptionStatusActive,
		ExpiresAt:   UnlimitedExpiresAt,
		IsUnlimited: true,
	}
	expiredSub := &UserSubscription{
		ID:        3,
		UserID:    3,
		GroupID:   5,
		Status:    SubscriptionStatusExpired,
		ExpiresAt: now.AddDate(0, 0, -2),
	}
	repo := newUnlimitedSubRepoStub(finiteSub, unlimitedSub, expiredSub)
	svc := NewSubscriptionService(nil, repo, nil, nil, nil)
	t.Cleanup(svc.Stop)
	svc.now = func() time.Time { return now }

	// Mixed day adjustment skips unlimited subscription without downgrading it.
	res, err := svc.BulkSubscriptionAction(context.Background(), &BulkSubscriptionActionInput{
		SubscriptionIDs: []int64{1, 2},
		Action:          "extend",
		Days:            7,
	})
	require.NoError(t, err)
	require.Equal(t, 1, res.SuccessCount)
	require.Equal(t, 1, res.SkippedCount)
	require.Equal(t, 0, res.FailedCount)
	require.Equal(t, now.AddDate(0, 0, 17), repo.subs[1].ExpiresAt)
	require.True(t, repo.unlimitedMarkers[2])
	require.Equal(t, UnlimitedExpiresAt, repo.subs[2].ExpiresAt)
	require.True(t, res.Results[1].Skipped)
	require.True(t, res.Results[1].Success)

	// Bulk unlimited sets finite & expired subscriptions to unlimited and activates expired.
	resUnlim, err := svc.BulkSubscriptionAction(context.Background(), &BulkSubscriptionActionInput{
		SubscriptionIDs: []int64{1, 3},
		Action:          "extend",
		Unlimited:       true,
	})
	require.NoError(t, err)
	require.Equal(t, 2, resUnlim.SuccessCount)
	require.Equal(t, 0, resUnlim.SkippedCount)
	require.Equal(t, 0, resUnlim.FailedCount)
	require.True(t, repo.unlimitedMarkers[1])
	require.True(t, repo.unlimitedMarkers[3])
	require.Equal(t, SubscriptionStatusActive, repo.subs[3].Status)

	// Validation rejects unlimited=true combined with nonzero days.
	err = (&BulkSubscriptionActionInput{
		SubscriptionIDs: []int64{1},
		Action:          "extend",
		Unlimited:       true,
		Days:            10,
	}).Validate()
	require.Error(t, err)
}

func TestUnlimitedSubscriptionRenewalRestoreAndReductionProtection(t *testing.T) {
	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	deletedAt := now.Add(-time.Hour)
	unlimitedSub := &UserSubscription{
		ID:          20,
		UserID:      1,
		GroupID:     5,
		Status:      SubscriptionStatusActive,
		StartsAt:    now.Add(-30 * 24 * time.Hour),
		ExpiresAt:   UnlimitedExpiresAt,
		IsUnlimited: true,
	}
	revokedUnlimited := &UserSubscription{
		ID:          21,
		UserID:      1,
		GroupID:     5,
		Status:      SubscriptionStatusActive,
		StartsAt:    now.Add(-30 * 24 * time.Hour),
		ExpiresAt:   UnlimitedExpiresAt,
		IsUnlimited: true,
		DeletedAt:   &deletedAt,
	}
	repo := &unlimitedMultiSubRepoStub{unlimitedSubRepoStub: newUnlimitedSubRepoStub(unlimitedSub, revokedUnlimited)}
	svc := NewSubscriptionService(nil, repo, nil, nil, nil)
	t.Cleanup(svc.Stop)
	svc.now = func() time.Time { return now }

	// Renewal / extend-type redeem must never clamp unlimited subscription down to MaxExpiresAt (2099-12-31).
	require.NoError(t, svc.updateExistingSubscriptionTerm(context.Background(), 20, 30, "redeem extend", false))
	require.Equal(t, UnlimitedExpiresAt, repo.subs[20].ExpiresAt)
	require.True(t, repo.unlimitedMarkers[20])
	require.Contains(t, repo.subs[20].Notes, "redeem extend")

	// Restoring a revoked unlimited subscription stays active and retains unlimited marker.
	restored, err := svc.RestoreSubscription(context.Background(), 21)
	require.NoError(t, err)
	require.Equal(t, SubscriptionStatusActive, restored.Status)
	require.True(t, restored.IsUnlimitedExpiry())
	require.True(t, repo.unlimitedMarkers[21])

	// Negative-day redeem code targeting an unlimited subscription is rejected.
	redeemSvc := &RedeemService{subscriptionService: svc}
	err = redeemSvc.applySubscriptionReduction(context.Background(), unlimitedSub, 5, "CODE-NEG")
	require.ErrorIs(t, err, ErrCannotReduceUnlimitedSubscription)
	require.Equal(t, UnlimitedExpiresAt, repo.subs[20].ExpiresAt)

	// Notification expiry formatting uses friendly label instead of 9999-12-31.
	require.Equal(t, "永不过期", formatSubscriptionNotificationExpiry(unlimitedSub))
	require.Equal(t, "2026-12-28 12:00", formatSubscriptionNotificationExpiry(&UserSubscription{ExpiresAt: now}))

	// Expiry reminder skips unlimited subscription completely.
	expirySvc := NewSubscriptionExpiryService(repo, time.Minute)
	expirySvc.SetNotificationEmailService(&NotificationEmailService{})
	require.NotPanics(t, func() {
		expirySvc.sendExpiryReminderIfDue(context.Background(), &UserSubscription{
			ID:          20,
			UserID:      1,
			GroupID:     5,
			ExpiresAt:   UnlimitedExpiresAt,
			IsUnlimited: true,
			User:        &User{Email: "user@example.com"},
			Group:       &Group{Name: "VIP"},
		})
	})

	// pickLatestMatchingSubscription prefers unlimited over finite.
	finite := UserSubscription{ID: 30, GroupID: 5, ExpiresAt: MaxExpiresAt}
	unlimZero := UserSubscription{ID: 29, GroupID: 5, IsUnlimited: true}
	best := pickLatestMatchingSubscription([]UserSubscription{finite, unlimZero}, []int64{5})
	require.NotNil(t, best)
	require.Equal(t, int64(29), best.ID)
}
