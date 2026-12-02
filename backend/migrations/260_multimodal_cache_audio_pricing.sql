-- Multimodal token pricing: image cache read, audio input, and audio output.
-- Also ensures channel_account_stats_model_pricing carries image_input_price.

ALTER TABLE channel_model_pricing
    ADD COLUMN IF NOT EXISTS image_cache_read_price NUMERIC(20,12),
    ADD COLUMN IF NOT EXISTS audio_input_price NUMERIC(20,12),
    ADD COLUMN IF NOT EXISTS audio_output_price NUMERIC(20,12);

COMMENT ON COLUMN channel_model_pricing.image_cache_read_price IS
    'Per-token image cache read price (USD); NULL inherits catalog rate or falls back to cache_read_price';
COMMENT ON COLUMN channel_model_pricing.audio_input_price IS
    'Per-token audio input price (USD); NULL inherits catalog rate or falls back to input_price';
COMMENT ON COLUMN channel_model_pricing.audio_output_price IS
    'Per-token audio output price (USD); NULL inherits catalog rate or falls back to output_price';

ALTER TABLE channel_account_stats_model_pricing
    ADD COLUMN IF NOT EXISTS image_input_price NUMERIC(20,12),
    ADD COLUMN IF NOT EXISTS image_cache_read_price NUMERIC(20,12),
    ADD COLUMN IF NOT EXISTS audio_input_price NUMERIC(20,12),
    ADD COLUMN IF NOT EXISTS audio_output_price NUMERIC(20,12);

COMMENT ON COLUMN channel_account_stats_model_pricing.image_input_price IS
    'Account stats per-token image input price (USD); NULL falls back to input_price';
COMMENT ON COLUMN channel_account_stats_model_pricing.image_cache_read_price IS
    'Account stats per-token image cache read price (USD); NULL falls back to cache_read_price';
COMMENT ON COLUMN channel_account_stats_model_pricing.audio_input_price IS
    'Account stats per-token audio input price (USD); NULL falls back to input_price';
COMMENT ON COLUMN channel_account_stats_model_pricing.audio_output_price IS
    'Account stats per-token audio output price (USD); NULL falls back to output_price';

ALTER TABLE usage_logs
    ADD COLUMN IF NOT EXISTS image_cache_read_tokens INTEGER NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS image_cache_read_cost DECIMAL(20, 10) NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS audio_input_tokens INTEGER NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS audio_input_cost DECIMAL(20, 10) NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS audio_output_tokens INTEGER NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS audio_output_cost DECIMAL(20, 10) NOT NULL DEFAULT 0;
