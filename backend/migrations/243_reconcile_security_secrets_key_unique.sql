-- Restore the uniqueness contract required by bootstrap ON CONFLICT (key).
-- Fail closed when duplicate keys exist; never delete or rewrite secret rows.
DO $$
BEGIN
    IF EXISTS (
        SELECT 1
        FROM security_secrets
        GROUP BY key
        HAVING COUNT(*) > 1
    ) THEN
        RAISE EXCEPTION 'security_secrets contains duplicate keys; refusing automatic reconciliation';
    END IF;
END $$;

CREATE UNIQUE INDEX IF NOT EXISTS idx_security_secrets_key_unique
    ON security_secrets (key);