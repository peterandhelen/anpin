-- Add display metadata columns used by membership tier handlers.
-- Keep 231 immutable for databases that already applied it.

ALTER TABLE membership_tiers ADD COLUMN IF NOT EXISTS icon VARCHAR(100) NOT NULL DEFAULT '';
ALTER TABLE membership_tiers ADD COLUMN IF NOT EXISTS color VARCHAR(50) NOT NULL DEFAULT '#6B7280';
ALTER TABLE membership_tiers ADD COLUMN IF NOT EXISTS description TEXT NOT NULL DEFAULT '';
