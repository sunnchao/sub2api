CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_usage_logs_benefit_source_created
    ON usage_logs (benefit_funding_source, created_at DESC, id DESC)
    WHERE benefit_tokens > 0;
