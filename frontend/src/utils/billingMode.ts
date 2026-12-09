export const BILLING_MODE_TOKEN = 'token'
export const BILLING_MODE_PER_REQUEST = 'per_request'
export const BILLING_MODE_IMAGE = 'image'
export const BILLING_MODE_VIDEO = 'video'

export function getBillingModeLabel(mode: string | null | undefined, t: (key: string) => string): string {
  switch (mode) {
    case BILLING_MODE_PER_REQUEST: return t('admin.usage.billingModePerRequest')
    case BILLING_MODE_IMAGE: return t('admin.usage.billingModeImage')
    case BILLING_MODE_VIDEO: return t('admin.usage.billingModeVideo')
    default: return t('admin.usage.billingModeToken')
  }
}

export function getBillingModeBadgeClass(mode: string | null | undefined): string {
  switch (mode) {
    case BILLING_MODE_PER_REQUEST: return 'bg-purple-100 text-purple-700 dark:bg-purple-900/30 dark:text-purple-300'
    case BILLING_MODE_IMAGE: return 'bg-pink-100 text-pink-700 dark:bg-pink-900/30 dark:text-pink-300'
    case BILLING_MODE_VIDEO: return 'bg-amber-100 text-amber-700 dark:bg-amber-900/30 dark:text-amber-300'
    default: return 'bg-blue-100 text-blue-700 dark:bg-blue-900/30 dark:text-blue-300'
  }
}

interface ImageBillingRow {
  image_count: number
  billing_mode?: string | null
  total_cost: number
  base_total_cost?: number | null
  group_selling_applied?: boolean
}

interface BasePriceRow {
  total_cost?: number | null
  base_total_cost?: number | null
  group_selling_applied?: boolean
}

export type CostDetailKey =
  | 'input_cost'
  | 'image_input_cost'
  | 'audio_input_cost'
  | 'output_cost'
  | 'image_output_cost'
  | 'audio_output_cost'
  | 'cache_creation_cost'
  | 'cache_read_cost'
  | 'image_cache_read_cost'

/**
 * Base-price total before group selling. Rows that applied group selling must
 * never fall back to total_cost: a missing snapshot means the base is unknown.
 */
export function baseTotalCost(row: BasePriceRow | null | undefined): number {
  if (!row) return 0
  if (row.group_selling_applied === true) {
    return row.base_total_cost ?? 0
  }
  return row.base_total_cost ?? row.total_cost ?? 0
}

/**
 * Base-price per-component cost. A snapshot, when present, is authoritative:
 * never fall back to the group-selling row fields for a missing component.
 * Only historical rows without any snapshot fall back to the stored costs.
 */
export function baseCostDetail<
  K extends CostDetailKey,
  R extends { base_cost_breakdown?: Record<string, number> | null; group_selling_applied?: boolean } & Partial<Record<K, number | null>>
>(row: R | null | undefined, key: K): number {
  if (!row) return 0
  const breakdown = row.base_cost_breakdown
  if (row.group_selling_applied === true || (breakdown && Object.keys(breakdown).length > 0)) {
    return breakdown?.[key] ?? 0
  }
  return row[key] ?? 0
}

interface AccountBilledRow extends BasePriceRow {
  account_stats_cost?: number | null
  account_rate_multiplier?: number | null
}

/** Account-billed cost: base cost (never group selling) × account rate multiplier. */
export function accountBilledCost(row: AccountBilledRow | null | undefined): number {
  if (!row) return 0
  const base = row.account_stats_cost != null
    ? row.account_stats_cost
    : baseTotalCost(row)
  const result = base * (row.account_rate_multiplier ?? 1)
  return Number.isFinite(result) ? result : 0
}

export function isImageUsage(row: Pick<ImageBillingRow, 'image_count' | 'billing_mode'> | null | undefined): boolean {
  return (row?.image_count ?? 0) > 0 && row?.billing_mode !== BILLING_MODE_TOKEN && row?.billing_mode !== BILLING_MODE_VIDEO
}

export function getDisplayBillingMode(row: Pick<ImageBillingRow, 'billing_mode' | 'image_count'> | null | undefined): string | null | undefined {
  // Explicit video/token modes always win over image_count heuristics.
  if (row?.billing_mode === BILLING_MODE_VIDEO || row?.billing_mode === BILLING_MODE_TOKEN) {
    return row.billing_mode
  }
  if ((row?.image_count ?? 0) > 0 && !row?.billing_mode) {
    return BILLING_MODE_IMAGE
  }
  return row?.billing_mode
}

export function imageUnitPrice(row: ImageBillingRow | null): number {
  if (!row || row.image_count <= 0) return 0
  const total = baseTotalCost(row)
  const price = total / row.image_count
  return Number.isFinite(price) ? price : 0
}
