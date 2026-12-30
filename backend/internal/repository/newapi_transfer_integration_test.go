//go:build integration

package repository

import (
	"context"
	"strconv"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

// Use real transactions: a test transaction wrapping one connection cannot
// exercise the unique partial indexes and row locks used across replicas.
func TestNewAPITransferAtomicSettlement(t *testing.T) {
	ctx := t.Context()
	repo := NewNewAPIMigrationRepository(integrationDB)
	const site = "https://issuer.migration.test"
	const origin = "https://local.migration.test"
	const key = "test-transfer-000001"
	const version = "test-newapi-version"
	var uid int64
	require.NoError(t, integrationDB.QueryRowContext(ctx, `INSERT INTO users(email,password_hash) VALUES('chirou@migration.test','unused') RETURNING id`).Scan(&uid))
	t.Cleanup(func() {
		for _, stmt := range []string{
			"DELETE FROM new_api_migration_records WHERE sub2api_user_id=$1",
			"DELETE FROM redeem_codes WHERE used_by=$1",
			"DELETE FROM auth_identities WHERE user_id=$1",
			"DELETE FROM users WHERE id=$1",
		} {
			_, err := integrationDB.ExecContext(context.Background(), stmt, uid)
			require.NoError(t, err)
		}
		_, err := integrationDB.Exec(`DELETE FROM settings WHERE key=$1 AND value::jsonb->>'version' IN ($2,'updated-version')`, service.SettingKeyNewAPIConnection, version)
		require.NoError(t, err)
	})
	require.NoError(t, repo.SaveNewAPIConnection(ctx, "", `{"version":"test-newapi-version"}`, false))
	require.ErrorIs(t, repo.SaveNewAPIConnection(ctx, "", `{"version":"stale"}`, false), service.ErrNewAPIConnectionChanged)
	conn := service.NewAPIConnection{Version: version, LinkEnabled: true, MigrationEnabled: true, AppID: 7}
	conn.IssuerURL, conn.ClientID = site, "test-app"
	require.NoError(t, repo.AuthorizeNewAPIAccount(ctx, conn, uid, service.NewAPIAccount{Subject: "42", Username: "alice"}, true))
	require.ErrorIs(t, repo.AuthorizeNewAPIAccount(ctx, conn, uid, service.NewAPIAccount{Subject: "43"}, true), service.ErrNewAPIConflict)
	account, err := repo.LinkedNewAPIAccount(ctx, conn, uid)
	require.NoError(t, err)
	require.Equal(t, "42", account.Subject)
	account.GrantCiphertext = "first"
	account.ExpiresAt = time.Now().Add(time.Hour)
	require.NoError(t, repo.AuthorizeNewAPIAccount(ctx, conn, uid, *account, false))
	account.GrantCiphertext = "stale"
	require.ErrorIs(t, repo.AuthorizeNewAPIAccount(ctx, conn, uid, *account, false), service.ErrNewAPIConnectionChanged)
	transfer := &service.NewAPITransfer{
		UserID: uid, IdentityID: account.IdentityID, AppID: 7, ClientID: conn.ClientID, Version: version,
		Issuer: site, Origin: origin, Username: "alice", Available: 7, Credit: "2.333333", ExchangeRate: "1",
		Request: service.NewAPIDebit{Key: key, Subject: "42", Quota: 7, Unit: "3", USD: "2.333333", Confirmed: true, Target: strconv.FormatInt(uid, 10)},
	}
	require.NoError(t, repo.BeginTransfer(ctx, transfer, "127.0.0.1"))
	duplicate := *transfer
	duplicate.Request.Key = "test-transfer-000002"
	require.ErrorIs(t, repo.BeginTransfer(ctx, &duplicate, ""), service.ErrNewAPIPending)
	legacy := &service.NewAPIMigrationRecord{SiteURL: site, Sub2APIUserID: uid, NewAPIUserID: 42, Direction: service.NewAPIMigrationDirectionFrom, Status: service.NewAPIMigrationStatusPending}
	require.ErrorIs(t, repo.CreatePending(ctx, legacy), service.ErrNewAPIMigrationDuplicate)
	legacy.NewAPIUserID = 43
	legacy.Status = service.NewAPIMigrationStatusCompleted
	require.NoError(t, repo.CreatePending(ctx, legacy))
	legacy.Status = service.NewAPIMigrationStatusPending
	require.ErrorIs(t, repo.CreatePending(ctx, legacy), service.ErrNewAPIMigrationDuplicate)
	require.NoError(t, repo.SaveNewAPIConnection(ctx, version, `{"version":"updated-version"}`, true))
	conn.Version = "updated-version"
	account, err = repo.LinkedNewAPIAccount(ctx, conn, uid)
	require.NoError(t, err)
	require.Equal(t, "first", account.GrantCiphertext)
	receipt := &service.NewAPIReceipt{AppID: 7, MigrationID: "mig-1", Status: "succeeded", Key: key, Issuer: site, Origin: origin, Subject: "42", Target: transfer.Request.Target, Quota: 7, Unit: "3", USD: "2.333333", Before: 7, After: 0}
	invalid := *receipt
	invalid.AppID++
	_, err = repo.CompleteTransfer(ctx, uid, key, &invalid)
	require.ErrorIs(t, err, service.ErrNewAPIPending)
	pending, err := repo.PendingTransfer(ctx, uid, site, conn.ClientID, "42")
	require.NoError(t, err)
	require.Equal(t, key, pending)
	// The unsettled index covers the source account across OAuth clients.
	// A new client must not hide the original reservation or take it over.
	pending, err = repo.PendingTransfer(ctx, uid, site, "another-client", "42")
	require.ErrorIs(t, err, service.ErrNewAPIMigrationNeedsReview)
	require.Equal(t, key, pending)
	pending, err = repo.PendingTransfer(ctx, uid+1, site, conn.ClientID, "42")
	require.NoError(t, err)
	require.Empty(t, pending)
	legacy.NewAPIUserID = 44
	require.NoError(t, repo.CreatePending(ctx, legacy))
	pending, err = repo.PendingTransfer(ctx, uid, site, conn.ClientID, "44")
	require.ErrorIs(t, err, service.ErrNewAPIMigrationNeedsReview)
	require.Empty(t, pending)
	results := make(chan error, 6)
	for range cap(results) {
		go func() {
			_, err := repo.CompleteTransfer(ctx, uid, key, receipt)
			results <- err
		}()
	}
	for range cap(results) {
		require.NoError(t, <-results)
	}
	var count int
	var balance string
	err = integrationDB.QueryRowContext(ctx, `SELECT u.balance::text,count(*) FROM users u
  JOIN new_api_migration_records m ON m.sub2api_user_id=u.id AND m.status='completed'
  JOIN redeem_codes r ON r.used_by=u.id AND r.value=m.sub2api_balance_delta
  WHERE u.id=$1 AND m.transaction_id=$2 GROUP BY u.id`, uid, key).Scan(&balance, &count)
	require.NoError(t, err)
	require.Equal(t, "2.33333300", balance)
	require.Equal(t, 1, count)
	require.ErrorIs(t, repo.BeginTransfer(ctx, transfer, ""), service.ErrNewAPIConnectionChanged)
	duplicate.Version = conn.Version
	require.NoError(t, repo.BeginTransfer(ctx, &duplicate, ""))
}
