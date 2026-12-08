<template>
  <section class="overflow-hidden rounded-2xl border border-gray-200 bg-white shadow-sm dark:border-dark-700 dark:bg-dark-900">
    <div v-if="loading" data-test="membership-loading" class="flex items-center justify-center py-14">
      <div class="h-7 w-7 animate-spin rounded-full border-2 border-gray-900 border-t-transparent dark:border-white dark:border-t-transparent"></div>
    </div>

    <div v-else-if="loadError || !info" data-test="membership-error" class="flex flex-col items-center justify-center gap-3 px-6 py-12 text-center">
      <div class="flex h-12 w-12 items-center justify-center rounded-2xl bg-red-50 text-red-500 ring-1 ring-red-100 dark:bg-red-900/20 dark:text-red-300 dark:ring-red-900/40">
        <Icon name="exclamationCircle" size="lg" :stroke-width="1.8" />
      </div>
      <div>
        <p class="text-sm font-semibold text-gray-950 dark:text-white">会员信息加载失败</p>
        <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">请检查网络后重试，如持续失败请联系管理员。</p>
      </div>
      <button
        type="button"
        data-test="membership-retry"
        class="inline-flex items-center gap-1.5 rounded-full bg-gray-950 px-4 py-1.5 text-xs font-semibold text-white transition hover:bg-gray-800 dark:bg-white dark:text-dark-950 dark:hover:bg-gray-200"
        @click="loadMembership"
      >
        <Icon name="refresh" size="sm" :stroke-width="1.8" />
        重试
      </button>
    </div>

    <div v-else-if="membershipDisabled" data-test="membership-disabled" class="flex flex-col gap-5 p-6 sm:flex-row sm:items-center sm:justify-between sm:p-7">
      <div class="flex items-start gap-4">
        <div class="flex h-12 w-12 shrink-0 items-center justify-center rounded-2xl bg-gray-100 text-gray-500 ring-1 ring-gray-200 dark:bg-dark-800 dark:text-gray-300 dark:ring-dark-700">
          <Icon name="lock" size="lg" :stroke-width="1.8" />
        </div>
        <div class="min-w-0">
          <h3 class="text-lg font-bold text-gray-950 dark:text-white">会员权限未开启</h3>
          <p class="mt-1 text-sm leading-relaxed text-gray-500 dark:text-gray-400">
            当前账户未开启会员服务，充值不享受会员加赠，会员等级不随累计充值升级。如有疑问请联系管理员。
          </p>
        </div>
      </div>
      <div class="shrink-0 rounded-2xl bg-gray-50 px-4 py-3 ring-1 ring-gray-200 dark:bg-dark-800 dark:ring-dark-700 sm:text-right">
        <p class="text-xs text-gray-500 dark:text-gray-400">累计充值</p>
        <p data-test="membership-total-recharged" class="mt-1 text-xl font-bold text-gray-950 dark:text-white">{{ formatCNY(info.total_recharged) }}</p>
      </div>
    </div>

    <div v-else data-test="membership-active" class="grid gap-0 lg:grid-cols-[minmax(0,0.95fr)_minmax(0,1.05fr)]">
      <div class="relative overflow-hidden bg-gray-950 p-6 text-white sm:p-7">
        <div :class="['absolute inset-x-0 top-0 h-1', tierStyle(currentTierKey).bar]"></div>
        <div class="flex items-start justify-between gap-5">
          <div class="min-w-0">
            <p class="text-xs font-semibold text-gray-400">当前会员</p>
            <h3 data-test="membership-current-tier" class="mt-2 text-2xl font-bold leading-tight text-white sm:text-3xl">
              {{ tierDisplayName(info.current_tier) }}
            </h3>
            <p class="mt-2 text-sm text-gray-300">累计充值 {{ formatCNY(info.total_recharged) }}</p>
          </div>
          <div :class="['flex h-14 w-14 shrink-0 items-center justify-center rounded-2xl bg-white/10 shadow-inner ring-1 ring-white/15', tierStyle(currentTierKey).heroIcon]">
            <Icon :name="tierStyle(currentTierKey).icon" size="lg" :stroke-width="1.8" />
          </div>
        </div>

        <div class="mt-6 rounded-2xl bg-white/[0.08] p-4 ring-1 ring-white/10">
          <div class="flex flex-wrap items-end justify-between gap-3">
            <div>
              <p class="text-xs text-gray-400">充值到账权益</p>
              <p class="mt-1 text-3xl font-bold text-white">{{ multiplierBonus(info.current_tier) }}</p>
            </div>
            <div class="rounded-full bg-white/10 px-3 py-1 text-xs font-semibold text-gray-200 ring-1 ring-white/10">
              {{ multiplierPreview(info.current_tier) }}
            </div>
          </div>
          <p class="mt-3 text-xs leading-relaxed text-gray-400">
            {{ currentBenefitText }}{{ nextBenefitText }}
          </p>
        </div>

        <div class="mt-4 flex items-center justify-between rounded-2xl bg-white/[0.06] px-4 py-3 ring-1 ring-white/10">
          <div>
            <p class="text-xs text-gray-400">下一等级</p>
            <p class="text-sm font-semibold text-white">
              {{ info.next_tier ? `${tierDisplayName(info.next_tier)} · 门槛 ${formatCNY(info.next_tier.threshold_cny)}` : '已满级' }}
            </p>
          </div>
          <span class="rounded-full bg-white/10 px-3 py-1 text-xs font-semibold text-emerald-200">
            {{ info.next_tier ? `还差 ${formatCNY(info.amount_to_next_tier)} 升级` : '最高权益' }}
          </span>
        </div>
      </div>

      <div class="p-6 sm:p-7">
        <div class="flex items-center justify-between gap-4">
          <div>
            <p class="text-sm font-semibold text-gray-950 dark:text-white">升级进度</p>
            <p class="text-xs text-gray-500 dark:text-gray-400">
              {{ info.next_tier ? `距离 ${tierDisplayName(info.next_tier)}` : '已达到最高等级' }}
            </p>
          </div>
          <span data-test="membership-progress-percent" :class="['rounded-full px-3 py-1 text-xs font-semibold', tierStyle(currentTierKey).pill]">
            {{ progressPercent.toFixed(1) }}%
          </span>
        </div>

        <div data-test="membership-progress-bar" class="mt-4 h-3 overflow-hidden rounded-full bg-gray-100 dark:bg-dark-700">
          <div :class="['h-full rounded-full transition-all duration-500', tierStyle(currentTierKey).progress]" :style="{ width: `${progressPercent}%` }"></div>
        </div>

        <div class="mt-4 flex items-center justify-between text-xs text-gray-500 dark:text-gray-400">
          <span>{{ formatCNY(currentThreshold) }}</span>
          <span>{{ info.next_tier ? formatCNY(info.next_tier.threshold_cny) : '满级' }}</span>
        </div>

        <div v-if="visibleTiers.length > 0" data-test="membership-tier-list" class="mt-6 grid grid-cols-2 gap-2 sm:grid-cols-3">
          <div v-for="tier in visibleTiers" :key="tier.id" data-test="membership-tier-card" :class="['rounded-2xl border p-3 transition', tierCardClass(tier)]">
            <div class="flex items-center justify-between gap-2">
              <div :class="['flex h-8 w-8 items-center justify-center rounded-xl ring-1', tierStyle(tier.tier_key).miniIcon]">
                <Icon :name="tierStyle(tier.tier_key).icon" size="sm" :stroke-width="1.8" />
              </div>
              <span v-if="tier.id === info.current_tier?.id" class="rounded-full bg-gray-950 px-2 py-0.5 text-[10px] font-semibold text-white dark:bg-white dark:text-dark-950">当前</span>
            </div>
            <p class="mt-2 truncate text-sm font-bold text-gray-950 dark:text-white">{{ tierDisplayName(tier) }}</p>
            <p class="mt-0.5 text-xs text-gray-500 dark:text-gray-400">门槛 {{ formatCNY(tier.threshold_cny) }}</p>
            <p class="mt-1 text-xs font-medium text-emerald-600 dark:text-emerald-400">{{ multiplierBonus(tier) }}</p>
          </div>
        </div>
      </div>
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import Icon from '@/components/icons/Icon.vue'
import {
  getMyMembershipInfo,
  listMembershipTiers,
  type MembershipInfo,
  type MembershipTier
} from '@/api/membership'

type IconName = 'userCircle' | 'shield' | 'sparkles' | 'badge' | 'fire'

const props = defineProps<{ managed?: boolean; membershipInfo?: MembershipInfo | null; pending?: boolean; failed?: boolean; fallbackMultiplier?: number }>()
const emit = defineEmits<{ retry: [] }>()
const localLoading = ref(true)
const localError = ref(false)
const tiers = ref<MembershipTier[]>([])
const localInfo = ref<MembershipInfo | null>(null)
const info = computed(() => props.managed ? props.membershipInfo : localInfo.value)
const loading = computed(() => props.managed ? props.pending : localLoading.value)
const loadError = computed(() => props.managed ? props.failed : localError.value)

const tierNames: Record<string, string> = {
  normal: '普通用户',
  silver: '白银会员',
  gold: '黄金会员',
  vip: 'VIP 会员',
  exclusive: '专属会员',
  platinum: '铂金会员',
  diamond: '钻石会员'
}

// 会员权限关闭：优先使用 membership_enabled；旧后端缺失该字段时按 membership_exempt 判断
const membershipDisabled = computed(() => {
  const value = info.value
  if (!value) return false
  if (typeof value.membership_enabled === 'boolean') return !value.membership_enabled
  return value.membership_exempt === true
})

const currentTierKey = computed(() => info.value?.current_tier?.tier_key || 'normal')
const currentThreshold = computed(() => info.value?.current_tier?.threshold_cny || 0)
const visibleTiers = computed(() =>
  tiers.value
    .filter((tier) => tier.enabled !== false)
    .sort(
      (a, b) =>
        (Number(a.threshold_cny) || 0) - (Number(b.threshold_cny) || 0) ||
        (a.sort_order ?? 0) - (b.sort_order ?? 0) ||
        a.id - b.id
    )
)
const progressPercent = computed(() => {
  if (!info.value?.next_tier) return 100
  const value = Number(info.value.progress_percent ?? 0)
  if (!Number.isFinite(value)) return 0
  return Math.max(0, Math.min(100, Number(value.toFixed(1))))
})

const currentBenefitText = computed(() => `当前等级权益：${multiplierPreview(info.value?.current_tier)}。`)
const nextBenefitText = computed(() => {
  const next = info.value?.next_tier
  if (!next) return ' 已经是最高等级。'
  return ` 再充值 ${formatCNY(info.value?.amount_to_next_tier || 0)} 可升级到 ${tierDisplayName(next)}（升级门槛 ${formatCNY(next.threshold_cny)}），升级后权益：${multiplierPreview(next)}。`
})

function tierDisplayName(tier?: MembershipTier | null): string {
  return (tier && (tierNames[tier.tier_key] || tier.name)) || tierNames.normal
}

function multiplierBonus(tier?: MembershipTier | null): string {
  const multiplier = tier?.recharge_multiplier || props.fallbackMultiplier || 1
  return multiplier <= 1 ? '无额外加赠' : `额外 +${Number(((multiplier - 1) * 100).toFixed(2))}%`
}

function multiplierPreview(tier?: MembershipTier | null): string {
  return `充值 100 到账 ${Number((100 * (tier?.recharge_multiplier || props.fallbackMultiplier || 1)).toFixed(2))}`
}

function formatCNY(value?: number): string {
  return `¥${Number(value || 0).toLocaleString('zh-CN', { maximumFractionDigits: 2 })}`
}

function tierCardClass(tier: MembershipTier): string {
  const style = tierStyle(tier.tier_key)
  return tier.id === info.value?.current_tier?.id ? style.activeCard : style.card
}

function tierStyle(key?: string): {
  icon: IconName
  bar: string
  heroIcon: string
  miniIcon: string
  pill: string
  progress: string
  card: string
  activeCard: string
} {
  const styles = {
    normal: {
      icon: 'userCircle' as IconName,
      bar: 'bg-gray-300',
      heroIcon: 'text-gray-200',
      miniIcon: 'bg-gray-100 text-gray-600 ring-gray-200 dark:bg-dark-700 dark:text-gray-300 dark:ring-dark-600',
      pill: 'bg-gray-100 text-gray-700 dark:bg-dark-700 dark:text-gray-200',
      progress: 'bg-gray-500',
      card: 'border-gray-200 bg-gray-50/70 hover:bg-white hover:shadow-sm dark:border-dark-700 dark:bg-dark-800/50 dark:hover:bg-dark-800',
      activeCard: 'border-gray-300 bg-white shadow-sm dark:border-dark-600 dark:bg-dark-800'
    },
    silver: {
      icon: 'shield' as IconName,
      bar: 'bg-gradient-to-r from-slate-300 via-sky-300 to-teal-400',
      heroIcon: 'text-slate-100',
      miniIcon: 'bg-slate-100 text-slate-600 ring-slate-200 dark:bg-slate-900/40 dark:text-slate-200 dark:ring-slate-700',
      pill: 'bg-slate-100 text-slate-700 dark:bg-slate-900/50 dark:text-slate-200',
      progress: 'bg-gradient-to-r from-slate-400 to-sky-400',
      card: 'border-slate-200 bg-slate-50/70 hover:bg-white hover:shadow-sm dark:border-slate-800 dark:bg-slate-900/20',
      activeCard: 'border-slate-300 bg-white shadow-sm dark:border-slate-600 dark:bg-slate-900/40'
    },
    gold: {
      icon: 'sparkles' as IconName,
      bar: 'bg-gradient-to-r from-amber-300 via-yellow-400 to-orange-400',
      heroIcon: 'text-amber-200',
      miniIcon: 'bg-amber-100 text-amber-700 ring-amber-200 dark:bg-amber-900/40 dark:text-amber-200 dark:ring-amber-700',
      pill: 'bg-amber-100 text-amber-800 dark:bg-amber-900/50 dark:text-amber-200',
      progress: 'bg-gradient-to-r from-amber-400 to-orange-400',
      card: 'border-amber-200 bg-amber-50/70 hover:bg-white hover:shadow-sm dark:border-amber-800 dark:bg-amber-900/20',
      activeCard: 'border-amber-300 bg-white shadow-sm dark:border-amber-600 dark:bg-amber-900/40'
    },
    platinum: {
      icon: 'badge' as IconName,
      bar: 'bg-gradient-to-r from-cyan-300 via-blue-400 to-indigo-400',
      heroIcon: 'text-cyan-200',
      miniIcon: 'bg-cyan-100 text-cyan-700 ring-cyan-200 dark:bg-cyan-900/40 dark:text-cyan-200 dark:ring-cyan-700',
      pill: 'bg-cyan-100 text-cyan-800 dark:bg-cyan-900/50 dark:text-cyan-200',
      progress: 'bg-gradient-to-r from-cyan-400 to-indigo-400',
      card: 'border-cyan-200 bg-cyan-50/70 hover:bg-white hover:shadow-sm dark:border-cyan-800 dark:bg-cyan-900/20',
      activeCard: 'border-cyan-300 bg-white shadow-sm dark:border-cyan-600 dark:bg-cyan-900/40'
    },
    diamond: {
      icon: 'fire' as IconName,
      bar: 'bg-gradient-to-r from-fuchsia-400 via-violet-400 to-indigo-400',
      heroIcon: 'text-fuchsia-200',
      miniIcon: 'bg-fuchsia-100 text-fuchsia-700 ring-fuchsia-200 dark:bg-fuchsia-900/40 dark:text-fuchsia-200 dark:ring-fuchsia-700',
      pill: 'bg-fuchsia-100 text-fuchsia-800 dark:bg-fuchsia-900/50 dark:text-fuchsia-200',
      progress: 'bg-gradient-to-r from-fuchsia-400 to-indigo-400',
      card: 'border-fuchsia-200 bg-fuchsia-50/70 hover:bg-white hover:shadow-sm dark:border-fuchsia-800 dark:bg-fuchsia-900/20',
      activeCard: 'border-fuchsia-300 bg-white shadow-sm dark:border-fuchsia-600 dark:bg-fuchsia-900/40'
    }
  }
  return styles[(key || 'normal') as keyof typeof styles] || styles.normal
}

async function loadMembership() {
  if (props.managed) { emit('retry'); return }
  localLoading.value = true
  localError.value = false
  // 分开处理：等级列表失败不影响当前等级与进度的展示
  const [infoResult, tiersResult] = await Promise.allSettled([
    getMyMembershipInfo(),
    listMembershipTiers()
  ])

  if (infoResult.status === 'fulfilled' && infoResult.value) {
    localInfo.value = infoResult.value
  } else {
    localInfo.value = null
    localError.value = true
    if (infoResult.status === 'rejected') {
      console.error('Failed to load membership info:', infoResult.reason)
    }
  }

  if (tiersResult.status === 'fulfilled') {
    tiers.value = tiersResult.value || []
  } else {
    tiers.value = []
    console.error('Failed to load membership tiers:', tiersResult.reason)
  }

  localLoading.value = false
}

onMounted(async () => {
  if (!props.managed) return loadMembership()
  try { tiers.value = await listMembershipTiers() } catch { tiers.value = [] }
})
</script>
