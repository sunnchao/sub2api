-- Extend marketing_campaigns to support multiple campaign types (Phase 2: group_timed_open)
-- while preserving all existing recharge_token_benefit campaigns and constraints.
ALTER TABLE marketing_campaigns
    ADD COLUMN IF NOT EXISTS campaign_type text NOT NULL DEFAULT 'recharge_token_benefit';
ALTER TABLE marketing_campaigns
    ADD COLUMN IF NOT EXISTS created_at timestamptz NOT NULL DEFAULT now();
ALTER TABLE marketing_campaigns
    ADD COLUMN IF NOT EXISTS updated_at timestamptz NOT NULL DEFAULT now();

DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM pg_constraint WHERE conname = 'marketing_campaigns_type_check'
    ) THEN
        ALTER TABLE marketing_campaigns
            ADD CONSTRAINT marketing_campaigns_type_check
            CHECK (campaign_type IN ('recharge_token_benefit', 'group_timed_open'));
    END IF;
END $$;

CREATE INDEX IF NOT EXISTS idx_marketing_campaigns_type_status
    ON marketing_campaigns (campaign_type, status, id DESC);

-- Daily materialized schedule per campaign and campaign-local date.
CREATE TABLE IF NOT EXISTS marketing_timed_open_schedules (
    id            bigserial PRIMARY KEY,
    campaign_id   bigint NOT NULL REFERENCES marketing_campaigns(id),
    schedule_date date NOT NULL,
    timezone      text NOT NULL DEFAULT 'Asia/Shanghai',
    source        text NOT NULL CHECK (source IN ('manual', 'weekday_rule', 'auto_random', 'override')),
    seed          bigint,
    is_closed     boolean NOT NULL DEFAULT false,
    locked        boolean NOT NULL DEFAULT false,
    generated_at  timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now(),
    UNIQUE (campaign_id, schedule_date)
);

-- Materialized UTC open windows; runtime hot path compares UTC timestamps without timezone parsing.
CREATE TABLE IF NOT EXISTS marketing_timed_open_windows (
    id          bigserial PRIMARY KEY,
    schedule_id bigint NOT NULL REFERENCES marketing_timed_open_schedules(id) ON DELETE CASCADE,
    campaign_id bigint NOT NULL REFERENCES marketing_campaigns(id),
    group_id    bigint NOT NULL,
    starts_at   timestamptz NOT NULL,
    ends_at     timestamptz NOT NULL,
    status      text NOT NULL DEFAULT 'scheduled' CHECK (status IN ('scheduled', 'cancelled')),
    created_at  timestamptz NOT NULL DEFAULT now(),
    CHECK (ends_at > starts_at)
);

CREATE INDEX IF NOT EXISTS idx_timed_open_windows_group_time
    ON marketing_timed_open_windows (group_id, starts_at, ends_at)
    WHERE status = 'scheduled';

CREATE INDEX IF NOT EXISTS idx_timed_open_windows_campaign_time
    ON marketing_timed_open_windows (campaign_id, starts_at, ends_at);

-- Nullable attribution columns on usage_logs (populated only for requests admitted via timed-open grant).
ALTER TABLE usage_logs
    ADD COLUMN IF NOT EXISTS timed_open_campaign_id bigint;
ALTER TABLE usage_logs
    ADD COLUMN IF NOT EXISTS timed_open_window_id bigint;
