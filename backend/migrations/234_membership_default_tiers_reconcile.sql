-- Seed only missing automatic membership tiers observed in the current live read-only snapshot.
-- Idempotent and non-destructive: existing tier rows and multipliers are never overwritten.
-- This is a new follow-up migration; 231/232 remain immutable.

INSERT INTO membership_tiers
    (name, tier_key, threshold_cny, recharge_multiplier, icon, color, sort_order, enabled, description)
VALUES
    ('Normal', 'normal', 0, 1.0000, 'user', '#6B7280', 0, TRUE, 'Default membership tier'),
    ('Silver', 'silver', 500, 1.0200, 'shield', '#C0C0C0', 10, TRUE, 'Total recharge reaches CNY 10'),
    ('Gold', 'gold', 1000, 1.0300, 'star', '#FFD700', 20, TRUE, 'Total recharge reaches CNY 100'),
    ('VIP', 'vip', 1000, 1.0000, '', '#3B82F6', 30, TRUE, '累计充值达到门槛自动升级'),
    ('Exclusive', 'exclusive', 5000, 1.0000, '', '#F59E0B', 40, TRUE, '专属会员等级'),
    ('Platinum', 'platinum', 5000, 1.0400, 'gem', '#E5E4E2', 50, TRUE, 'Total recharge reaches CNY 500'),
    ('Diamond', 'diamond', 10000, 1.0500, 'diamond', '#B9F2FF', 60, TRUE, 'Total recharge reaches CNY 1000')
ON CONFLICT (tier_key) DO NOTHING;
