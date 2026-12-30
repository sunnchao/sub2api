import { describe, expect, it } from 'vitest'
import { currencySymbol, formatPaymentAmount, paymentBaseAmount } from '../currency'

describe('paymentBaseAmount', () => {
  it.each([
    [100, 2, 'CNY', 98.03],
    [99.99, 2, 'CNY', 98.02],
    [103, 3, 'CNY', 100],
    [100, 0, 'CNY', 100],
    [103, 2.5, 'JPY', 100],
    [12.469, 1, 'KWD', 12.345],
  ] as const)('recovers the gateway price for %s at %s%% in %s', (paid, rate, currency, base) => {
    expect(paymentBaseAmount(paid, rate, currency)).toBe(base)
  })
})

describe('formatPaymentAmount', () => {
  it('uses the currency default fraction digits', () => {
    expect(formatPaymentAmount(100, 'JPY', 'en-US')).not.toContain('.00')
    expect(formatPaymentAmount(100, 'KRW', 'en-US')).not.toContain('.00')
    expect(formatPaymentAmount(100, 'HKD', 'en-US')).toContain('.00')
  })
})

describe('currencySymbol', () => {
  it('maps common payment currencies and falls back safely', () => {
    expect(currencySymbol('USD')).toBe('$')
    expect(currencySymbol('cny')).toBe('¥')
    expect(currencySymbol('EUR')).toBe('€')
    expect(currencySymbol('')).toBe('¥')
    expect(currencySymbol('XYZ')).toBe('XYZ')
  })
})
