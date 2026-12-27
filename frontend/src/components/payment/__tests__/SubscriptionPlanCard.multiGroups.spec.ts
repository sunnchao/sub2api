import { mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'
import { createPinia } from 'pinia'
import { createI18n } from 'vue-i18n'
import type { SubscriptionPlan } from '@/types/payment'
import type { UserSubscription } from '@/types'
import SubscriptionPlanCard from '../SubscriptionPlanCard.vue'

const i18n = createI18n({
  legacy: false,
  locale: 'zh',
  fallbackWarn: false,
  missingWarn: false,
  messages: {
    zh: {
      common: { close: '关闭' },
      payment: {
        days: '天',
        weeks: '周',
        months: '月',
        perMonth: '月',
        models: '支持模型',
        multiPlatform: '多平台',
        partialPeakRate: '部分分组含高峰倍率',
        boundGroups: '绑定分组',
        boundGroupsCount: '共绑定 {count} 个分组',
        groupFallback: '分组 #{id}',
        groupUnavailable: '已缺失',
        groupDisabled: '已禁用',
        ownedBadge: '已开通',
        subscribeNow: '立即订阅',
        planCard: {
          quota: '额度',
          rate: '倍率',
          unlimited: '不限',
          hourlyLimit: '{hours}小时限额',
          dailyLimit: '日限额',
          weeklyLimit: '周限额',
          monthlyLimit: '月限额',
        },
      },
    },
  },
})

describe('SubscriptionPlanCard multi-group support', () => {
  const comboPlan: SubscriptionPlan = {
    id: 50,
    group_id: 10,
    group_ids: [10, 20, 30],
    group_platform: 'anthropic',
    group_name: 'Claude Sub',
    groups: [
      { id: 10, name: 'Claude Sub', platform: 'anthropic', subscription_type: 'subscription', status: 'active', rate_multiplier: 0.8 },
      { id: 20, name: 'OpenAI Std', platform: 'openai', subscription_type: 'standard', status: 'active', rate_multiplier: 1.5, peak_rate_enabled: true, peak_start: '09:00', peak_end: '18:00', peak_rate_multiplier: 2.0 },
      { id: 30, name: 'Antigravity', platform: 'antigravity', subscription_type: 'standard', status: 'active', rate_multiplier: 1.0, supported_model_scopes: ['claude', 'gemini_image'] },
    ],
    rate_multiplier: 0.8,
    supported_model_scopes: ['claude', 'gemini_image'],
    name: 'All-in-One Combo',
    description: 'Cross-platform bundle',
    price: 99,
    validity_days: 30,
    validity_unit: 'days',
    features: [],
    for_sale: true,
    sort_order: 1,
  }

  it('shows multi-platform badge, gradient accent bar, rate range, partial peak rate hint, and hides Antigravity scopes on multi-platform summary', () => {
    const wrapper = mount(SubscriptionPlanCard, {
      props: { plan: comboPlan },
      global: { plugins: [i18n, createPinia()] },
    })

    const text = wrapper.text()
    expect(text).toContain('多平台')
    expect(text).toContain('×0.8–×1.5')
    expect(text).toContain('部分分组含高峰倍率')
    expect(text).not.toContain('Imagen')
    expect(wrapper.html()).toContain('bg-gradient-to-r')
    expect(wrapper.find('[data-testid="subscription-groups-more-btn"]').text()).toBe('+1')
  })

  it('matches owned badge by exact group_ids set equality for direct plans', () => {
    const subsetSub = {
      id: 1, user_id: 1, group_id: 10, group_ids: [10, 20], status: 'active',
      starts_at: '', expires_at: '2099-01-01T00:00:00Z',
      daily_usage_usd: 0, weekly_usage_usd: 0, monthly_usage_usd: 0, hourly_usage_usd: 0,
      daily_window_start: null, weekly_window_start: null, monthly_window_start: null, hourly_window_start: null,
      created_at: '', updated_at: '',
    } as UserSubscription

    const wrapperSubset = mount(SubscriptionPlanCard, {
      props: { plan: comboPlan, activeSubscriptions: [subsetSub] },
      global: { plugins: [i18n, createPinia()] },
    })
    expect(wrapperSubset.find('[data-testid="plan-owned-badge"]').exists()).toBe(false)

    const reorderedExactSub = { ...subsetSub, id: 2, group_ids: [30, 10, 20] } as UserSubscription
    const wrapperExact = mount(SubscriptionPlanCard, {
      props: { plan: comboPlan, activeSubscriptions: [reorderedExactSub] },
      global: { plugins: [i18n, createPinia()] },
    })
    expect(wrapperExact.find('[data-testid="plan-owned-badge"]').exists()).toBe(true)
  })
})
