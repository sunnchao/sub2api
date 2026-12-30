-- Ensure redeem_codes.created_at has a SQL-level DEFAULT NOW() on databases
-- originally initialized by Ent (which only sets a Go-side default).
ALTER TABLE redeem_codes
    ALTER COLUMN created_at SET DEFAULT NOW();
