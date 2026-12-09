import { describe, expect, it } from 'vitest'
import {
  BILLING_MODE_IMAGE,
  BILLING_MODE_TOKEN,
  BILLING_MODE_VIDEO,
  accountBilledCost,
  baseCostDetail,
  baseTotalCost,
  getDisplayBillingMode,
  imageUnitPrice,
  isImageUsage
} from '../billingMode'

describe('billingMode helpers', () => {
  it('prefers explicit video mode over image_count', () => {
    expect(
      getDisplayBillingMode({ image_count: 1, billing_mode: BILLING_MODE_VIDEO })
    ).toBe(BILLING_MODE_VIDEO)
    expect(isImageUsage({ image_count: 1, billing_mode: BILLING_MODE_VIDEO })).toBe(false)
  })

  it('infers image when image_count set and mode missing', () => {
    expect(getDisplayBillingMode({ image_count: 2, billing_mode: null })).toBe(BILLING_MODE_IMAGE)
  })

  it('keeps token mode even with image_count', () => {
    expect(
      getDisplayBillingMode({ image_count: 1, billing_mode: BILLING_MODE_TOKEN })
    ).toBe(BILLING_MODE_TOKEN)
  })

  it('uses the base total for image unit price when available', () => {
    expect(
      imageUnitPrice({ image_count: 2, total_cost: 0.125, base_total_cost: 0.1 })
    ).toBe(0.05)
  })

  it('falls back to total cost for image unit price on historical rows', () => {
    expect(
      imageUnitPrice({ image_count: 2, total_cost: 0.1 })
    ).toBe(0.05)
  })

  it('never falls back to the marked-up total when group selling applied', () => {
    const row = { total_cost: 4, base_total_cost: null, group_selling_applied: true }
    expect(baseTotalCost(row)).toBe(0)
    expect(imageUnitPrice({ image_count: 2, ...row })).toBe(0)
  })

  it('bills accounts from the base price, not the group selling price', () => {
    expect(
      accountBilledCost({
        total_cost: 4,
        base_total_cost: 2,
        account_rate_multiplier: 1.5,
        group_selling_applied: true,
      })
    ).toBe(3)
  })

  it('bills accounts at zero when group selling applied without a base snapshot', () => {
    expect(
      accountBilledCost({
        total_cost: 4,
        base_total_cost: null,
        account_stats_cost: null,
        account_rate_multiplier: 1.5,
        group_selling_applied: true,
      })
    ).toBe(0)
  })

  it('prefers the account stats cost when present', () => {
    expect(
      accountBilledCost({
        total_cost: 4,
        base_total_cost: 2,
        account_stats_cost: 1.25,
        account_rate_multiplier: 2,
        group_selling_applied: true,
      })
    ).toBe(2.5)
  })

  it('reads per-component costs from the base snapshot', () => {
    expect(
      baseCostDetail(
        {
          input_cost: 3,
          base_cost_breakdown: { input_cost: 1.5, output_cost: 0.5 },
          group_selling_applied: true,
        },
        'input_cost'
      )
    ).toBe(1.5)
  })

  it('never falls back to marked-up components when a snapshot lacks the key', () => {
    expect(
      baseCostDetail(
        {
          input_cost: 3,
          base_cost_breakdown: { output_cost: 0.5 },
          group_selling_applied: true,
        },
        'input_cost'
      )
    ).toBe(0)
  })

  it('falls back to stored components for historical rows without a snapshot', () => {
    expect(baseCostDetail({ input_cost: 3 }, 'input_cost')).toBe(3)
  })
})
