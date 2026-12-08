-- Add membership tier UI fields expected by membership_handler.go.
-- Kept as an additive/idempotent migration so existing 0.1.155/0.1.156 data is preserved.
ALTER TABLE membership_tiers ADD COLUMN IF NOT EXISTS icon VARCHAR(64) NOT NULL DEFAULT '';
ALTER TABLE membership_tiers ADD COLUMN IF NOT EXISTS color VARCHAR(32) NOT NULL DEFAULT '#6B7280';
ALTER TABLE membership_tiers ADD COLUMN IF NOT EXISTS description TEXT NOT NULL DEFAULT '';

UPDATE membership_tiers
SET
  icon = COALESCE(NULLIF(icon, ''), CASE tier_key
    WHEN 'normal' THEN 'userCircle'
    WHEN 'silver' THEN 'shield'
    WHEN 'gold' THEN 'sparkles'
    WHEN 'platinum' THEN 'badge'
    WHEN 'diamond' THEN 'fire'
    ELSE ''
  END),
  color = COALESCE(NULLIF(color, ''), CASE tier_key
    WHEN 'normal' THEN '#6B7280'
    WHEN 'silver' THEN '#94A3B8'
    WHEN 'gold' THEN '#F59E0B'
    WHEN 'platinum' THEN '#3B82F6'
    WHEN 'diamond' THEN '#8B5CF6'
    ELSE '#6B7280'
  END),
  description = COALESCE(description, '')
WHERE true;
