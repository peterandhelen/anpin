-- Idempotent default automatic membership tiers for fresh installs.
-- Existing rows are never overwritten; 239/240 remain immutable.
-- This is intentionally separate from the recovered 231-234 live-history chain.
INSERT INTO membership_tiers
    (name, tier_key, threshold_cny, recharge_multiplier, icon, color, sort_order, enabled, description)
VALUES
    ('Normal', 'normal', 0, 1.0000, 'user', '#6B7280', 0, TRUE, 'Default membership tier'),
    ('Silver', 'silver', 500, 1.0200, 'shield', '#C0C0C0', 10, TRUE, 'Cumulative recharge reaches CNY 500'),
    ('Gold', 'gold', 1000, 1.0300, 'star', '#FFD700', 20, TRUE, 'Cumulative recharge reaches CNY 1000'),
    ('VIP', 'vip', 1000, 1.0000, '', '#3B82F6', 30, TRUE, '累计充值达到门槛自动升级'),
    ('Exclusive', 'exclusive', 5000, 1.0000, '', '#F59E0B', 40, TRUE, '专属会员等级'),
    ('Platinum', 'platinum', 5000, 1.0400, 'gem', '#E5E4E2', 50, TRUE, 'Cumulative recharge reaches CNY 5000'),
    ('Diamond', 'diamond', 10000, 1.0500, 'diamond', '#B9F2FF', 60, TRUE, 'Cumulative recharge reaches CNY 10000')
ON CONFLICT (tier_key) DO NOTHING;
