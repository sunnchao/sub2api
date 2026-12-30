-- Store benefit settlement details beside usage logs so every paginated query,
-- detail endpoint and export reports the same transaction snapshot.
ALTER TABLE usage_logs ADD COLUMN IF NOT EXISTS benefit_tokens bigint NOT NULL DEFAULT 0;
ALTER TABLE usage_logs ADD COLUMN IF NOT EXISTS benefit_original_usd numeric(24,12) NOT NULL DEFAULT 0;
ALTER TABLE usage_logs ADD COLUMN IF NOT EXISTS benefit_saved_usd numeric(24,12) NOT NULL DEFAULT 0;
ALTER TABLE usage_logs ADD COLUMN IF NOT EXISTS benefit_funding_source text;

-- source is the fallback authorized at admission. Only the persisted billing
-- command says whether it was actually used. Project the same settlement for
-- backfill, new usage snapshots and the independent (longer-lived) ledger.
CREATE OR REPLACE VIEW token_benefit_usage AS
SELECT request_id, api_key_id, user_id, group_id, platform, model, state,
       reserved, consumed, source, original_usd, saved_usd, created_at,
       command->>'InputTokens' AS input, command->>'OutputTokens' AS output,
       command->>'CacheReadTokens' AS cache_read, command->>'CacheCreationTokens' AS cache_write,
       CASE WHEN state = 'settled' AND consumed > 0
                 AND jsonb_typeof(command->'BalanceCost') = 'number'
                 AND jsonb_typeof(command->'SubscriptionCost') = 'number' THEN
           CASE
               WHEN command->'BalanceCost' > '0'::jsonb AND command->'SubscriptionCost' = '0'::jsonb THEN 'balance'
               WHEN command->'SubscriptionCost' > '0'::jsonb AND command->'BalanceCost' = '0'::jsonb THEN 'subscription'
               WHEN command->'BalanceCost' = '0'::jsonb AND command->'SubscriptionCost' = '0'::jsonb THEN 'benefit'
           END
       END AS benefit_funding_source
FROM token_reservations;

UPDATE usage_logs ul
SET benefit_tokens = r.consumed,
    benefit_original_usd = r.original_usd,
    benefit_saved_usd = r.saved_usd,
    benefit_funding_source = r.benefit_funding_source
FROM token_benefit_usage r
WHERE r.request_id = ul.request_id AND r.user_id = ul.user_id AND r.api_key_id = ul.api_key_id
  AND ul.benefit_settled AND ul.benefit_tokens = 0
  AND r.state = 'settled' AND r.consumed > 0;
