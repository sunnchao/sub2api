import type { UserTimedOpenItem } from '@/api/benefits'

export type TimedOpenEffectiveStatus =
  | 'open'
  | 'upcoming'
  | 'closed_today'
  | 'blind_box'
  | 'prewarm'
  | 'ended'

export type TimedOpenWindowState = 'ended' | 'active' | 'upcoming'

export interface TimedOpenTodayWindowView {
  startsAt: string
  endsAt: string
  startClock: string
  endClock: string
  spanLabel: string
  crossesFromPrevDay: boolean
  crossesToNextDay: boolean
  state: TimedOpenWindowState
}

export interface TimedOpenNextOpenInfo {
  startsAt: string
  endsAt: string | null
  isTomorrow: boolean
  dateLabel: string
  timeLabel: string
}

export interface TimedOpenViewState {
  effectiveStatus: TimedOpenEffectiveStatus
  hasTodayWindows: boolean
  todayWindows: TimedOpenTodayWindowView[]
  countdownKind: 'close' | 'open' | null
  countdownMs: number
  nextFutureOpen: TimedOpenNextOpenInfo | null
  showDescription: boolean
}

export interface TimedOpenCrossDayLabels {
  prevDay?: string
  nextDay?: string
}

const DEFAULT_TZ = 'Asia/Shanghai'

function toDate(value: number | string): Date {
  return typeof value === 'number' ? new Date(value) : new Date(value)
}

function safeTimezone(tz?: string): string {
  const candidate = (tz || '').trim() || DEFAULT_TZ
  try {
    Intl.DateTimeFormat('en-CA', { timeZone: candidate })
    return candidate
  } catch {
    return DEFAULT_TZ
  }
}

export function localDateKey(msOrIso: number | string, tz?: string): string {
  const date = toDate(msOrIso)
  if (Number.isNaN(date.getTime())) return ''
  return new Intl.DateTimeFormat('en-CA', {
    timeZone: safeTimezone(tz),
    year: 'numeric',
    month: '2-digit',
    day: '2-digit'
  }).format(date)
}

export function addDaysToDateKey(dateKey: string, deltaDays: number): string {
  const match = /^(\d{4})-(\d{2})-(\d{2})$/.exec(dateKey)
  if (!match) return ''
  const year = Number(match[1])
  const month = Number(match[2])
  const day = Number(match[3])
  const utc = new Date(Date.UTC(year, month - 1, day + deltaDays))
  const y = String(utc.getUTCFullYear()).padStart(4, '0')
  const m = String(utc.getUTCMonth() + 1).padStart(2, '0')
  const d = String(utc.getUTCDate()).padStart(2, '0')
  return `${y}-${m}-${d}`
}

export function formatLocalHHMM(msOrIso: number | string, tz?: string): string {
  const date = toDate(msOrIso)
  if (Number.isNaN(date.getTime())) return ''
  return new Intl.DateTimeFormat('en-GB', {
    timeZone: safeTimezone(tz),
    hour: '2-digit',
    minute: '2-digit',
    hourCycle: 'h23'
  }).format(date)
}

export function formatShortDate(msOrIso: number | string, tz?: string): string {
  const key = localDateKey(msOrIso, tz)
  return key ? key.slice(5).replace('-', '/') : ''
}

export function formatPeriodShort(
  startsIso: string,
  endsIso: string,
  tz?: string
): { start: string; end: string } {
  return {
    start: formatShortDate(startsIso, tz),
    end: formatShortDate(endsIso, tz)
  }
}

export function formatDateTimeShort(iso: string, tz?: string): string {
  const dateLabel = formatShortDate(iso, tz)
  const timeLabel = formatLocalHHMM(iso, tz)
  if (!dateLabel || !timeLabel) return ''
  return `${dateLabel} ${timeLabel}`
}

export function formatCountdownDuration(ms: number): string {
  const sec = Math.max(0, Math.floor(ms / 1000))
  const h = Math.floor(sec / 3600)
  const m = Math.floor((sec % 3600) / 60)
  const s = sec % 60
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${pad(h)}:${pad(m)}:${pad(s)}`
}

export function shouldShowTimedOpenDescription(
  item: Pick<UserTimedOpenItem, 'name' | 'description'>
): boolean {
  const desc = (item.description || '').trim()
  if (!desc) return false
  return desc !== (item.name || '').trim()
}

function buildWindowView(
  startsAt: string,
  endsAt: string,
  nowMs: number,
  todayKey: string,
  tz: string,
  labels?: TimedOpenCrossDayLabels
): TimedOpenTodayWindowView | null {
  const startMs = Date.parse(startsAt)
  const endMs = Date.parse(endsAt)
  if (!Number.isFinite(startMs) || !Number.isFinite(endMs) || endMs <= startMs) {
    return null
  }
  const startKey = localDateKey(startMs, tz)
  const endInclusiveKey = localDateKey(endMs - 1, tz)
  const crossesFromPrevDay = Boolean(startKey && todayKey && startKey < todayKey)
  const crossesToNextDay = Boolean(endInclusiveKey && todayKey && endInclusiveKey > todayKey)
  const startClock = formatLocalHHMM(startMs, tz)
  const endClock = formatLocalHHMM(endMs, tz)
  const prevLabel = labels?.prevDay ? `${labels.prevDay} ` : ''
  const nextLabel = labels?.nextDay ? `${labels.nextDay} ` : '+1d '
  const startPart = crossesFromPrevDay ? `${prevLabel}${startClock}` : startClock
  const endPart = crossesToNextDay ? `${nextLabel}${endClock}` : endClock
  const state: TimedOpenWindowState =
    startMs <= nowMs && nowMs < endMs ? 'active' : nowMs >= endMs ? 'ended' : 'upcoming'
  return {
    startsAt,
    endsAt,
    startClock,
    endClock,
    spanLabel: `${startPart}–${endPart}`,
    crossesFromPrevDay,
    crossesToNextDay,
    state
  }
}

export function resolveTimedOpenViewState(
  item: UserTimedOpenItem,
  nowMs: number,
  labels?: TimedOpenCrossDayLabels
): TimedOpenViewState {
  const tz = safeTimezone(item.timezone)
  const todayKey = localDateKey(nowMs, tz)
  const tomorrowKey = addDaysToDateKey(todayKey, 1)
  const showDescription = shouldShowTimedOpenDescription(item)

  const endsAtMs = Date.parse(item.ends_at)
  if (item.status === 'ended' || (Number.isFinite(endsAtMs) && endsAtMs <= nowMs)) {
    return {
      effectiveStatus: 'ended',
      hasTodayWindows: false,
      todayWindows: [],
      countdownKind: null,
      countdownMs: 0,
      nextFutureOpen: null,
      showDescription
    }
  }

  const sortedTodayWindows = (item.today_windows || [])
    .map((w) => buildWindowView(w.starts_at, w.ends_at, nowMs, todayKey, tz, labels))
    .filter((w): w is TimedOpenTodayWindowView => w !== null)
    .sort((a, b) => Date.parse(a.startsAt) - Date.parse(b.startsAt))

  const startsAtMs = Date.parse(item.starts_at)
  if (item.status === 'prewarm' && Number.isFinite(startsAtMs) && startsAtMs > nowMs) {
    return {
      effectiveStatus: 'prewarm',
      hasTodayWindows: item.blind_box ? false : sortedTodayWindows.length > 0,
      todayWindows: item.blind_box ? [] : sortedTodayWindows,
      countdownKind: null,
      countdownMs: 0,
      nextFutureOpen: null,
      showDescription
    }
  }

  // Strict blind-box gate: never leak future timestamps before a window is actually open.
  if (item.blind_box) {
    const activeFromList = sortedTodayWindows.find((w) => w.state === 'active')
    const currentEndMs = item.current_window_ends_at ? Date.parse(item.current_window_ends_at) : NaN
    const isActive =
      item.status === 'open' &&
      ((Number.isFinite(currentEndMs) && currentEndMs > nowMs) || Boolean(activeFromList))
    if (isActive) {
      const targetEndMs =
        Number.isFinite(currentEndMs) && currentEndMs > nowMs
          ? currentEndMs
          : Date.parse(activeFromList!.endsAt)
      return {
        effectiveStatus: 'open',
        hasTodayWindows: Boolean(activeFromList),
        todayWindows: activeFromList ? [activeFromList] : [],
        countdownKind: 'close',
        countdownMs: Math.max(0, targetEndMs - nowMs),
        nextFutureOpen: null,
        showDescription
      }
    }
    return {
      effectiveStatus: 'blind_box',
      hasTodayWindows: false,
      todayWindows: [],
      countdownKind: null,
      countdownMs: 0,
      nextFutureOpen: null,
      showDescription
    }
  }

  // Non-blind-box: check active window first.
  const activeWin = sortedTodayWindows.find((w) => w.state === 'active')
  const currentEndMs = item.current_window_ends_at ? Date.parse(item.current_window_ends_at) : NaN
  if (activeWin || (item.status === 'open' && Number.isFinite(currentEndMs) && currentEndMs > nowMs)) {
    const endMs = activeWin ? Date.parse(activeWin.endsAt) : currentEndMs
    return {
      effectiveStatus: 'open',
      hasTodayWindows: sortedTodayWindows.length > 0,
      todayWindows: sortedTodayWindows,
      countdownKind: 'close',
      countdownMs: Math.max(0, endMs - nowMs),
      nextFutureOpen: null,
      showDescription
    }
  }

  // Next upcoming window starting TODAY (same local date in campaign timezone).
  const upcomingTodayWin = sortedTodayWindows.find(
    (w) => w.state === 'upcoming' && localDateKey(w.startsAt, tz) === todayKey
  )
  const nextStartMs = item.next_window_starts_at ? Date.parse(item.next_window_starts_at) : NaN
  const nextIsToday =
    Number.isFinite(nextStartMs) &&
    nextStartMs > nowMs &&
    localDateKey(nextStartMs, tz) === todayKey

  if (upcomingTodayWin || nextIsToday) {
    const targetStartMs = upcomingTodayWin ? Date.parse(upcomingTodayWin.startsAt) : nextStartMs
    return {
      effectiveStatus: 'upcoming',
      hasTodayWindows: sortedTodayWindows.length > 0,
      todayWindows: sortedTodayWindows,
      countdownKind: 'open',
      countdownMs: Math.max(0, targetStartMs - nowMs),
      nextFutureOpen: null,
      showDescription
    }
  }

  // Otherwise today's windows have either all ended or there are none today.
  let nextFutureOpen: TimedOpenNextOpenInfo | null = null
  if (item.next_window_starts_at && Number.isFinite(nextStartMs) && nextStartMs > nowMs) {
    const targetKey = localDateKey(nextStartMs, tz)
    nextFutureOpen = {
      startsAt: item.next_window_starts_at,
      endsAt: item.next_window_ends_at ?? null,
      isTomorrow: Boolean(targetKey && tomorrowKey && targetKey === tomorrowKey),
      dateLabel: targetKey ? targetKey.slice(5).replace('-', '/') : '',
      timeLabel: formatLocalHHMM(nextStartMs, tz)
    }
  }

  return {
    effectiveStatus: 'closed_today',
    hasTodayWindows: sortedTodayWindows.length > 0,
    todayWindows: sortedTodayWindows,
    countdownKind: null,
    countdownMs: 0,
    nextFutureOpen,
    showDescription
  }
}
