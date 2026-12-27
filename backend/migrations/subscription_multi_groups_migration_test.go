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

func TestSubscriptionMultiGroupsMigrationSQL(t *testing.T) {
	path := filepath.Join(".", "268_subscription_multi_groups.sql")
	raw, err := os.ReadFile(path)
	require.NoError(t, err)
	sqlText := string(raw)

	for _, table := range []string{
		"CREATE TABLE IF NOT EXISTS subscription_template_groups",
		"CREATE TABLE IF NOT EXISTS subscription_plan_groups",
		"CREATE TABLE IF NOT EXISTS user_subscription_groups",
	} {
		require.Contains(t, sqlText, table)
	}
	require.NotContains(t, strings.ToUpper(sqlText), "ALTER TABLE")

	db, err := sql.Open("sqlite", ":memory:")
	require.NoError(t, err)
	defer func() { _ = db.Close() }()

	bootstrap := []string{
		`CREATE TABLE groups (id INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT NOT NULL)`,
		`CREATE TABLE subscription_templates (id INTEGER PRIMARY KEY AUTOINCREMENT, group_id INTEGER NOT NULL, created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP)`,
		`CREATE TABLE subscription_plans (id INTEGER PRIMARY KEY AUTOINCREMENT, group_id INTEGER NOT NULL, created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP)`,
		`CREATE TABLE user_subscriptions (id INTEGER PRIMARY KEY AUTOINCREMENT, group_id INTEGER NOT NULL, created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP)`,
		`INSERT INTO groups (id, name) VALUES (10, 'G1'), (20, 'G2')`,
		`INSERT INTO subscription_templates (id, group_id) VALUES (1, 10)`,
		`INSERT INTO subscription_plans (id, group_id) VALUES (2, 20)`,
		`INSERT INTO user_subscriptions (id, group_id) VALUES (3, 10)`,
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

	var tplCount, planCount, subCount int
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM subscription_template_groups WHERE template_id = 1 AND group_id = 10`).Scan(&tplCount))
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM subscription_plan_groups WHERE plan_id = 2 AND group_id = 20`).Scan(&planCount))
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM user_subscription_groups WHERE subscription_id = 3 AND group_id = 10`).Scan(&subCount))
	require.Equal(t, 1, tplCount)
	require.Equal(t, 1, planCount)
	require.Equal(t, 1, subCount)

	// Multiple groups per entity are allowed and ordered by sort_order.
	_, err = db.Exec(`INSERT INTO user_subscription_groups (subscription_id, group_id, sort_order) VALUES (3, 20, 1)`)
	require.NoError(t, err)
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM user_subscription_groups WHERE subscription_id = 3`).Scan(&subCount))
	require.Equal(t, 2, subCount)
}
