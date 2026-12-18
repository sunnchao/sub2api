import type { BillingMode, ChannelTimePricing, PricingInterval } from '@/api/admin/channels'
import { REASONING_EFFORT_LEVELS } from '@/constants/channel'

type TranslateFn = (key: string, params?: Record<string, unknown>) => string

export interface IntervalFormEntry {
  min_tokens: number
  max_tokens: number | null
  tier_label: string
  input_price: number | string | null
  output_price: number | string | null
  cache_write_price: number | string | null
  cache_write_1h_price?: number | string | null
  cache_write_12h_price?: number | string | null
  cache_read_price: number | string | null
  image_input_price?: number | string | null
  image_output_price?: number | string | null
  image_cache_read_price?: number | string | null
  audio_input_price?: number | string | null
  audio_output_price?: number | string | null
  input_multiplier: number | string | null
  output_multiplier: number | string | null
  cache_write_multiplier: number | string | null
  cache_read_multiplier: number | string | null
  per_request_price: number | string | null
  sort_order: number
}

export interface PricingFormEntry {
  models: string[]
  billing_mode: BillingMode
  rate_multiplier?: number | string | null
  input_price: number | string | null
  output_price: number | string | null
  cache_write_price: number | string | null
  cache_write_1h_price?: number | string | null
  cache_write_12h_price?: number | string | null
  cache_read_price: number | string | null
  fast_multiplier?: number | string | null
  flex_multiplier?: number | string | null
  ultrafast_multiplier?: number | string | null
  reasoning_effort_multipliers?: Record<string, number | string> | null
  image_input_price: number | string | null
  image_output_price: number | string | null
  image_cache_read_price?: number | string | null
  audio_input_price?: number | string | null
  audio_output_price?: number | string | null
  per_request_price: number | string | null
  intervals: IntervalFormEntry[]
  time_pricing: TimePricingFormEntry
}

export interface TimePricingPeriodFormEntry {
  start_time: string
  end_time: string
  multiplier: number | string
}

export interface TimePricingDatePeriodFormEntry {
  start_at: string
  end_at: string
  multiplier: number | string
}

export interface TimePricingFormEntry {
  timezone: string
  weekdays_only: boolean
  periods: TimePricingPeriodFormEntry[]
  date_periods: TimePricingDatePeriodFormEntry[]
}

export const DEFAULT_TIME_PRICING_TIMEZONE = 'Asia/Shanghai'

const CLOCK_TIME = /^(?:[01]\d|2[0-3]):[0-5]\d:[0-5]\d$/
const LEGACY_CLOCK_TIME = /^(?:[01]\d|2[0-3]):[0-5]\d$/
const WALL_DATE_TIME = /^\d{4}-\d{2}-\d{2} \d{2}:\d{2}:\d{2}$/
const TWO_DECIMAL_MULTIPLIER = /^\d+(?:\.\d{1,2})?$/
const timePricingMultiplierFormatter = new Intl.NumberFormat('en-US', {
  useGrouping: false,
  minimumFractionDigits: 2,
  maximumFractionDigits: 2,
})

export function formatTimePricingMultiplier(value: number | string): string {
  return timePricingMultiplierFormatter.format(Number(value))
}

export function isValidTimePricingMultiplier(value: number | string): boolean {
  const multiplier = String(value)
  const numericValue = Number(multiplier)
  return TWO_DECIMAL_MULTIPLIER.test(multiplier) &&
    Number.isFinite(numericValue * 100) && numericValue >= 0.01
}

export const COMMON_TIMEZONES = [
  'UTC', 'Asia/Shanghai', 'Asia/Tokyo', 'Asia/Seoul', 'Asia/Singapore', 'Asia/Kolkata',
  'Australia/Sydney', 'Europe/London', 'Europe/Paris', 'Europe/Berlin',
  'America/New_York', 'America/Chicago', 'America/Denver', 'America/Los_Angeles',
  'America/Toronto', 'America/Sao_Paulo', 'Pacific/Auckland', 'Pacific/Honolulu',
]

export function createDefaultTimePricingForm(): TimePricingFormEntry {
  return { timezone: DEFAULT_TIME_PRICING_TIMEZONE, weekdays_only: false, periods: [], date_periods: [] }
}

export function apiTimePricingToForm(value: ChannelTimePricing | null | undefined): TimePricingFormEntry {
  if (!value) return createDefaultTimePricingForm()
  return {
    timezone: value.timezone || DEFAULT_TIME_PRICING_TIMEZONE,
    weekdays_only: value.weekdays_only === true,
    periods: (value.periods || []).map(period => ({
      start_time: LEGACY_CLOCK_TIME.test(period.start_time) ? `${period.start_time}:00` : period.start_time,
      end_time: LEGACY_CLOCK_TIME.test(period.end_time) ? `${period.end_time}:00` : period.end_time,
      multiplier: formatTimePricingMultiplier(period.multiplier),
    })),
    date_periods: (value.date_periods ?? []).map(period => ({
      start_at: period.start_at?.trim() ?? '',
      end_at: period.end_at?.trim() ?? '',
      multiplier: formatTimePricingMultiplier(period.multiplier),
    })),
  }
}

export function formTimePricingToAPI(value: TimePricingFormEntry | null | undefined): ChannelTimePricing | null {
  if (!value || (!value.periods?.length && !value.date_periods?.length)) return null
  const timezone = typeof value.timezone === 'string' ? value.timezone.trim() : ''
  return {
    timezone,
    weekdays_only: value.weekdays_only === true,
    periods: (value.periods ?? []).map(period => ({
      start_time: period.start_time,
      end_time: period.end_time,
      multiplier: Number(period.multiplier),
    })),
    date_periods: (value.date_periods ?? []).map(period => ({
      start_at: period.start_at.trim(),
      end_at: period.end_at.trim(),
      multiplier: Number(period.multiplier),
    })),
  }
}

export function toDatetimeLocalValue(value: string): string {
  return value.trim().replace(' ', 'T')
}

export function fromDatetimeLocalValue(value: string): string {
  const wallTime = value.trim().replace('T', ' ').replace(/(\d{2}:\d{2}:\d{2})\.0+$/, '$1')
  return /^\d{4}-\d{2}-\d{2} \d{2}:\d{2}$/.test(wallTime) ? `${wallTime}:00` : wallTime
}

function createTimePricingFormatter(timezone: string): Intl.DateTimeFormat | null {
  const zone = timezone.trim()
  if (!zone || zone.toLowerCase() === 'local' || /^[+-]/.test(zone)) return null
  try {
    return new Intl.DateTimeFormat('en-US', { timeZone: zone, timeZoneName: 'longOffset' })
  } catch {
    return null
  }
}

function timezoneOffsetMs(formatter: Intl.DateTimeFormat, at: number): number | null {
  const offset = formatter.formatToParts(at).find(part => part.type === 'timeZoneName')?.value
  if (offset === 'GMT') return 0
  const match = /^GMT([+-])(\d{2}):(\d{2})(?::(\d{2}))?$/.exec(offset ?? '')
  if (!match) return null
  const [, sign, hours, minutes, seconds = '0'] = match
  return (sign === '-' ? -1 : 1) * (Number(hours) * 3600 + Number(minutes) * 60 + Number(seconds)) * 1000
}

function parseZonedDateTime(value: string, formatter: Intl.DateTimeFormat): number | null {
  if (!WALL_DATE_TIME.test(value)) return null
  const iso = `${toDatetimeLocalValue(value)}.000Z`
  const wallTime = Date.parse(iso)
  if (!Number.isFinite(wallTime) || new Date(wallTime).toISOString() !== iso) return null

  const initialOffset = timezoneOffsetMs(formatter, wallTime)
  if (initialOffset === null) return null
  const candidate = wallTime - initialOffset
  const candidateOffset = timezoneOffsetMs(formatter, candidate)
  if (candidateOffset === null) return null
  if (candidateOffset === initialOffset) return candidate

  const adjusted = wallTime - candidateOffset
  return timezoneOffsetMs(formatter, adjusted) === candidateOffset ? adjusted : null
}

export function dateTimeInTimezoneToEpochMs(value: string, timezone: string): number | null {
  const formatter = createTimePricingFormatter(timezone)
  return formatter ? parseZonedDateTime(value.trim(), formatter) : null
}

export function isDatePeriodExpired(
  period: Pick<TimePricingDatePeriodFormEntry, 'end_at'>,
  timezone: string,
  now = new Date(),
): boolean {
  if (!period.end_at.trim()) return false
  const end = dateTimeInTimezoneToEpochMs(period.end_at, timezone)
  return end !== null && end <= now.getTime()
}

export function nextMonthDatePricingCutoff(timezone: string, now = new Date()): string | null {
  const formatter = createTimePricingFormatter(timezone)
  const offset = formatter ? timezoneOffsetMs(formatter, now.getTime()) : null
  if (offset === null) return null
  const local = new Date(now.getTime() + offset)
  local.setUTCMonth(local.getUTCMonth() + 1, 1)
  return `${local.toISOString().slice(0, 10)} 00:00:00`
}

function timeToSeconds(time: string, isEnd: boolean): number {
  if (isEnd && time === '00:00:00') return 24 * 60 * 60
  const [hours, minutes, seconds] = time.split(':').map(Number)
  return hours * 60 * 60 + minutes * 60 + seconds
}

function timePricingValidationMessage(t: TranslateFn, key: string): string {
  return t(`admin.channels.timePricingValidation.${key}`)
}

export function validateTimePricing(value: TimePricingFormEntry, t: TranslateFn): string | null {
  const dailyPeriods = value?.periods ?? []
  const datePeriods = value?.date_periods ?? []
  if (!dailyPeriods.length && !datePeriods.length) return null

  const formatter = createTimePricingFormatter(typeof value.timezone === 'string' ? value.timezone : '')
  if (!formatter) return timePricingValidationMessage(t, 'timezone')

  const periods = [] as { start: number, end: number }[]
  let maxDailyMultiplier = 1
  for (const period of dailyPeriods) {
    if (!CLOCK_TIME.test(period.start_time) || !CLOCK_TIME.test(period.end_time)) {
      return timePricingValidationMessage(t, 'format')
    }
    if (period.start_time === period.end_time) {
      return timePricingValidationMessage(t, 'range')
    }

    const start = timeToSeconds(period.start_time, false)
    const end = timeToSeconds(period.end_time, true)
    if (start >= end) return timePricingValidationMessage(t, 'range')

    if (!isValidTimePricingMultiplier(period.multiplier)) {
      return timePricingValidationMessage(t, 'multiplier')
    }
    maxDailyMultiplier = Math.max(maxDailyMultiplier, Number(period.multiplier))
    periods.push({ start, end })
  }

  if (hasOverlappingTimePeriods(periods)) return timePricingValidationMessage(t, 'overlap')

  const stages: { start: number; end: number }[] = []
  let maxDateMultiplier = 1
  for (const period of datePeriods) {
    const startAt = period.start_at.trim()
    const endAt = period.end_at.trim()
    if (!startAt && !endAt) return timePricingValidationMessage(t, 'dateEmptyBounds')

    const start = startAt ? parseZonedDateTime(startAt, formatter) : -Infinity
    const end = endAt ? parseZonedDateTime(endAt, formatter) : Infinity
    if (start === null || end === null) return timePricingValidationMessage(t, 'dateFormat')
    if (start >= end) return timePricingValidationMessage(t, 'dateRange')
    if (!isValidTimePricingMultiplier(period.multiplier)) return timePricingValidationMessage(t, 'multiplier')
    maxDateMultiplier = Math.max(maxDateMultiplier, Number(period.multiplier))
    stages.push({ start, end })
  }
  if (hasOverlappingTimePeriods(stages)) return timePricingValidationMessage(t, 'dateOverlap')
  if (!Number.isFinite(maxDailyMultiplier * maxDateMultiplier)) {
    return timePricingValidationMessage(t, 'combinedMultiplier')
  }
  return null
}

function hasOverlappingTimePeriods(periods: { start: number; end: number }[]): boolean {
  periods.sort((left, right) => left.start - right.start)
  return periods.some((period, index) => index > 0 && period.start < periods[index - 1].end)
}

export function formatTimezoneOffset(timezone: string, at = new Date()): string {
  try {
    const part = new Intl.DateTimeFormat('en-US', {
      timeZone: timezone,
      timeZoneName: 'shortOffset',
    }).formatToParts(at).find(item => item.type === 'timeZoneName')?.value
    if (!part || part === 'GMT') return 'UTC+00:00'
    const match = /^GMT([+-])(\d{1,2})(?::(\d{2}))?$/.exec(part)
    if (!match) return ''
    return `UTC${match[1]}${match[2].padStart(2, '0')}:${match[3] || '00'}`
  } catch {
    return ''
  }
}

// 价格转换：后端存 per-token，前端显示 per-MTok ($/1M tokens)
const MTOK = 1_000_000

export function toNullableNumber(val: number | string | null | undefined): number | null {
  if (val === null || val === undefined || val === '') return null
  const num = Number(val)
  return isNaN(num) ? null : num
}

export function isValidPositiveMultiplier(val: number | string | null | undefined): boolean {
  if (val === null || val === undefined || val === '') return true
  const multiplier = Number(val)
  return Number.isFinite(multiplier) && multiplier > 0
}

export function formReasoningEffortMultipliersToAPI(
  value: PricingFormEntry['reasoning_effort_multipliers'],
): Record<string, number> | null {
  const entries = Object.entries(value || {})
    .filter(([, multiplier]) => multiplier !== '')
    .map(([effort, multiplier]) => [effort, Number(multiplier)])
  return entries.length ? Object.fromEntries(entries) : null
}

export function validateReasoningEffortMultipliers(
  value: PricingFormEntry['reasoning_effort_multipliers'],
  t: TranslateFn,
): string | null {
  for (const [effort, multiplier] of Object.entries(value || {})) {
    if (!REASONING_EFFORT_LEVELS.some(level => level === effort)) {
      return t('admin.channels.form.reasoningEffortLevelInvalid', { effort })
    }
    if (multiplier !== '' && !isValidPositiveMultiplier(multiplier)) {
      return t('admin.channels.form.reasoningEffortMultiplierPositive', { effort })
    }
  }
  return null
}

/** 前端显示值($/MTok) → 后端存储值(per-token) */
export function mTokToPerToken(val: number | string | null | undefined): number | null {
  const num = toNullableNumber(val)
  return num === null ? null : parseFloat((num / MTOK).toPrecision(10))
}

/** 后端存储值(per-token) → 前端显示值($/MTok) */
export function perTokenToMTok(val: number | null | undefined): number | null {
  if (val === null || val === undefined) return null
  // toPrecision(10) 消除 IEEE 754 浮点乘法精度误差，如 5e-8 * 1e6 = 0.04999...96 → 0.05
  return parseFloat((val * MTOK).toPrecision(10))
}

export function apiIntervalsToForm(intervals: PricingInterval[]): IntervalFormEntry[] {
  return (intervals || []).map(iv => ({
    min_tokens: iv.min_tokens,
    max_tokens: iv.max_tokens,
    tier_label: iv.tier_label || '',
    input_price: perTokenToMTok(iv.input_price),
    output_price: perTokenToMTok(iv.output_price),
    cache_write_price: perTokenToMTok(iv.cache_write_price),
    cache_write_1h_price: perTokenToMTok(iv.cache_write_1h_price),
    cache_write_12h_price: perTokenToMTok(iv.cache_write_12h_price),
    cache_read_price: perTokenToMTok(iv.cache_read_price),
    image_input_price: perTokenToMTok(iv.image_input_price),
    image_output_price: perTokenToMTok(iv.image_output_price),
    image_cache_read_price: perTokenToMTok(iv.image_cache_read_price),
    audio_input_price: perTokenToMTok(iv.audio_input_price),
    audio_output_price: perTokenToMTok(iv.audio_output_price),
    input_multiplier: iv.input_multiplier,
    output_multiplier: iv.output_multiplier,
    cache_write_multiplier: iv.cache_write_multiplier,
    cache_read_multiplier: iv.cache_read_multiplier,
    per_request_price: iv.per_request_price,
    sort_order: iv.sort_order
  }))
}

export function switchPricingEntryBillingMode(
  entry: PricingFormEntry,
  nextMode: BillingMode,
): PricingFormEntry {
  const next: PricingFormEntry = {
    ...entry,
    billing_mode: nextMode,
    intervals: [],
    time_pricing: { ...entry.time_pricing, periods: [], date_periods: [] },
  }
  if (nextMode === 'token') {
    next.per_request_price = null
  } else {
    next.input_price = null
    next.output_price = null
    next.cache_write_price = null
    if ('cache_write_1h_price' in next) next.cache_write_1h_price = null
    if ('cache_write_12h_price' in next) next.cache_write_12h_price = null
    next.cache_read_price = null
    next.image_input_price = null
    next.image_output_price = null
    if ('image_cache_read_price' in next) next.image_cache_read_price = null
    if ('audio_input_price' in next) next.audio_input_price = null
    if ('audio_output_price' in next) next.audio_output_price = null
    if ('fast_multiplier' in next) next.fast_multiplier = null
    if ('flex_multiplier' in next) next.flex_multiplier = null
    if ('ultrafast_multiplier' in next) next.ultrafast_multiplier = null
  }
  return next
}

export function formPricingPricesToAPI(entry: PricingFormEntry) {
  if (entry.billing_mode !== 'token') {
    return {
      input_price: null,
      output_price: null,
      cache_write_price: null,
      cache_write_1h_price: null,
      cache_write_12h_price: null,
      cache_read_price: null,
      image_input_price: null,
      image_output_price: null,
      image_cache_read_price: null,
      audio_input_price: null,
      audio_output_price: null,
      per_request_price: toNullableNumber(entry.per_request_price),
    }
  }
  return {
    input_price: mTokToPerToken(entry.input_price),
    output_price: mTokToPerToken(entry.output_price),
    cache_write_price: mTokToPerToken(entry.cache_write_price),
    cache_write_1h_price: mTokToPerToken(entry.cache_write_1h_price),
    cache_write_12h_price: mTokToPerToken(entry.cache_write_12h_price),
    cache_read_price: mTokToPerToken(entry.cache_read_price),
    image_input_price: mTokToPerToken(entry.image_input_price),
    image_output_price: mTokToPerToken(entry.image_output_price),
    image_cache_read_price: mTokToPerToken(entry.image_cache_read_price ?? null),
    audio_input_price: mTokToPerToken(entry.audio_input_price ?? null),
    audio_output_price: mTokToPerToken(entry.audio_output_price ?? null),
    per_request_price: null,
  }
}

export function formIntervalsToAPI(intervals: IntervalFormEntry[], mode?: BillingMode): PricingInterval[] {
  const tokenOnly = mode === 'token'
  const requestOnly = mode != null && mode !== 'token'
  return (intervals || []).map(iv => ({
    min_tokens: iv.min_tokens,
    max_tokens: iv.max_tokens,
    tier_label: iv.tier_label,
    input_price: requestOnly ? null : mTokToPerToken(iv.input_price),
    output_price: requestOnly ? null : mTokToPerToken(iv.output_price),
    cache_write_price: requestOnly ? null : mTokToPerToken(iv.cache_write_price),
    cache_write_1h_price: requestOnly ? null : mTokToPerToken(iv.cache_write_1h_price),
    cache_write_12h_price: requestOnly ? null : mTokToPerToken(iv.cache_write_12h_price),
    cache_read_price: requestOnly ? null : mTokToPerToken(iv.cache_read_price),
    image_input_price: requestOnly ? null : mTokToPerToken(iv.image_input_price),
    image_output_price: requestOnly ? null : mTokToPerToken(iv.image_output_price),
    image_cache_read_price: requestOnly ? null : mTokToPerToken(iv.image_cache_read_price),
    audio_input_price: requestOnly ? null : mTokToPerToken(iv.audio_input_price),
    audio_output_price: requestOnly ? null : mTokToPerToken(iv.audio_output_price),
    input_multiplier: requestOnly ? null : toNullableNumber(iv.input_multiplier),
    output_multiplier: requestOnly ? null : toNullableNumber(iv.output_multiplier),
    cache_write_multiplier: requestOnly ? null : toNullableNumber(iv.cache_write_multiplier),
    cache_read_multiplier: requestOnly ? null : toNullableNumber(iv.cache_read_multiplier),
    per_request_price: tokenOnly ? null : toNullableNumber(iv.per_request_price),
    sort_order: iv.sort_order
  }))
}

// ── 模型模式冲突检测 ──────────────────────────────────────

interface ModelPattern {
  pattern: string
  prefix: string  // lowercase, 通配符去掉尾部 *
  wildcard: boolean
}

function toModelPattern(model: string): ModelPattern {
  const lower = model.toLowerCase()
  const wildcard = lower.endsWith('*')
  return {
    pattern: model,
    prefix: wildcard ? lower.slice(0, -1) : lower,
    wildcard,
  }
}

function patternsConflict(a: ModelPattern, b: ModelPattern): boolean {
  if (!a.wildcard && !b.wildcard) return a.prefix === b.prefix
  if (a.wildcard && !b.wildcard) return b.prefix.startsWith(a.prefix)
  if (!a.wildcard && b.wildcard) return a.prefix.startsWith(b.prefix)
  // 双通配符：任一前缀是另一前缀的前缀即冲突
  return a.prefix.startsWith(b.prefix) || b.prefix.startsWith(a.prefix)
}

/** 检测模型模式列表中的冲突，返回冲突的两个模式名；无冲突返回 null */
export function findModelConflict(models: string[]): [string, string] | null {
  const patterns = models.map(toModelPattern)
  for (let i = 0; i < patterns.length; i++) {
    for (let j = i + 1; j < patterns.length; j++) {
      if (patternsConflict(patterns[i], patterns[j])) {
        return [patterns[i].pattern, patterns[j].pattern]
      }
    }
  }
  return null
}

// ── 区间校验 ──────────────────────────────────────────────

/** 校验区间列表的合法性，返回错误消息；通过则返回 null
 *
 * mode 决定区间语义：
 * - token：区间是上下文 token 数分段 (min, max]，不能重叠，无上限段必须放最后
 * - per_request / image：区间是按 tier_label 分层（1K/2K/4K 等），后端按 label
 *   匹配，不依赖 min/max，因此跳过重叠 / last-unlimited 校验
 */
export function validateIntervals(
  intervals: IntervalFormEntry[],
  mode: BillingMode,
  t: TranslateFn,
): string | null {
  if (!intervals || intervals.length === 0) return null

  // 按 min_tokens 排序（不修改原数组）
  const sorted = [...intervals].sort((a, b) => a.min_tokens - b.min_tokens)

  for (let i = 0; i < sorted.length; i++) {
    const err = validateSingleInterval(sorted[i], i, t)
    if (err) return err
  }

  // per_request / image 模式按 tier_label 匹配，不做 token 区间重叠校验
  if (mode !== 'token') return null
  return checkIntervalOverlap(sorted, t)
}

function intervalValidationMessage(
  t: TranslateFn,
  key: string,
  params: Record<string, unknown>,
): string {
  return t(`admin.channels.intervalValidation.${key}`, params)
}

function intervalPriceLabel(t: TranslateFn, key: string): string {
  return t(`admin.channels.intervalValidation.price.${key}`)
}

function validateSingleInterval(iv: IntervalFormEntry, idx: number, t: TranslateFn): string | null {
  const index = idx + 1
  if (iv.min_tokens < 0) {
    return intervalValidationMessage(
      t,
      'negativeMin',
      { index, value: iv.min_tokens },
    )
  }
  if (iv.max_tokens != null) {
    if (iv.max_tokens <= 0) {
      return intervalValidationMessage(
        t,
        'maxPositive',
        { index, value: iv.max_tokens },
      )
    }
    if (iv.max_tokens <= iv.min_tokens) {
      return intervalValidationMessage(
        t,
        'maxGreaterThanMin',
        { index, max: iv.max_tokens, min: iv.min_tokens },
      )
    }
  }
  return validateIntervalPrices(iv, idx, t)
}

function validateIntervalPrices(iv: IntervalFormEntry, idx: number, t: TranslateFn): string | null {
  const index = idx + 1
  const prices: [string, number | string | null][] = [
    ['inputPrice', iv.input_price],
    ['outputPrice', iv.output_price],
    ['cacheWritePrice', iv.cache_write_price],
    ['cacheWrite1hPrice', iv.cache_write_1h_price ?? null],
    ['cacheWrite12hPrice', iv.cache_write_12h_price ?? null],
    ['cacheReadPrice', iv.cache_read_price],
    ['imageInputPrice', iv.image_input_price ?? null],
    ['imageOutputPrice', iv.image_output_price ?? null],
    ['imageCacheReadPrice', iv.image_cache_read_price ?? null],
    ['audioInputPrice', iv.audio_input_price ?? null],
    ['audioOutputPrice', iv.audio_output_price ?? null],
    ['perRequestPrice', iv.per_request_price],
  ]
  for (const [key, val] of prices) {
    if (val != null && val !== '' && Number(val) < 0) {
      const field = intervalPriceLabel(t, key)
      return intervalValidationMessage(
        t,
        'negativePrice',
        { index, field },
      )
    }
  }
  const multipliers: [string, number | string | null][] = [
    ['inputMultiplier', iv.input_multiplier],
    ['outputMultiplier', iv.output_multiplier],
    ['cacheWriteMultiplier', iv.cache_write_multiplier],
    ['cacheReadMultiplier', iv.cache_read_multiplier],
  ]
  for (const [key, val] of multipliers) {
    if (!isValidPositiveMultiplier(val)) {
      return intervalValidationMessage(t, 'multiplierPositive', {
        index,
        field: intervalPriceLabel(t, key),
      })
    }
  }
  return null
}

function checkIntervalOverlap(sorted: IntervalFormEntry[], t: TranslateFn): string | null {
  for (let i = 0; i < sorted.length; i++) {
    // 无上限区间必须是最后一个
    if (sorted[i].max_tokens == null && i < sorted.length - 1) {
      return intervalValidationMessage(
        t,
        'unboundedLast',
        { index: i + 1 },
      )
    }
    if (i === 0) continue
    const prev = sorted[i - 1]
    // (min, max] 语义：前一个区间上界 > 当前区间下界则重叠
    if (prev.max_tokens == null || prev.max_tokens > sorted[i].min_tokens) {
      const prevMax = prev.max_tokens == null ? '∞' : String(prev.max_tokens)
      return intervalValidationMessage(
        t,
        'overlap',
        { previousIndex: i, currentIndex: i + 1, previousMax: prevMax, currentMin: sorted[i].min_tokens },
      )
    }
  }
  return null
}

/** 平台对应的模型 tag 样式（背景+文字） */
export function getPlatformTagClass(platform: string): string {
  switch (platform) {
    case 'anthropic': return 'bg-orange-100 text-orange-700 dark:bg-orange-900/30 dark:text-orange-400'
    case 'openai': return 'bg-emerald-100 text-emerald-700 dark:bg-emerald-900/30 dark:text-emerald-400'
    case 'gemini': return 'bg-blue-100 text-blue-700 dark:bg-blue-900/30 dark:text-blue-400'
    case 'antigravity': return 'bg-purple-100 text-purple-700 dark:bg-purple-900/30 dark:text-purple-400'
    case 'grok': return 'bg-slate-100 text-slate-700 dark:bg-slate-800 dark:text-slate-300'
    case 'qwen': return 'bg-violet-100 text-violet-700 dark:bg-violet-900/30 dark:text-violet-400'
    case 'kimi': return 'bg-pink-100 text-pink-700 dark:bg-pink-900/30 dark:text-pink-400'
    case 'zhipu': return 'bg-indigo-100 text-indigo-700 dark:bg-indigo-900/30 dark:text-indigo-400'
    case 'deepseek': return 'bg-teal-100 text-teal-700 dark:bg-teal-900/30 dark:text-teal-400'
    default: return 'bg-gray-100 text-gray-700 dark:bg-gray-900/30 dark:text-gray-400'
  }
}

/** 平台对应的模型文字色（仅 text-*，用于 input/text 场景）— 与 getPlatformTagClass 同色系 */
export function getPlatformTextClass(platform: string): string {
  switch (platform) {
    case 'anthropic': return 'text-orange-700 dark:text-orange-400'
    case 'openai': return 'text-emerald-700 dark:text-emerald-400'
    case 'gemini': return 'text-blue-700 dark:text-blue-400'
    case 'antigravity': return 'text-purple-700 dark:text-purple-400'
    case 'grok': return 'text-slate-700 dark:text-slate-300'
    case 'qwen': return 'text-violet-700 dark:text-violet-400'
    case 'kimi': return 'text-pink-700 dark:text-pink-400'
    case 'zhipu': return 'text-indigo-700 dark:text-indigo-400'
    case 'deepseek': return 'text-teal-700 dark:text-teal-400'
    default: return ''
  }
}
