-- Per-context-interval multimodal token pricing.
-- These fields mirror the flat channel_model_pricing multimodal columns so
-- image/audio rates can vary by context tier.

ALTER TABLE channel_pricing_intervals
    ADD COLUMN IF NOT EXISTS image_input_price NUMERIC(20,12),
    ADD COLUMN IF NOT EXISTS image_output_price NUMERIC(20,12),
    ADD COLUMN IF NOT EXISTS image_cache_read_price NUMERIC(20,12),
    ADD COLUMN IF NOT EXISTS audio_input_price NUMERIC(20,12),
    ADD COLUMN IF NOT EXISTS audio_output_price NUMERIC(20,12);

COMMENT ON COLUMN channel_pricing_intervals.image_input_price IS
    'Interval-specific per-token image input price (USD); NULL falls back to the channel/catalog rate';
COMMENT ON COLUMN channel_pricing_intervals.image_output_price IS
    'Interval-specific per-token image output price (USD); NULL falls back to the channel/catalog rate';
COMMENT ON COLUMN channel_pricing_intervals.image_cache_read_price IS
    'Interval-specific per-token image cache read price (USD); NULL falls back to the channel/catalog rate';
COMMENT ON COLUMN channel_pricing_intervals.audio_input_price IS
    'Interval-specific per-token audio input price (USD); NULL falls back to the channel/catalog rate';
COMMENT ON COLUMN channel_pricing_intervals.audio_output_price IS
    'Interval-specific per-token audio output price (USD); NULL falls back to the channel/catalog rate';

ALTER TABLE channel_account_stats_pricing_intervals
    ADD COLUMN IF NOT EXISTS image_input_price NUMERIC(20,12),
    ADD COLUMN IF NOT EXISTS image_output_price NUMERIC(20,12),
    ADD COLUMN IF NOT EXISTS image_cache_read_price NUMERIC(20,12),
    ADD COLUMN IF NOT EXISTS audio_input_price NUMERIC(20,12),
    ADD COLUMN IF NOT EXISTS audio_output_price NUMERIC(20,12);

COMMENT ON COLUMN channel_account_stats_pricing_intervals.image_input_price IS
    'Account stats interval-specific per-token image input price (USD)';
COMMENT ON COLUMN channel_account_stats_pricing_intervals.image_output_price IS
    'Account stats interval-specific per-token image output price (USD)';
COMMENT ON COLUMN channel_account_stats_pricing_intervals.image_cache_read_price IS
    'Account stats interval-specific per-token image cache read price (USD)';
COMMENT ON COLUMN channel_account_stats_pricing_intervals.audio_input_price IS
    'Account stats interval-specific per-token audio input price (USD)';
COMMENT ON COLUMN channel_account_stats_pricing_intervals.audio_output_price IS
    'Account stats interval-specific per-token audio output price (USD)';
