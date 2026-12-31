import { describe, expect, it } from 'vitest'
import type { UserTimedOpenItem } from '@/api/benefits'
import {
  formatCountdownDuration,
  formatDateTimeShort,
  formatPeriodShort,
  resolveTimedOpenViewState,
  shouldShowTimedOpenDescription
} from '../timedOpen'

function makeItem(overrides: Partial<UserTimedOpenItem> = {}): UserTimedOpenItem {
  return {
    campaign_id: 1,
    name: 'Codex 福利特惠',
    description: 'Codex 福利特惠',
    group_id: 11,
    group_name: 'Codex Plus',
    group_platform: 'openai',
    rate_multiplier: 0.25,
    timezone: 'Asia/Shanghai',
    visibility_mode: 'advance_preview',
    blind_box: false,
    status: 'upcoming',
    starts_at: '2026-12-31T08:27:00Z',
    ends_at: '2027-01-07T08:27:00Z',
    allow_prebind: true,
    can_bind_now: true,
    already_permanent: false,
    eligible: true,
    current_window_ends_at: null,
    next_window_starts_at: null,
    next_window_ends_at: null,
    today_windows: [],
    bound_key_ids: [],
    bound_key_names: [],
    ...overrides
  }
}

describe('timedOpen utils', () => {
  it('resolves ended today window with tomorrow opening as closed_today instead of upcoming', () => {
    const nowMs = Date.parse('2026-12-31T17:20:41+08:00')
    const item = makeItem({
      // Even if a legacy backend sends status='upcoming', frontend stays truthful.
      status: 'upcoming',
      today_windows: [
        {
          starts_at: '2026-12-31T16:27:00+08:00',
          ends_at: '2026-12-31T17:00:00+08:00'
        }
      ],
      next_window_starts_at: '2027-01-01T11:00:00+08:00',
      next_window_ends_at: '2027-01-01T12:00:00+08:00'
    })

    const view = resolveTimedOpenViewState(item, nowMs)
    expect(view.effectiveStatus).toBe('closed_today')
    expect(view.countdownKind).toBeNull()
    expect(view.countdownMs).toBe(0)
    expect(view.hasTodayWindows).toBe(true)
    expect(view.todayWindows).toHaveLength(1)
    expect(view.todayWindows[0].state).toBe('ended')
    expect(view.todayWindows[0].spanLabel).toBe('16:27–17:00')
    expect(view.nextFutureOpen).toEqual({
      startsAt: '2027-01-01T11:00:00+08:00',
      endsAt: '2027-01-01T12:00:00+08:00',
      isTomorrow: true,
      dateLabel: '01/01',
      timeLabel: '11:00'
    })
    expect(view.showDescription).toBe(false)
  })

  it('distinguishes ended, active, and upcoming states across multiple today windows', () => {
    const nowMs = Date.parse('2026-12-31T17:20:41+08:00')
    const item = makeItem({
      status: 'open',
      current_window_ends_at: '2026-12-31T18:30:00+08:00',
      today_windows: [
        { starts_at: '2026-12-31T20:00:00+08:00', ends_at: '2026-12-31T21:00:00+08:00' },
        { starts_at: '2026-12-31T10:00:00+08:00', ends_at: '2026-12-31T12:00:00+08:00' },
        { starts_at: '2026-12-31T16:30:00+08:00', ends_at: '2026-12-31T18:30:00+08:00' }
      ]
    })

    const view = resolveTimedOpenViewState(item, nowMs)
    expect(view.effectiveStatus).toBe('open')
    expect(view.countdownKind).toBe('close')
    expect(view.countdownMs).toBe(Date.parse('2026-12-31T18:30:00+08:00') - nowMs)
    expect(view.todayWindows.map((w) => [w.spanLabel, w.state])).toEqual([
      ['10:00–12:00', 'ended'],
      ['16:30–18:30', 'active'],
      ['20:00–21:00', 'upcoming']
    ])
  })

  it('reports upcoming with open countdown only when next window starts today', () => {
    const nowMs = Date.parse('2026-12-31T17:20:41+08:00')
    const item = makeItem({
      status: 'upcoming',
      today_windows: [
        { starts_at: '2026-12-31T19:00:00+08:00', ends_at: '2026-12-31T21:00:00+08:00' }
      ],
      next_window_starts_at: '2026-12-31T19:00:00+08:00',
      next_window_ends_at: '2026-12-31T21:00:00+08:00'
    })

    const view = resolveTimedOpenViewState(item, nowMs)
    expect(view.effectiveStatus).toBe('upcoming')
    expect(view.countdownKind).toBe('open')
    expect(view.countdownMs).toBe(Date.parse('2026-12-31T19:00:00+08:00') - nowMs)
    expect(view.todayWindows[0].state).toBe('upcoming')
  })

  it('handles no windows today with a future date open more than one day away', () => {
    const nowMs = Date.parse('2026-12-31T17:20:41+08:00')
    const item = makeItem({
      status: 'closed_today',
      today_windows: [],
      next_window_starts_at: '2027-01-03T10:00:00+08:00',
      next_window_ends_at: '2027-01-03T12:00:00+08:00'
    })

    const view = resolveTimedOpenViewState(item, nowMs)
    expect(view.effectiveStatus).toBe('closed_today')
    expect(view.hasTodayWindows).toBe(false)
    expect(view.todayWindows).toEqual([])
    expect(view.nextFutureOpen).toEqual({
      startsAt: '2027-01-03T10:00:00+08:00',
      endsAt: '2027-01-03T12:00:00+08:00',
      isTomorrow: false,
      dateLabel: '01/03',
      timeLabel: '10:00'
    })
  })

  it('never leaks timestamps in blind-box mode before opening, and shows close countdown while open', () => {
    const nowMs = Date.parse('2026-12-31T17:20:41+08:00')
    const closedBlind = makeItem({
      blind_box: true,
      visibility_mode: 'blind_box',
      status: 'blind_box',
      today_windows: [
        { starts_at: '2026-12-31T19:00:00+08:00', ends_at: '2026-12-31T20:00:00+08:00' }
      ],
      next_window_starts_at: '2026-12-31T19:00:00+08:00',
      next_window_ends_at: '2026-12-31T20:00:00+08:00'
    })
    const closedView = resolveTimedOpenViewState(closedBlind, nowMs)
    expect(closedView.effectiveStatus).toBe('blind_box')
    expect(closedView.todayWindows).toEqual([])
    expect(closedView.nextFutureOpen).toBeNull()
    expect(closedView.countdownKind).toBeNull()

    const openBlind = makeItem({
      blind_box: true,
      visibility_mode: 'blind_box',
      status: 'open',
      current_window_ends_at: '2026-12-31T18:00:00+08:00',
      today_windows: [
        { starts_at: '2026-12-31T17:00:00+08:00', ends_at: '2026-12-31T18:00:00+08:00' }
      ]
    })
    const openView = resolveTimedOpenViewState(openBlind, nowMs)
    expect(openView.effectiveStatus).toBe('open')
    expect(openView.countdownKind).toBe('close')
    expect(openView.todayWindows).toHaveLength(1)
  })

  it('handles prewarm, cross-midnight markers, description dedupe, and short formatters', () => {
    const nowMs = Date.parse('2026-12-31T17:20:41+08:00')
    const prewarm = makeItem({
      status: 'prewarm',
      starts_at: '2027-01-01T10:00:00+08:00',
      ends_at: '2027-01-08T10:00:00+08:00'
    })
    expect(resolveTimedOpenViewState(prewarm, nowMs).effectiveStatus).toBe('prewarm')

    const cross = makeItem({
      status: 'open',
      current_window_ends_at: '2027-01-01T02:00:00+08:00',
      today_windows: [
        { starts_at: '2026-12-31T23:00:00+08:00', ends_at: '2027-01-01T02:00:00+08:00' }
      ]
    })
    const crossView = resolveTimedOpenViewState(cross, Date.parse('2026-12-31T23:30:00+08:00'), {
      prevDay: '昨日',
      nextDay: '次日'
    })
    expect(crossView.todayWindows[0].crossesToNextDay).toBe(true)
    expect(crossView.todayWindows[0].spanLabel).toBe('23:00–次日 02:00')

    expect(shouldShowTimedOpenDescription({ name: 'Test', description: '' })).toBe(false)
    expect(shouldShowTimedOpenDescription({ name: 'Test', description: '  Test  ' })).toBe(false)
    expect(shouldShowTimedOpenDescription({ name: 'Test', description: 'Special note' })).toBe(true)
    expect(formatPeriodShort('2026-12-31T08:27:00Z', '2027-01-07T08:27:00Z', 'Asia/Shanghai')).toEqual({
      start: '12/31',
      end: '01/07'
    })
    expect(formatDateTimeShort('2027-01-01T02:00:00Z', 'Asia/Shanghai')).toBe('01/01 10:00')
    expect(formatCountdownDuration(3661_000)).toBe('01:01:01')
  })
})
