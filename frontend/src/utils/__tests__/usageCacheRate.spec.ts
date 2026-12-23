import { describe, expect, it } from 'vitest'

import {
  CACHE_RATE_TEXT_CLASSES,
  formatUsageCacheRate,
  formatUsageCacheRateForExport,
  getUsageCacheRateStats,
  usageCacheRateTier,
} from '../usageCacheRate'

describe('usageCacheRate', () => {
  it('computes Anthropic cache rate with cache_creation_tokens in denominator', () => {
    const stats = getUsageCacheRateStats({
      input_tokens: 200,
      cache_creation_tokens: 300,
      cache_read_tokens: 500,
      billing_mode: 'token',
      image_count: 0,
    })

    expect(stats).toEqual({
      inputTokens: 200,
      cacheCreationTokens: 300,
      cacheReadTokens: 500,
      totalPromptTokens: 1000,
      rate: 0.5,
      percent: 50,
    })
    expect(formatUsageCacheRate({
      input_tokens: 200,
      cache_creation_tokens: 300,
      cache_read_tokens: 500,
    })).toBe('50.0%')
  })

  it('returns 0.0% on cold-start cache creation without cache reads', () => {
    const row = {
      input_tokens: 10,
      cache_creation_tokens: 5000,
      cache_read_tokens: 0,
      billing_mode: 'token',
      image_count: 0,
    }
    const stats = getUsageCacheRateStats(row)
    expect(stats?.rate).toBe(0)
    expect(usageCacheRateTier(stats!.rate)).toBe('zero')
    expect(formatUsageCacheRate(row)).toBe('0.0%')
    expect(formatUsageCacheRateForExport(row)).toBe('0.0%')
  })

  it('computes OpenAI / Gemini / DeepSeek cache rate against uncached + cached input', () => {
    const row = {
      input_tokens: 500,
      cache_creation_tokens: 0,
      cache_read_tokens: 1500,
      billing_mode: 'token',
      image_count: 0,
    }
    expect(getUsageCacheRateStats(row)?.percent).toBe(75)
    expect(formatUsageCacheRate(row)).toBe('75.0%')
  })

  it('computes high cache hit rate accurately for realistic multi-turn rows', () => {
    const row = {
      input_tokens: 4057,
      cache_creation_tokens: 4,
      cache_read_tokens: 278272,
      billing_mode: 'token',
      image_count: 0,
    }
    expect(formatUsageCacheRate(row)).toBe('98.6%')
    expect(formatUsageCacheRateForExport(row)).toBe('98.6%')
    expect(usageCacheRateTier(getUsageCacheRateStats(row)!.rate)).toBe('high')
  })

  it('handles 100% cache hit without exceeding 1.0', () => {
    const row = {
      input_tokens: 0,
      cache_creation_tokens: 0,
      cache_read_tokens: 2048,
      billing_mode: 'token',
      image_count: 0,
    }
    expect(getUsageCacheRateStats(row)?.rate).toBe(1)
    expect(formatUsageCacheRate(row)).toBe('100.0%')
    expect(usageCacheRateTier(1)).toBe('high')
  })

  it('computes cache rate for per_request rows that still record prompt tokens', () => {
    const row = {
      input_tokens: 100,
      cache_creation_tokens: 0,
      cache_read_tokens: 900,
      billing_mode: 'per_request',
      image_count: 0,
    }
    expect(formatUsageCacheRate(row)).toBe('90.0%')
  })

  it('computes cache rate for token-billed multimodal rows with image_count > 0', () => {
    const row = {
      input_tokens: 1000,
      cache_creation_tokens: 0,
      cache_read_tokens: 500,
      billing_mode: 'token',
      image_count: 1,
    }
    expect(formatUsageCacheRate(row)).toBe('33.3%')
  })

  it('returns null / "-" / "" for image-billed, video-billed, or zero-prompt rows', () => {
    const cases = [
      null,
      undefined,
      { input_tokens: 0, cache_creation_tokens: 0, cache_read_tokens: 0, billing_mode: 'token', image_count: 0 },
      { input_tokens: 100, cache_creation_tokens: 0, cache_read_tokens: 400, billing_mode: 'image', image_count: 2 },
      { input_tokens: 100, cache_creation_tokens: 0, cache_read_tokens: 400, billing_mode: null, image_count: 1 },
      { input_tokens: 100, cache_creation_tokens: 0, cache_read_tokens: 400, billing_mode: 'video', image_count: 0 },
      { input_tokens: -10, cache_creation_tokens: Number.NaN, cache_read_tokens: 0, billing_mode: 'token', image_count: 0 },
    ]

    for (const row of cases) {
      expect(getUsageCacheRateStats(row)).toBeNull()
      expect(formatUsageCacheRate(row)).toBe('-')
      expect(formatUsageCacheRateForExport(row)).toBe('')
    }
  })

  it('maps cache rate tiers at boundary thresholds', () => {
    expect(usageCacheRateTier(0)).toBe('zero')
    expect(usageCacheRateTier(-0.1)).toBe('zero')
    expect(usageCacheRateTier(Number.NaN)).toBe('zero')
    expect(usageCacheRateTier(0.001)).toBe('low')
    expect(usageCacheRateTier(0.399)).toBe('low')
    expect(usageCacheRateTier(0.4)).toBe('medium')
    expect(usageCacheRateTier(0.799)).toBe('medium')
    expect(usageCacheRateTier(0.8)).toBe('high')
    expect(usageCacheRateTier(1)).toBe('high')
    expect(CACHE_RATE_TEXT_CLASSES.high).toContain('emerald')
    expect(CACHE_RATE_TEXT_CLASSES.medium).toContain('sky')
    expect(CACHE_RATE_TEXT_CLASSES.low).toContain('amber')
    expect(CACHE_RATE_TEXT_CLASSES.zero).toContain('gray')
  })
})
