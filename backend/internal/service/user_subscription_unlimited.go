package service

import (
	"context"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

// UnlimitedExpiresAt is the far-future anchor written to user_subscriptions.expires_at
// for unlimited subscriptions. It sits strictly beyond MaxExpiresAt (2099-12-31) so
// FEFO ordering always consumes finite-term subscriptions first across both PostgreSQL
// and SQLite without modifying Ent schemas or SQL predicates.
var UnlimitedExpiresAt = time.Date(9999, 12, 31, 23, 59, 59, 0, time.UTC)

// ErrCannotShortenUnlimited is returned when switching an unlimited subscription back to
// a finite term without providing a positive day count in [1, MaxValidityDays].
var ErrCannotShortenUnlimited = infraerrors.BadRequest(
	"CANNOT_SHORTEN_UNLIMITED",
	"switching an unlimited subscription to finite validity requires days between 1 and 36500",
)

// ErrCannotReduceUnlimitedSubscription is returned when a negative-day redeem code targets
// an unlimited subscription.
var ErrCannotReduceUnlimitedSubscription = infraerrors.BadRequest(
	"CANNOT_REDUCE_UNLIMITED_SUBSCRIPTION",
	"cannot deduct validity days from an unlimited subscription; please adjust via admin panel",
)

// IsUnlimitedExpiryTime reports whether t is at or beyond the unlimited anchor year.
func IsUnlimitedExpiryTime(t time.Time) bool {
	return !t.IsZero() && t.UTC().Year() >= 9999
}

// UserSubscriptionUnlimitedRepository is an optional extension interface implemented by
// userSubscriptionRepository to persist unlimited subscription markers in the sidecar table
// without altering the core UserSubscriptionRepository interface.
type UserSubscriptionUnlimitedRepository interface {
	SetSubscriptionUnlimited(ctx context.Context, subscriptionID int64, unlimited bool) error
	GetUnlimitedSubscriptionIDs(ctx context.Context, subscriptionIDs []int64) (map[int64]bool, error)
}

func (s *SubscriptionService) unlimitedRepository() UserSubscriptionUnlimitedRepository {
	if s == nil || s.userSubRepo == nil {
		return nil
	}
	repo, _ := s.userSubRepo.(UserSubscriptionUnlimitedRepository)
	return repo
}

func (s *SubscriptionService) setSubscriptionUnlimitedFlag(ctx context.Context, subscriptionID int64, unlimited bool) error {
	repo := s.unlimitedRepository()
	if repo == nil {
		return nil
	}
	return repo.SetSubscriptionUnlimited(ctx, subscriptionID, unlimited)
}

// SetSubscriptionUnlimited marks a subscription as never expiring (writes the 9999-12-31
// anchor to user_subscriptions.expires_at and upserts the sidecar marker), automatically
// restoring expired subscriptions to active status and invalidating all bound caches.
func (s *SubscriptionService) SetSubscriptionUnlimited(ctx context.Context, subscriptionID int64) (*UserSubscription, error) {
	err := s.withSubscriptionUpdateTx(ctx, func(txCtx context.Context) error {
		sub, lockErr := s.userSubRepo.GetByIDForUpdate(txCtx, subscriptionID)
		if lockErr != nil {
			return ErrSubscriptionNotFound
		}

		if err := s.userSubRepo.ExtendExpiry(txCtx, subscriptionID, UnlimitedExpiresAt); err != nil {
			return err
		}
		if err := s.setSubscriptionUnlimitedFlag(txCtx, subscriptionID, true); err != nil {
			return err
		}
		if sub.Status == SubscriptionStatusExpired {
			if err := s.userSubRepo.UpdateStatus(txCtx, subscriptionID, SubscriptionStatusActive); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	sub, err := s.userSubRepo.GetByID(ctx, subscriptionID)
	if err != nil {
		return nil, err
	}
	if !sub.IsUnlimitedExpiry() {
		sub.IsUnlimited = true
	}
	if !IsUnlimitedExpiryTime(sub.ExpiresAt) {
		sub.ExpiresAt = UnlimitedExpiresAt
	}

	s.maybeInvalidateSubscriptionGroupsCaches(sub.UserID, sub.BoundGroupIDs(), sub.ID, false)
	return sub, nil
}
