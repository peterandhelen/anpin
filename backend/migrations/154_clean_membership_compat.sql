-- 154_clean_membership_compat.sql
-- Compatibility layer for anpin.ai clean-membership customization.
-- Idempotent: safe on databases that already have membership_tiers/users membership columns.

CREATE TABLE IF NOT EXISTS membership_tiers (
    id BIGSERIAL PRIMARY KEY,
    name VARCHAR(50) NOT NULL,
    tier_key VARCHAR(30) NOT NULL,
    threshold_cny NUMERIC(20,2) NOT NULL DEFAULT 0,
    recharge_multiplier NUMERIC(10,4) NOT NULL DEFAULT 1.0,
    icon VARCHAR(50) NOT NULL DEFAULT '',
    color VARCHAR(20) NOT NULL DEFAULT '#6B7280',
    sort_order INTEGER NOT NULL DEFAULT 0,
    enabled BOOLEAN NOT NULL DEFAULT TRUE,
    description TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE UNIQUE INDEX IF NOT EXISTS membership_tiers_tier_key_key ON membership_tiers (tier_key);
CREATE INDEX IF NOT EXISTS idx_membership_tiers_enabled_sort ON membership_tiers (enabled, sort_order, threshold_cny);

ALTER TABLE users ADD COLUMN IF NOT EXISTS membership_tier_id BIGINT;
ALTER TABLE users ADD COLUMN IF NOT EXISTS membership_tier_name VARCHAR(50) NOT NULL DEFAULT '';
ALTER TABLE users ADD COLUMN IF NOT EXISTS membership_tier_manual BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE users ADD COLUMN IF NOT EXISTS membership_exempt BOOLEAN NOT NULL DEFAULT FALSE;

CREATE INDEX IF NOT EXISTS idx_users_membership_tier_id ON users (membership_tier_id);
CREATE INDEX IF NOT EXISTS idx_users_membership_exempt ON users (membership_exempt);

INSERT INTO membership_tiers (name, tier_key, threshold_cny, recharge_multiplier, icon, color, sort_order, enabled, description)
VALUES
    ('普通会员', 'normal', 0, 1.0000, '', '#6B7280', 0, TRUE, '默认会员等级'),
    ('高级会员', 'vip', 1000, 1.0000, '', '#3B82F6', 10, TRUE, '累计充值达到门槛自动升级'),
    ('专属会员', 'exclusive', 5000, 1.0000, '', '#F59E0B', 20, TRUE, '专属会员等级')
ON CONFLICT (tier_key) DO NOTHING;

UPDATE users u
SET membership_tier_id = mt.id,
    membership_tier_name = mt.name
FROM membership_tiers mt
WHERE u.membership_tier_id IS NULL
  AND mt.tier_key = 'normal';
