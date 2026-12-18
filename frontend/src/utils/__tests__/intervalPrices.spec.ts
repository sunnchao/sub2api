import { describe, expect, it } from 'vitest'
import { resolveIntervalPrices } from '../pricing'

const base = { input_price: 10, output_price: 50, cache_write_price: 12.5, cache_write_1h_price: 30, cache_read_price: 2 }
const interval = { min_tokens: 272000, max_tokens: null, input_price: null, output_price: null, cache_write_price: null, cache_write_1h_price: null, cache_read_price: null, per_request_price: null }

describe('resolveIntervalPrices', () => {
  it('inherits base prices without overrides', () => {
    expect(resolveIntervalPrices(interval, base)).toMatchObject(base)
    expect(resolveIntervalPrices(interval, base).cache_write_12h_price).toBeNull()
  })
  it('applies cache multiplier to both durations', () => {
    expect(resolveIntervalPrices({ ...interval, cache_write_multiplier: 2 }, base)).toMatchObject({ cache_write_price: 25, cache_write_1h_price: 60 })
  })
  it('uses explicit cache write for both durations before multiplier', () => {
    expect(resolveIntervalPrices({ ...interval, cache_write_price: 20, cache_write_multiplier: 2 }, base)).toMatchObject({ cache_write_price: 20, cache_write_1h_price: 20 })
  })
  it('preserves explicit zero and separate 1h override', () => {
    expect(resolveIntervalPrices({ ...interval, cache_write_price: 0, cache_write_1h_price: 7, cache_write_multiplier: 2 }, base)).toMatchObject({ cache_write_price: 0, cache_write_1h_price: 7 })
  })
  it('inherits and scales the OpenAI 12h rate independently', () => {
    const openai = { ...base, cache_write_12h_price: 25 }
    expect(resolveIntervalPrices({ ...interval, cache_write_multiplier: 2 }, openai))
      .toMatchObject({ cache_write_price: 25, cache_write_12h_price: 50 })
    expect(resolveIntervalPrices({ ...interval, cache_write_12h_price: 0, cache_write_multiplier: 2 }, openai))
      .toMatchObject({ cache_write_price: 25, cache_write_12h_price: 0 })
    expect(resolveIntervalPrices({ ...interval, cache_write_price: 7 }, openai))
      .toMatchObject({ cache_write_price: 7, cache_write_12h_price: 7 })
  })
  it('inherits, scales, and overrides multimodal image and audio prices', () => {
    const multimodal = {
      ...base,
      image_input_price: 8,
      image_output_price: 30,
      image_cache_read_price: 2,
      audio_input_price: 32,
      audio_output_price: 64
    }
    expect(resolveIntervalPrices(interval, multimodal)).toMatchObject({
      image_input_price: 8,
      image_output_price: 30,
      image_cache_read_price: 2,
      audio_input_price: 32,
      audio_output_price: 64
    })
    expect(resolveIntervalPrices({
      ...interval,
      input_multiplier: 2,
      output_multiplier: 1.5,
      cache_read_multiplier: 2
    }, multimodal)).toMatchObject({
      image_input_price: 16,
      image_output_price: 45,
      image_cache_read_price: 4,
      audio_input_price: 64,
      audio_output_price: 96
    })
    expect(resolveIntervalPrices({
      ...interval,
      image_input_price: 0,
      image_output_price: 20,
      image_cache_read_price: 0,
      input_multiplier: 2,
      output_multiplier: 2,
      cache_read_multiplier: 2
    }, multimodal)).toMatchObject({
      image_input_price: 0,
      image_output_price: 20,
      image_cache_read_price: 0
    })
  })
})
