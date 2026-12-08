import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import MembershipProgress from '../MembershipProgress.vue'
import type { MembershipInfo, MembershipTier } from '@/api/membership'

const apiGet = vi.hoisted(() => vi.fn())

vi.mock('@/api/client', () => ({
  apiClient: {
    get: apiGet
  }
}))

const MY_INFO_URL = '/user/membership/my-info'
const TIERS_URL = '/user/membership/tiers'

function tier(id: number, tierKey: string, threshold: number, multiplier: number, sortOrder: number): MembershipTier {
  return {
    id,
    name: tierKey.charAt(0).toUpperCase() + tierKey.slice(1),
    tier_key: tierKey,
    threshold_cny: threshold,
    recharge_multiplier: multiplier,
    icon: '',
    color: '',
    sort_order: sortOrder,
    enabled: true,
    description: ''
  }
}

const tiersFixture: MembershipTier[] = [
  tier(1, 'normal', 0, 1, 0),
  tier(2, 'silver', 500, 1.02, 10),
  tier(3, 'gold', 1000, 1.03, 20),
  tier(4, 'vip', 1000, 1, 30),
  tier(5, 'exclusive', 5000, 1, 40),
  tier(6, 'platinum', 5000, 1.04, 50),
  tier(7, 'diamond', 10000, 1.05, 60)
]

function activeInfo(overrides: Partial<MembershipInfo> = {}): MembershipInfo {
  return {
    total_recharged: 800,
    membership_tier_id: 2,
    membership_tier_name: 'Silver',
    membership_tier_manual: false,
    membership_exempt: false,
    membership_enabled: true,
    current_tier: tiersFixture[1],
    next_tier: tiersFixture[2],
    progress_percent: 60,
    amount_to_next_tier: 200,
    ...overrides
  }
}

function disabledInfo(overrides: Partial<MembershipInfo> = {}): MembershipInfo {
  return {
    total_recharged: 800,
    membership_tier_id: null,
    membership_tier_name: '',
    membership_tier_manual: false,
    membership_exempt: true,
    membership_enabled: false,
    current_tier: null,
    next_tier: null,
    progress_percent: 0,
    amount_to_next_tier: 0,
    ...overrides
  }
}

type Responder = () => Promise<unknown>

function routeRequests(handlers: { info: Responder; tiers: Responder }) {
  apiGet.mockImplementation((url: string) => {
    if (url === MY_INFO_URL) return handlers.info()
    if (url === TIERS_URL) return handlers.tiers()
    return Promise.reject(new Error(`unexpected url: ${url}`))
  })
}

function ok<T>(data: T): Responder {
  return () => Promise.resolve({ data })
}

function fail(message = 'Request failed with status code 404'): Responder {
  return () => Promise.reject(new Error(message))
}

async function mountComponent() {
  const wrapper = mount(MembershipProgress)
  await flushPromises()
  return wrapper
}

function callsTo(url: string) {
  return apiGet.mock.calls.filter(([calledUrl]) => calledUrl === url).length
}

describe('MembershipProgress', () => {
  it('renders updated shared membership information without fetching a second copy', async () => {
    routeRequests({ info: ok(activeInfo()), tiers: ok(tiersFixture) })
    const wrapper = mount(MembershipProgress, { props: { managed: true, membershipInfo: activeInfo() } })
    await flushPromises()
    expect(callsTo(MY_INFO_URL)).toBe(0)
    expect(wrapper.text()).toContain('充值 100 到账 102')
    await wrapper.setProps({ membershipInfo: activeInfo({ total_recharged: 1200, current_tier: tiersFixture[2] }) })
    expect(wrapper.get('[data-test="membership-current-tier"]').text()).toBe('黄金会员')
    expect(wrapper.text()).toContain('累计充值 ¥1,200')
    expect(wrapper.text()).toContain('充值 100 到账 103')
  })
  beforeEach(() => {
    apiGet.mockReset()
    vi.spyOn(console, 'error').mockImplementation(() => {})
  })

  afterEach(() => {
    vi.restoreAllMocks()
  })

  it('requests membership info and tiers from the /user/membership endpoints', async () => {
    routeRequests({ info: ok(activeInfo()), tiers: ok(tiersFixture) })

    await mountComponent()

    expect(apiGet).toHaveBeenCalledWith(MY_INFO_URL)
    expect(apiGet).toHaveBeenCalledWith(TIERS_URL)
    expect(apiGet).not.toHaveBeenCalledWith('/membership/my-info')
    expect(apiGet).not.toHaveBeenCalledWith('/membership/tiers')
  })

  it('shows a loading spinner until the requests settle', async () => {
    routeRequests({ info: ok(activeInfo()), tiers: ok(tiersFixture) })

    const wrapper = mount(MembershipProgress)
    expect(wrapper.find('[data-test="membership-loading"]').exists()).toBe(true)

    await flushPromises()
    expect(wrapper.find('[data-test="membership-loading"]').exists()).toBe(false)
  })

  it('renders the current tier, progress and remaining amount in the active state', async () => {
    routeRequests({ info: ok(activeInfo()), tiers: ok(tiersFixture) })

    const wrapper = await mountComponent()

    expect(wrapper.find('[data-test="membership-active"]').exists()).toBe(true)
    expect(wrapper.get('[data-test="membership-current-tier"]').text()).toBe('白银会员')
    expect(wrapper.get('[data-test="membership-progress-percent"]').text()).toBe('60.0%')
    expect(wrapper.text()).toContain('还差 ¥200 升级')
    expect(wrapper.text()).toContain('累计充值 ¥800')

    const bar = wrapper.get('[data-test="membership-progress-bar"]')
    expect((bar.element.firstElementChild as HTMLElement).style.width).toBe('60%')

    // 全部已启用等级都展示（不再截断为 6 个），当前等级高亮
    const cards = wrapper.findAll('[data-test="membership-tier-card"]')
    expect(cards).toHaveLength(tiersFixture.length)
    const currentCards = cards.filter((card) => card.text().includes('当前'))
    expect(currentCards).toHaveLength(1)
    expect(currentCards[0].text()).toContain('白银会员')

    expect(wrapper.find('[data-test="membership-error"]').exists()).toBe(false)
    expect(wrapper.find('[data-test="membership-disabled"]').exists()).toBe(false)
  })

  it('renders the disabled card without tiers or progress when membership is turned off', async () => {
    routeRequests({ info: ok(disabledInfo()), tiers: ok(tiersFixture) })

    const wrapper = await mountComponent()

    const card = wrapper.get('[data-test="membership-disabled"]')
    expect(card.text()).toContain('会员权限未开启')
    expect(card.text()).toContain(
      '当前账户未开启会员服务，充值不享受会员加赠，会员等级不随累计充值升级。如有疑问请联系管理员。'
    )
    expect(wrapper.get('[data-test="membership-total-recharged"]').text()).toBe('¥800')

    expect(wrapper.find('[data-test="membership-progress-bar"]').exists()).toBe(false)
    expect(wrapper.find('[data-test="membership-active"]').exists()).toBe(false)
    expect(wrapper.find('[data-test="membership-tier-list"]').exists()).toBe(false)
    expect(wrapper.text()).not.toContain('升级进度')
  })

  it('falls back to membership_exempt when membership_enabled is missing (legacy backend)', async () => {
    const legacy = disabledInfo()
    delete legacy.membership_enabled
    routeRequests({ info: ok(legacy), tiers: ok(tiersFixture) })

    const wrapper = await mountComponent()

    expect(wrapper.text()).toContain('会员权限未开启')
    expect(wrapper.find('[data-test="membership-progress-bar"]').exists()).toBe(false)
  })

  it('treats a missing membership_enabled with membership_exempt=false as active', async () => {
    const legacy = activeInfo()
    delete legacy.membership_enabled
    routeRequests({ info: ok(legacy), tiers: ok(tiersFixture) })

    const wrapper = await mountComponent()

    expect(wrapper.find('[data-test="membership-active"]').exists()).toBe(true)
    expect(wrapper.text()).not.toContain('会员权限未开启')
  })

  it('shows an error state with a retry button and recovers after retrying', async () => {
    routeRequests({ info: fail(), tiers: ok(tiersFixture) })

    const wrapper = await mountComponent()

    const errorState = wrapper.get('[data-test="membership-error"]')
    expect(errorState.text()).toContain('会员信息加载失败')
    const retry = wrapper.get('[data-test="membership-retry"]')
    expect(retry.text()).toContain('重试')
    expect(wrapper.find('[data-test="membership-active"]').exists()).toBe(false)
    expect(callsTo(MY_INFO_URL)).toBe(1)

    routeRequests({ info: ok(activeInfo()), tiers: ok(tiersFixture) })
    await retry.trigger('click')
    await flushPromises()

    expect(callsTo(MY_INFO_URL)).toBe(2)
    expect(wrapper.find('[data-test="membership-error"]').exists()).toBe(false)
    expect(wrapper.find('[data-test="membership-active"]').exists()).toBe(true)
    expect(wrapper.get('[data-test="membership-current-tier"]').text()).toBe('白银会员')
    expect(wrapper.text()).toContain('还差 ¥200 升级')
  })

  it('still renders tier and progress when only the tiers request fails', async () => {
    routeRequests({ info: ok(activeInfo()), tiers: fail('tiers unavailable') })

    const wrapper = await mountComponent()

    expect(wrapper.find('[data-test="membership-error"]').exists()).toBe(false)
    expect(wrapper.find('[data-test="membership-active"]').exists()).toBe(true)
    expect(wrapper.get('[data-test="membership-current-tier"]').text()).toBe('白银会员')
    expect(wrapper.get('[data-test="membership-progress-percent"]').text()).toBe('60.0%')
    expect(wrapper.text()).toContain('还差 ¥200 升级')
    expect(wrapper.find('[data-test="membership-tier-list"]').exists()).toBe(false)
  })
})
