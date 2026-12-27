import type { GroupPlatform, SubscriptionType } from '@/types'
import type { SubscriptionPlan } from '@/types/payment'
import type { UserSubscription } from '@/types'
import { hasPeakRate, formatPeakRateWindow } from '@/utils/peak-rate'
import {
  platformAccentBarClass,
  platformBadgeClass,
  platformBadgeLightClass,
  platformBorderClass,
  platformButtonClass,
  platformDiscountClass,
  platformIconClass,
  platformLabel,
  platformTextClass
} from '@/utils/platformColors'

export interface SubscriptionGroupDisplayItem {
  id: number
  name: string
  platform?: GroupPlatform | ''
  supported_platforms?: string[]
  subscription_type?: SubscriptionType
  status?: string
  rate_multiplier?: number
  peak_rate_enabled?: boolean
  peak_start?: string
  peak_end?: string
  peak_rate_multiplier?: number
  supported_model_scopes?: string[]
  missing?: boolean
  inactive?: boolean
}

type GroupLike = {
  id?: number
  name?: string
  platform?: string
  supported_platforms?: string[]
  subscription_type?: SubscriptionType
  status?: string
  rate_multiplier?: number
  peak_rate_enabled?: boolean
  peak_start?: string
  peak_end?: string
  peak_rate_multiplier?: number
  supported_model_scopes?: string[]
}

export function normalizeGroupDisplayItems(params: {
  groups?: Array<GroupLike | null | undefined> | null
  groupIds?: number[] | null
  fallbackGroup?: GroupLike | null
  fallbackGroupId?: number | null
  fallbackName?: string
  fallbackPlatform?: string
  fallbackSubscriptionType?: SubscriptionType
  fallbackStatus?: string
  fallbackRateMultiplier?: number
  fallbackPeakRate?: {
    peak_rate_enabled?: boolean
    peak_start?: string
    peak_end?: string
    peak_rate_multiplier?: number
  }
  fallbackModelScopes?: string[]
}): SubscriptionGroupDisplayItem[] {
  const byId = new Map<number, GroupLike>()
  const orderedIds: number[] = []
  const seen = new Set<number>()

  const pushId = (id: number | undefined | null) => {
    if (typeof id === 'number' && id > 0 && !seen.has(id)) {
      seen.add(id)
      orderedIds.push(id)
    }
  }

  for (const g of params.groups || []) {
    if (g && typeof g.id === 'number' && g.id > 0) {
      byId.set(g.id, g)
    }
  }
  if (params.fallbackGroup && typeof params.fallbackGroup.id === 'number' && params.fallbackGroup.id > 0) {
    if (!byId.has(params.fallbackGroup.id)) {
      byId.set(params.fallbackGroup.id, params.fallbackGroup)
    }
  }

  for (const id of params.groupIds || []) pushId(id)
  if (orderedIds.length === 0) {
    for (const g of params.groups || []) {
      if (g) pushId(g.id)
    }
  }
  if (orderedIds.length === 0) {
    pushId(params.fallbackGroup?.id ?? params.fallbackGroupId ?? null)
  }

  if (orderedIds.length === 0) {
    if (params.fallbackName && params.fallbackName.trim()) {
      return [{
        id: 0,
        name: params.fallbackName,
        platform: (params.fallbackPlatform || '') as GroupPlatform | '',
        subscription_type: params.fallbackSubscriptionType,
        status: params.fallbackStatus,
        rate_multiplier: params.fallbackRateMultiplier,
        peak_rate_enabled: params.fallbackPeakRate?.peak_rate_enabled,
        peak_start: params.fallbackPeakRate?.peak_start,
        peak_end: params.fallbackPeakRate?.peak_end,
        peak_rate_multiplier: params.fallbackPeakRate?.peak_rate_multiplier,
        supported_model_scopes: params.fallbackModelScopes,
        inactive: Boolean(params.fallbackStatus && params.fallbackStatus !== 'active')
      }]
    }
    return []
  }

  return orderedIds.map((id) => {
    const g = byId.get(id)
    if (!g) {
      if (id === params.fallbackGroupId && params.fallbackName && params.fallbackName.trim()) {
        return {
          id,
          name: params.fallbackName,
          platform: (params.fallbackPlatform || '') as GroupPlatform | '',
          subscription_type: params.fallbackSubscriptionType,
          status: params.fallbackStatus,
          rate_multiplier: params.fallbackRateMultiplier,
          peak_rate_enabled: params.fallbackPeakRate?.peak_rate_enabled,
          peak_start: params.fallbackPeakRate?.peak_start,
          peak_end: params.fallbackPeakRate?.peak_end,
          peak_rate_multiplier: params.fallbackPeakRate?.peak_rate_multiplier,
          supported_model_scopes: params.fallbackModelScopes,
          inactive: Boolean(params.fallbackStatus && params.fallbackStatus !== 'active')
        }
      }
      return { id, name: '', missing: true }
    }
    const name = (g.name || '').trim()
    return {
      id,
      name,
      platform: (g.platform || '') as GroupPlatform | '',
      supported_platforms: g.supported_platforms,
      subscription_type: g.subscription_type,
      status: g.status,
      rate_multiplier: g.rate_multiplier,
      peak_rate_enabled: g.peak_rate_enabled,
      peak_start: g.peak_start,
      peak_end: g.peak_end,
      peak_rate_multiplier: g.peak_rate_multiplier,
      supported_model_scopes: g.supported_model_scopes,
      missing: !name,
      inactive: Boolean(g.status && g.status !== 'active')
    }
  })
}

export function planGroupItems(plan: SubscriptionPlan): SubscriptionGroupDisplayItem[] {
  return normalizeGroupDisplayItems({
    groups: plan.groups,
    groupIds: plan.group_ids,
    fallbackGroupId: plan.group_id,
    fallbackName: plan.group_name,
    fallbackPlatform: plan.group_platform,
    fallbackSubscriptionType: plan.group_subscription_type,
    fallbackStatus: plan.group_status,
    fallbackRateMultiplier: plan.rate_multiplier,
    fallbackPeakRate: {
      peak_rate_enabled: plan.peak_rate_enabled,
      peak_start: plan.peak_start,
      peak_end: plan.peak_end,
      peak_rate_multiplier: plan.peak_rate_multiplier
    },
    fallbackModelScopes: plan.supported_model_scopes
  })
}

export function subscriptionGroupItems(sub: UserSubscription): SubscriptionGroupDisplayItem[] {
  return normalizeGroupDisplayItems({
    groups: sub.groups,
    groupIds: sub.group_ids,
    fallbackGroup: sub.group,
    fallbackGroupId: sub.group_id
  })
}

export function distinctGroupPlatforms(items: SubscriptionGroupDisplayItem[]): string[] {
  const seen = new Set<string>()
  const out: string[] = []
  for (const item of items) {
    const p = (item.platform || '').trim()
    if (!p || item.missing || seen.has(p)) continue
    seen.add(p)
    out.push(p)
  }
  return out
}

export function isMultiPlatformGroups(items: SubscriptionGroupDisplayItem[]): boolean {
  return distinctGroupPlatforms(items).length > 1
}

export function resolvedGroupTheme(items: SubscriptionGroupDisplayItem[], fallbackPlatform = '') {
  const platforms = distinctGroupPlatforms(items)
  const multi = platforms.length > 1
  const single = platforms.length === 1 ? platforms[0] : (multi ? '' : fallbackPlatform)

  return {
    isMultiPlatform: multi,
    platform: single,
    accentBar: multi ? 'bg-gradient-to-r from-primary-500 via-violet-500 to-cyan-500' : platformAccentBarClass(single),
    accentDot: multi
      ? 'bg-primary-500'
      : single === 'anthropic'
        ? 'bg-orange-500'
        : single === 'openai'
          ? 'bg-green-500'
          : single === 'antigravity'
            ? 'bg-purple-500'
            : single === 'gemini'
              ? 'bg-blue-500'
              : single
                ? 'bg-primary-500'
                : 'bg-gray-400',
    border: multi ? 'border-primary-500/25 dark:border-primary-500/30' : platformBorderClass(single),
    badge: multi ? 'border-primary-500/30 bg-primary-500/10 text-primary-700 dark:text-primary-300' : platformBadgeClass(single),
    badgeLight: multi ? 'bg-primary-500/10 text-primary-700 dark:text-primary-300' : platformBadgeLightClass(single),
    text: multi ? 'text-primary-600 dark:text-primary-400' : platformTextClass(single),
    icon: multi ? 'text-primary-500 dark:text-primary-400' : platformIconClass(single),
    button: multi ? 'bg-primary-600 text-white hover:bg-primary-700 dark:bg-primary-500 dark:hover:bg-primary-600' : platformButtonClass(single),
    discount: multi ? 'bg-primary-500/10 text-primary-700 dark:text-primary-300' : platformDiscountClass(single),
    label: (t: (key: string) => string) => (multi ? t('payment.multiPlatform') : platformLabel(single))
  }
}

function formatRateNum(rate: number): string {
  return String(Number(rate.toPrecision(10)))
}

export function formatGroupRateSummary(items: SubscriptionGroupDisplayItem[], fallbackRate?: number): {
  text: string
  isRange: boolean
} {
  const validRates = items
    .filter((item) => !item.missing && typeof item.rate_multiplier === 'number' && Number.isFinite(item.rate_multiplier))
    .map((item) => item.rate_multiplier as number)

  if (validRates.length === 0) {
    if (typeof fallbackRate === 'number' && Number.isFinite(fallbackRate) && fallbackRate > 0) {
      return { text: `×${formatRateNum(fallbackRate)}`, isRange: false }
    }
    return { text: '-', isRange: false }
  }

  const min = Math.min(...validRates)
  const max = Math.max(...validRates)
  if (Math.abs(min - max) < 1e-9) {
    return { text: `×${formatRateNum(min)}`, isRange: false }
  }
  return { text: `×${formatRateNum(min)}–×${formatRateNum(max)}`, isRange: true }
}

export function summarizeGroupPeakRates(
  items: SubscriptionGroupDisplayItem[],
  tzLabel: string,
  t: (key: string) => string
): string | null {
  const activeItems = items.filter((item) => !item.missing)
  const withPeak = activeItems.filter((item) => hasPeakRate(item))
  if (withPeak.length === 0) return null
  if (activeItems.length === 1 || withPeak.length === activeItems.length) {
    const labels = Array.from(new Set(withPeak.map((item) => formatPeakRateWindow(item, tzLabel)).filter(Boolean)))
    if (labels.length === 1) return labels[0]
  }
  return t('payment.partialPeakRate')
}

export function formatGroupNamesCompact(
  items: SubscriptionGroupDisplayItem[],
  t: (key: string, params?: Record<string, unknown>) => string,
  maxNames = 2
): string {
  if (items.length === 0) return ''
  const names = items.map((item) => (item.missing || !item.name ? t('payment.groupFallback', { id: item.id }) : item.name))
  if (names.length <= maxNames) return names.join('、')
  return `${names.slice(0, maxNames).join('、')} +${names.length - maxNames}`
}

export function groupModelScopeLabels(item: SubscriptionGroupDisplayItem): string[] {
  if (item.platform !== 'antigravity') return []
  const scopes = item.supported_model_scopes
  if (!scopes || scopes.length === 0) return []
  const map: Record<string, string> = {
    claude: 'Claude',
    gemini_text: 'Gemini',
    gemini_image: 'Imagen'
  }
  return scopes.map((s) => map[s] || s)
}
