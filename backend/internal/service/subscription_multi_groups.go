package service

import (
	"context"
	"fmt"
	"slices"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

// UserSubscriptionGroupsRepository is an optional extension interface implemented by
// userSubscriptionRepository to persist and query multi-group bindings in user_subscription_groups.
type UserSubscriptionGroupsRepository interface {
	SetSubscriptionGroups(ctx context.Context, subscriptionID int64, groupIDs []int64) error
	GetSubscriptionGroupIDs(ctx context.Context, subscriptionIDs []int64) (map[int64][]int64, error)
}

// PlanGroupsRepository is an optional extension interface implemented by
// entSubscriptionExtStore to manage direct-bound multi-group rows in subscription_plan_groups.
type PlanGroupsRepository interface {
	SetPlanGroups(ctx context.Context, planID int64, groupIDs []int64) error
	ClearPlanGroups(ctx context.Context, planID int64) error
	GetPlanGroupIDs(ctx context.Context, planIDs []int64) (map[int64][]int64, error)
}

// normalizeOrderedGroupIDs deduplicates positive group IDs while preserving order.
// When groupIDs has no valid IDs and primaryGroupID > 0, it falls back to []int64{primaryGroupID}.
func normalizeOrderedGroupIDs(primaryGroupID int64, groupIDs []int64) []int64 {
	seen := make(map[int64]struct{}, len(groupIDs)+1)
	out := make([]int64, 0, len(groupIDs))
	for _, id := range groupIDs {
		if id <= 0 {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	if len(out) == 0 && primaryGroupID > 0 {
		out = append(out, primaryGroupID)
	}
	return out
}

// sameGroupIDSet reports whether two slices contain the exact same set of positive group IDs.
func sameGroupIDSet(a, b []int64) bool {
	na := normalizeOrderedGroupIDs(0, a)
	nb := normalizeOrderedGroupIDs(0, b)
	if len(na) != len(nb) {
		return false
	}
	slices.Sort(na)
	slices.Sort(nb)
	return slices.Equal(na, nb)
}

func pickLatestMatchingSubscription(subs []UserSubscription, groupIDs []int64) *UserSubscription {
	var best *UserSubscription
	for i := range subs {
		if !sameGroupIDSet(subs[i].BoundGroupIDs(), groupIDs) {
			continue
		}
		if best == nil ||
			(subs[i].IsUnlimitedExpiry() && !best.IsUnlimitedExpiry()) ||
			(subs[i].IsUnlimitedExpiry() == best.IsUnlimitedExpiry() &&
				(subs[i].ExpiresAt.After(best.ExpiresAt) ||
					(subs[i].ExpiresAt.Equal(best.ExpiresAt) && subs[i].ID > best.ID))) {
			cp := subs[i]
			best = &cp
		}
	}
	return best
}

// unionGroupIDs returns the deduplicated union of two group ID slices preserving first-seen order.
func unionGroupIDs(a, b []int64) []int64 {
	seen := make(map[int64]struct{}, len(a)+len(b))
	out := make([]int64, 0, len(a)+len(b))
	for _, list := range [][]int64{a, b} {
		for _, id := range list {
			if id <= 0 {
				continue
			}
			if _, ok := seen[id]; ok {
				continue
			}
			seen[id] = struct{}{}
			out = append(out, id)
		}
	}
	return out
}

// BoundGroupIDs returns the ordered, deduplicated group IDs bound to this subscription.
func (s *UserSubscription) BoundGroupIDs() []int64 {
	if s == nil {
		return nil
	}
	return normalizeOrderedGroupIDs(s.GroupID, s.GroupIDs)
}

// BoundGroups returns the ordered, non-nil Group objects bound to this subscription.
func (s *UserSubscription) BoundGroups() []*Group {
	if s == nil {
		return nil
	}
	if len(s.Groups) > 0 {
		out := make([]*Group, 0, len(s.Groups))
		for _, g := range s.Groups {
			if g != nil {
				out = append(out, g)
			}
		}
		if len(out) > 0 {
			return out
		}
	}
	if s.Group != nil {
		return []*Group{s.Group}
	}
	return nil
}

// BoundGroupIDs returns the ordered, deduplicated group IDs bound to this template.
func (t *SubscriptionTemplate) BoundGroupIDs() []int64 {
	if t == nil {
		return nil
	}
	return normalizeOrderedGroupIDs(t.GroupID, t.GroupIDs)
}

// BoundGroups returns the ordered, non-nil Group objects bound to this template.
func (t *SubscriptionTemplate) BoundGroups() []*Group {
	if t == nil {
		return nil
	}
	if len(t.Groups) > 0 {
		out := make([]*Group, 0, len(t.Groups))
		for _, g := range t.Groups {
			if g != nil {
				out = append(out, g)
			}
		}
		if len(out) > 0 {
			return out
		}
	}
	if t.Group != nil {
		return []*Group{t.Group}
	}
	return nil
}

func cloneInt64Slice(in []int64) []int64 {
	if len(in) == 0 {
		return nil
	}
	out := make([]int64, len(in))
	copy(out, in)
	return out
}

func cloneGroupPtrSlice(in []*Group) []*Group {
	if len(in) == 0 {
		return nil
	}
	out := make([]*Group, len(in))
	copy(out, in)
	return out
}

func validateActiveGroups(
	ctx context.Context,
	groupRepo GroupRepository,
	groupIDs []int64,
	requireSubTypeWhenSingle bool,
) ([]*Group, error) {
	if len(groupIDs) == 0 {
		return nil, infraerrors.BadRequest("SUBSCRIPTION_GROUP_REQUIRED", "at least one group_id is required")
	}
	groups := make([]*Group, 0, len(groupIDs))
	for _, gid := range groupIDs {
		g, err := groupRepo.GetByID(ctx, gid)
		if err != nil {
			return nil, fmt.Errorf("group not found: %w", err)
		}
		if !g.IsActive() {
			return nil, infraerrors.BadRequest("GROUP_INACTIVE", "target group is not active")
		}
		groups = append(groups, g)
	}
	if requireSubTypeWhenSingle && len(groups) == 1 && !groups[0].IsSubscriptionType() {
		return nil, ErrGroupNotSubscriptionType
	}
	return groups, nil
}

func (s *SubscriptionService) subGroupsRepository() UserSubscriptionGroupsRepository {
	if s == nil || s.userSubRepo == nil {
		return nil
	}
	repo, _ := s.userSubRepo.(UserSubscriptionGroupsRepository)
	return repo
}

// invalidateSubscriptionGroupsCaches synchronously invalidates L1, legacy Redis, pubsub,
// and instance-level billing caches across all bound group IDs of a subscription.
func (s *SubscriptionService) invalidateSubscriptionGroupsCaches(userID int64, groupIDs []int64, subscriptionID int64) error {
	unique := normalizeOrderedGroupIDs(0, groupIDs)
	for _, gid := range unique {
		if err := s.invalidateSubscriptionCaches(userID, gid); err != nil {
			return err
		}
	}
	if subscriptionID > 0 && s.billingCacheService != nil {
		cacheCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := s.billingCacheService.InvalidateSubscriptionInstance(cacheCtx, subscriptionID); err != nil {
			return fmt.Errorf("invalidate billing subscription instance cache: %w", err)
		}
	}
	return nil
}

// maybeInvalidateSubscriptionGroupsCaches asynchronously invalidates legacy Redis and
// instance caches across all bound groups (and synchronously clears L1) unless deferred.
func (s *SubscriptionService) maybeInvalidateSubscriptionGroupsCaches(userID int64, groupIDs []int64, subscriptionID int64, deferred bool) {
	if deferred {
		return
	}
	unique := normalizeOrderedGroupIDs(0, groupIDs)
	for _, gid := range unique {
		s.InvalidateSubCache(userID, gid)
	}
	if s.billingCacheService != nil {
		go func() {
			cacheCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			for _, gid := range unique {
				_ = s.billingCacheService.InvalidateSubscription(cacheCtx, userID, gid)
				_ = s.billingCacheService.PublishSubscriptionCacheInvalidation(cacheCtx, subCacheKey(userID, gid))
			}
			if subscriptionID > 0 {
				_ = s.billingCacheService.InvalidateSubscriptionInstance(cacheCtx, subscriptionID)
			}
		}()
	}
}

// AdminUpdateSubscriptionGroups replaces the bound groups of an issued subscription instance.
// It keeps user_subscriptions.group_id synchronized with groupIDs[0] and invalidates caches
// for the union of old and new group IDs plus the instance billing cache.
func (s *SubscriptionService) AdminUpdateSubscriptionGroups(ctx context.Context, subscriptionID int64, rawGroupIDs []int64) (*UserSubscription, error) {
	if subscriptionID <= 0 {
		return nil, ErrSubscriptionNotFound
	}
	groupIDs := normalizeOrderedGroupIDs(0, rawGroupIDs)
	if len(groupIDs) == 0 {
		return nil, infraerrors.BadRequest("SUBSCRIPTION_GROUP_REQUIRED", "at least one group_id is required")
	}
	if _, err := validateActiveGroups(ctx, s.groupRepo, groupIDs, false); err != nil {
		return nil, err
	}

	sub, err := s.userSubRepo.GetByID(ctx, subscriptionID)
	if err != nil {
		return nil, err
	}
	oldGroupIDs := sub.BoundGroupIDs()

	groupsRepo := s.subGroupsRepository()
	if groupsRepo == nil {
		return nil, infraerrors.InternalServer("SUBSCRIPTION_MULTI_GROUP_UNSUPPORTED", "subscription repository does not support multi-group bindings")
	}

	if err := s.withSubscriptionUpdateTx(ctx, func(txCtx context.Context) error {
		locked, lockErr := s.userSubRepo.GetByIDForUpdate(txCtx, subscriptionID)
		if lockErr != nil {
			return lockErr
		}
		oldGroupIDs = unionGroupIDs(oldGroupIDs, locked.BoundGroupIDs())
		locked.GroupID = groupIDs[0]
		if updateErr := s.userSubRepo.Update(txCtx, locked); updateErr != nil {
			return updateErr
		}
		return groupsRepo.SetSubscriptionGroups(txCtx, subscriptionID, groupIDs)
	}); err != nil {
		return nil, err
	}

	affectedGroupIDs := unionGroupIDs(oldGroupIDs, groupIDs)
	if err := s.invalidateSubscriptionGroupsCaches(sub.UserID, affectedGroupIDs, sub.ID); err != nil {
		return nil, err
	}
	return s.userSubRepo.GetByID(ctx, subscriptionID)
}
