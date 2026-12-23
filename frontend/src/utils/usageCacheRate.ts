import type { UsageLog } from '@/types'
import { BILLING_MODE_VIDEO, isImageUsage } from '@/utils/billingMode'

export type UsageCacheRateRow = Partial<
  Pick<UsageLog, 'input_tokens' | 'cache_creation_tokens' | 'cache_read_tokens' | 'image_count' | 'billing_mode'>
>

export interface UsageCacheRateStats {
  inputTokens: number
  cacheCreationTokens: number
  cacheReadTokens: number
  totalPromptTokens: number
  /** Ratio in [0, 1]. */
  rate: number
  /** Percentage in [0, 100]. */
  percent: number
}

/**
 * 缓存率分档（用于用量明细“缓存率”列的快速视觉扫视）。
 *
 * 高命中（≥80%）：绿色；中命中（40%–80%）：天蓝；低命中（0%–40%）：琥珀；
 * 0% 缓存命中（如首轮对话/短 prompt 低于缓存阈值）属正常场景，用中性灰而非报错红。
 */
export type UsageCacheRateTier = 'high' | 'medium' | 'low' | 'zero'

export const CACHE_RATE_TIER_THRESHOLDS = {
  high: 0.8,
  medium: 0.4,
} as const

export const CACHE_RATE_TEXT_CLASSES: Record<UsageCacheRateTier, string> = {
  high: 'text-emerald-600 dark:text-emerald-400',
  medium: 'text-sky-600 dark:text-sky-400',
  low: 'text-amber-600 dark:text-amber-400',
  zero: 'text-gray-400 dark:text-gray-500',
}

const toNonNegativeTokenCount = (value: number | null | undefined): number => {
  if (typeof value !== 'number' || !Number.isFinite(value) || value <= 0) {
    return 0
  }
  return value
}

/**
 * 计算单条使用记录的输入缓存命中率。
 *
 * 后端落库时已将全平台（Anthropic / OpenAI / Gemini / DeepSeek 等）的输入 Token 归一化为三类互斥桶：
 * - `input_tokens`：未缓存输入（已含图片/音频未缓存输入，不可重复累加）
 * - `cache_creation_tokens`：缓存写入（未命中且写入缓存，不计入分子但计入总输入分母）
 * - `cache_read_tokens`：缓存命中读取（已含图片/音频缓存读取）
 *
 * 公式与 `TokenUsageTrend.vue`、`channel_monitor_v2_repo.go` 保持完全一致：
 *   cache_rate = cache_read_tokens / (input_tokens + cache_creation_tokens + cache_read_tokens)
 *
 * 图片按张计费、视频按秒计费，或总输入 Token 为 0 时返回 null（页面展示为 `-`）。
 */
export const getUsageCacheRateStats = (
  row: UsageCacheRateRow | null | undefined
): UsageCacheRateStats | null => {
  if (!row) return null
  if (
    isImageUsage({ image_count: row.image_count ?? 0, billing_mode: row.billing_mode }) ||
    row.billing_mode === BILLING_MODE_VIDEO
  ) {
    return null
  }

  const inputTokens = toNonNegativeTokenCount(row.input_tokens)
  const cacheCreationTokens = toNonNegativeTokenCount(row.cache_creation_tokens)
  const cacheReadTokens = toNonNegativeTokenCount(row.cache_read_tokens)
  const totalPromptTokens = inputTokens + cacheCreationTokens + cacheReadTokens
  if (totalPromptTokens <= 0) {
    return null
  }

  const rate = Math.min(1, Math.max(0, cacheReadTokens / totalPromptTokens))
  return {
    inputTokens,
    cacheCreationTokens,
    cacheReadTokens,
    totalPromptTokens,
    rate,
    percent: rate * 100,
  }
}

export const usageCacheRateTier = (rate: number): UsageCacheRateTier => {
  if (!Number.isFinite(rate) || rate <= 0) return 'zero'
  if (rate >= CACHE_RATE_TIER_THRESHOLDS.high) return 'high'
  if (rate >= CACHE_RATE_TIER_THRESHOLDS.medium) return 'medium'
  return 'low'
}

export const formatUsageCacheRate = (row: UsageCacheRateRow | null | undefined): string => {
  const stats = getUsageCacheRateStats(row)
  if (!stats) return '-'
  return `${stats.percent.toFixed(1)}%`
}

export const formatUsageCacheRateForExport = (row: UsageCacheRateRow | null | undefined): string => {
  const stats = getUsageCacheRateStats(row)
  if (!stats) return ''
  return `${stats.percent.toFixed(1)}%`
}
