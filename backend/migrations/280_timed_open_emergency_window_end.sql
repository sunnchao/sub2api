-- Preserve the planned interval when an administrator closes it early. A
-- repeated publish can then distinguish a deliberate close from stale rules.
ALTER TABLE marketing_timed_open_windows
    ADD COLUMN IF NOT EXISTS scheduled_ends_at timestamptz;
