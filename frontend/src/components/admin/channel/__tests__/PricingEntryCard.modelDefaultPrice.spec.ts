import { flushPromises, shallowMount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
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

const getModelDefaultPricing = vi.mocked(channelsAPI.getModelDefaultPricing)

function createEntry(models: string[] = []): PricingFormEntry {
  return {
    models,
    billing_mode: 'token',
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
      periods: [],
      date_periods: [],
    },
  }
}

function addModels(entry: PricingFormEntry, models: string[], platform?: string) {
  const wrapper = shallowMount(PricingEntryCard, { props: { entry, platform } })
  wrapper.findComponent({ name: 'ModelTagInput' }).vm.$emit('update:models', models)
  return wrapper
}

const emittedEntries = (wrapper: ReturnType<typeof shallowMount>) =>
  (wrapper.emitted('update') ?? []).map(e => e[0] as PricingFormEntry)

describe('PricingEntryCard default price auto-fill', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    getModelDefaultPricing.mockResolvedValue({ found: true, input_price: 3e-6, output_price: 15e-6 })
  })

  it('auto-fills the default price when a model is added to an empty entry', async () => {
    const wrapper = addModels(createEntry(), ['claude-opus-4-8'])
    await wrapper.setProps({ entry: createEntry(['claude-opus-4-8']) })
    await flushPromises()

    expect(getModelDefaultPricing).toHaveBeenCalledTimes(1)
    expect(getModelDefaultPricing).toHaveBeenCalledWith('claude-opus-4-8')
    expect(emittedEntries(wrapper).at(-1)).toMatchObject({
      models: ['claude-opus-4-8'],
      input_price: 3,
      output_price: 15,
    })
  })

  it('passes the platform so custom platforms use provider-scoped pricing', async () => {
    const model = 'deepseek-v4-pro'
    const wrapper = addModels(createEntry(), [model], 'hunyuan')
    await wrapper.setProps({ entry: createEntry([model]) })
    await flushPromises()

    expect(getModelDefaultPricing).toHaveBeenCalledWith(model, 'hunyuan')
  })

  it('keeps the model and reports a missing default price', async () => {
    const models = ['hunyuan-custom']
    getModelDefaultPricing.mockResolvedValueOnce({ found: false })
    const wrapper = addModels(createEntry(), models)
    await wrapper.setProps({ entry: createEntry(models) })
    await flushPromises()

    expect(emittedEntries(wrapper)).toEqual([createEntry(models)])
    expect(wrapper.get('[role="status"]').text()).toBe('admin.channels.form.defaultPriceNotFound')
    expect(wrapper.find('input[type="number"]').attributes('placeholder')).toBe(
      'admin.channels.form.noDefaultPricePlaceholder'
    )

    await wrapper.setProps({ entry: { ...createEntry(models), input_price: 0 } })
    expect(wrapper.get('[role="status"]').text()).toBe('admin.channels.form.priceConfigured')
    expect(wrapper.findAll('input[type="number"]')[1].attributes('placeholder')).toBe(
      'admin.channels.form.noDefaultPricePlaceholder'
    )
  })

  it('distinguishes an unsuccessful lookup from a catalog miss', async () => {
    const models = ['qwen-custom']
    getModelDefaultPricing.mockRejectedValueOnce(new Error('lookup failed'))
    const wrapper = addModels(createEntry(), models)
    await wrapper.setProps({ entry: createEntry(models) })
    await flushPromises()

    expect(emittedEntries(wrapper)).toEqual([createEntry(models)])
    expect(wrapper.get('[role="status"]').text()).toBe('admin.channels.form.defaultPriceLookupFailed')
  })

  it('shows whether a saved pricing entry has rates when collapsed', async () => {
    const entry = createEntry(['qwen-custom'])
    const wrapper = shallowMount(PricingEntryCard, { props: { entry } })
    expect(wrapper.get('[role="status"]').text()).toBe('admin.channels.form.priceNotConfigured')
    await wrapper.setProps({ entry: { ...entry, output_price: '0' } })
    expect(wrapper.get('[role="status"]').text()).toBe('admin.channels.form.priceConfigured')
  })

  it('keeps a price entered while the default lookup was still running', async () => {
    let resolvePrice!: (value: Awaited<ReturnType<typeof getModelDefaultPricing>>) => void
    getModelDefaultPricing.mockReturnValueOnce(new Promise(resolve => { resolvePrice = resolve }))
    const models = ['qwen-custom']
    const wrapper = addModels(createEntry(), models)
    await wrapper.setProps({ entry: { ...createEntry(models), output_price: '0' } })

    resolvePrice({ found: true, input_price: 3e-6, output_price: 15e-6 })
    await flushPromises()

    expect(emittedEntries(wrapper)).toEqual([createEntry(models)])
    expect(wrapper.get('[role="status"]').text()).toBe('admin.channels.form.priceConfigured')
  })

  it('does not overwrite prices when appending a model to an entry that already has one', async () => {
    const entry = createEntry(['claude-opus-4-7'])
    const wrapper = addModels(entry, ['claude-opus-4-7', 'claude-opus-4-8'])
    await flushPromises()

    expect(getModelDefaultPricing).not.toHaveBeenCalled()
    expect(emittedEntries(wrapper).at(-1)).toMatchObject({
      models: ['claude-opus-4-7', 'claude-opus-4-8'],
    })
    for (const emitted of emittedEntries(wrapper)) {
      expect(emitted.input_price).toBeNull()
      expect(emitted.output_price).toBeNull()
      expect(emitted.cache_write_price).toBeNull()
      expect(emitted.cache_read_price).toBeNull()
    }
  })

  it('does not auto-fill a shared price when several models are added to an empty entry at once', async () => {
    const wrapper = addModels(createEntry(), ['claude-opus-4-7', 'claude-opus-4-8'])
    await flushPromises()

    expect(getModelDefaultPricing).not.toHaveBeenCalled()
    expect(emittedEntries(wrapper).at(-1)).toMatchObject({
      models: ['claude-opus-4-7', 'claude-opus-4-8'],
      input_price: null,
      output_price: null,
    })
  })

  it('keeps manual prices untouched when a model is appended', async () => {
    const entry = { ...createEntry(['claude-opus-4-7']), input_price: '1.5' }
    const wrapper = addModels(entry, ['claude-opus-4-7', 'claude-opus-4-8'])
    await flushPromises()

    expect(getModelDefaultPricing).not.toHaveBeenCalled()
    for (const emitted of emittedEntries(wrapper)) {
      expect(emitted.input_price).toBe('1.5')
    }
  })

  it('auto-fills image cache read and audio prices when present and leaves absent fields null', async () => {
    getModelDefaultPricing.mockResolvedValueOnce({
      found: true,
      input_price: 5e-6,
      output_price: 20e-6,
      image_input_price: 8e-6,
      image_output_price: 32e-6,
      image_cache_read_price: 2e-6,
      audio_input_price: 40e-6,
      audio_output_price: null,
    })
    const wrapper = addModels(createEntry(), ['gpt-multimodal'])
    await wrapper.setProps({ entry: createEntry(['gpt-multimodal']) })
    await flushPromises()

    expect(emittedEntries(wrapper).at(-1)).toMatchObject({
      input_price: 5,
      output_price: 20,
      image_input_price: 8,
      image_output_price: 32,
      image_cache_read_price: 2,
      audio_input_price: 40,
      audio_output_price: null,
    })
  })

  it('does not auto-fill when an audio or image cache price is already set', async () => {
    const entry = { ...createEntry(['gpt-audio']), audio_input_price: 25 }
    addModels(entry, ['gpt-audio', 'gpt-audio-2'])
    await flushPromises()
    expect(getModelDefaultPricing).not.toHaveBeenCalled()
  })
})
