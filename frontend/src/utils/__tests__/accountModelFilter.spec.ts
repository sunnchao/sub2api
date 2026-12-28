import { describe, expect, it } from 'vitest'

import {
  accountMatchesModelFilterLocally,
  normalizeAccountModelFilter,
  wildcardMatchFold
} from '../accountModelFilter'

describe('normalizeAccountModelFilter', () => {
  it('trims surrounding whitespace and returns empty for blank or non-string values', () => {
    expect(normalizeAccountModelFilter('  gpt-5.4  ')).toBe('gpt-5.4')
    expect(normalizeAccountModelFilter('   \t\n  ')).toBe('')
    expect(normalizeAccountModelFilter('')).toBe('')
    expect(normalizeAccountModelFilter(null)).toBe('')
    expect(normalizeAccountModelFilter(undefined)).toBe('')
  })

  it('caps length at 100 characters after trimming', () => {
    const longModel = `  ${'a'.repeat(120)}  `
    expect(normalizeAccountModelFilter(longModel)).toHaveLength(100)
  })
})

describe('wildcardMatchFold', () => {
  it('matches case-insensitively with wildcards and exact values', () => {
    expect(wildcardMatchFold('claude-*', 'CLAUDE-OPUS-4-6')).toBe(true)
    expect(wildcardMatchFold('claude-*', 'opus')).toBe(false)
    expect(wildcardMatchFold('claude-*', 'gpt-5.4')).toBe(false)
    expect(wildcardMatchFold('*-mini', 'gpt-5.4-mini')).toBe(true)
    expect(wildcardMatchFold('gpt-5.4', 'gpt-5.4-mini')).toBe(false)
  })
})

describe('accountMatchesModelFilterLocally', () => {
  it('returns true for empty or whitespace-only queries', () => {
    const account = {
      platform: 'anthropic' as const,
      credentials: { model_mapping: { 'claude-opus-4-6': 'claude-opus-4-6' } }
    }
    expect(accountMatchesModelFilterLocally(account, '')).toBe(true)
    expect(accountMatchesModelFilterLocally(account, '   ')).toBe(true)
  })

  it('matches exact mapping keys case-insensitively with whitespace trimming', () => {
    const account = {
      platform: 'anthropic' as const,
      credentials: { model_mapping: { 'Claude-Opus-4-6': 'claude-opus-4-6-2025' } }
    }
    expect(accountMatchesModelFilterLocally(account, '  claude-opus-4-6  ')).toBe(true)
    expect(accountMatchesModelFilterLocally(account, 'CLAUDE-OPUS-4-6')).toBe(true)
  })

  it('rejects substrings, sibling models, target values, and user wildcard queries', () => {
    const claudeAccount = {
      platform: 'anthropic' as const,
      credentials: { model_mapping: { 'client-alias': 'claude-opus-4-6', 'claude-opus-4-6': 'upstream' } }
    }
    expect(accountMatchesModelFilterLocally(claudeAccount, 'opus')).toBe(false)
    expect(accountMatchesModelFilterLocally(claudeAccount, 'claude-opus')).toBe(false)
    expect(accountMatchesModelFilterLocally(claudeAccount, 'claude-*')).toBe(false)
    expect(accountMatchesModelFilterLocally(claudeAccount, 'upstream')).toBe(false)

    const miniOnlyAccount = {
      platform: 'openai' as const,
      credentials: { model_mapping: { 'gpt-5.4-mini': 'gpt-5.4-mini' } }
    }
    expect(accountMatchesModelFilterLocally(miniOnlyAccount, 'gpt-5.4')).toBe(false)
    expect(accountMatchesModelFilterLocally(miniOnlyAccount, 'gpt-5.4-mini')).toBe(true)
  })

  it('supports account-side wildcard keys for exact concrete models without fuzzy or cross-family matches', () => {
    const account = {
      platform: 'anthropic' as const,
      credentials: { model_mapping: { 'claude-*': 'claude-sonnet-4-6' } }
    }
    expect(accountMatchesModelFilterLocally(account, 'claude-opus-4-6')).toBe(true)
    expect(accountMatchesModelFilterLocally(account, 'claude-*')).toBe(true)
    expect(accountMatchesModelFilterLocally(account, 'claude-opus-*')).toBe(false)
    expect(accountMatchesModelFilterLocally(account, 'opus')).toBe(false)
    expect(accountMatchesModelFilterLocally(account, 'claude')).toBe(false)
    expect(accountMatchesModelFilterLocally(account, 'gpt-5.4')).toBe(false)
  })

  it('does not strip arbitrary slash prefixes on keys or queries', () => {
    const vendorWildcard = {
      platform: 'cline' as const,
      credentials: { model_mapping: { 'vendor/*': 'upstream-model' } }
    }
    expect(accountMatchesModelFilterLocally(vendorWildcard, 'vendor/model')).toBe(true)
    expect(accountMatchesModelFilterLocally(vendorWildcard, 'model')).toBe(false)
    expect(accountMatchesModelFilterLocally(vendorWildcard, 'other/model')).toBe(false)

    const prefixedExact = {
      platform: 'openai' as const,
      credentials: { model_mapping: { 'openai/gpt-5.4': 'gpt-5.4' } }
    }
    expect(accountMatchesModelFilterLocally(prefixedExact, 'openai/gpt-5.4')).toBe(true)
    expect(accountMatchesModelFilterLocally(prefixedExact, 'gpt-5.4')).toBe(false)
    expect(accountMatchesModelFilterLocally(prefixedExact, 'azure/gpt-5.4')).toBe(false)
  })

  it('preserves runtime equivalent normalizations ([1m], models/, Gemini customtools)', () => {
    const deepseek = {
      platform: 'deepseek' as const,
      credentials: { model_mapping: { 'deepseek-v4-pro': 'deepseek-v4-pro' } }
    }
    expect(accountMatchesModelFilterLocally(deepseek, 'deepseek-v4-pro[1m]')).toBe(true)
    expect(accountMatchesModelFilterLocally(deepseek, 'deepseek-v4-pro[1m][1m]')).toBe(true)
    expect(accountMatchesModelFilterLocally(deepseek, 'deepseek-v4')).toBe(false)

    const gemini = {
      platform: 'gemini' as const,
      credentials: { model_mapping: { 'gemini-3.1-pro-preview': 'gemini-3.1-pro-preview' } }
    }
    expect(accountMatchesModelFilterLocally(gemini, 'models/GEMINI-3.1-PRO-PREVIEW-CUSTOMTOOLS')).toBe(true)

    const nonGemini = {
      platform: 'openai' as const,
      credentials: { model_mapping: { 'gemini-3.1-pro-preview': 'gemini-3.1-pro-preview' } }
    }
    expect(accountMatchesModelFilterLocally(nonGemini, 'gemini-3.1-pro-preview-customtools')).toBe(false)
  })

  it('respects openai passthrough and passthrough model filter flags', () => {
    const passthroughWithoutFilter = {
      platform: 'openai' as const,
      extra: { openai_passthrough: true },
      credentials: { model_mapping: { 'claude-opus-4-6': 'gpt-5.4' } }
    }
    expect(accountMatchesModelFilterLocally(passthroughWithoutFilter, 'gpt-5.4')).toBe(true)

    const passthroughWithFilter = {
      platform: 'openai' as const,
      extra: { openai_passthrough: true, openai_passthrough_model_filter: true },
      credentials: { model_mapping: { 'client-alias': 'gpt-5.4' } }
    }
    expect(accountMatchesModelFilterLocally(passthroughWithFilter, 'client-alias')).toBe(true)
    expect(accountMatchesModelFilterLocally(passthroughWithFilter, 'alias')).toBe(false)
    expect(accountMatchesModelFilterLocally(passthroughWithFilter, 'gpt-5.4')).toBe(false)

    const passthroughWithEmptyFilter = {
      platform: 'openai' as const,
      extra: { openai_passthrough: true, openai_passthrough_model_filter: true },
      credentials: {}
    }
    expect(accountMatchesModelFilterLocally(passthroughWithEmptyFilter, 'gpt-5.4')).toBe(false)
  })
})
