package migrations

import (
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	_ "modernc.org/sqlite"
)

func TestUserSubscriptionUnlimitedMigrationSQL(t *testing.T) {
	path := filepath.Join(".", "270_user_subscription_unlimited.sql")
	raw, err := os.ReadFile(path)
	require.NoError(t, err)
	sqlText := string(raw)

	require.Contains(t, sqlText, "CREATE TABLE IF NOT EXISTS user_subscription_unlimited")
	require.Contains(t, sqlText, "subscription_id BIGINT PRIMARY KEY REFERENCES user_subscriptions(id) ON DELETE CASCADE")
	require.NotContains(t, strings.ToUpper(sqlText), "ALTER TABLE")

	db, err := sql.Open("sqlite", ":memory:")
	require.NoError(t, err)
	defer func() { _ = db.Close() }()

	_, err = db.Exec(`PRAGMA foreign_keys = ON`)
	require.NoError(t, err)

	bootstrap := []string{
		`CREATE TABLE user_subscriptions (id INTEGER PRIMARY KEY AUTOINCREMENT, user_id INTEGER NOT NULL)`,
		`INSERT INTO user_subscriptions (id, user_id) VALUES (1, 100), (2, 100)`,
	}
	for _, stmt := range bootstrap {
		_, err := db.Exec(stmt)
		require.NoError(t, err)
	}

	sqliteDDL := strings.ReplaceAll(sqlText, "BIGINT", "INTEGER")
	sqliteDDL = strings.ReplaceAll(sqliteDDL, "TIMESTAMPTZ", "DATETIME")
	sqliteDDL = strings.ReplaceAll(sqliteDDL, "NOW()", "CURRENT_TIMESTAMP")

	for run := 0; run < 2; run++ {
		for _, part := range strings.Split(sqliteDDL, ";") {
			lines := strings.Split(part, "\n")
			filtered := make([]string, 0, len(lines))
			for _, line := range lines {
				trimmed := strings.TrimSpace(line)
				if trimmed == "" || strings.HasPrefix(trimmed, "--") {
					continue
				}
				filtered = append(filtered, line)
			}
			stmt := strings.TrimSpace(strings.Join(filtered, "\n"))
			if stmt == "" || strings.HasPrefix(strings.ToUpper(stmt), "COMMENT ON ") {
				continue
			}
			_, err := db.Exec(stmt)
			require.NoError(t, err, "run=%d stmt=%s", run, stmt)
		}
	}

	// Primary key uniqueness on subscription_id.
	_, err = db.Exec(`INSERT INTO user_subscription_unlimited (subscription_id) VALUES (1)`)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO user_subscription_unlimited (subscription_id) VALUES (1)`)
	require.Error(t, err)

	// Deleting a user_subscription cascades the unlimited marker.
	_, err = db.Exec(`DELETE FROM user_subscriptions WHERE id = 1`)
	require.NoError(t, err)
	var count int
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM user_subscription_unlimited WHERE subscription_id = 1`).Scan(&count))
	require.Equal(t, 0, count)

	// Non-existent subscription_id rejected by FK.
	_, err = db.Exec(`INSERT INTO user_subscription_unlimited (subscription_id) VALUES (999)`)
	require.Error(t, err)
}
