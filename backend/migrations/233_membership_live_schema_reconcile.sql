-- Reconcile membership schema with the current live shape.
-- Additive and idempotent. Never removes or rewrites existing user/tier data.
-- This is a new follow-up migration; 231/232 remain immutable.

ALTER TABLE users ADD COLUMN IF NOT EXISTS total_recharged DECIMAL(20,8) NOT NULL DEFAULT 0;
ALTER TABLE users ADD COLUMN IF NOT EXISTS membership_tier_id BIGINT;
ALTER TABLE users ADD COLUMN IF NOT EXISTS membership_tier_name VARCHAR(100) NOT NULL DEFAULT '';
ALTER TABLE users ADD COLUMN IF NOT EXISTS membership_tier_manual BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE users ADD COLUMN IF NOT EXISTS membership_exempt BOOLEAN NOT NULL DEFAULT FALSE;

CREATE TABLE IF NOT EXISTS membership_tiers (
    id BIGSERIAL PRIMARY KEY,
    name VARCHAR(100) NOT NULL,
    tier_key VARCHAR(64) NOT NULL,
    threshold_cny DECIMAL(20,8) NOT NULL DEFAULT 0,
    recharge_multiplier DECIMAL(12,6) NOT NULL DEFAULT 1,
    icon VARCHAR(100) NOT NULL DEFAULT '',
    color VARCHAR(50) NOT NULL DEFAULT '#6B7280',
    sort_order INTEGER NOT NULL DEFAULT 0,
    enabled BOOLEAN NOT NULL DEFAULT TRUE,
    description TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_membership_tiers_tier_key ON membership_tiers (tier_key);
CREATE INDEX IF NOT EXISTS idx_membership_tiers_enabled ON membership_tiers (enabled);
CREATE INDEX IF NOT EXISTS idx_membership_tiers_enabled_sort ON membership_tiers (enabled, sort_order, threshold_cny);
CREATE INDEX IF NOT EXISTS idx_membership_tiers_enabled_threshold ON membership_tiers (enabled, threshold_cny DESC, sort_order DESC, id DESC);
CREATE INDEX IF NOT EXISTS idx_membership_tiers_sort_order ON membership_tiers (sort_order);
CREATE INDEX IF NOT EXISTS idx_membership_tiers_threshold_cny ON membership_tiers (threshold_cny);
CREATE INDEX IF NOT EXISTS idx_membership_tiers_tier_key_lookup ON membership_tiers (tier_key);
CREATE INDEX IF NOT EXISTS idx_users_membership_exempt ON users (membership_exempt);
CREATE INDEX IF NOT EXISTS idx_users_membership_tier_id ON users (membership_tier_id);
CREATE INDEX IF NOT EXISTS idx_users_membership_tier_manual ON users (membership_tier_manual);
CREATE INDEX IF NOT EXISTS idx_users_total_recharged ON users (total_recharged);
