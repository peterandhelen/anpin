/**
 * User Membership API endpoints
 * Membership tier info and recharge progress for the current user
 */

import { apiClient } from './client'

export interface MembershipTier {
  id: number
  name: string
  tier_key: string
  threshold_cny: number
  recharge_multiplier: number
  icon?: string
  color?: string
  sort_order?: number
  enabled?: boolean
  description?: string
}

export interface MembershipInfo {
  total_recharged: number
  membership_tier_id?: number | null
  membership_tier_name?: string
  membership_tier_manual?: boolean
  membership_exempt?: boolean
  /** Whether membership benefits are enabled for this user. Older backends omit it. */
  membership_enabled?: boolean
  current_tier?: MembershipTier | null
  next_tier?: MembershipTier | null
  progress_percent?: number
  amount_to_next_tier?: number
}

/** Membership replaces the global recharge multiplier; it never stacks with it. */
export function resolveMembershipRechargeMultiplier(info: MembershipInfo | null, fallback: number): number {
  const globalMultiplier = Number.isFinite(fallback) && fallback > 0 ? fallback : 1
  if (!info || info.membership_enabled === false || info.membership_exempt === true || info.current_tier?.enabled === false) return globalMultiplier
  const multiplier = info.current_tier?.recharge_multiplier
  return typeof multiplier === 'number' && Number.isFinite(multiplier) && multiplier > 0
    ? multiplier
    : globalMultiplier
}

/** Get current user's membership tier and upgrade progress */
export async function getMyMembershipInfo(): Promise<MembershipInfo> {
  const { data } = await apiClient.get<MembershipInfo>('/user/membership/my-info')
  return data
}

/** List enabled membership tiers */
export async function listMembershipTiers(): Promise<MembershipTier[]> {
  const { data } = await apiClient.get<MembershipTier[]>('/user/membership/tiers')
  return Array.isArray(data) ? data : []
}

export const membershipAPI = {
  getMyMembershipInfo,
  listMembershipTiers
}

export default membershipAPI
