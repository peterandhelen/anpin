-- Additive membership display fields. Kept separate from 238 so applied
-- migration checksums remain stable across upgrades.
ALTER TABLE membership_tiers ADD COLUMN IF NOT EXISTS icon VARCHAR(64) NOT NULL DEFAULT '';
ALTER TABLE membership_tiers ADD COLUMN IF NOT EXISTS color VARCHAR(32) NOT NULL DEFAULT '#6B7280';
ALTER TABLE membership_tiers ADD COLUMN IF NOT EXISTS description TEXT NOT NULL DEFAULT '';

UPDATE membership_tiers
SET
  icon = CASE WHEN icon = '' THEN CASE tier_key
    WHEN 'normal' THEN 'userCircle'
    WHEN 'silver' THEN 'shield'
    WHEN 'gold' THEN 'sparkles'
    WHEN 'platinum' THEN 'badge'
    WHEN 'diamond' THEN 'fire'
    ELSE '' END ELSE icon END,
  color = CASE WHEN color = '' OR color IS NULL OR (color = '#6B7280' AND lower(trim(tier_key)) <> 'normal') THEN CASE tier_key
    WHEN 'normal' THEN '#6B7280'
    WHEN 'silver' THEN '#94A3B8'
    WHEN 'gold' THEN '#F59E0B'
    WHEN 'platinum' THEN '#3B82F6'
    WHEN 'diamond' THEN '#8B5CF6'
    ELSE '#6B7280' END ELSE color END,
  description = COALESCE(description, '');
