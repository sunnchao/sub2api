package migrations

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestGroupImagePrice8KMigration(t *testing.T) {
	content, err := FS.ReadFile("266_group_image_price_8k.sql")
	require.NoError(t, err)

	sql := strings.Join(strings.Fields(string(content)), " ")
	require.Contains(t, sql, "ADD COLUMN IF NOT EXISTS image_price_8k DECIMAL(20,8)")
	require.Contains(t, sql, "COMMENT ON COLUMN groups.image_price_8k")
	require.Contains(t, sql, "usage_logs_image_billing_size_check")
	require.Contains(t, sql, "'8K'")
}
