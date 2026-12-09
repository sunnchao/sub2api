-- Pre-group-selling cost snapshot for usage logs.
-- total_cost / *_cost keep the customer-facing (group selling) amounts, while
-- base_total_cost / base_cost_breakdown keep the base-price amounts used for
-- cost-detail display and account billing statistics.

ALTER TABLE usage_logs
    ADD COLUMN IF NOT EXISTS base_total_cost NUMERIC(20,10),
    ADD COLUMN IF NOT EXISTS base_cost_breakdown JSONB,
    ADD COLUMN IF NOT EXISTS group_selling_applied BOOLEAN NOT NULL DEFAULT FALSE;

COMMENT ON COLUMN usage_logs.base_total_cost IS
    'Total cost computed from base pricing before group selling rules; NULL for historical rows or rows without group selling.';
COMMENT ON COLUMN usage_logs.base_cost_breakdown IS
    'Cost component breakdown computed from base pricing; NULL for historical rows.';
COMMENT ON COLUMN usage_logs.group_selling_applied IS
    'Whether group selling pricing changed total_cost for this row.';
