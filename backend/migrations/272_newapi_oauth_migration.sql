-- Login identity is independent of the revocable balance grant.
CREATE TABLE IF NOT EXISTS new_api_migration_grants (
    identity_id BIGINT PRIMARY KEY REFERENCES auth_identities(id) ON DELETE CASCADE,
    user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    client_id TEXT NOT NULL,
    config_version TEXT NOT NULL,
    grant_ciphertext TEXT NOT NULL,
    expires_at TIMESTAMPTZ NOT NULL
);

ALTER TABLE new_api_migration_records ADD COLUMN IF NOT EXISTS transaction_id TEXT;
ALTER TABLE new_api_migration_records ADD COLUMN IF NOT EXISTS client_id TEXT;
ALTER TABLE new_api_migration_records ADD COLUMN IF NOT EXISTS config_version TEXT;
ALTER TABLE new_api_migration_records ADD COLUMN IF NOT EXISTS transfer_request JSONB;
ALTER TABLE new_api_migration_records ADD COLUMN IF NOT EXISTS upstream_receipt JSONB;
CREATE UNIQUE INDEX IF NOT EXISTS uidx_new_api_migration_transaction
    ON new_api_migration_records (transaction_id) WHERE transaction_id IS NOT NULL;

-- The original full-balance API stays one-shot. OAuth supports repeated partial
-- transfers. Either path must finish its pending debit before the next one.
CREATE UNIQUE INDEX IF NOT EXISTS uidx_new_api_migration_unsettled
    ON new_api_migration_records (site_url, new_api_user_id)
    WHERE direction = 'from_new_api' AND status IN ('pending', 'needs_manual_review');
CREATE UNIQUE INDEX IF NOT EXISTS uidx_new_api_migration_legacy_once
    ON new_api_migration_records (site_url, new_api_user_id)
    WHERE transaction_id IS NULL AND direction = 'from_new_api'
      AND status IN ('pending', 'completed', 'needs_manual_review');
DROP INDEX IF EXISTS uidx_new_api_migration_from_once;
