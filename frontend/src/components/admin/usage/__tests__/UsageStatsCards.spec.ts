import { describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'

import UsageStatsCards from '../UsageStatsCards.vue'

const messages: Record<string, string> = {
  'usage.totalRequests': 'Total Requests',
  'usage.inSelectedRange': 'in selected range',
  'usage.totalTokens': 'Total Tokens',
  'usage.in': 'In',
  'usage.out': 'Out',
  'usage.cacheTotal': 'Cache',
  'usage.cacheBreakdown': 'Cache Token Breakdown',
  'usage.cacheCreationTokensLabel': 'Cache Creation',
  'usage.cacheReadTokensLabel': 'Cache Read',
  'usage.totalCost': 'Total Cost',
  'usage.accountCost': 'Cost',
  'usage.standardCost': 'Standard',
  'usage.avgDuration': 'Avg Duration',
}

vi.mock('vue-i18n', async () => {
  const actual = await vi.importActual<typeof import('vue-i18n')>('vue-i18n')
  return {
    ...actual,
    useI18n: () => ({
      t: (key: string) => messages[key] ?? key,
    }),
  }
})

const stats = {
  total_requests: 1,
  total_input_tokens: 100,
  total_output_tokens: 50,
  total_cache_tokens: 34,
  total_cache_creation_tokens: 12,
  total_cache_read_tokens: 22,
  total_tokens: 184,
  total_cost: 0.001,
  total_actual_cost: 0.001,
  total_account_cost: 0.001,
  average_duration_ms: 250,
}

describe('UsageStatsCards', () => {
  it('preserves ordinary sub-cent totals and shows a separate benefit-only subtotal', async () => {
    const amounts = { ...stats, total_actual_cost: 0.000006468, total_cost: 0.000006468 }
    const wrapper = mount(UsageStatsCards, {
      props: { stats: amounts, showAccountCost: false },
      global: { stubs: { Icon: true, Teleport: true } },
    })
    expect(wrapper.text()).toContain('$0.000006468')
    expect(wrapper.text()).not.toContain('benefit.coveredRequests')
    const benefit = {
      tokens: 25, original_usd: 0.000006468, saved_usd: 0.000006468, net_usd: 0,
      only_requests: 1, balance_requests: 0, subscription_requests: 0, unknown_requests: 0,
    }
    await wrapper.setProps({ stats: { ...amounts, total_actual_cost: 0, benefit } })
    expect(wrapper.text()).toContain('usage.billingSourceBenefit × 1')
    expect(wrapper.text()).toContain('benefit.saving$0.000006468')
    expect(wrapper.text()).toContain('benefit.netCharge$0.00000000')
    expect(wrapper.text()).not.toContain('usage.billingSourceBenefitBalance')
  })

  it('shows cache token breakdown values', () => {
    const wrapper = mount(UsageStatsCards, {
      props: {
        stats,
      },
      global: {
        stubs: {
          Icon: true,
          Teleport: true,
        },
      },
    })

    const text = wrapper.text()
    expect(text).toContain('Cache: 34')
    expect(text).toContain('Cache Token Breakdown')
    expect(text).toContain('Cache Creation')
    expect(text).toContain('12')
    expect(text).toContain('Cache Read')
    expect(text).toContain('22')
  })

  it('keeps the cache tooltip out of the layout while it is hidden', () => {
    const wrapper = mount(UsageStatsCards, {
      props: {
        stats,
      },
      global: {
        stubs: {
          Icon: true,
          Teleport: true,
        },
      },
    })

    // 浮层挂到 body 且默认 display: none，固定宽度不会撑宽窄屏页面
    const tooltip = wrapper.get('[role="tooltip"]')
    expect(tooltip.isVisible()).toBe(false)
  })
})
