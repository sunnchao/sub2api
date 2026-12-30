-- Keep the API key list index-only for both new and historical usage.
CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_usage_logs_api_key_created_benefit
    ON usage_logs (api_key_id, created_at)
    INCLUDE (benefit_tokens, benefit_saved_usd)
    WHERE benefit_tokens > 0;
