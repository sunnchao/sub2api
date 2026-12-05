-- Preserve the complete channel pricing configuration on explicit group prices.

ALTER TABLE channel_group_selling_model_pricing
    ADD COLUMN IF NOT EXISTS fast_multiplier NUMERIC(12,6),
    ADD COLUMN IF NOT EXISTS flex_multiplier NUMERIC(12,6),
    ADD COLUMN IF NOT EXISTS ultrafast_multiplier NUMERIC(12,6),
    ADD COLUMN IF NOT EXISTS time_pricing JSONB;

DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM pg_constraint
        WHERE conname = 'channel_group_selling_model_pricing_fast_multiplier_positive'
          AND conrelid = 'channel_group_selling_model_pricing'::regclass
    ) THEN
        ALTER TABLE channel_group_selling_model_pricing
            ADD CONSTRAINT channel_group_selling_model_pricing_fast_multiplier_positive
            CHECK (fast_multiplier IS NULL OR fast_multiplier > 0);
    END IF;
    IF NOT EXISTS (
        SELECT 1 FROM pg_constraint
        WHERE conname = 'channel_group_selling_model_pricing_flex_multiplier_positive'
          AND conrelid = 'channel_group_selling_model_pricing'::regclass
    ) THEN
        ALTER TABLE channel_group_selling_model_pricing
            ADD CONSTRAINT channel_group_selling_model_pricing_flex_multiplier_positive
            CHECK (flex_multiplier IS NULL OR flex_multiplier > 0);
    END IF;
    IF NOT EXISTS (
        SELECT 1 FROM pg_constraint
        WHERE conname = 'channel_group_selling_model_pricing_ultrafast_multiplier_positive'
          AND conrelid = 'channel_group_selling_model_pricing'::regclass
    ) THEN
        ALTER TABLE channel_group_selling_model_pricing
            ADD CONSTRAINT channel_group_selling_model_pricing_ultrafast_multiplier_positive
            CHECK (ultrafast_multiplier IS NULL OR ultrafast_multiplier > 0);
    END IF;
END $$;

CREATE TABLE IF NOT EXISTS channel_group_selling_pricing_intervals (
    id BIGSERIAL PRIMARY KEY,
    pricing_id BIGINT NOT NULL REFERENCES channel_group_selling_model_pricing(id) ON DELETE CASCADE,
    min_tokens INT NOT NULL DEFAULT 0,
    max_tokens INT,
    tier_label VARCHAR(50),
    input_price NUMERIC(20,12),
    output_price NUMERIC(20,12),
    cache_write_price NUMERIC(20,12),
    cache_write_1h_price NUMERIC(20,12),
    cache_write_12h_price NUMERIC(20,12),
    cache_read_price NUMERIC(20,12),
    image_input_price NUMERIC(20,12),
    image_output_price NUMERIC(20,12),
    image_cache_read_price NUMERIC(20,12),
    audio_input_price NUMERIC(20,12),
    audio_output_price NUMERIC(20,12),
    input_multiplier NUMERIC(12,6),
    output_multiplier NUMERIC(12,6),
    cache_write_multiplier NUMERIC(12,6),
    cache_read_multiplier NUMERIC(12,6),
    per_request_price NUMERIC(20,12),
    sort_order INT NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_cgs_pricing_intervals_pricing_id
    ON channel_group_selling_pricing_intervals (pricing_id);
