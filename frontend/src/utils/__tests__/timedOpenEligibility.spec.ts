import { describe, expect, it } from 'vitest'
import { createI18n } from 'vue-i18n'
import enBenefit from '@/i18n/locales/en/benefit'
import zhBenefit from '@/i18n/locales/zh/benefit'
import {
  formatEligibilityCheckMessage,
  formatSignupSourceLabel,
  formatTimedOpenUSD,
  resolveTimedOpenEligibilitySummary,
  TIMED_OPEN_SIGNUP_SOURCES
} from '../timedOpenEligibility'

function makeTranslator(locale: 'zh' | 'en') {
  const i18n = createI18n({
    legacy: false,
    locale,
    messages: {
      zh: { benefit: zhBenefit },
      en: { benefit: enBenefit }
    }
  })
  return {
    t: i18n.global.t as (
      key: string,
      paramsOrPlural?: Record<string, unknown> | number,
      plural?: number
    ) => string,
    te: i18n.global.te
  }
}

function collectKeyPaths(obj: Record<string, unknown>, prefix = ''): string[] {
  const out: string[] = []
  for (const [k, v] of Object.entries(obj)) {
    const path = prefix ? `${prefix}.${k}` : k
    if (v && typeof v === 'object' && !Array.isArray(v)) {
      out.push(...collectKeyPaths(v as Record<string, unknown>, path))
    } else {
      out.push(path)
    }
  }
  return out.sort()
}

describe('timedOpenEligibility utils', () => {
  it('formats USD amounts with thousands separators and trims redundant .00 decimals', () => {
    expect(formatTimedOpenUSD(900000)).toBe('$900,000')
    expect(formatTimedOpenUSD(99141.57)).toBe('$99,141.57')
    expect(formatTimedOpenUSD(100.0)).toBe('$100')
    expect(formatTimedOpenUSD(25.5)).toBe('$25.5')
    expect(formatTimedOpenUSD(0)).toBe('$0')
    expect(formatTimedOpenUSD(-0.0000000001)).toBe('$0')
    expect(formatTimedOpenUSD(0.005)).toBe('$0.005')
    expect(formatTimedOpenUSD(Number.NaN)).toBe('$0')
  })

  it('formats all 8 signup sources with localized labels and preserves unknown values', () => {
    const zh = makeTranslator('zh')
    const en = makeTranslator('en')

    expect(TIMED_OPEN_SIGNUP_SOURCES).toEqual([
      'email',
      'linuxdo',
      'wechat',
      'oidc',
      'github',
      'google',
      'dingtalk',
      'newapi'
    ])
    expect(formatSignupSourceLabel('email', zh)).toBe('邮箱')
    expect(formatSignupSourceLabel('linuxdo', zh)).toBe('Linux DO')
    expect(formatSignupSourceLabel('wechat', zh)).toBe('微信')
    expect(formatSignupSourceLabel('dingtalk', zh)).toBe('钉钉')
    expect(formatSignupSourceLabel('newapi', zh)).toBe('NewAPI')

    expect(formatSignupSourceLabel('email', en)).toBe('Email')
    expect(formatSignupSourceLabel('wechat', en)).toBe('WeChat')
    expect(formatSignupSourceLabel('dingtalk', en)).toBe('DingTalk')
    expect(formatSignupSourceLabel('custom_legacy', en)).toBe('custom_legacy')
  })

  it('formats every eligibility check with dynamic thresholds and current values in zh and en', () => {
    const zh = makeTranslator('zh')
    const en = makeTranslator('en')

    expect(
      formatEligibilityCheckMessage(
        { code: 'min_balance', passed: false, required_amount: 900000, current_amount: 99141.57 },
        zh
      )
    ).toBe('最低余额需保持在 $900,000 以上（当前 $99,141.57）')
    expect(
      formatEligibilityCheckMessage(
        { code: 'min_balance', passed: false, required_amount: 900000, current_amount: 99141.57 },
        en
      )
    ).toBe('Minimum balance of $900,000 required (current: $99,141.57)')
    expect(
      formatEligibilityCheckMessage({ code: 'min_balance', passed: false, required_amount: 50 }, zh)
    ).toBe('最低余额需保持在 $50 以上')

    expect(
      formatEligibilityCheckMessage(
        { code: 'min_total_recharged', passed: false, required_amount: 100, current_amount: 25 },
        zh
      )
    ).toBe('累计充值需满 $100（当前 $25）')
    expect(
      formatEligibilityCheckMessage(
        { code: 'min_total_recharged', passed: false, required_amount: 100, current_amount: 25 },
        en
      )
    ).toBe('Cumulative recharge of $100 required (current: $25)')

    expect(
      formatEligibilityCheckMessage(
        { code: 'min_account_age_days', passed: false, required_days: 7, current_days: 2 },
        zh
      )
    ).toBe('账号需注册满 7 天（当前已注册 2 天）')
    expect(
      formatEligibilityCheckMessage(
        { code: 'min_account_age_days', passed: false, required_days: 7, current_days: 2 },
        en
      )
    ).toBe('Account must be at least 7 days old (current: 2 days)')
    expect(
      formatEligibilityCheckMessage(
        { code: 'min_account_age_days', passed: false, required_days: 1, current_days: 0 },
        en
      )
    ).toBe('Account must be at least 1 day old (current: 0 days)')

    expect(formatEligibilityCheckMessage({ code: 'require_real_payment', passed: false }, zh)).toBe(
      '需至少完成过一次真实外部支付'
    )
    expect(formatEligibilityCheckMessage({ code: 'require_real_payment', passed: false }, en)).toBe(
      'Requires at least one completed online payment'
    )

    expect(
      formatEligibilityCheckMessage(
        {
          code: 'signup_source',
          passed: false,
          allowed_sources: ['email', 'linuxdo'],
          current_source: 'github'
        },
        zh
      )
    ).toBe('仅限 邮箱、Linux DO 注册用户参与（当前：GitHub）')
    expect(
      formatEligibilityCheckMessage(
        {
          code: 'signup_source',
          passed: false,
          allowed_sources: ['email', 'linuxdo'],
          current_source: 'github'
        },
        en
      )
    ).toBe('Limited to Email, Linux DO signup accounts (current: GitHub)')
    expect(
      formatEligibilityCheckMessage(
        { code: 'signup_source', passed: false, allowed_sources: ['email', 'linuxdo'] },
        zh
      )
    ).toBe('仅限 邮箱、Linux DO 注册用户参与')
    expect(
      formatEligibilityCheckMessage(
        { code: 'signup_source', passed: false, allowed_sources: ['email', 'linuxdo'] },
        en
      )
    ).toBe('Limited to Email, Linux DO signup accounts')

    expect(
      formatEligibilityCheckMessage(
        { code: 'subscription_required', passed: false, subscription_group_names: ['分组A', '分组B'] },
        zh
      )
    ).toBe('需持有指定分组有效订阅（分组A、分组B）')
    expect(
      formatEligibilityCheckMessage(
        { code: 'subscription_required', passed: false, subscription_group_names: ['Group A', 'Group B'] },
        en
      )
    ).toBe('Requires an active subscription in specified groups (Group A, Group B)')
    expect(formatEligibilityCheckMessage({ code: 'subscription_required', passed: false }, zh)).toBe(
      '需持有有效订阅'
    )

    expect(
      formatEligibilityCheckMessage(
        { code: 'subscription_excluded', passed: false, subscription_group_names: ['分组A', '分组B'] },
        zh
      )
    ).toBe('不对持有指定分组订阅的用户开放（分组A、分组B）')
    expect(
      formatEligibilityCheckMessage(
        { code: 'subscription_excluded', passed: false, subscription_group_names: ['Group A', 'Group B'] },
        en
      )
    ).toBe('Unavailable to active subscribers of specified groups (Group A, Group B)')
    expect(formatEligibilityCheckMessage({ code: 'subscription_excluded', passed: false }, zh)).toBe(
      '当前活动不对有效订阅用户开放'
    )

    expect(formatEligibilityCheckMessage({ code: 'restricted_public_user', passed: false }, zh)).toBe(
      zhBenefit.timedOpen.reasons.restricted_public_user
    )
    expect(formatEligibilityCheckMessage({ code: 'not_in_whitelist', passed: false }, en)).toBe(
      enBenefit.timedOpen.reasons.not_in_whitelist
    )
    expect(formatEligibilityCheckMessage({ code: 'blacklisted', passed: false }, zh)).toBe(
      zhBenefit.timedOpen.reasons.blacklisted
    )
    expect(formatEligibilityCheckMessage({ code: 'unknown_future_code', passed: false }, zh)).toBe(
      zhBenefit.timedOpen.reasons.default
    )
  })

  it('orders failed checks before passed checks and supports static fallback when checks are absent', () => {
    const zh = makeTranslator('zh')

    const summary = resolveTimedOpenEligibilitySummary(
      {
        eligible: false,
        ineligible_reason: 'require_real_payment',
        eligibility_checks: [
          { code: 'min_account_age_days', passed: true, required_days: 7, current_days: 30 },
          { code: 'require_real_payment', passed: false },
          { code: 'min_balance', passed: false, required_amount: 900000, current_amount: 99141.57 }
        ]
      },
      zh
    )
    expect(summary.failedChecks.map((c) => c.code)).toEqual(['require_real_payment', 'min_balance'])
    expect(summary.passedChecks.map((c) => c.code)).toEqual(['min_account_age_days'])
    expect(summary.checks.map((c) => c.code)).toEqual([
      'require_real_payment',
      'min_balance',
      'min_account_age_days'
    ])

    // Legacy payload without eligibility_checks falls back cleanly to static reason copy.
    const legacy = resolveTimedOpenEligibilitySummary(
      {
        eligible: false,
        ineligible_reason: 'min_balance'
      },
      zh
    )
    expect(legacy.failedChecks).toEqual([
      {
        code: 'min_balance',
        passed: false,
        text: zhBenefit.timedOpen.reasons.min_balance
      }
    ])
  })

  it('keeps zh and en benefit.timedOpen i18n keys in strict 1:1 parity', () => {
    const zhKeys = collectKeyPaths(zhBenefit.timedOpen as unknown as Record<string, unknown>)
    const enKeys = collectKeyPaths(enBenefit.timedOpen as unknown as Record<string, unknown>)
    expect(zhKeys).toEqual(enKeys)
  })
})
