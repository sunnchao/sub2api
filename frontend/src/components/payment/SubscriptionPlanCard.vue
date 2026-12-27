<template>
  <div
    :class="[
      'group relative flex flex-col overflow-hidden rounded-2xl border transition-all',
      'hover:shadow-xl hover:-translate-y-0.5',
      borderClass,
      'bg-white dark:bg-dark-800',
    ]"
  >
    <!-- Colored top accent bar -->
    <div :class="['h-1.5', accentClass]" />

    <div class="flex flex-1 flex-col p-4">
      <!-- Header: name + badge + price -->
      <div class="mb-3 flex items-start justify-between gap-2">
        <div class="min-w-0 flex-1">
          <h3
            :title="plan.name"
            class="h-12 min-w-0 break-words [overflow-wrap:anywhere] text-base font-bold leading-6 text-gray-900 dark:text-white line-clamp-2"
          >
            {{ plan.name }}
          </h3>
          <div v-if="hasOwnedMatchingSub" class="mt-1">
            <span
              class="inline-flex shrink-0 rounded-full bg-emerald-100 px-2 py-0.5 text-[10px] font-medium text-emerald-700 dark:bg-emerald-900/40 dark:text-emerald-300"
              data-testid="plan-owned-badge"
            >
              {{ t('payment.alreadyOwnedBadge') }}
            </span>
          </div>
          <p v-if="plan.description" class="mt-0.5 text-xs leading-relaxed text-gray-500 dark:text-dark-400 line-clamp-2">
            {{ plan.description }}
          </p>
        </div>
        <div class="shrink-0 text-right">
          <div class="flex items-baseline gap-1">
            <span class="text-xs text-gray-400 dark:text-dark-500">{{ planCurrencySymbol }}</span>
            <span :class="['text-2xl font-extrabold tracking-tight', textClass]">{{ plan.price }}</span>
            <span v-if="plan.currency" class="text-xs font-medium text-gray-400 dark:text-dark-500">{{ plan.currency }}</span>
          </div>
          <div class="flex items-center justify-end gap-1">
            <span :class="['inline-flex shrink-0 rounded-full px-2 py-0.5 text-[11px] font-medium', badgeLightClass]">
              {{ pLabel }}
            </span>
            <span class="text-[11px] text-gray-400 dark:text-dark-500">/ {{ validitySuffix }}</span>
          </div>
          <div v-if="plan.original_price" class="mt-0.5 flex items-center justify-end gap-1.5">
            <span class="text-xs text-gray-400 line-through dark:text-dark-500">{{ planCurrencySymbol }}{{ plan.original_price }}<template v-if="plan.currency"> {{ plan.currency }}</template></span>
            <span :class="['rounded px-1 py-0.5 text-[10px] font-semibold', discountClass]">{{ discountText }}</span>
          </div>
        </div>
      </div>

      <!-- Bound group(s) -->
      <div v-if="groupItems.length > 0" class="mb-2.5 flex flex-wrap items-center gap-1.5" data-testid="plan-bound-groups">
        <span class="shrink-0 text-[11px] text-gray-400 dark:text-dark-500">{{ t('payment.boundGroups') }}</span>
        <SubscriptionGroupsBadges
          :items="groupItems"
          :max-visible="2"
          :show-rate="false"
        />
      </div>

      <!-- Group quota info (compact) -->
      <div class="mb-3 grid grid-cols-2 gap-x-3 gap-y-1 rounded-lg bg-gray-50 px-3 py-2 text-xs dark:bg-dark-700/50">
        <div class="flex items-center justify-between gap-1">
          <span class="text-gray-400 dark:text-dark-500">{{ t('payment.planCard.rate') }}</span>
          <span class="text-right font-medium text-gray-700 dark:text-gray-300" :title="rateSummary.isRange ? t('payment.rateVariesByGroup') : undefined">{{ rateDisplay }}</span>
        </div>
        <div v-if="peakRateDisplay" class="col-span-2 flex items-center justify-between gap-2">
          <span class="text-gray-400 dark:text-dark-500">{{ t('payment.planCard.peakRate') }}</span>
          <span class="text-right font-medium text-amber-700 dark:text-amber-300">{{ peakRateDisplay }}</span>
        </div>
        <div v-if="plan.hourly_limit_usd != null" class="flex items-center justify-between">
          <span class="text-gray-400 dark:text-dark-500">
            {{
              t('payment.planCard.hourlyLimit', {
                hours: plan.hourly_window_hours || 5
              })
            }}
          </span>
          <span class="font-medium text-gray-700 dark:text-gray-300">${{ plan.hourly_limit_usd }}</span>
        </div>
        <div v-if="plan.daily_limit_usd != null" class="flex items-center justify-between">
          <span class="text-gray-400 dark:text-dark-500">{{ t('payment.planCard.dailyLimit') }}</span>
          <span class="font-medium text-gray-700 dark:text-gray-300">${{ plan.daily_limit_usd }}</span>
        </div>
        <div v-if="plan.weekly_limit_usd != null" class="flex items-center justify-between">
          <span class="text-gray-400 dark:text-dark-500">{{ t('payment.planCard.weeklyLimit') }}</span>
          <span class="font-medium text-gray-700 dark:text-gray-300">${{ plan.weekly_limit_usd }}</span>
        </div>
        <div v-if="plan.monthly_limit_usd != null" class="flex items-center justify-between">
          <span class="text-gray-400 dark:text-dark-500">{{ t('payment.planCard.monthlyLimit') }}</span>
          <span class="font-medium text-gray-700 dark:text-gray-300">${{ plan.monthly_limit_usd }}</span>
        </div>
        <div v-if="plan.daily_limit_usd == null && plan.weekly_limit_usd == null && plan.monthly_limit_usd == null && plan.hourly_limit_usd == null" class="flex items-center justify-between">
          <span class="text-gray-400 dark:text-dark-500">{{ t('payment.planCard.quota') }}</span>
          <span class="font-medium text-gray-700 dark:text-gray-300">{{ t('payment.planCard.unlimited') }}</span>
        </div>
        <div v-if="modelScopeLabels.length > 0" class="col-span-2 flex items-center justify-between">
          <span class="text-gray-400 dark:text-dark-500">{{ t('payment.planCard.models') }}</span>
          <div class="flex flex-wrap justify-end gap-1">
            <span v-for="scope in modelScopeLabels" :key="scope"
              class="rounded bg-gray-200/80 px-1.5 py-0.5 text-[10px] font-medium text-gray-600 dark:bg-dark-600 dark:text-gray-300">
              {{ scope }}
            </span>
          </div>
        </div>
      </div>

      <!-- Features list (compact) -->
      <div v-if="plan.features.length > 0" class="mb-3 space-y-1">
        <div v-for="feature in plan.features" :key="feature" class="flex items-start gap-1.5">
          <svg :class="['mt-0.5 h-3.5 w-3.5 flex-shrink-0', iconClass]" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2.5">
            <path stroke-linecap="round" stroke-linejoin="round" d="M4.5 12.75l6 6 9-13.5" />
          </svg>
          <span class="text-xs text-gray-600 dark:text-gray-300">{{ feature }}</span>
        </div>
      </div>

      <div class="flex-1" />

      <!-- Subscribe Button (always defaults to new/stack purchase; renewal is available in confirm & subscription cards) -->
      <button
        type="button"
        :class="['w-full rounded-xl py-2.5 text-sm font-semibold transition-all active:scale-[0.98]', btnClass]"
        @click="emit('select', plan)"
      >
        {{ t('payment.subscribeNow') }}
      </button>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { SubscriptionPlan } from '@/types/payment'
import type { UserSubscription } from '@/types'
import { useAppStore } from '@/stores/app'
import { serverTimezoneLabel } from '@/utils/peak-rate'
import { planValiditySuffix } from './validity'
import { currencySymbol } from '@/components/payment/currency'
import SubscriptionGroupsBadges from '@/components/common/SubscriptionGroupsBadges.vue'
import {
  formatGroupRateSummary,
  groupModelScopeLabels,
  planGroupItems,
  resolvedGroupTheme,
  summarizeGroupPeakRates
} from '@/utils/subscriptionGroups'

const props = defineProps<{ plan: SubscriptionPlan; activeSubscriptions?: UserSubscription[] }>()
const emit = defineEmits<{ select: [plan: SubscriptionPlan] }>()
const { t } = useI18n()

const platform = computed(() => props.plan.group_platform || '')
const groupItems = computed(() => planGroupItems(props.plan))
const theme = computed(() => resolvedGroupTheme(groupItems.value, platform.value))

const hasOwnedMatchingSub = computed(() =>
  props.activeSubscriptions?.some(s => {
    if (s.status !== 'active') return false
    if (props.plan.template_id) return s.template_id === props.plan.template_id
    const subIds = [...new Set((s.group_ids?.length ? s.group_ids : [s.group_id]).filter(id => id > 0))].sort((a, b) => a - b)
    const planIds = [...new Set((props.plan.group_ids?.length ? props.plan.group_ids : [props.plan.group_id]).filter(id => id > 0))].sort((a, b) => a - b)
    return subIds.length === planIds.length && subIds.every((id, idx) => id === planIds[idx])
  }) ?? false
)

// Derived color classes (multi-platform uses a neutral gradient/primary theme)
const accentClass = computed(() => theme.value.accentBar)
const borderClass = computed(() => theme.value.border)
const badgeLightClass = computed(() => theme.value.badgeLight)
const textClass = computed(() => theme.value.text)
const iconClass = computed(() => theme.value.icon)
const btnClass = computed(() => theme.value.button)
const discountClass = computed(() => theme.value.discount)
const pLabel = computed(() => theme.value.label(t))

const discountText = computed(() => {
  if (!props.plan.original_price || props.plan.original_price <= 0) return ''
  const pct = Math.round((1 - props.plan.price / props.plan.original_price) * 100)
  return pct > 0 ? `-${pct}%` : ''
})

const rateSummary = computed(() => formatGroupRateSummary(groupItems.value, props.plan.rate_multiplier ?? 1))
const rateDisplay = computed(() => rateSummary.value.text)

const appStore = useAppStore()
const planCurrencySymbol = computed(() => currencySymbol(props.plan.currency || 'USD'))

const peakRateDisplay = computed(() =>
  summarizeGroupPeakRates(
    groupItems.value,
    serverTimezoneLabel(appStore.cachedPublicSettings?.server_utc_offset),
    t
  )
)

const modelScopeLabels = computed(() => {
  // For multi-platform plans, show scopes inside the per-group popover to avoid misleading labels.
  if (theme.value.isMultiPlatform) return []
  const scopes = new Set<string>()
  for (const item of groupItems.value) {
    if (item.missing) continue
    for (const label of groupModelScopeLabels(item)) scopes.add(label)
  }
  if (scopes.size === 0 && platform.value === 'antigravity') {
    const fallbackScopes = props.plan.supported_model_scopes || []
    const labels: Record<string, string> = { claude: 'Claude', gemini_text: 'Gemini', gemini_image: 'Imagen' }
    for (const s of fallbackScopes) scopes.add(labels[s] || s)
  }
  return Array.from(scopes)
})

const validitySuffix = computed(() => planValiditySuffix(props.plan, t))
</script>
