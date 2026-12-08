-- Reconcile the subscription columns that legacy 003_subscription.sql adds, for
-- deployments where that file was recorded as applied but only partially ran.
--
-- Background: some long-lived deployments recorded 003_subscription.sql as
-- applied while only `groups.platform` actually landed. The migration runner
-- never re-runs an applied file, so those schemas stay incomplete and the
-- runtime fails with errors such as
-- "column groups.subscription_type does not exist" (scheduler snapshot) and
-- "column payment_orders.subscription_group_id does not exist" (order expiry).
--
-- Additive and idempotent: every statement is IF NOT EXISTS and DEFAULT-backed,
-- so existing rows keep their values and no data is rewritten.
-- The historical 003 file stays immutable.

ALTER TABLE groups ADD COLUMN IF NOT EXISTS subscription_type VARCHAR(20) NOT NULL DEFAULT 'standard';
ALTER TABLE groups ADD COLUMN IF NOT EXISTS daily_limit_usd DECIMAL(20, 8) DEFAULT NULL;
ALTER TABLE groups ADD COLUMN IF NOT EXISTS weekly_limit_usd DECIMAL(20, 8) DEFAULT NULL;
ALTER TABLE groups ADD COLUMN IF NOT EXISTS monthly_limit_usd DECIMAL(20, 8) DEFAULT NULL;
ALTER TABLE groups ADD COLUMN IF NOT EXISTS default_validity_days INT NOT NULL DEFAULT 30;

CREATE INDEX IF NOT EXISTS idx_groups_subscription_type ON groups(subscription_type);

-- subscription_plans.group_id / redeem_codes.group_id + validity_days /
-- user_subscriptions.group_id / payment_orders.subscription_* come from the same
-- partially applied file and are required by the runtime expiry + plan queries.
ALTER TABLE subscription_plans ADD COLUMN IF NOT EXISTS group_id BIGINT;
ALTER TABLE redeem_codes ADD COLUMN IF NOT EXISTS group_id BIGINT;
ALTER TABLE redeem_codes ADD COLUMN IF NOT EXISTS validity_days INT NOT NULL DEFAULT 0;
ALTER TABLE user_subscriptions ADD COLUMN IF NOT EXISTS group_id BIGINT;
ALTER TABLE payment_orders ADD COLUMN IF NOT EXISTS subscription_group_id BIGINT;
ALTER TABLE payment_orders ADD COLUMN IF NOT EXISTS subscription_days INT;

CREATE INDEX IF NOT EXISTS idx_subscription_plans_group_id ON subscription_plans(group_id);
CREATE INDEX IF NOT EXISTS idx_redeem_codes_group_id ON redeem_codes(group_id);
CREATE INDEX IF NOT EXISTS idx_user_subscriptions_group_id ON user_subscriptions(group_id);
CREATE INDEX IF NOT EXISTS idx_payment_orders_subscription_group_id ON payment_orders(subscription_group_id);
