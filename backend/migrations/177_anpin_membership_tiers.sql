-- anpin.ai clean-membership compatibility fields and recharge tiers.
-- Keep this migration idempotent so it can run safely on both fresh sidecars
-- and existing deployments that already have parts of the historical schema.

ALTER TABLE users ADD COLUMN IF NOT EXISTS membership_tier_id BIGINT;
ALTER TABLE users ADD COLUMN IF NOT EXISTS membership_tier_name VARCHAR(100) NOT NULL DEFAULT '';
ALTER TABLE users ADD COLUMN IF NOT EXISTS membership_tier_manual BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE users ADD COLUMN IF NOT EXISTS membership_exempt BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE users ADD COLUMN IF NOT EXISTS total_recharged DECIMAL(20,8) NOT NULL DEFAULT 0;

CREATE TABLE IF NOT EXISTS membership_tiers (
    id BIGSERIAL PRIMARY KEY,
    tier_key VARCHAR(64) NOT NULL UNIQUE,
    name VARCHAR(100) NOT NULL,
    display_name VARCHAR(100) NOT NULL,
    threshold_cny DECIMAL(20,8) NOT NULL DEFAULT 0,
    recharge_multiplier DECIMAL(10,4) NOT NULL DEFAULT 1,
    benefits JSONB NOT NULL DEFAULT '{}'::jsonb,
    enabled BOOLEAN NOT NULL DEFAULT TRUE,
    sort_order INT NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_membership_tiers_enabled_sort ON membership_tiers (enabled, sort_order);
CREATE INDEX IF NOT EXISTS idx_users_membership_tier_id ON users (membership_tier_id);
CREATE INDEX IF NOT EXISTS idx_users_total_recharged ON users (total_recharged);
