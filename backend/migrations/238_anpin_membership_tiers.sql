-- Additive membership schema for the v0.2.4 membership/payment package.
-- Existing official migrations are intentionally left unchanged.
ALTER TABLE users ADD COLUMN IF NOT EXISTS membership_tier_id BIGINT;
ALTER TABLE users ADD COLUMN IF NOT EXISTS membership_tier_name VARCHAR(100) NOT NULL DEFAULT '';
ALTER TABLE users ADD COLUMN IF NOT EXISTS membership_tier_manual BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE users ADD COLUMN IF NOT EXISTS membership_exempt BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE users ADD COLUMN IF NOT EXISTS total_recharged DECIMAL(20,8) NOT NULL DEFAULT 0;

CREATE TABLE IF NOT EXISTS membership_tiers (
    id BIGSERIAL PRIMARY KEY,
    tier_key VARCHAR(64) NOT NULL UNIQUE,
    name VARCHAR(100) NOT NULL,
    threshold_cny DECIMAL(20,8) NOT NULL DEFAULT 0,
    recharge_multiplier DECIMAL(10,4) NOT NULL DEFAULT 1,
    enabled BOOLEAN NOT NULL DEFAULT TRUE,
    sort_order INT NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT membership_tiers_threshold_nonnegative CHECK (threshold_cny >= 0),
    CONSTRAINT membership_tiers_multiplier_positive CHECK (recharge_multiplier > 0)
);

CREATE INDEX IF NOT EXISTS idx_membership_tiers_enabled_sort
    ON membership_tiers (enabled, sort_order, threshold_cny);
CREATE INDEX IF NOT EXISTS idx_users_membership_tier_id
    ON users (membership_tier_id);
CREATE INDEX IF NOT EXISTS idx_users_total_recharged
    ON users (total_recharged);
