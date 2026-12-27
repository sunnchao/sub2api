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

func TestSubscriptionPlanDisplayGroupsMigrationSQL(t *testing.T) {
	path := filepath.Join(".", "269_subscription_plan_display_groups.sql")
	raw, err := os.ReadFile(path)
	require.NoError(t, err)
	sqlText := string(raw)

	for _, table := range []string{
		"CREATE TABLE IF NOT EXISTS subscription_plan_display_groups",
		"CREATE TABLE IF NOT EXISTS subscription_plan_display_group_bindings",
		"PRIMARY KEY (plan_id, display_group_id)",
	} {
		require.Contains(t, sqlText, table)
	}
	require.NotContains(t, strings.ToUpper(sqlText), "ALTER TABLE")

	db, err := sql.Open("sqlite", ":memory:")
	require.NoError(t, err)
	defer func() { _ = db.Close() }()

	_, err = db.Exec(`PRAGMA foreign_keys = ON`)
	require.NoError(t, err)

	bootstrap := []string{
		`CREATE TABLE subscription_plans (id INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT NOT NULL)`,
		`INSERT INTO subscription_plans (id, name) VALUES (1, 'Plan A'), (2, 'Plan B')`,
	}
	for _, stmt := range bootstrap {
		_, err := db.Exec(stmt)
		require.NoError(t, err)
	}

	sqliteDDL := strings.ReplaceAll(sqlText, "BIGSERIAL PRIMARY KEY", "INTEGER PRIMARY KEY AUTOINCREMENT")
	sqliteDDL = strings.ReplaceAll(sqliteDDL, "BIGINT", "INTEGER")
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

	// Case-insensitive unique index on name.
	_, err = db.Exec(`INSERT INTO subscription_plan_display_groups (id, name, sort_order) VALUES (10, 'Claude Plans', 0)`)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO subscription_plan_display_groups (id, name, sort_order) VALUES (11, 'claude plans', 1)`)
	require.Error(t, err)

	_, err = db.Exec(`INSERT INTO subscription_plan_display_groups (id, name, sort_order) VALUES (20, 'Hot', 1)`)
	require.NoError(t, err)

	// One plan can bind multiple display groups.
	_, err = db.Exec(`INSERT INTO subscription_plan_display_group_bindings (plan_id, display_group_id) VALUES (1, 10), (1, 20), (2, 10)`)
	require.NoError(t, err)

	var count int
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM subscription_plan_display_group_bindings WHERE plan_id = 1`).Scan(&count))
	require.Equal(t, 2, count)

	// Deleting a display group cascades binding rows without deleting plans.
	_, err = db.Exec(`DELETE FROM subscription_plan_display_groups WHERE id = 20`)
	require.NoError(t, err)
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM subscription_plan_display_group_bindings WHERE display_group_id = 20`).Scan(&count))
	require.Equal(t, 0, count)
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM subscription_plans WHERE id = 1`).Scan(&count))
	require.Equal(t, 1, count)

	// Deleting a plan cascades binding rows without deleting display groups.
	_, err = db.Exec(`DELETE FROM subscription_plans WHERE id = 1`)
	require.NoError(t, err)
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM subscription_plan_display_group_bindings WHERE plan_id = 1`).Scan(&count))
	require.Equal(t, 0, count)
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM subscription_plan_display_groups WHERE id = 10`).Scan(&count))
	require.Equal(t, 1, count)
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM subscription_plan_display_group_bindings WHERE plan_id = 2 AND display_group_id = 10`).Scan(&count))
	require.Equal(t, 1, count)
}
