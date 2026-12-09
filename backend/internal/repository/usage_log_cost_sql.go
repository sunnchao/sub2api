package repository

import "fmt"

// baseTotalCostSQLExpr returns the base-price total cost for a usage log row.
// Rows that applied group selling must never fall back to total_cost: if the
// base snapshot is missing the amount is unknown and must be treated as 0.
func baseTotalCostSQLExpr(prefix string) string {
	return fmt.Sprintf(
		"(CASE WHEN %sgroup_selling_applied THEN COALESCE(%sbase_total_cost, 0) ELSE COALESCE(%sbase_total_cost, %stotal_cost, 0) END)",
		prefix, prefix, prefix, prefix,
	)
}

// accountStatsBaseCostSQLExpr returns the pre-multiplier cost used by account
// statistics. Historical rows without group selling keep the previous fallback.
func accountStatsBaseCostSQLExpr(prefix string) string {
	return fmt.Sprintf(
		"(CASE WHEN %sgroup_selling_applied THEN COALESCE(%saccount_stats_cost, %sbase_total_cost, 0) ELSE COALESCE(%saccount_stats_cost, %sbase_total_cost, %stotal_cost, 0) END)",
		prefix, prefix, prefix, prefix, prefix, prefix,
	)
}

// accountCostSQLExpr returns the account-billed cost including the account
// rate multiplier.
func accountCostSQLExpr(prefix string) string {
	return fmt.Sprintf(
		"(%s * COALESCE(%saccount_rate_multiplier, 1))",
		accountStatsBaseCostSQLExpr(prefix), prefix,
	)
}
