import { describe, expect, it } from 'vitest'
import type { UsageLog } from '@/types'
import { benefitExportValues, formatBenefitUSD, formatUsageUSD, usageBillingLabelKey, usageBillingOptions, usageSubscriptionName } from './usageBenefit'

describe('usage benefit billing labels', () => {
  it.each([
    [{ billing_type: 0, benefit_tokens: 25, benefit_funding_source: 'benefit' }, 'usage.billingSourceBenefit'],
    [{ billing_type: 1, benefit_tokens: 25, benefit_funding_source: 'benefit' }, 'usage.billingSourceBenefit'],
    [{ billing_type: 0, benefit_tokens: 10, benefit_funding_source: 'balance' }, 'usage.billingSourceBenefitBalance'],
    [{ billing_type: 1, benefit_tokens: 10, benefit_funding_source: 'subscription' }, 'usage.billingSourceBenefitSubscription'],
    [{ billing_type: 0, benefit_tokens: 0, benefit_funding_source: null }, 'usage.billingSourceBalance'],
    [{ billing_type: 1, benefit_tokens: 0, benefit_funding_source: null }, 'usage.billingSourceSubscription'],
    [{ billing_type: 0, benefit_tokens: 10, benefit_funding_source: null }, 'usage.billingSourceBenefitUnknown'],
  ] as const)('maps persisted source fields without inferring from cost or model', (row, expected) => {
    expect(usageBillingLabelKey(row)).toBe(expected)
  })

  it('retains raw filters for existing links without using them for the five settlement choices', () => {
    const t = (key: string) => key
    expect(usageBillingOptions(t).map(o => o.value)).toEqual([null, 5, 6, 2, 3, 4])
    expect(usageBillingOptions(t, false).map(o => o.value)).toEqual([null, 5, 2, 3])
    expect(usageBillingOptions(t, true, 0)).toContainEqual({ value: 0, label: 'benefit.rawBalance' })
    expect(usageBillingOptions(t, true, 1)).toContainEqual({ value: 1, label: 'benefit.rawSubscription' })
  })

  it('keeps the full stored deduction precision and never presents an unused fallback as paid', () => {
    const row = {
      billing_type: 1, benefit_tokens: 25, benefit_funding_source: 'benefit',
      benefit_original_usd: 0.000006468, benefit_saved_usd: 0.000006468, actual_cost: 0,
      subscription: { template_name: 'Unused plan' },
    } as UsageLog
    expect(usageSubscriptionName(row)).toBe('')
    expect(benefitExportValues(row)).toEqual([25, 0.000006468, 0.000006468, 0])
    expect(benefitExportValues(row, formatBenefitUSD)).toEqual([25, '0.000006468', '0.000006468', '0.00000000'])
    expect(formatBenefitUSD(0.000000000001)).toBe('0.000000000001')
    expect(formatUsageUSD(0.000006468)).toBe('0.000006468')
    expect(formatUsageUSD(0.5, 4)).toBe('0.5000')
  })

  it('handles historical payloads without any benefit properties', () => {
    const row = { billing_type: 0, actual_cost: 0, model: 'deepseek-v4-flash' } as UsageLog
    expect(usageBillingLabelKey(row)).toBe('usage.billingSourceBalance')
    expect(benefitExportValues(row)).toEqual([0, '', 0, 0])
  })
})
