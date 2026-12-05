-- Per-model rate multiplier for explicit group selling price entries.
-- Applied on top of the card price (or the official/base catalog price when
-- the token card only sets a multiplier) and before the group rate multiplier.

ALTER TABLE channel_group_selling_model_pricing
    ADD COLUMN IF NOT EXISTS rate_multiplier NUMERIC(12,6);

DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM pg_constraint
        WHERE conname = 'channel_group_selling_model_pricing_rate_multiplier_positive'
          AND conrelid = 'channel_group_selling_model_pricing'::regclass
    ) THEN
        ALTER TABLE channel_group_selling_model_pricing
            ADD CONSTRAINT channel_group_selling_model_pricing_rate_multiplier_positive
            CHECK (rate_multiplier IS NULL OR rate_multiplier > 0);
    END IF;
END $$;

COMMENT ON COLUMN channel_group_selling_model_pricing.rate_multiplier IS
    'Optional per-model selling multiplier applied to this price card before the group rate multiplier.';
