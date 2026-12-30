import type { UsageLog } from '@/types'

type UsageFunding = Pick<UsageLog, 'benefit_tokens' | 'benefit_funding_source' | 'billing_type'>

// The ledger stores twelve decimal places. Preserve sub-cent savings and the
// existing eight-decimal export format without adding locale separators.
const benefitUSD = new Intl.NumberFormat('en-US', {
  useGrouping: false,
  minimumFractionDigits: 8,
  maximumFractionDigits: 12,
})

export function formatBenefitUSD(amount: number) {
  return benefitUSD.format(amount)
}

// Keep the existing compact format for ordinary costs unless rounding would
// hide a sub-cent charge or lose significant digits from the request log.
export function formatUsageUSD(amount: number, digits = 6): string {
  if (amount > 0 && amount < 0.01 && Number(amount.toFixed(digits)) !== amount) return formatBenefitUSD(amount)
  return amount.toFixed(digits)
}

export function hasUsageBenefit(row?: Pick<UsageLog, 'benefit_tokens'> | null): boolean {
  return (row?.benefit_tokens ?? 0) > 0
}

export function usageBillingLabelKey(log: UsageFunding) {
  if (hasUsageBenefit(log)) {
    if (log.benefit_funding_source === 'benefit') return 'usage.billingSourceBenefit'
    if (log.benefit_funding_source === 'balance') return 'usage.billingSourceBenefitBalance'
    if (log.benefit_funding_source === 'subscription') return 'usage.billingSourceBenefitSubscription'
    return 'usage.billingSourceBenefitUnknown'
  }
  return log.billing_type === 1 ? 'usage.billingSourceSubscription' : 'usage.billingSourceBalance'
}

export function isSubscriptionBilled(row?: UsageFunding | null) {
  if (!row) return false
  return hasUsageBenefit(row) ? row.benefit_funding_source === 'subscription' : row.billing_type === 1
}

export function usageSubscriptionName(row: UsageLog) {
  if (!isSubscriptionBilled(row)) return ''
  return row.subscription?.template_name?.trim() || row.group?.name?.trim() || ''
}

// The CSV and XLSX contain the same benefit columns in the same order.
export function benefitExportValues(row: UsageLog, formatUSD: (value: number) => number | string = value => value) {
  return [
    row.benefit_tokens ?? 0,
    hasUsageBenefit(row) && row.benefit_original_usd != null ? formatUSD(row.benefit_original_usd) : '',
    formatUSD(row.benefit_saved_usd ?? 0),
    formatUSD(row.actual_cost ?? 0),
  ]
}

// 0 and 1 are the legacy raw billing_type filters used by subscription links.
// 2–6 select exact settlement sources, matching usageBillingCondition in Go.
export function usageBillingOptions(t: (key: string) => string, subscriptions = true, current?: number | null) {
  const options = [
    { value: null, label: t('admin.usage.allBillingTypes') },
    { value: 5, label: t('admin.usage.billingTypeBalance') },
    { value: 6, label: t('admin.usage.billingTypeSubscription') },
    { value: 2, label: t('usage.billingSourceBenefit') },
    { value: 3, label: t('usage.billingSourceBenefitBalance') },
    { value: 4, label: t('usage.billingSourceBenefitSubscription') },
  ]
  if (current === 0 || current === 1) {
    options.push({ value: current, label: t(current === 0 ? 'benefit.rawBalance' : 'benefit.rawSubscription') })
  }
  return subscriptions ? options : options.filter(({ value }) => value !== 6 && value !== 4 && value !== 1)
}
