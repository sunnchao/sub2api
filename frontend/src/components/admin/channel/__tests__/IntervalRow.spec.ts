import { enableAutoUnmount, mount } from '@vue/test-utils'
import { afterEach, describe, expect, it, vi } from 'vitest'
import IntervalRow from '../IntervalRow.vue'
import type { IntervalFormEntry } from '../types'

vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))
enableAutoUnmount(afterEach)
const interval: IntervalFormEntry = {
  min_tokens: 0, max_tokens: null, tier_label: '', sort_order: 0,
  input_price: null, output_price: null, cache_write_price: null, cache_read_price: null,
  input_multiplier: null, output_multiplier: null, cache_write_multiplier: null,
  cache_read_multiplier: null, per_request_price: null,
}

describe('pricing interval token bounds', () => {
  it.each([
    ['1e6', 1000000, 1000000],
    ['2.72e5', 272000, 272000],
    ['128000', 128000, 128000],
    ['', 0, null],
  ])('parses %s without losing the exponent', async (value, min, max) => {
    const wrapper = mount(IntervalRow, { props: { interval, mode: 'token' } })
    const inputs = wrapper.findAll('input[type="number"]')
    await inputs[0].setValue(value)
    await inputs[1].setValue(value)
    expect(wrapper.emitted('update')?.[0]?.[0]).toMatchObject({ min_tokens: min })
    expect(wrapper.emitted('update')?.[1]?.[0]).toMatchObject({ max_tokens: max })
  })
})

describe('pricing interval multimodal prices', () => {
  it('renders and emits image and audio prices', async () => {
    const withPrices: IntervalFormEntry = {
      ...interval,
      image_input_price: 8, image_output_price: 30, image_cache_read_price: 2,
      audio_input_price: 40, audio_output_price: 50,
    }
    const wrapper = mount(IntervalRow, { props: { interval: withPrices, mode: 'token' } })
    const inputFor = (label: string) => {
      const labelEl = wrapper.findAll('label').find(item => item.text().includes(label))
      expect(labelEl, `missing ${label}`).toBeTruthy()
      return labelEl!.element.parentElement!.querySelector('input') as HTMLInputElement
    }

    expect(inputFor('admin.channels.form.imageInputPrice').value).toBe('8')
    expect(inputFor('admin.channels.form.imageTokenPrice').value).toBe('30')
    expect(inputFor('admin.channels.form.imageCacheReadPrice').value).toBe('2')
    expect(inputFor('admin.channels.form.audioInputPrice').value).toBe('40')
    expect(inputFor('admin.channels.form.audioOutputPrice').value).toBe('50')

    await wrapper.findAll('input[type="number"]')[7].setValue('9')
    expect(wrapper.emitted('update')?.[0]?.[0]).toMatchObject({ image_input_price: '9' })
  })
})
