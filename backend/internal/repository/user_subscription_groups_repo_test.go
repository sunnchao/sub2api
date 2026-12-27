//go:build unit

package repository

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/DATA-DOG/go-sqlmock"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/ent/enttest"
	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
	_ "modernc.org/sqlite"
)

func newSubGroupsRepoTestClient(t *testing.T, name string, withMultiGroupTable bool) (*dbent.Client, *sql.DB) {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+name+"?mode=memory&cache=shared&_fk=1")
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })

	_, err = db.Exec("PRAGMA foreign_keys = ON")
	require.NoError(t, err)

	drv := entsql.OpenDB(dialect.SQLite, db)
	client := enttest.NewClient(t, enttest.WithOptions(dbent.Driver(drv)))
	t.Cleanup(func() { _ = client.Close() })

	if withMultiGroupTable {
		_, err = db.Exec(`CREATE TABLE IF NOT EXISTS user_subscription_groups (
			subscription_id INTEGER NOT NULL REFERENCES user_subscriptions(id) ON DELETE CASCADE,
			group_id INTEGER NOT NULL REFERENCES groups(id),
			sort_order INT NOT NULL DEFAULT 0,
			created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			PRIMARY KEY (subscription_id, group_id)
		)`)
		require.NoError(t, err)
		_, err = db.Exec(`CREATE INDEX IF NOT EXISTS idx_user_subscription_groups_group_id ON user_subscription_groups(group_id)`)
		require.NoError(t, err)
	}
	return client, db
}

func TestUserSubscriptionGroupsRepo_LookupOrderingFilterAndSoftDelete(t *testing.T) {
	ctx := context.Background()
	client, _ := newSubGroupsRepoTestClient(t, "sub_groups_repo_full", true)

	u, err := client.User.Create().
		SetEmail("multi-grp@example.com").
		SetUsername("multi-grp").
		SetPasswordHash("hashed").
		SetRole(service.RoleUser).
		SetStatus(service.StatusActive).
		Save(ctx)
	require.NoError(t, err)

	g1, err := client.Group.Create().
		SetName("Claude Sub").
		SetPlatform(service.PlatformAnthropic).
		SetSubscriptionType(service.SubscriptionTypeSubscription).
		SetRateMultiplier(1.0).
		SetStatus(service.StatusActive).
		Save(ctx)
	require.NoError(t, err)

	g2, err := client.Group.Create().
		SetName("OpenAI Std").
		SetPlatform(service.PlatformOpenAI).
		SetSubscriptionType(service.SubscriptionTypeStandard).
		SetRateMultiplier(1.5).
		SetStatus(service.StatusActive).
		Save(ctx)
	require.NoError(t, err)

	g3, err := client.Group.Create().
		SetName("Gemini Deleted").
		SetPlatform(service.PlatformGemini).
		SetSubscriptionType(service.SubscriptionTypeStandard).
		SetRateMultiplier(0.8).
		SetStatus(service.StatusActive).
		Save(ctx)
	require.NoError(t, err)

	subRepo := NewUserSubscriptionRepository(client)
	groupsRepo, ok := subRepo.(service.UserSubscriptionGroupsRepository)
	require.True(t, ok)

	now := time.Now().UTC().Truncate(time.Second)
	sub := &service.UserSubscription{
		UserID:    u.ID,
		GroupID:   g1.ID,
		Status:    service.SubscriptionStatusActive,
		StartsAt:  now.Add(-time.Hour),
		ExpiresAt: now.Add(30 * 24 * time.Hour),
	}
	require.NoError(t, subRepo.Create(ctx, sub))
	require.NoError(t, groupsRepo.SetSubscriptionGroups(ctx, sub.ID, []int64{g2.ID, g1.ID, g3.ID, g2.ID}))

	// Verify sort_order preserved and deduplicated.
	idsMap, err := groupsRepo.GetSubscriptionGroupIDs(ctx, []int64{sub.ID})
	require.NoError(t, err)
	require.Equal(t, []int64{g2.ID, g1.ID, g3.ID}, idsMap[sub.ID])

	// Secondary group lookup, existence, counts, and platform filters all match.
	activeByG2, err := subRepo.GetActiveByUserIDAndGroupID(ctx, u.ID, g2.ID)
	require.NoError(t, err)
	require.Equal(t, sub.ID, activeByG2.ID)
	require.Equal(t, []int64{g2.ID, g1.ID, g3.ID}, activeByG2.GroupIDs)
	require.Len(t, activeByG2.Groups, 3)
	require.Equal(t, g2.ID, activeByG2.Groups[0].ID)
	require.Equal(t, g1.ID, activeByG2.Groups[1].ID)
	require.Equal(t, g3.ID, activeByG2.Groups[2].ID)

	anyByG2, err := subRepo.GetByUserIDAndGroupID(ctx, u.ID, g2.ID)
	require.NoError(t, err)
	require.Equal(t, sub.ID, anyByG2.ID)

	existsG2, err := subRepo.ExistsByUserIDAndGroupID(ctx, u.ID, g2.ID)
	require.NoError(t, err)
	require.True(t, existsG2)

	concreteRepo := subRepo.(*userSubscriptionRepository)
	cntG2, err := concreteRepo.CountByGroupID(ctx, g2.ID)
	require.NoError(t, err)
	require.Equal(t, int64(1), cntG2)

	activeCntG2, err := concreteRepo.CountActiveByGroupID(ctx, g2.ID)
	require.NoError(t, err)
	require.Equal(t, int64(1), activeCntG2)

	byGroupList, pag, err := subRepo.ListByGroupID(ctx, g2.ID, pagination.PaginationParams{Page: 1, PageSize: 20})
	require.NoError(t, err)
	require.Equal(t, int64(1), pag.Total)
	require.Len(t, byGroupList, 1)
	require.Equal(t, []int64{g2.ID, g1.ID, g3.ID}, byGroupList[0].GroupIDs)

	// Admin List filters by secondary group ID and secondary platform.
	g2ID := g2.ID
	listedByGroup, pag, err := subRepo.List(ctx, pagination.PaginationParams{Page: 1, PageSize: 20}, nil, &g2ID, "", service.PlatformOpenAI, "", "")
	require.NoError(t, err)
	require.Equal(t, int64(1), pag.Total)
	require.Len(t, listedByGroup, 1)
	require.Equal(t, sub.ID, listedByGroup[0].ID)

	// ListActiveByUserIDAndGroupID also matches secondary group.
	multiRepo := subRepo.(service.UserSubscriptionMultiRepository)
	multiActive, err := multiRepo.ListActiveByUserIDAndGroupID(ctx, u.ID, g2.ID)
	require.NoError(t, err)
	require.Len(t, multiActive, 1)
	require.Equal(t, sub.ID, multiActive[0].ID)

	// Soft-deleting g3 keeps g3.ID in GroupIDs (for missing-group UI fallback) while omitting deleted Group object.
	require.NoError(t, client.Group.UpdateOneID(g3.ID).SetDeletedAt(now).Exec(ctx))
	reloaded, err := subRepo.GetByID(ctx, sub.ID)
	require.NoError(t, err)
	require.Equal(t, []int64{g2.ID, g1.ID, g3.ID}, reloaded.GroupIDs)
	require.Len(t, reloaded.Groups, 2)
	require.Equal(t, g2.ID, reloaded.Groups[0].ID)
	require.Equal(t, g1.ID, reloaded.Groups[1].ID)
}

func TestUserSubscriptionGroupsRepo_MissingTableFallback(t *testing.T) {
	ctx := context.Background()
	client, _ := newSubGroupsRepoTestClient(t, "sub_groups_repo_fallback", false)

	u, err := client.User.Create().
		SetEmail("legacy@example.com").
		SetUsername("legacy").
		SetPasswordHash("hashed").
		SetRole(service.RoleUser).
		SetStatus(service.StatusActive).
		Save(ctx)
	require.NoError(t, err)

	g, err := client.Group.Create().
		SetName("Legacy Claude").
		SetPlatform(service.PlatformAnthropic).
		SetSubscriptionType(service.SubscriptionTypeSubscription).
		SetRateMultiplier(1.0).
		SetStatus(service.StatusActive).
		Save(ctx)
	require.NoError(t, err)

	subRepo := NewUserSubscriptionRepository(client)
	groupsRepo := subRepo.(service.UserSubscriptionGroupsRepository)

	now := time.Now().UTC()
	sub := &service.UserSubscription{
		UserID:    u.ID,
		GroupID:   g.ID,
		Status:    service.SubscriptionStatusActive,
		StartsAt:  now.Add(-time.Hour),
		ExpiresAt: now.Add(24 * time.Hour),
	}
	require.NoError(t, subRepo.Create(ctx, sub))
	require.NoError(t, groupsRepo.SetSubscriptionGroups(ctx, sub.ID, []int64{g.ID}))

	idsMap, err := groupsRepo.GetSubscriptionGroupIDs(ctx, []int64{sub.ID})
	require.NoError(t, err)
	require.Empty(t, idsMap)

	got, err := subRepo.GetByID(ctx, sub.ID)
	require.NoError(t, err)
	require.Equal(t, []int64{g.ID}, got.GroupIDs)
	require.Len(t, got.Groups, 1)
	require.Equal(t, g.ID, got.Groups[0].ID)

	active, err := subRepo.GetActiveByUserIDAndGroupID(ctx, u.ID, g.ID)
	require.NoError(t, err)
	require.Equal(t, sub.ID, active.ID)
}

func TestIncrementUsageBillingSubscription_MultiGroupExistsAndFallback(t *testing.T) {
	ctx := context.Background()

	t.Run("uses user_subscription_groups EXISTS guard and succeeds when rows affected", func(t *testing.T) {
		db, mock, err := sqlmock.New()
		require.NoError(t, err)
		defer func() { _ = db.Close() }()

		mock.ExpectBegin()
		tx, err := db.BeginTx(ctx, nil)
		require.NoError(t, err)

		mock.ExpectExec("(?s)UPDATE user_subscriptions us.*EXISTS \\(.*FROM user_subscription_groups usg.*JOIN groups g ON g.id = usg.group_id.*g.deleted_at IS NULL.*\\).*OR EXISTS \\(.*FROM groups g.*g.id = us.group_id.*g.deleted_at IS NULL.*\\)").
			WithArgs(1.25, int64(42)).
			WillReturnResult(sqlmock.NewResult(0, 1))
		mock.ExpectCommit()

		require.NoError(t, incrementUsageBillingSubscription(ctx, tx, 42, 1.25))
		require.NoError(t, tx.Commit())
		require.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("returns ErrSubscriptionNotFound when all bound groups are soft-deleted", func(t *testing.T) {
		db, mock, err := sqlmock.New()
		require.NoError(t, err)
		defer func() { _ = db.Close() }()

		mock.ExpectBegin()
		tx, err := db.BeginTx(ctx, nil)
		require.NoError(t, err)

		mock.ExpectExec("(?s)UPDATE user_subscriptions us.*FROM user_subscription_groups usg").
			WithArgs(1.25, int64(42)).
			WillReturnResult(sqlmock.NewResult(0, 0))
		mock.ExpectRollback()

		err = incrementUsageBillingSubscription(ctx, tx, 42, 1.25)
		require.ErrorIs(t, err, service.ErrSubscriptionNotFound)
		require.NoError(t, tx.Rollback())
		require.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("falls back to legacy SQL when user_subscription_groups table is missing", func(t *testing.T) {
		db, mock, err := sqlmock.New()
		require.NoError(t, err)
		defer func() { _ = db.Close() }()

		mock.ExpectBegin()
		tx, err := db.BeginTx(ctx, nil)
		require.NoError(t, err)

		mock.ExpectExec("(?s)UPDATE user_subscriptions us.*FROM user_subscription_groups usg").
			WithArgs(2.5, int64(7)).
			WillReturnError(errors.New("no such table: user_subscription_groups"))
		mock.ExpectExec("(?s)UPDATE user_subscriptions us.*FROM groups g.*us.group_id = g.id").
			WithArgs(2.5, int64(7)).
			WillReturnResult(sqlmock.NewResult(0, 1))
		mock.ExpectCommit()

		require.NoError(t, incrementUsageBillingSubscription(ctx, tx, 7, 2.5))
		require.NoError(t, tx.Commit())
		require.NoError(t, mock.ExpectationsWereMet())
	})
}

func TestUserSubscriptionRepo_IncrementUsageUsesMultiGroupExists(t *testing.T) {
	ctx := context.Background()
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()

	drv := entsql.OpenDB(dialect.Postgres, db)
	client := dbent.NewClient(dbent.Driver(drv))
	repo := NewUserSubscriptionRepository(client)

	mock.ExpectExec("(?s)UPDATE user_subscriptions us.*EXISTS \\(.*FROM user_subscription_groups usg.*JOIN groups g ON g.id = usg.group_id.*g.deleted_at IS NULL.*\\).*OR EXISTS \\(.*FROM groups g.*g.id = us.group_id.*g.deleted_at IS NULL.*\\)").
		WithArgs(3.0, int64(99)).
		WillReturnResult(sqlmock.NewResult(0, 1))

	require.NoError(t, repo.IncrementUsage(ctx, 99, 3.0))
	require.NoError(t, mock.ExpectationsWereMet())
}
