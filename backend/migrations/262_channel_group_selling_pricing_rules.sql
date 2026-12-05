-- Per-group channel selling price rules.
-- Allows channel admins to set different selling prices (or a rate multiplier)
-- for specific groups, sitting between Group.ModelPricing and the global
-- Channel.ModelPricing in the resolver priority chain.

CREATE TABLE IF NOT EXISTS channel_group_selling_pricing_rules (
    id BIGSERIAL PRIMARY KEY,
    channel_id BIGINT NOT NULL REFERENCES channels(id) ON DELETE CASCADE,
    name TEXT NOT NULL DEFAULT '',
    group_ids BIGINT[] NOT NULL DEFAULT '{}',
    sort_order INTEGER NOT NULL DEFAULT 0,
    -- NULL means use explicit pricing entries in channel_group_selling_model_pricing.
    -- Non-NULL means multiply every matched channel model-pricing price by this factor.
    rate_multiplier NUMERIC(10,6),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_cgs_pricing_rules_channel_id
    ON channel_group_selling_pricing_rules (channel_id);

COMMENT ON TABLE channel_group_selling_pricing_rules IS
    'Per-group selling price overrides within a channel; queried before the global channel model_pricing.';
COMMENT ON COLUMN channel_group_selling_pricing_rules.rate_multiplier IS
    'When set, every price in the matched channel model-pricing entry is multiplied by this factor instead of using explicit pricing rows.';

-- Explicit per-model pricing entries (used only when rate_multiplier IS NULL).
CREATE TABLE IF NOT EXISTS channel_group_selling_model_pricing (
    id BIGSERIAL PRIMARY KEY,
    rule_id BIGINT NOT NULL REFERENCES channel_group_selling_pricing_rules(id) ON DELETE CASCADE,
    platform TEXT NOT NULL DEFAULT '',
    models JSONB NOT NULL DEFAULT '[]',
    billing_mode TEXT NOT NULL DEFAULT 'token',
    input_price NUMERIC(20,12),
    output_price NUMERIC(20,12),
    cache_write_price NUMERIC(20,12),
    cache_write_1h_price NUMERIC(20,12),
    cache_write_12h_price NUMERIC(20,12),
    cache_read_price NUMERIC(20,12),
    reasoning_effort_multipliers JSONB,
    image_input_price NUMERIC(20,12),
    image_output_price NUMERIC(20,12),
    image_cache_read_price NUMERIC(20,12),
    audio_input_price NUMERIC(20,12),
    audio_output_price NUMERIC(20,12),
    per_request_price NUMERIC(20,12),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_cgs_model_pricing_rule_id
    ON channel_group_selling_model_pricing (rule_id);

COMMENT ON TABLE channel_group_selling_model_pricing IS
    'Per-model pricing entries for a group selling rule; mirrors channel_model_pricing structure.';
