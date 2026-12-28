package repository

import (
	"context"
	"fmt"
	"strings"
	"time"

	"entgo.io/ent/dialect"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/service"
)

func isMissingSubscriptionUnlimitedTable(err error, dialectName string) bool {
	if err == nil || dialectName == dialect.Postgres {
		return false
	}
	return strings.Contains(err.Error(), "no such table: user_subscription_unlimited")
}

// SetSubscriptionUnlimited upserts or removes the 1:1 unlimited marker row in
// user_subscription_unlimited inside the caller's transaction (or standalone if none).
func (r *userSubscriptionRepository) SetSubscriptionUnlimited(ctx context.Context, subscriptionID int64, unlimited bool) error {
	if subscriptionID <= 0 {
		return nil
	}
	client := clientFromContext(ctx, r.client)
	d := client.Driver().Dialect()
	if !unlimited {
		deleteSQL := fmt.Sprintf(`DELETE FROM user_subscription_unlimited WHERE subscription_id = %s`, sqlPlaceholder(d, 1))
		_, err := client.ExecContext(ctx, deleteSQL, subscriptionID)
		if isMissingSubscriptionUnlimitedTable(err, d) {
			return nil
		}
		return err
	}

	now := time.Now().UTC()
	upsertSQL := fmt.Sprintf(`
		INSERT INTO user_subscription_unlimited (subscription_id, updated_at)
		VALUES (%s, %s)
		ON CONFLICT (subscription_id) DO UPDATE SET updated_at = EXCLUDED.updated_at`,
		sqlPlaceholder(d, 1), sqlPlaceholder(d, 2))
	_, err := client.ExecContext(ctx, upsertSQL, subscriptionID, now)
	if isMissingSubscriptionUnlimitedTable(err, d) {
		return nil
	}
	return err
}

// GetUnlimitedSubscriptionIDs loads unlimited flags for the given subscription IDs in one batch query.
func (r *userSubscriptionRepository) GetUnlimitedSubscriptionIDs(ctx context.Context, subscriptionIDs []int64) (map[int64]bool, error) {
	return loadUnlimitedSubscriptionIDs(ctx, clientFromContext(ctx, r.client), subscriptionIDs)
}

func loadUnlimitedSubscriptionIDs(ctx context.Context, client *dbent.Client, subscriptionIDs []int64) (map[int64]bool, error) {
	out := make(map[int64]bool)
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
		SELECT subscription_id
		FROM user_subscription_unlimited
		WHERE subscription_id IN (%s)`,
		sqlInPlaceholders(d, 1, len(unique)))
	rows, err := client.QueryContext(ctx, query, args...)
	if err != nil {
		if isMissingSubscriptionUnlimitedTable(err, d) {
			return out, nil
		}
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var subID int64
		if scanErr := rows.Scan(&subID); scanErr != nil {
			return nil, scanErr
		}
		out[subID] = true
	}
	return out, rows.Err()
}

func (r *userSubscriptionRepository) attachSubscriptionUnlimited(ctx context.Context, client *dbent.Client, subs []service.UserSubscription) error {
	if len(subs) == 0 || client == nil {
		return nil
	}
	ids := make([]int64, 0, len(subs))
	for i := range subs {
		if service.IsUnlimitedExpiryTime(subs[i].ExpiresAt) {
			subs[i].IsUnlimited = true
		}
		if subs[i].ID > 0 {
			ids = append(ids, subs[i].ID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	flags, err := loadUnlimitedSubscriptionIDs(ctx, client, ids)
	if err != nil {
		return err
	}
	for i := range subs {
		if flags[subs[i].ID] {
			subs[i].IsUnlimited = true
			if !service.IsUnlimitedExpiryTime(subs[i].ExpiresAt) {
				subs[i].ExpiresAt = service.UnlimitedExpiresAt
			}
		}
	}
	return nil
}

func (r *userSubscriptionRepository) attachSubscriptionUnlimitedSingle(ctx context.Context, client *dbent.Client, sub *service.UserSubscription) error {
	if sub == nil {
		return nil
	}
	if service.IsUnlimitedExpiryTime(sub.ExpiresAt) {
		sub.IsUnlimited = true
	}
	if sub.ID <= 0 || client == nil {
		return nil
	}
	flags, err := loadUnlimitedSubscriptionIDs(ctx, client, []int64{sub.ID})
	if err != nil {
		return err
	}
	if flags[sub.ID] {
		sub.IsUnlimited = true
		if !service.IsUnlimitedExpiryTime(sub.ExpiresAt) {
			sub.ExpiresAt = service.UnlimitedExpiresAt
		}
	}
	return nil
}

var _ service.UserSubscriptionUnlimitedRepository = (*userSubscriptionRepository)(nil)
