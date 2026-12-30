package migrations

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestNewAPIQuotaMigrationSQL(t *testing.T) {
	content, err := FS.ReadFile("253_new_api_quota_migration.sql")
	require.NoError(t, err)

	sql := strings.Join(strings.Fields(string(content)), " ")
	require.Contains(t, sql, "CREATE TABLE IF NOT EXISTS new_api_migration_records")
	require.Contains(t, sql, "CREATE UNIQUE INDEX IF NOT EXISTS uidx_new_api_migration_from_once")
	require.Contains(t, sql, "WHERE direction = 'from_new_api' AND status IN ('pending', 'completed', 'needs_manual_review')")
}

func TestNewAPIOAuthMigrationSQL(t *testing.T) {
	content, err := FS.ReadFile("272_newapi_oauth_migration.sql")
	require.NoError(t, err)
	sql := strings.Join(strings.Fields(string(content)), " ")
	require.Contains(t, sql, "CREATE TABLE IF NOT EXISTS new_api_migration_grants")
	require.Contains(t, sql, "identity_id BIGINT PRIMARY KEY REFERENCES auth_identities(id) ON DELETE CASCADE")
	for _, column := range []string{"transaction_id TEXT", "client_id TEXT", "config_version TEXT", "transfer_request JSONB", "upstream_receipt JSONB"} {
		require.Contains(t, sql, "ALTER TABLE new_api_migration_records ADD COLUMN IF NOT EXISTS "+column)
	}
	require.Contains(t, sql, "CREATE UNIQUE INDEX IF NOT EXISTS uidx_new_api_migration_transaction ON new_api_migration_records (transaction_id) WHERE transaction_id IS NOT NULL")
	require.Contains(t, sql, "CREATE UNIQUE INDEX IF NOT EXISTS uidx_new_api_migration_unsettled ON new_api_migration_records (site_url, new_api_user_id) WHERE direction = 'from_new_api' AND status IN ('pending', 'needs_manual_review')")
	require.Contains(t, sql, "CREATE UNIQUE INDEX IF NOT EXISTS uidx_new_api_migration_legacy_once ON new_api_migration_records (site_url, new_api_user_id) WHERE transaction_id IS NULL AND direction = 'from_new_api' AND status IN ('pending', 'completed', 'needs_manual_review')")
	require.Contains(t, sql, "DROP INDEX IF EXISTS uidx_new_api_migration_from_once")
}

func TestRedeemCodesCreatedAtDefaultMigrationSQL(t *testing.T) {
	content, err := FS.ReadFile("273_redeem_codes_created_at_default.sql")
	require.NoError(t, err)

	sql := strings.Join(strings.Fields(string(content)), " ")
	require.Contains(t, sql, "ALTER TABLE redeem_codes ALTER COLUMN created_at SET DEFAULT NOW();")
}
