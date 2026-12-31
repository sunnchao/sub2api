import type {
  TimedOpenEligibilityCheck,
  TimedOpenSignupSource,
  UserTimedOpenItem
} from '@/api/benefits'

export const TIMED_OPEN_SIGNUP_SOURCES: readonly TimedOpenSignupSource[] = [
  'email',
  'linuxdo',
  'wechat',
  'oidc',
  'github',
  'google',
  'dingtalk',
  'newapi'
] as const

export interface TimedOpenTranslateFns {
  t: (key: string, paramsOrPlural?: Record<string, unknown> | number, plural?: number) => string
  te: (key: string) => boolean
}

export interface TimedOpenFormattedCheck {
  code: string
  passed: boolean
  text: string
}

export interface TimedOpenEligibilitySummary {
  checks: TimedOpenFormattedCheck[]
  failedChecks: TimedOpenFormattedCheck[]
  passedChecks: TimedOpenFormattedCheck[]
  fallbackReasonText: string
}

const usdCompactFormatter = new Intl.NumberFormat('en-US', {
  minimumFractionDigits: 0,
  maximumFractionDigits: 2
})

const usdPreciseFormatter = new Intl.NumberFormat('en-US', {
  minimumFractionDigits: 0,
  maximumFractionDigits: 4
})

const intFormatter = new Intl.NumberFormat('en-US', {
  maximumFractionDigits: 0
})

/**
 * Formats USD amounts with thousands separators, stripping redundant `.00` on whole numbers
 * while keeping up to 2 decimal places (or up to 4 decimals for tiny sub-cent positive values).
 */
export function formatTimedOpenUSD(amount: number): string {
  if (!Number.isFinite(amount)) return '$0'
  const normalized = Math.abs(amount) < 1e-9 ? 0 : amount
  const sign = normalized < 0 ? '-' : ''
  const abs = Math.abs(normalized)
  const formatter = abs > 0 && abs < 0.01 ? usdPreciseFormatter : usdCompactFormatter
  return `${sign}$${formatter.format(abs)}`
}

export function formatSignupSourceLabel(source: string, { t, te }: TimedOpenTranslateFns): string {
  const normalized = (source || '').trim().toLowerCase()
  if (!normalized) return ''
  const key = `benefit.timedOpen.signupSources.${normalized}`
  if (te(key)) {
    return t(key)
  }
  return source.trim()
}

export function formatStaticTimedOpenReason(
  reason: string | undefined,
  { t, te }: TimedOpenTranslateFns
): string {
  if (reason && te(`benefit.timedOpen.reasons.${reason}`)) {
    return t(`benefit.timedOpen.reasons.${reason}`)
  }
  return t('benefit.timedOpen.reasons.default')
}

function formatDaysCount(days: number, { t }: TimedOpenTranslateFns): string {
  const safe = Number.isFinite(days) ? Math.max(0, Math.floor(days)) : 0
  return t('benefit.timedOpen.daysCount', { count: intFormatter.format(safe) }, safe)
}

function getListSeparator({ t, te }: TimedOpenTranslateFns): string {
  return te('benefit.timedOpen.listSeparator') ? t('benefit.timedOpen.listSeparator') : ', '
}

/**
 * Formats a single structured TimedOpenEligibilityCheck into a localized,
 * threshold- and current-value-aware sentence, falling back to static reason copy
 * when structured values are unavailable.
 */
export function formatEligibilityCheckMessage(
  check: TimedOpenEligibilityCheck,
  i18n: TimedOpenTranslateFns
): string {
  const { t } = i18n
  const sep = getListSeparator(i18n)

  switch (check.code) {
    case 'min_balance': {
      if (typeof check.required_amount === 'number' && Number.isFinite(check.required_amount)) {
        const required = formatTimedOpenUSD(check.required_amount)
        if (typeof check.current_amount === 'number' && Number.isFinite(check.current_amount)) {
          return t('benefit.timedOpen.dynamicReasons.min_balance', {
            required,
            current: formatTimedOpenUSD(check.current_amount)
          })
        }
        return t('benefit.timedOpen.dynamicReasons.min_balance_no_current', { required })
      }
      return formatStaticTimedOpenReason(check.code, i18n)
    }

    case 'min_total_recharged': {
      if (typeof check.required_amount === 'number' && Number.isFinite(check.required_amount)) {
        const required = formatTimedOpenUSD(check.required_amount)
        if (typeof check.current_amount === 'number' && Number.isFinite(check.current_amount)) {
          return t('benefit.timedOpen.dynamicReasons.min_total_recharged', {
            required,
            current: formatTimedOpenUSD(check.current_amount)
          })
        }
        return t('benefit.timedOpen.dynamicReasons.min_total_recharged_no_current', { required })
      }
      return formatStaticTimedOpenReason(check.code, i18n)
    }

    case 'min_account_age_days': {
      if (typeof check.required_days === 'number' && Number.isFinite(check.required_days)) {
        const required = formatDaysCount(check.required_days, i18n)
        if (typeof check.current_days === 'number' && Number.isFinite(check.current_days)) {
          return t('benefit.timedOpen.dynamicReasons.min_account_age_days', {
            required,
            current: formatDaysCount(check.current_days, i18n)
          })
        }
        return t('benefit.timedOpen.dynamicReasons.min_account_age_days_no_current', { required })
      }
      return formatStaticTimedOpenReason(check.code, i18n)
    }

    case 'signup_source': {
      const allowed = (check.allowed_sources || [])
        .map((s) => formatSignupSourceLabel(s, i18n))
        .filter(Boolean)
      if (allowed.length > 0) {
        const sources = allowed.join(sep)
        const current = formatSignupSourceLabel(check.current_source || '', i18n)
        if (current) {
          return t('benefit.timedOpen.dynamicReasons.signup_source', { sources, current })
        }
        return t('benefit.timedOpen.dynamicReasons.signup_source_no_current', { sources })
      }
      return formatStaticTimedOpenReason(check.code, i18n)
    }

    case 'subscription_required': {
      const groups = (check.subscription_group_names || []).map((g) => g.trim()).filter(Boolean)
      if (groups.length > 0) {
        return t('benefit.timedOpen.dynamicReasons.subscription_required_groups', {
          groups: groups.join(sep)
        })
      }
      return formatStaticTimedOpenReason(check.code, i18n)
    }

    case 'subscription_excluded': {
      const groups = (check.subscription_group_names || []).map((g) => g.trim()).filter(Boolean)
      if (groups.length > 0) {
        return t('benefit.timedOpen.dynamicReasons.subscription_excluded_groups', {
          groups: groups.join(sep)
        })
      }
      return formatStaticTimedOpenReason(check.code, i18n)
    }

    default:
      return formatStaticTimedOpenReason(check.code, i18n)
  }
}

/**
 * Resolves formatted eligibility checks for user-facing cards/banners.
 * Failed checks are ordered before passed checks so blockers are immediately visible.
 * Falls back cleanly to static `ineligible_reason` when `eligibility_checks` is absent.
 */
export function resolveTimedOpenEligibilitySummary(
  item: Pick<UserTimedOpenItem, 'eligible' | 'ineligible_reason' | 'eligibility_checks'>,
  i18n: TimedOpenTranslateFns
): TimedOpenEligibilitySummary {
  const rawChecks = item.eligibility_checks || []
  const fallbackReasonText = formatStaticTimedOpenReason(item.ineligible_reason, i18n)

  if (rawChecks.length > 0) {
    const formatted = rawChecks.map((chk) => ({
      code: chk.code,
      passed: Boolean(chk.passed),
      text: formatEligibilityCheckMessage(chk, i18n)
    }))
    const failedChecks = formatted.filter((c) => !c.passed)
    const passedChecks = formatted.filter((c) => c.passed)
    return {
      checks: [...failedChecks, ...passedChecks],
      failedChecks,
      passedChecks,
      fallbackReasonText: failedChecks[0]?.text || fallbackReasonText
    }
  }

  if (!item.eligible) {
    const fallbackItem: TimedOpenFormattedCheck = {
      code: item.ineligible_reason || 'default',
      passed: false,
      text: fallbackReasonText
    }
    return {
      checks: [fallbackItem],
      failedChecks: [fallbackItem],
      passedChecks: [],
      fallbackReasonText
    }
  }

  return {
    checks: [],
    failedChecks: [],
    passedChecks: [],
    fallbackReasonText
  }
}
