CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_usage_logs_timed_open_campaign_created
    ON usage_logs (timed_open_campaign_id, created_at DESC)
    INCLUDE (user_id, actual_cost, total_cost, input_tokens, output_tokens)
    WHERE timed_open_campaign_id IS NOT NULL;
