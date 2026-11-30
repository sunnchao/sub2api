import { mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import TimePricingSection from '../TimePricingSection.vue'
import { createDefaultTimePricingForm, type TimePricingFormEntry } from '../types'

vi.mock('vue-i18n', async importOriginal => ({
  ...await importOriginal<typeof import('vue-i18n')>(),
  useI18n: () => ({ t: (key: string) => key }),
}))

const SelectStub = {
  name: 'Select',
  props: ['modelValue', 'options'],
  emits: ['update:modelValue'],
  template: '<button type="button" v-bind="$attrs" />',
}

describe('TimePricingSection', () => {
  beforeEach(() => {
    vi.clearAllMocks()
  })

  it('offers every-day and weekdays-only scopes', async () => {
    const value = createDefaultTimePricingForm()
    const wrapper = mount(TimePricingSection, {
      props: { modelValue: value },
      global: { stubs: { Select: SelectStub, Icon: true } },
    })

    const selects = wrapper.findAllComponents(SelectStub)
    expect(selects).toHaveLength(2)
    expect(selects[1].props('modelValue')).toBe(false)
    expect(selects[1].props('options')).toEqual([
      { value: false, label: 'admin.channels.form.timePricingEveryDay' },
      { value: true, label: 'admin.channels.form.timePricingWeekdaysOnly' },
    ])

    selects[1].vm.$emit('update:modelValue', true)
    expect(wrapper.emitted('update:modelValue')?.[0]?.[0]).toEqual({
      ...value,
      weekdays_only: true,
    })
  })

  it('adds a neutral period immutably', async () => {
    const value = createDefaultTimePricingForm()
    const wrapper = mount(TimePricingSection, {
      props: { modelValue: value },
      global: { stubs: { Select: SelectStub, Icon: true } },
    })

    await wrapper.get('[data-testid="add-time-period"]').trigger('click')

    expect(wrapper.emitted('update:modelValue')?.[0]?.[0]).toEqual({
      ...value,
      periods: [{ start_time: '', end_time: '', multiplier: '1.00' }],
    })
    expect(value.periods).toHaveLength(0)
  })

  it('removes without mutating props', async () => {
    const value = {
      ...createDefaultTimePricingForm(),
      periods: [{ start_time: '09:00:00', end_time: '12:00:00', multiplier: '2.00' }],
    }
    const wrapper = mount(TimePricingSection, {
      props: { modelValue: value },
      global: { stubs: { Select: SelectStub, Icon: true } },
    })

    const removeButton = wrapper.get('[data-testid="remove-time-period-0"]')
    expect(removeButton.attributes('title')).toBe('admin.channels.form.removeTimePeriod')
    expect(removeButton.attributes('aria-label')).toBe('admin.channels.form.removeTimePeriod')
    await removeButton.trigger('click')

    expect(wrapper.emitted('update:modelValue')?.[0]?.[0]).toEqual({
      ...value,
      periods: [],
    })
    expect(value.periods).toHaveLength(1)
  })

  it('uses locale-independent 24-hour second inputs', () => {
    const value = {
      ...createDefaultTimePricingForm(),
      periods: [{ start_time: '09:00:00', end_time: '12:00:00', multiplier: '2.00' }],
    }
    const wrapper = mount(TimePricingSection, {
      props: { modelValue: value },
      global: { stubs: { Select: SelectStub, Icon: true } },
    })

    const timeInputs = wrapper.findAll('input[inputmode="numeric"]')
    expect(timeInputs).toHaveLength(2)
    expect(timeInputs.every(input => input.attributes('type') === 'text')).toBe(true)
    expect(timeInputs.every(input => input.attributes('maxlength') === '8')).toBe(true)
    expect(timeInputs.every(input => input.attributes('placeholder') === 'HH:mm:ss')).toBe(true)
  })

  it('updates the timezone and normalizes full-width colons immutably', async () => {
    const value = {
      ...createDefaultTimePricingForm(),
      periods: [{ start_time: '09:00:00', end_time: '12:00:00', multiplier: '2.00' }],
    }
    const wrapper = mount(TimePricingSection, {
      props: { modelValue: value },
      global: { stubs: { Select: SelectStub, Icon: true } },
    })

    wrapper.getComponent(SelectStub).vm.$emit('update:modelValue', 'Europe/London')
    await wrapper.get('input').setValue('10：30：15')

    expect(wrapper.emitted('update:modelValue')?.[0]?.[0]).toEqual({
      ...value,
      timezone: 'Europe/London',
    })
    expect(wrapper.emitted('update:modelValue')?.[1]?.[0]).toEqual({
      ...value,
      periods: [{ ...value.periods[0], start_time: '10:30:15' }],
    })
    expect(value).toEqual({
      ...createDefaultTimePricingForm(),
      periods: [{ start_time: '09:00:00', end_time: '12:00:00', multiplier: '2.00' }],
    })
  })

  it('normalizes 24:00:00 to 00:00:00', async () => {
    const value = {
      ...createDefaultTimePricingForm(),
      periods: [{ start_time: '09:00:00', end_time: '12:00:00', multiplier: '2.00' }],
    }
    const wrapper = mount(TimePricingSection, {
      props: { modelValue: value },
      global: { stubs: { Select: SelectStub, Icon: true } },
    })

    await wrapper.get('input').setValue('24:00:00')

    expect(wrapper.emitted('update:modelValue')?.[0]?.[0]).toEqual({
      ...value,
      periods: [{ ...value.periods[0], start_time: '00:00:00' }],
    })
  })

  it('formats only a valid positive multiplier on blur', async () => {
    const value = {
      ...createDefaultTimePricingForm(),
      periods: [{ start_time: '09:00:00', end_time: '12:00:00', multiplier: '2' }],
    }
    const wrapper = mount(TimePricingSection, {
      props: { modelValue: value },
      global: { stubs: { Select: SelectStub, Icon: true } },
    })

    const multiplier = wrapper.get('input[type="number"]')
    expect(multiplier.attributes('min')).toBe('0.01')
    expect(multiplier.attributes('step')).toBe('0.01')
    await multiplier.trigger('blur')

    expect(wrapper.emitted('update:modelValue')?.[0]?.[0]).toEqual({
      ...value,
      periods: [{ ...value.periods[0], multiplier: '2.00' }],
    })

  })

  it.each(['1.234', '1e2', '.5'])('keeps invalid multiplier %s unchanged on blur', async invalid => {
    const value = {
      ...createDefaultTimePricingForm(),
      periods: [{ start_time: '09:00:00', end_time: '12:00:00', multiplier: invalid }],
    }
    const wrapper = mount(TimePricingSection, {
      props: { modelValue: value },
      global: { stubs: { Select: SelectStub, Icon: true } },
    })

    await wrapper.get('input[type="number"]').trigger('blur')

    expect(wrapper.emitted('update:modelValue')).toBeUndefined()
    expect(value.periods[0].multiplier).toBe(invalid)
  })

  it('uses unique input ids across component instances', () => {
    const value = {
      ...createDefaultTimePricingForm(),
      periods: [{ start_time: '09:00:00', end_time: '12:00:00', multiplier: '2.00' }],
      date_periods: [{ start_at: '', end_at: '2027-01-01 00:00:00', multiplier: '0.50' }],
    }
    const wrapper = mount({
      components: { TimePricingSection },
      data: () => ({ first: value, second: value }),
      template: `
        <div>
          <TimePricingSection v-model="first" />
          <TimePricingSection v-model="second" />
        </div>
      `,
    }, {
      global: { stubs: { Select: SelectStub, Icon: true } },
    })

    const ids = wrapper.findAll('input').map(input => input.attributes('id'))
    expect(ids).toHaveLength(12)
    expect(new Set(ids).size).toBe(ids.length)
  })
})

describe('TimePricingSection date stages', () => {
  const cutoff = '2027-01-01 00:00:00'
  const promotion = { start_at: '', end_at: cutoff, multiplier: '0.50' }
  const standard = { start_at: cutoff, end_at: '', multiplier: '1.00' }

  function mountSection(value: TimePricingFormEntry) {
    return mount(TimePricingSection, {
      props: { modelValue: value },
      global: { stubs: { Select: SelectStub, Icon: true } },
    })
  }

  afterEach(() => vi.useRealTimers())

  it('adds a neutral date stage without mutating props', async () => {
    const value = createDefaultTimePricingForm()
    const wrapper = mountSection(value)
    await wrapper.get('[data-testid="add-date-period"]').trigger('click')
    expect(wrapper.emitted('update:modelValue')?.[0]?.[0]).toEqual({
      ...value, date_periods: [{ start_at: '', end_at: '', multiplier: '1.00' }],
    })
    expect(value.date_periods).toEqual([])
  })

  it('splits two open stages at next month in the configured zone and disables repeat insertion', async () => {
    vi.useFakeTimers()
    vi.setSystemTime(new Date('2026-12-01T02:00:00Z'))
    const value = { ...createDefaultTimePricingForm(), timezone: 'America/Los_Angeles' }
    const wrapper = mountSection(value)
    const split = wrapper.get('[data-testid="split-date-periods"]')
    expect(split.attributes('disabled')).toBeUndefined()
    await split.trigger('click')
    const update = wrapper.emitted('update:modelValue')?.[0]?.[0] as TimePricingFormEntry
    expect(update.date_periods).toEqual([
      { start_at: '', end_at: '2026-12-01 00:00:00', multiplier: '1.00' },
      { start_at: '2026-12-01 00:00:00', end_at: '', multiplier: '1.00' },
    ])
    expect(value.date_periods).toEqual([])
    await wrapper.setProps({ modelValue: update })
    expect(split.attributes('disabled')).toBeDefined()
    expect(split.attributes('title')).toBe('admin.channels.form.splitDatePeriodsDisabled')
    await split.trigger('click')
    expect(wrapper.emitted('update:modelValue')).toHaveLength(1)
  })

  it('preserves seconds in native inputs and clears either open bound immutably', async () => {
    const value = { ...createDefaultTimePricingForm(), date_periods: [{ ...promotion, end_at: '2027-01-01 00:00:30' }] }
    const wrapper = mountSection(value)
    const [start, end] = wrapper.findAll<HTMLInputElement>('input[type="datetime-local"]')
    expect(start.attributes('step')).toBe('1')
    expect(end.element.value.replace(/\.000$/, '')).toBe('2027-01-01T00:00:30')
    await start.setValue('2026-12-01T12:34')
    const update = wrapper.emitted('update:modelValue')?.[0]?.[0] as TimePricingFormEntry
    expect(update.date_periods[0].start_at).toBe('2026-12-01 12:34:00')
    await wrapper.setProps({ modelValue: update })

    await end.setValue('2027-01-01T00:00:45')
    const updatedEnd = wrapper.emitted('update:modelValue')?.[1]?.[0] as TimePricingFormEntry
    expect(updatedEnd.date_periods[0].end_at).toBe('2027-01-01 00:00:45')
    await wrapper.setProps({ modelValue: updatedEnd })

    await wrapper.get('button[aria-label="admin.channels.form.clearDatePeriodEnd"]').trigger('click')
    const cleared = wrapper.emitted('update:modelValue')?.[2]?.[0] as TimePricingFormEntry
    expect(cleared.date_periods[0]).toEqual({ ...promotion, start_at: '2026-12-01 12:34:00', end_at: '' })
    expect(value.date_periods[0]).toEqual({ ...promotion, end_at: '2027-01-01 00:00:30' })
  })

  it('removes a date stage without mutating other rows', async () => {
    const value = { ...createDefaultTimePricingForm(), date_periods: [promotion, standard] }
    const wrapper = mountSection(value)
    await wrapper.get('[data-testid="remove-date-period-0"]').trigger('click')
    expect(wrapper.emitted('update:modelValue')?.[0]?.[0]).toEqual({ ...value, date_periods: [standard] })
    expect(value.date_periods).toEqual([promotion, standard])
  })

  it.each([['2', '2.00'], ['1.234', null]])('formats a date multiplier %s only when valid', async (multiplier, expected) => {
    const value = { ...createDefaultTimePricingForm(), date_periods: [{ ...promotion, multiplier }] }
    const wrapper = mountSection(value)
    await wrapper.get('input[id*="-date-multiplier-"]').trigger('blur')
    if (expected === null) {
      expect(wrapper.emitted('update:modelValue')).toBeUndefined()
    } else {
      expect(wrapper.emitted('update:modelValue')?.[0]?.[0]).toEqual({
        ...value, date_periods: [{ ...promotion, multiplier: expected }],
      })
    }
    expect(value.date_periods[0].multiplier).toBe(multiplier)
  })

  it('lets form validation handle a hidden invalid date multiplier', async () => {
    const wrapper = mount({
      components: { TimePricingSection },
      data: () => ({ value: { ...createDefaultTimePricingForm(), date_periods: [promotion] } }),
      template: '<form><TimePricingSection :model-value="value" style="display: none" /></form>',
    }, {
      global: { stubs: { Select: SelectStub, Icon: true } },
    })
    await wrapper.get('input[id*="-date-multiplier-"]').setValue('1.005')
    expect((wrapper.get('form').element as HTMLFormElement).checkValidity()).toBe(true)
  })

  it('marks only the elapsed stage as expired at the configured cutoff', () => {
    vi.useFakeTimers()
    vi.setSystemTime(new Date('2027-01-01T08:00:00Z'))
    const wrapper = mountSection({
      ...createDefaultTimePricingForm(),
      timezone: 'America/Los_Angeles',
      date_periods: [promotion, standard, { ...promotion, end_at: '2027-01-01 00:00:01' }],
    })
    expect(wrapper.findAll('[data-testid="expired-date-period"]').map(badge => badge.text()))
      .toEqual(['admin.channels.form.datePeriodExpired'])
  })
})
