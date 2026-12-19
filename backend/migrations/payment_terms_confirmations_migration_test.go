package migrations

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestPaymentTermsConfirmationsMigration(t *testing.T) {
	content, err := FS.ReadFile("267_payment_terms_confirmations.sql")
	require.NoError(t, err)

	sql := strings.Join(strings.Fields(string(content)), " ")
	require.Contains(t, sql, "CREATE TABLE IF NOT EXISTS user_payment_terms_confirmations")
	require.Contains(t, sql, "user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE")
	require.Contains(t, sql, "confirmed_at TIMESTAMPTZ NOT NULL DEFAULT NOW()")
	require.Contains(t, sql, "client_ip VARCHAR(64) NOT NULL DEFAULT ''")
	require.Contains(t, sql, "user_agent VARCHAR(512) NOT NULL DEFAULT ''")
	require.Contains(t, sql, "CREATE UNIQUE INDEX IF NOT EXISTS idx_user_payment_terms_confirmations_user_id ON user_payment_terms_confirmations (user_id)")
}
