import { describe, expect, it } from 'vitest'
import {
  apiIntervalsToForm,
  apiTimePricingToForm,
  createDefaultTimePricingForm,
  formIntervalsToAPI,
  formPricingPricesToAPI,
  formReasoningEffortMultipliersToAPI,
  formTimePricingToAPI,
  fromDatetimeLocalValue,
  isDatePeriodExpired,
  isValidPositiveMultiplier,
  switchPricingEntryBillingMode,
  toDatetimeLocalValue,
  validateIntervals,
  validateReasoningEffortMultipliers,
  validateTimePricing,
  type IntervalFormEntry,
  type PricingFormEntry,
  type TimePricingDatePeriodFormEntry,
  type TimePricingFormEntry,
  type TimePricingPeriodFormEntry,
} from '../types'

describe('reasoning effort multipliers', () => {
  it('serializes independent overrides without altering their values', () => {
    expect(formReasoningEffortMultipliersToAPI({ none: '0.5', high: 1, max: '3', low: '' }))
      .toEqual({ none: 0.5, high: 1, max: 3 })
  })

  it.each([null, undefined, {}, { max: '' }])('clears empty overrides with null: %j', value => {
    expect(formReasoningEffortMultipliersToAPI(value)).toBeNull()
    expect(validateReasoningEffortMultipliers(value, t)).toBeNull()
  })

  it('accepts supported levels with positive finite multipliers, including discounts', () => {
    expect(validateReasoningEffortMultipliers({
      none: 0.01, minimal: 0.5, low: 1, medium: '1.2', high: 2, xhigh: 2.5, max: 3,
    }, t)).toBeNull()
  })

  it.each([0, -1, Infinity, NaN, 'invalid', 'Infinity'])('rejects invalid multiplier %s', multiplier => {
    expect(validateReasoningEffortMultipliers({ high: multiplier }, t)).toContain('reasoningEffortMultiplierPositive')
  })

  it('rejects unsupported effort keys', () => {
    expect(validateReasoningEffortMultipliers({ unknown: 2 }, t)).toContain('reasoningEffortLevelInvalid')
  })
})

describe('interval multiplier conversion', () => {
  it('round-trips independent OpenAI TTL prices and explicit zero', () => {
    const form = [makeInterval({ cache_write_price: 0, cache_write_12h_price: '1.625' })]
    const serialized = formIntervalsToAPI(form)
    expect(serialized[0]).toMatchObject({ cache_write_price: 0, cache_write_12h_price: 0.000001625 })
    expect(apiIntervalsToForm(serialized)[0]).toMatchObject({ cache_write_price: 0, cache_write_12h_price: 1.625 })
    expect(validateIntervals([makeInterval({ cache_write_12h_price: -1 })], 'token', t)).toContain('negativePrice')
  })

  it('round-trips interval image and audio prices', () => {
    const form = [makeInterval({
      image_input_price: '8',
      image_output_price: 30,
      image_cache_read_price: '2',
      audio_input_price: '40',
      audio_output_price: '50',
    })]
    const serialized = formIntervalsToAPI(form)
    expect(serialized[0]).toMatchObject({
      image_input_price: 0.000008,
      image_output_price: 0.00003,
      image_cache_read_price: 0.000002,
      audio_input_price: 0.00004,
      audio_output_price: 0.00005,
    })
    expect(apiIntervalsToForm(serialized)[0]).toMatchObject({
      image_input_price: 8,
      image_output_price: 30,
      image_cache_read_price: 2,
      audio_input_price: 40,
      audio_output_price: 50,
    })
  })

  it('preserves component multipliers without MTok conversion', () => {
    const form = apiIntervalsToForm([{
      min_tokens: 272000,
      max_tokens: null,
      tier_label: '',
      input_price: null,
      output_price: null,
      cache_write_price: null,
      cache_read_price: null,
      input_multiplier: 2,
      output_multiplier: 1.5,
      cache_write_multiplier: 2,
      cache_read_multiplier: 2,
      per_request_price: null,
      sort_order: 0,
    }])

    expect(form[0].input_multiplier).toBe(2)
    expect(form[0].output_multiplier).toBe(1.5)
    expect(formIntervalsToAPI(form)[0]).toMatchObject({
      input_multiplier: 2,
      output_multiplier: 1.5,
      cache_write_multiplier: 2,
      cache_read_multiplier: 2,
    })
  })
})

describe('positive multiplier validation', () => {
  it('accepts empty and positive values but rejects zero and negative values', () => {
    expect(isValidPositiveMultiplier(null)).toBe(true)
    expect(isValidPositiveMultiplier('')).toBe(true)
    expect(isValidPositiveMultiplier('0.5')).toBe(true)
    expect(isValidPositiveMultiplier(0)).toBe(false)
    expect(isValidPositiveMultiplier(-1)).toBe(false)
  })

  it('rejects a zero interval multiplier', () => {
    expect(validateIntervals([
      makeInterval({ min_tokens: 100, input_multiplier: 0 }),
    ], 'token', t)).toContain('multiplierPositive')
  })
})

function makeInterval(over: Partial<IntervalFormEntry>): IntervalFormEntry {
  return {
    min_tokens: 0,
    max_tokens: null,
    tier_label: '',
    input_price: null,
    output_price: null,
    cache_write_price: null,
    cache_read_price: null,
    input_multiplier: null,
    output_multiplier: null,
    cache_write_multiplier: null,
    cache_read_multiplier: null,
    per_request_price: null,
    sort_order: 0,
    ...over,
  }
}

function t(key: string, params?: Record<string, unknown>): string {
  return `${key}${params ? ` ${JSON.stringify(params)}` : ''}`
}

describe('validateIntervals', () => {
  describe('token mode', () => {
    it('rejects unbounded interval that is not last', () => {
      const intervals: IntervalFormEntry[] = [
        makeInterval({ min_tokens: 0, max_tokens: null, input_price: 1, output_price: 1 }),
        makeInterval({ min_tokens: 200000, max_tokens: 500000, input_price: 2, output_price: 2 }),
      ]
      expect(validateIntervals(intervals, 'token', t)).toContain('unboundedLast')
    })

    it('accepts unbounded interval at the end', () => {
      const intervals: IntervalFormEntry[] = [
        makeInterval({ min_tokens: 0, max_tokens: 200000, input_price: 1, output_price: 1 }),
        makeInterval({ min_tokens: 200000, max_tokens: null, input_price: 2, output_price: 2 }),
      ]
      expect(validateIntervals(intervals, 'token', t)).toBeNull()
    })

    it('rejects overlapping intervals', () => {
      const intervals: IntervalFormEntry[] = [
        makeInterval({ min_tokens: 0, max_tokens: 250000, input_price: 1, output_price: 1 }),
        makeInterval({ min_tokens: 200000, max_tokens: 500000, input_price: 2, output_price: 2 }),
      ]
      expect(validateIntervals(intervals, 'token', t)).toContain('overlap')
    })

    it('rejects unbounded interval in token mode', () => {
      const intervals: IntervalFormEntry[] = [
        makeInterval({ min_tokens: 0, max_tokens: null, input_price: 1, output_price: 1 }),
        makeInterval({ min_tokens: 100, max_tokens: 200, input_price: 2, output_price: 2 }),
      ]
      expect(validateIntervals(intervals, 'token', t)).toContain('unboundedLast')
    })
  })

  describe('image / per_request mode', () => {
    it('allows multiple unbounded tiers identified by label', () => {
      const intervals: IntervalFormEntry[] = [
        makeInterval({ tier_label: '1K', per_request_price: 0.04 }),
        makeInterval({ tier_label: '2K', per_request_price: 0.06 }),
        makeInterval({ tier_label: '4K', per_request_price: 0.08 }),
      ]
      expect(validateIntervals(intervals, 'image', t)).toBeNull()
      expect(validateIntervals(intervals, 'per_request', t)).toBeNull()
    })

    it('still rejects negative prices', () => {
      const intervals: IntervalFormEntry[] = [
        makeInterval({ tier_label: '1K', per_request_price: -1 }),
      ]
      expect(validateIntervals(intervals, 'image', t)).toContain('negativePrice')
    })

    it('still rejects max <= min on a single tier', () => {
      const intervals: IntervalFormEntry[] = [
        makeInterval({ tier_label: '1K', min_tokens: 100, max_tokens: 50, per_request_price: 0.04 }),
      ]
      expect(validateIntervals(intervals, 'image', t)).toContain('maxGreaterThanMin')
    })
  })
})

describe('time pricing', () => {
  it('uses a disabled Shanghai default', () => {
    const form = createDefaultTimePricingForm()
    expect(form).toEqual({ timezone: 'Asia/Shanghai', periods: [], date_periods: [], weekdays_only: false })
    expect(formTimePricingToAPI(form)).toBeNull()
  })

  it('defaults missing API day scope to every day', () => {
    const form = apiTimePricingToForm({
      timezone: 'Asia/Shanghai',
      periods: [{ start_time: '09:00', end_time: '12:00', multiplier: 2 }],
    })
    expect(form.weekdays_only).toBe(false)
    expect(form.date_periods).toEqual([])
  })

  it('round-trips day scope and formats multiplier', () => {
    const form = apiTimePricingToForm({
      timezone: 'Asia/Shanghai',
      weekdays_only: true,
      periods: [{ start_time: '09:00', end_time: '12:00', multiplier: 2 }],
    })
    expect(form.weekdays_only).toBe(true)
    expect(form.periods[0]).toEqual({
      start_time: '09:00:00',
      end_time: '12:00:00',
      multiplier: '2.00',
    })
    expect(formTimePricingToAPI(form)).toEqual({
      timezone: 'Asia/Shanghai',
      weekdays_only: true,
      periods: [{ start_time: '09:00:00', end_time: '12:00:00', multiplier: 2 }],
      date_periods: [],
    })
  })

  it.each([
    ['separated', [{ start_time: '09:00:00', end_time: '12:00:00', multiplier: '2.00' }, { start_time: '14:00:00', end_time: '18:00:00', multiplier: '2.00' }], null],
    ['adjacent', [{ start_time: '09:00:00', end_time: '12:00:00', multiplier: '2.00' }, { start_time: '12:00:00', end_time: '14:00:00', multiplier: '1.50' }], null],
    ['midnight split', [{ start_time: '22:00:00', end_time: '00:00:00', multiplier: '2.00' }, { start_time: '00:00:00', end_time: '02:00:00', multiplier: '2.00' }], null],
    ['overlap by one second', [{ start_time: '09:00:00', end_time: '12:00:00', multiplier: '2.00' }, { start_time: '11:59:59', end_time: '14:00:00', multiplier: '2.00' }], 'overlap'],
    ['cross midnight', [{ start_time: '22:00:00', end_time: '02:00:00', multiplier: '2.00' }], 'range'],
    ['equal midnight', [{ start_time: '00:00:00', end_time: '00:00:00', multiplier: '2.00' }], 'range'],
    ['missing seconds', [{ start_time: '09:00', end_time: '12:00', multiplier: '2.00' }], 'format'],
    ['zero', [{ start_time: '09:00:00', end_time: '12:00:00', multiplier: '0.00' }], 'multiplier'],
    ['three decimals', [{ start_time: '09:00:00', end_time: '12:00:00', multiplier: '1.001' }], 'multiplier'],
  ])('%s', (_name, periods, errorKey) => {
    const result = validateTimePricing({
      ...createDefaultTimePricingForm(),
      timezone: 'Asia/Shanghai',
      periods: periods as TimePricingPeriodFormEntry[],
    }, t)
    if (errorKey === null) expect(result).toBeNull()
    else expect(result).toContain(String(errorKey))
  })

  it('rejects non-IANA timezone', () => {
    expect(validateTimePricing({
      ...createDefaultTimePricingForm(),
      timezone: 'UTC+8',
      periods: [{ start_time: '09:00:00', end_time: '12:00:00', multiplier: '2.00' }],
    }, t)).toContain('timezone')
  })

  it.each([
    ['missing', undefined],
    ['blank', '   '],
  ])('rejects a %s timezone without throwing during conversion', (_name, timezone) => {
    const form = {
      timezone,
      periods: [{ start_time: '09:00:00', end_time: '12:00:00', multiplier: '2.00' }],
    } as unknown as TimePricingFormEntry

    expect(validateTimePricing(form, t)).toContain('timezone')
    expect(() => formTimePricingToAPI(form)).not.toThrow()
    expect(formTimePricingToAPI(form)?.timezone).toBe('')
  })
})

describe('date stage pricing', () => {
  const cutoff = '2027-01-01 00:00:00'
  const before: TimePricingDatePeriodFormEntry = { start_at: '', end_at: cutoff, multiplier: '0.50' }
  const after: TimePricingDatePeriodFormEntry = { start_at: cutoff, end_at: '', multiplier: '2.00' }

  it('round-trips date-only pricing with open bounds and numeric multipliers', () => {
    const form = apiTimePricingToForm({
      timezone: 'America/Los_Angeles',
      periods: [],
      date_periods: [{ end_at: cutoff, multiplier: 0.5 }, { start_at: cutoff, multiplier: 2 }],
    })
    expect(form.date_periods).toEqual([before, after])
    expect(formTimePricingToAPI(form)).toEqual({
      timezone: 'America/Los_Angeles',
      weekdays_only: false,
      periods: [],
      date_periods: [{ start_at: '', end_at: cutoff, multiplier: 0.5 }, { start_at: cutoff, end_at: '', multiplier: 2 }],
    })
  })

  it('round-trips a large finite API multiplier in plain decimal notation', () => {
    const config = {
      timezone: 'Asia/Shanghai',
      weekdays_only: false,
      periods: [],
      date_periods: [{ start_at: '', end_at: cutoff, multiplier: 1e21 }],
    }
    const form = apiTimePricingToForm(config)
    expect(form.date_periods[0].multiplier).toBe('1000000000000000000000.00')
    expect(validateTimePricing(form, t)).toBeNull()
    expect(formTimePricingToAPI(form)).toEqual(config)
  })

  it.each([
    ['', ''],
    [cutoff, '2027-01-01T00:00:00'],
    ['2027-01-01 00:00:30', '2027-01-01T00:00:30'],
  ])('converts between native values and wall time %s', (wallTime, nativeValue) => {
    expect(toDatetimeLocalValue(wallTime)).toBe(nativeValue)
    expect(fromDatetimeLocalValue(nativeValue)).toBe(wallTime)
  })

  it('normalizes minute-only native values', () => {
    expect(fromDatetimeLocalValue('2027-01-01T00:00')).toBe(cutoff)
  })

  const validationCases: { name: string; dates: TimePricingDatePeriodFormEntry[]; error?: string }[] = [
    { name: 'open start', dates: [before] },
    { name: 'open end', dates: [after] },
    { name: 'adjacent stages out of order', dates: [after, before] },
    { name: 'three stages', dates: [
      { ...before, end_at: '2026-12-01 00:00:00' },
      { ...before, start_at: '2026-12-01 00:00:00', multiplier: 0.75 },
      after,
    ] },
    { name: 'history', dates: [{ ...before, start_at: '2025-01-01 00:00:00', end_at: '2025-02-01 00:00:00' }] },
    { name: 'both bounds empty', dates: [{ ...before, start_at: ' ', end_at: '' }], error: 'dateEmptyBounds' },
    { name: 'missing seconds', dates: [{ ...before, end_at: '2027-01-01 00:00' }], error: 'dateFormat' },
    { name: 'invalid calendar date', dates: [{ ...before, end_at: '2026-02-30 00:00:00' }], error: 'dateFormat' },
    { name: 'nonexistent DST time', dates: [{ ...before, end_at: '2026-03-08 02:30:00' }], error: 'dateFormat' },
    { name: 'equal bounds', dates: [{ ...before, start_at: cutoff }], error: 'dateRange' },
    { name: 'reversed bounds', dates: [{ ...before, start_at: '2027-01-01 00:00:01' }], error: 'dateRange' },
    { name: 'two open starts', dates: [before, before], error: 'dateOverlap' },
    { name: 'two open ends', dates: [after, after], error: 'dateOverlap' },
    { name: 'overlap by one second', dates: [{ ...before, end_at: '2027-01-01 00:00:01' }, after], error: 'dateOverlap' },
    { name: 'zero multiplier', dates: [{ ...before, multiplier: 0 }], error: 'multiplier' },
    { name: 'three decimal places', dates: [{ ...before, multiplier: '1.005' }], error: 'multiplier' },
  ]

  it.each(validationCases)('validates $name alongside daily pricing', ({ dates, error }) => {
    const form = {
      ...createDefaultTimePricingForm(),
      timezone: 'America/Los_Angeles',
      periods: [{ start_time: '09:00:00', end_time: '12:00:00', multiplier: 2 }],
      date_periods: dates,
    }
    expect(validateTimePricing(form, t)).toBe(error ? `admin.channels.timePricingValidation.${error}` : null)
  })

  it.each(['', 'Local', '+08:00', 'UTC+8'])('rejects a non-IANA zone %j for date-only pricing', timezone => {
    expect(validateTimePricing({
      ...createDefaultTimePricingForm(), timezone, date_periods: [before],
    }, t)).toContain('timezone')
  })

  it('rejects date and daily multipliers whose product would overflow', () => {
    const multiplier = `1${'0'.repeat(160)}`
    const form = {
      ...createDefaultTimePricingForm(),
      periods: [{ start_time: '09:00:00', end_time: '12:00:00', multiplier }],
      date_periods: [{ ...before, multiplier }],
    }
    expect(validateTimePricing({ ...form, date_periods: [] }, t)).toBeNull()
    expect(validateTimePricing({ ...form, periods: [] }, t)).toBeNull()
    expect(validateTimePricing(form, t)).toBe('admin.channels.timePricingValidation.combinedMultiplier')
  })

  it('recognizes expiry at the configured zone boundary and keeps open ends active', () => {
    const justBefore = new Date('2027-01-01T07:59:59Z')
    const cutoffAt = new Date('2027-01-01T08:00:00Z')
    expect(isDatePeriodExpired(before, 'America/Los_Angeles', justBefore)).toBe(false)
    expect(isDatePeriodExpired(before, 'America/Los_Angeles', cutoffAt)).toBe(true)
    expect(isDatePeriodExpired(after, 'America/Los_Angeles', cutoffAt)).toBe(false)
  })

  it('uses the same repeated DST hour as billing for the date cutoff', () => {
    const pacific = { ...before, end_at: '2026-11-01 01:30:00' }
    const berlin = { ...before, end_at: '2026-10-25 02:30:00' }
    expect(isDatePeriodExpired(pacific, 'America/Los_Angeles', new Date('2026-11-01T08:29:59Z'))).toBe(false)
    expect(isDatePeriodExpired(pacific, 'America/Los_Angeles', new Date('2026-11-01T08:30:00Z'))).toBe(true)
    expect(isDatePeriodExpired(berlin, 'Europe/Berlin', new Date('2026-10-25T01:29:59Z'))).toBe(false)
    expect(isDatePeriodExpired(berlin, 'Europe/Berlin', new Date('2026-10-25T01:30:00Z'))).toBe(true)
  })
})

describe('billing mode field sanitization', () => {
  function makeEntry(overrides: Partial<PricingFormEntry> = {}): PricingFormEntry {
    return {
      models: ['gemini-3.8-flash-c'],
      billing_mode: 'token',
      rate_multiplier: '4',
      input_price: '0.75',
      output_price: '3.75',
      cache_write_price: '0',
      cache_write_1h_price: '1',
      cache_write_12h_price: '2',
      cache_read_price: '0.075',
      fast_multiplier: '1.5',
      flex_multiplier: '0.8',
      ultrafast_multiplier: '2',
      reasoning_effort_multipliers: { high: '1.5' },
      image_input_price: '8',
      image_output_price: '30',
      image_cache_read_price: '2',
      audio_input_price: '4',
      audio_output_price: '16',
      per_request_price: '0.08',
      intervals: [],
      time_pricing: createDefaultTimePricingForm(),
      ...overrides,
    }
  }

  it('clears token-only prices and multipliers when switching to per_request / image / video', () => {
    const switched = switchPricingEntryBillingMode(makeEntry(), 'per_request')
    expect(switched.billing_mode).toBe('per_request')
    expect(switched.rate_multiplier).toBe('4')
    expect(switched.reasoning_effort_multipliers).toEqual({ high: '1.5' })
    expect(switched.input_price).toBeNull()
    expect(switched.output_price).toBeNull()
    expect(switched.cache_write_price).toBeNull()
    expect(switched.cache_write_1h_price).toBeNull()
    expect(switched.cache_write_12h_price).toBeNull()
    expect(switched.cache_read_price).toBeNull()
    expect(switched.image_input_price).toBeNull()
    expect(switched.image_output_price).toBeNull()
    expect(switched.image_cache_read_price).toBeNull()
    expect(switched.audio_input_price).toBeNull()
    expect(switched.audio_output_price).toBeNull()
    expect(switched.fast_multiplier).toBeNull()
    expect(switched.flex_multiplier).toBeNull()
    expect(switched.ultrafast_multiplier).toBeNull()
  })

  it('clears per_request_price when switching back to token mode', () => {
    const switched = switchPricingEntryBillingMode(makeEntry({ billing_mode: 'per_request', per_request_price: '0.16' }), 'token')
    expect(switched.billing_mode).toBe('token')
    expect(switched.per_request_price).toBeNull()
  })

  it('strips irrelevant mode fields when serializing entries and intervals to API', () => {
    expect(formPricingPricesToAPI(makeEntry({ billing_mode: 'per_request', per_request_price: '0.08' }))).toEqual({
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
      per_request_price: 0.08,
    })

    expect(formPricingPricesToAPI(makeEntry({ billing_mode: 'token', per_request_price: '0.08' }))).toMatchObject({
      input_price: 7.5e-7,
      output_price: 3.75e-6,
      per_request_price: null,
    })

    const interval: IntervalFormEntry = {
      min_tokens: 0, max_tokens: null, tier_label: '1K',
      input_price: '5', output_price: '30', cache_write_price: null, cache_read_price: null,
      input_multiplier: '2', output_multiplier: null, cache_write_multiplier: null, cache_read_multiplier: null,
      per_request_price: '0.04', sort_order: 0,
    }
    expect(formIntervalsToAPI([interval], 'per_request')[0]).toMatchObject({
      input_price: null, output_price: null, input_multiplier: null, per_request_price: 0.04,
    })
    expect(formIntervalsToAPI([interval], 'token')[0]).toMatchObject({
      input_price: 5e-6, output_price: 3e-5, input_multiplier: 2, per_request_price: null,
    })
  })
})
