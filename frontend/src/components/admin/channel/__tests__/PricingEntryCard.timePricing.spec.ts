import { flushPromises, shallowMount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'
import PricingEntryCard from '../PricingEntryCard.vue'
import type { PricingFormEntry } from '../types'
import channelsAPI from '@/api/admin/channels'

vi.mock('@/api/admin/channels', () => ({
  default: { getModelDefaultPricing: vi.fn() },
}))

vi.mock('vue-i18n', async importOriginal => ({
  ...await importOriginal<typeof import('vue-i18n')>(),
  useI18n: () => ({ t: (key: string) => key }),
}))

function createEntry(billingMode: PricingFormEntry['billing_mode'] = 'token'): PricingFormEntry {
  return {
    models: [],
    billing_mode: billingMode,
    input_price: null,
    output_price: null,
    cache_write_price: null,
    cache_read_price: null,
    fast_multiplier: null,
    flex_multiplier: null,
    ultrafast_multiplier: null,
    reasoning_effort_multipliers: null,
    image_input_price: null,
    image_output_price: null,
    image_cache_read_price: null,
    audio_input_price: null,
    audio_output_price: null,
    per_request_price: null,
    intervals: [],
    time_pricing: {
      timezone: 'Asia/Shanghai',
      weekdays_only: false,
      periods: [{ start_time: '09:00', end_time: '12:00', multiplier: '2.00' }],
      date_periods: [{ start_at: '', end_at: '2027-01-01 00:00:00', multiplier: '0.50' }],
    },
  }
}

describe('PricingEntryCard time pricing visibility', () => {
  it('is hidden by default', () => {
    const wrapper = shallowMount(PricingEntryCard, {
      props: { entry: createEntry() },
    })

    expect(wrapper.findComponent({ name: 'TimePricingSection' }).exists()).toBe(false)
  })

  it('is shown for token pricing when explicitly enabled', () => {
    const wrapper = shallowMount(PricingEntryCard, {
      props: { entry: createEntry(), enableTimePricing: true },
    })

    expect(wrapper.findComponent({ name: 'TimePricingSection' }).exists()).toBe(true)
  })

  it('is hidden for non-token pricing even when explicitly enabled', () => {
    const wrapper = shallowMount(PricingEntryCard, {
      props: { entry: createEntry('per_request'), enableTimePricing: true },
    })

    expect(wrapper.findComponent({ name: 'TimePricingSection' }).exists()).toBe(false)
  })

  it('clears daily periods and date stages when changing billing mode', () => {
    const entry = createEntry()
    const wrapper = shallowMount(PricingEntryCard, {
      props: { entry, enableTimePricing: true },
    })

    wrapper.findComponent({ name: 'Select' }).vm.$emit('update:modelValue', 'image')

    expect(wrapper.emitted('update')?.[0]?.[0]).toEqual({
      ...entry,
      billing_mode: 'image',
      intervals: [],
      time_pricing: { timezone: 'Asia/Shanghai', weekdays_only: false, periods: [], date_periods: [] },
    })
    expect(entry.time_pricing.periods).toHaveLength(1)
    expect(entry.time_pricing.date_periods).toHaveLength(1)
  })

  it('clears hidden token prices when switching from token to per_request and clears per_request_price when switching back', () => {
    const tokenEntry = {
      ...createEntry('token'),
      input_price: '0.75',
      output_price: '3.75',
      cache_write_price: '0',
      cache_read_price: '0.075',
      image_input_price: '8',
      image_output_price: '30',
      fast_multiplier: '2',
    }
    const wrapper = shallowMount(PricingEntryCard, {
      props: { entry: tokenEntry, enableTimePricing: true },
    })

    wrapper.findComponent({ name: 'Select' }).vm.$emit('update:modelValue', 'per_request')
    const switched = wrapper.emitted('update')?.[0]?.[0] as PricingFormEntry
    expect(switched.billing_mode).toBe('per_request')
    expect(switched.input_price).toBeNull()
    expect(switched.output_price).toBeNull()
    expect(switched.cache_write_price).toBeNull()
    expect(switched.cache_read_price).toBeNull()
    expect(switched.image_input_price).toBeNull()
    expect(switched.image_output_price).toBeNull()
    expect(switched.fast_multiplier).toBeNull()

    const perReqWrapper = shallowMount(PricingEntryCard, {
      props: { entry: { ...createEntry('per_request'), per_request_price: '0.16' } },
    })
    perReqWrapper.findComponent({ name: 'Select' }).vm.$emit('update:modelValue', 'token')
    const backToToken = perReqWrapper.emitted('update')?.[0]?.[0] as PricingFormEntry
    expect(backToToken.billing_mode).toBe('token')
    expect(backToToken.per_request_price).toBeNull()
  })
})

describe('PricingEntryCard request multipliers', () => {
  it('shows Fast and Flex controls only when explicitly enabled', () => {
    const hidden = shallowMount(PricingEntryCard, { props: { entry: createEntry() } })
    expect(hidden.text()).not.toContain('admin.channels.form.fastMultiplier')

    const shown = shallowMount(PricingEntryCard, {
      props: { entry: createEntry(), enableTierMultipliers: true },
    })
    expect(shown.text()).toContain('admin.channels.form.fastMultiplier')
    expect(shown.text()).toContain('admin.channels.form.flexMultiplier')
    expect(shown.text()).toContain('admin.channels.form.reasoningEffortMultipliers')
  })

  it.each(['token', 'per_request', 'image', 'video'] as const)('supports every reasoning level for %s pricing and account statistics', billingMode => {
    const wrapper = shallowMount(PricingEntryCard, { props: { entry: createEntry(billingMode) } })
    expect(wrapper.findAll('[data-reasoning-effort]').map(input => input.attributes('data-reasoning-effort')))
      .toEqual(['none', 'minimal', 'low', 'medium', 'high', 'xhigh', 'max'])
  })

  it('edits levels independently, then clears individual and all overrides', async () => {
    const entry = { ...createEntry(), reasoning_effort_multipliers: { high: 1.5, max: 3 } }
    const wrapper = shallowMount(PricingEntryCard, { props: { entry } })
    const update = () => wrapper.emitted('update')!.at(-1)![0] as PricingFormEntry

    await wrapper.get('[data-reasoning-effort="high"]').setValue('0.75')
    expect(update().reasoning_effort_multipliers).toEqual({ high: '0.75', max: 3 })
    expect(entry.reasoning_effort_multipliers.high).toBe(1.5)
    await wrapper.setProps({ entry: update() })

    await wrapper.get('[data-reasoning-effort="max"]').setValue('')
    expect(update().reasoning_effort_multipliers).toEqual({ high: '0.75' })
    await wrapper.setProps({ entry: update() })

    await wrapper.get('[data-testid="reasoning-effort-multipliers"] button').trigger('click')
    expect(update().reasoning_effort_multipliers).toBeNull()
    await wrapper.setProps({ entry: update() })
    expect(wrapper.get<HTMLInputElement>('[data-reasoning-effort="high"]').element.value).toBe('')
  })

  it('clearing the last configured level restores default billing', async () => {
    const wrapper = shallowMount(PricingEntryCard, {
      props: { entry: { ...createEntry(), reasoning_effort_multipliers: { max: 3 } } },
    })
    await wrapper.get('[data-reasoning-effort="max"]').setValue('')
    expect((wrapper.emitted('update')![0][0] as PricingFormEntry).reasoning_effort_multipliers).toBeNull()
  })

  it('marks invalid multipliers and shows a validation error', () => {
    const wrapper = shallowMount(PricingEntryCard, {
      props: { entry: { ...createEntry(), reasoning_effort_multipliers: { high: 0, max: 2 } } },
    })
    expect(wrapper.get('[data-reasoning-effort="high"]').attributes('aria-invalid')).toBe('true')
    expect(wrapper.get('[data-reasoning-effort="max"]').attributes('aria-invalid')).toBe('false')
    expect(wrapper.get('[role="alert"]').text()).toContain('reasoningEffortMultiplierPositive')
  })

  it('does not assign a model-specific multiplier to Fable', () => {
    const wrapper = shallowMount(PricingEntryCard, {
      props: { entry: { ...createEntry(), models: ['claude-fable-5-1'] } },
    })
    expect(wrapper.get<HTMLInputElement>('[data-reasoning-effort="max"]').element.value).toBe('')
    expect(wrapper.get('[data-reasoning-effort="max"]').attributes('placeholder'))
      .toBe('admin.channels.form.reasoningEffortMultiplierDefault')
  })

  it('keeps custom effort multipliers when auto-filling model token prices', async () => {
    vi.mocked(channelsAPI.getModelDefaultPricing).mockResolvedValue({
      found: true, input_price: 3e-6, output_price: 15e-6,
    })
    const wrapper = shallowMount(PricingEntryCard, {
      props: { entry: { ...createEntry(), reasoning_effort_multipliers: { high: 0.5 } } },
    })
    wrapper.findComponent({ name: 'ModelTagInput' }).vm.$emit('update:models', ['example-model'])
    await wrapper.setProps({ entry: { ...wrapper.props('entry'), models: ['example-model'] } })
    await flushPromises()
    expect(wrapper.emitted('update')!.at(-1)![0]).toMatchObject({
      models: ['example-model'], input_price: 3, output_price: 15,
      reasoning_effort_multipliers: { high: 0.5 },
    })
  })
})

describe('PricingEntryCard model selling price multiplier', () => {
  it('is hidden by default and shown when explicitly enabled', () => {
    const hidden = shallowMount(PricingEntryCard, { props: { entry: createEntry() } })
    expect(hidden.find('[data-testid="model-rate-multiplier"]').exists()).toBe(false)

    const shown = shallowMount(PricingEntryCard, {
      props: { entry: createEntry(), showRateMultiplier: true },
    })
    expect(shown.find('[data-testid="model-rate-multiplier"]').exists()).toBe(true)
  })

  it('edits and clears the multiplier independently of the price fields', async () => {
    const entry = { ...createEntry(), rate_multiplier: 1.25 }
    const wrapper = shallowMount(PricingEntryCard, {
      props: { entry, showRateMultiplier: true },
    })
    const update = () => wrapper.emitted('update')!.at(-1)![0] as PricingFormEntry

    const input = wrapper.get<HTMLInputElement>('[data-testid="model-rate-multiplier"]')
    expect(input.element.value).toBe('1.25')
    await input.setValue('1.5')
    expect(update().rate_multiplier).toBe('1.5')
    expect(update().input_price).toBeNull()
    await wrapper.setProps({ entry: update() })

    await wrapper.get('[data-testid="model-rate-multiplier"]').setValue('')
    expect(update().rate_multiplier).toBeNull()
  })

  it('counts a rate-only card as configured only for Token billing', () => {
    const token = shallowMount(PricingEntryCard, {
      props: {
        entry: { ...createEntry(), models: ['example-model'], rate_multiplier: 1.5 },
        showRateMultiplier: true,
      },
    })
    expect(token.get('[role="status"]').text()).toBe('admin.channels.form.priceConfigured')

    const perRequest = shallowMount(PricingEntryCard, {
      props: {
        entry: {
          ...createEntry('per_request'),
          models: ['example-model'],
          rate_multiplier: 1.5,
        },
        showRateMultiplier: true,
      },
    })
    expect(perRequest.get('[role="status"]').text()).toBe('admin.channels.form.priceNotConfigured')

    const hidden = shallowMount(PricingEntryCard, {
      props: {
        entry: { ...createEntry(), models: ['example-model'], rate_multiplier: 1.5 },
      },
    })
    expect(hidden.get('[role="status"]').text()).toBe('admin.channels.form.priceNotConfigured')
  })
})
