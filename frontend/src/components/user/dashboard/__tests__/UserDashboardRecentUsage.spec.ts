import { describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'

vi.mock('vue-i18n', async () => {
  const actual = await vi.importActual<typeof import('vue-i18n')>('vue-i18n')
  return {
    ...actual,
    useI18n: () => ({
      t: (key: string, params?: { count: string }) => params ? key + ' ' + params.count : key,
    }),
  }
})

import UserDashboardRecentUsage from '../UserDashboardRecentUsage.vue'
import type { UsageLog } from '@/types'

function makeLog(over: Partial<UsageLog> = {}): UsageLog {
  return {
    id: 1,
    user_id: 1,
    api_key_id: 1,
    account_id: null,
    request_id: 'req-1',
    model: 'gpt-4o',
    group_id: null,
    subscription_id: null,
    input_tokens: 100,
    output_tokens: 50,
    cache_creation_tokens: 0,
    cache_read_tokens: 0,
    cache_creation_5m_tokens: 0,
    cache_creation_1h_tokens: 0,
    input_cost: 0.001,
    output_cost: 0.002,
    cache_creation_cost: 0,
    cache_read_cost: 0,
    total_cost: 0.003,
    actual_cost: 0.003,
    rate_multiplier: 1,
    long_context_billing_applied: false,
    billing_type: 0,
    stream: false,
    native_compaction_v2: false,
    duration_ms: null,
    first_token_ms: null,
    image_count: 0,
    created_at: '2026-01-01T00:00:00Z',
    ...over,
  } as UsageLog
}

function mountCard(logs: UsageLog[]) {
  return mount(UserDashboardRecentUsage, {
    props: { data: logs, loading: false },
    global: {
      stubs: {
        Icon: true,
        RouterLink: true,
      },
    },
  })
}

describe('UserDashboardRecentUsage standard price', () => {
  it('distinguishes 19 input/output tokens from a 25-token deduction that includes 6 cached reads', () => {
    const wrapper = mountCard([makeLog({
      input_tokens: 11, output_tokens: 8, cache_read_tokens: 6,
      total_cost: 0.000006468, actual_cost: 0, billing_type: 1,
      benefit_tokens: 25, benefit_funding_source: 'benefit',
    })])
    expect(wrapper.text()).toContain('19 tokens')
    expect(wrapper.text()).toContain('dashboard.cachedTokensExcluded 6')
    expect(wrapper.text()).toContain('usage.billingSourceBenefit · 25 Token')
    expect(wrapper.text()).toContain('$0.000006468')
    expect(wrapper.text()).not.toContain('usage.billingSourceSubscription')
  })

  it('shows the customer standard total including group selling', () => {
    const wrapper = mountCard([
      makeLog({
        total_cost: 0.006,
        base_total_cost: 0.004,
        group_selling_applied: true,
      }),
    ])

    expect(wrapper.text()).toContain('$0.0060')
    expect(wrapper.text()).not.toContain('$0.0040')
  })

  it('shows the customer standard total when no base snapshot exists', () => {
    const wrapper = mountCard([
      makeLog({
        total_cost: 0.006,
        base_total_cost: null,
        group_selling_applied: true,
      }),
    ])

    expect(wrapper.text()).toContain('$0.0060')
    expect(wrapper.text()).not.toContain('$0.0000')
  })

  it('falls back to total cost for historical rows without a snapshot', () => {
    const wrapper = mountCard([makeLog({ total_cost: 0.006 })])

    expect(wrapper.text()).toContain('$0.0060')
  })
})
