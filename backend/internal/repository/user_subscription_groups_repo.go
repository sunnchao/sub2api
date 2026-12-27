package repository

import (
	"context"
	"fmt"
	"strings"
	"time"

	"entgo.io/ent/dialect"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/ent/group"
	"github.com/Wei-Shaw/sub2api/internal/service"
)

func isMissingSubscriptionGroupTable(err error, dialectName string) bool {
	if err == nil || dialectName == dialect.Postgres {
		return false
	}
	return strings.Contains(err.Error(), "no such table: user_subscription_groups")
}

// SetSubscriptionGroups atomically replaces the ordered group bindings for a subscription
// inside the caller's transaction (or standalone if none).
func (r *userSubscriptionRepository) SetSubscriptionGroups(ctx context.Context, subscriptionID int64, rawGroupIDs []int64) error {
	if subscriptionID <= 0 {
		return nil
	}
	client := clientFromContext(ctx, r.client)
	d := client.Driver().Dialect()
	groupIDs := uniqueInt64s(rawGroupIDs)

	deleteSQL := fmt.Sprintf(`DELETE FROM user_subscription_groups WHERE subscription_id = %s`, sqlPlaceholder(d, 1))
	if _, err := client.ExecContext(ctx, deleteSQL, subscriptionID); err != nil {
		if isMissingSubscriptionGroupTable(err, d) {
			return nil
		}
		return err
	}
	if len(groupIDs) == 0 {
		return nil
	}

	now := time.Now().UTC()
	values := make([]string, 0, len(groupIDs))
	args := make([]any, 0, len(groupIDs)*4)
	sortOrder := 0
	for _, gid := range groupIDs {
		if gid <= 0 {
			continue
		}
		base := len(args)
		values = append(values, fmt.Sprintf("(%s, %s, %s, %s)",
			sqlPlaceholder(d, base+1),
			sqlPlaceholder(d, base+2),
			sqlPlaceholder(d, base+3),
			sqlPlaceholder(d, base+4),
		))
		args = append(args, subscriptionID, gid, sortOrder, now)
		sortOrder++
	}
	if len(values) == 0 {
		return nil
	}
	insertSQL := `INSERT INTO user_subscription_groups (subscription_id, group_id, sort_order, created_at) VALUES ` +
		strings.Join(values, ", ") +
		` ON CONFLICT (subscription_id, group_id) DO UPDATE SET sort_order = EXCLUDED.sort_order`
	_, err := client.ExecContext(ctx, insertSQL, args...)
	if isMissingSubscriptionGroupTable(err, d) {
		return nil
	}
	return err
}

// GetSubscriptionGroupIDs loads ordered group IDs per subscription in a single batch query.
func (r *userSubscriptionRepository) GetSubscriptionGroupIDs(ctx context.Context, subscriptionIDs []int64) (map[int64][]int64, error) {
	return loadSubscriptionGroupIDs(ctx, clientFromContext(ctx, r.client), subscriptionIDs)
}

func loadSubscriptionGroupIDs(ctx context.Context, client *dbent.Client, subscriptionIDs []int64) (map[int64][]int64, error) {
	out := make(map[int64][]int64)
	if client == nil || len(subscriptionIDs) == 0 {
		return out, nil
	}
	d := client.Driver().Dialect()
	unique := uniqueInt64s(subscriptionIDs)
	args := make([]any, len(unique))
	for i, id := range unique {
		args[i] = id
	}
	query := fmt.Sprintf(`
		SELECT subscription_id, group_id
		FROM user_subscription_groups
		WHERE subscription_id IN (%s)
		ORDER BY subscription_id ASC, sort_order ASC, group_id ASC`,
		sqlInPlaceholders(d, 1, len(unique)))
	rows, err := client.QueryContext(ctx, query, args...)
	if err != nil {
		if isMissingSubscriptionGroupTable(err, d) {
			return out, nil
		}
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var subID, gid int64
		if scanErr := rows.Scan(&subID, &gid); scanErr != nil {
			return nil, scanErr
		}
		out[subID] = append(out[subID], gid)
	}
	return out, rows.Err()
}

func (r *userSubscriptionRepository) subscriptionIDsMatchingGroup(ctx context.Context, client *dbent.Client, groupID int64) ([]int64, error) {
	if client == nil || groupID <= 0 {
		return nil, nil
	}
	d := client.Driver().Dialect()
	query := fmt.Sprintf(`SELECT subscription_id FROM user_subscription_groups WHERE group_id = %s`, sqlPlaceholder(d, 1))
	rows, err := client.QueryContext(ctx, query, groupID)
	if err != nil {
		if isMissingSubscriptionGroupTable(err, d) {
			return nil, nil
		}
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var ids []int64
	for rows.Next() {
		var id int64
		if scanErr := rows.Scan(&id); scanErr != nil {
			return nil, scanErr
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func (r *userSubscriptionRepository) subscriptionIDsMatchingPlatform(ctx context.Context, client *dbent.Client, platform string) ([]int64, error) {
	if client == nil || platform == "" {
		return nil, nil
	}
	d := client.Driver().Dialect()
	query := fmt.Sprintf(`
		SELECT DISTINCT usg.subscription_id
		FROM user_subscription_groups usg
		JOIN groups g ON g.id = usg.group_id
		WHERE g.platform = %s AND g.deleted_at IS NULL`, sqlPlaceholder(d, 1))
	rows, err := client.QueryContext(ctx, query, platform)
	if err != nil {
		if isMissingSubscriptionGroupTable(err, d) {
			return nil, nil
		}
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var ids []int64
	for rows.Next() {
		var id int64
		if scanErr := rows.Scan(&id); scanErr != nil {
			return nil, scanErr
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func (r *userSubscriptionRepository) attachSubscriptionGroups(ctx context.Context, client *dbent.Client, subs []service.UserSubscription) error {
	if len(subs) == 0 || client == nil {
		return nil
	}
	subIDs := make([]int64, 0, len(subs))
	for i := range subs {
		if subs[i].ID > 0 {
			subIDs = append(subIDs, subs[i].ID)
		}
	}
	groupIDsBySub, err := loadSubscriptionGroupIDs(ctx, client, subIDs)
	if err != nil {
		return err
	}

	groupByID := make(map[int64]*service.Group)
	neededGroupIDs := make([]int64, 0, len(subs))
	for i := range subs {
		if subs[i].Group != nil && subs[i].Group.ID > 0 {
			groupByID[subs[i].Group.ID] = subs[i].Group
		}
		gids := groupIDsBySub[subs[i].ID]
		if len(gids) == 0 && subs[i].GroupID > 0 {
			gids = []int64{subs[i].GroupID}
		}
		subs[i].GroupIDs = uniqueInt64s(gids)
		for _, gid := range subs[i].GroupIDs {
			if _, ok := groupByID[gid]; !ok && gid > 0 {
				neededGroupIDs = append(neededGroupIDs, gid)
			}
		}
	}

	missingIDs := uniqueInt64s(neededGroupIDs)
	if len(missingIDs) > 0 {
		groups, queryErr := client.Group.Query().Where(group.IDIn(missingIDs...)).All(ctx)
		if queryErr != nil {
			return queryErr
		}
		for _, g := range groups {
			groupByID[g.ID] = groupEntityToService(g)
		}
	}

	for i := range subs {
		boundGroups := make([]*service.Group, 0, len(subs[i].GroupIDs))
		for _, gid := range subs[i].GroupIDs {
			if g := groupByID[gid]; g != nil {
				boundGroups = append(boundGroups, g)
			}
		}
		subs[i].Groups = boundGroups
		if subs[i].Group == nil && subs[i].GroupID > 0 {
			subs[i].Group = groupByID[subs[i].GroupID]
		}
	}
	return nil
}

func (r *userSubscriptionRepository) attachSubscriptionGroupsSingle(ctx context.Context, client *dbent.Client, sub *service.UserSubscription) error {
	if sub == nil || sub.ID <= 0 || client == nil {
		return nil
	}
	slice := []service.UserSubscription{*sub}
	if err := r.attachSubscriptionGroups(ctx, client, slice); err != nil {
		return err
	}
	sub.GroupIDs = slice[0].GroupIDs
	sub.Groups = slice[0].Groups
	if sub.Group == nil {
		sub.Group = slice[0].Group
	}
	return nil
}

var _ service.UserSubscriptionGroupsRepository = (*userSubscriptionRepository)(nil)
