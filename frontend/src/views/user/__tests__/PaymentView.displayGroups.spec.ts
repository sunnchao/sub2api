import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, shallowMount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { createI18n } from 'vue-i18n'
import PaymentView from '../PaymentView.vue'
import type { CheckoutInfoResponse, PlanDisplayGroup, SubscriptionPlan } from '@/types/payment'

const routeState = vi.hoisted(() => ({
  path: '/purchase',
  query: {} as Record<string, unknown>,
}))
const getCheckoutInfo = vi.hoisted(() => vi.fn())

vi.mock('vue-router', async () => {
  const actual = await vi.importActual<typeof import('vue-router')>('vue-router')
  return {
    ...actual,
    useRoute: () => routeState,
    useRouter: () => ({
      replace: vi.fn(),
      push: vi.fn(),
      resolve: vi.fn(() => ({ href: '/payment/stripe' })),
    }),
  }
})

vi.mock('@/stores/auth', () => ({
  useAuthStore: () => ({
    user: { username: 'demo-user', balance: 200 },
    refreshUser: vi.fn(),
  }),
}))

vi.mock('@/stores/payment', () => ({
  usePaymentStore: () => ({ createOrder: vi.fn() }),
}))

vi.mock('@/stores/subscriptions', () => ({
  useSubscriptionStore: () => ({
    activeSubscriptions: [],
    fetchActiveSubscriptions: vi.fn().mockResolvedValue(undefined),
  }),
}))

vi.mock('@/stores', () => ({
  useAppStore: () => ({
    showError: vi.fn(),
    showInfo: vi.fn(),
    showWarning: vi.fn(),
    cachedPublicSettings: {
      payment_enabled: true,
      subscription_enabled: true,
    },
  }),
}))

vi.mock('@/api/payment', () => ({
  paymentAPI: {
    getCheckoutInfo,
    getMyOrders: vi.fn().mockResolvedValue({ data: { items: [], total: 0 } }),
    confirmTerms: vi.fn(),
  },
}))

const i18n = createI18n({
  legacy: false,
  locale: 'zh',
  fallbackWarn: false,
  missingWarn: false,
  messages: {
    zh: {
      common: { cancel: '取消', close: '关闭' },
      payment: {
        tabTopUp: '充值',
        tabSubscribe: '订阅',
        planTabs: { all: '全部', other: '其他' },
        boundGroupsCount: '已绑定分组（{count}）',
        planCard: {
          rate: '倍率',
          peakRate: '高峰倍率',
          unlimited: '不限',
          quota: '配额',
          hourlyLimit: '{hours}小时限额',
          dailyLimit: '日限额',
          weeklyLimit: '周限额',
          monthlyLimit: '月限额',
        },
        days: '天',
      },
    },
  },
})

function makePlan(id: number, name: string, displayGroups: PlanDisplayGroup[] = []): SubscriptionPlan {
  return {
    id,
    group_id: 1,
    group_ids: [1],
    group_platform: 'anthropic',
    group_name: 'Claude Sub',
    display_group_ids: displayGroups.map(g => g.id),
    display_groups: displayGroups,
    rate_multiplier: 1,
    name,
    description: `${name} desc`,
    price: 10 + id,
    validity_days: 30,
    validity_unit: 'days',
    features: [],
    for_sale: true,
    sort_order: id,
  }
}

function checkoutFixture(plans: SubscriptionPlan[], planDisplayGroups: PlanDisplayGroup[] = []): { data: CheckoutInfoResponse } {
  return {
    data: {
      methods: { alipay: { daily_limit: 0, daily_used: 0, daily_remaining: 0, single_min: 1, single_max: 1000, fee_rate: 0, available: true } },
      global_min: 1,
      global_max: 1000,
      plans,
      plan_display_groups: planDisplayGroups,
      balance_disabled: false,
      balance_recharge_multiplier: 1,
      subscription_usd_to_cny_rate: 0,
      recharge_fee_rate: 0,
      help_text: '',
      help_image_url: '',
      stripe_publishable_key: '',
    },
  }
}

function mountPaymentView() {
  return shallowMount(PaymentView, {
    global: {
      plugins: [i18n, createPinia()],
      stubs: {
        AppLayout: { template: '<div><slot /></div>' },
        SubscriptionPlanCard: {
          props: ['plan'],
          emits: ['select'],
          template: '<button data-testid="plan-card-stub" :data-plan-id="plan.id" @click="$emit(\'select\', plan)">{{ plan.name }}</button>',
        },
        SubscriptionGroupsBadges: true,
        PaymentMethodSelector: true,
        PaymentStatusPanel: true,
        RechargeTermsModal: true,
        RedeemStoreModal: true,
        Icon: true,
      },
    },
  })
}

describe('PaymentView secondary display group tabs', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    routeState.path = '/purchase'
    routeState.query = { tab: 'subscription' }
  })

  it('hides the secondary tab bar when no for-sale plan has a display group', async () => {
    getCheckoutInfo.mockResolvedValueOnce(
      checkoutFixture([makePlan(1, 'Plan A'), makePlan(2, 'Plan B')], [{ id: 9, name: 'Unused', sort_order: 0 }]),
    )
    const wrapper = mountPaymentView()
    await flushPromises()

    expect(wrapper.find('[data-testid="plan-display-group-tabs"]').exists()).toBe(false)
    expect(wrapper.findAll('[data-testid="plan-card-stub"]')).toHaveLength(2)
  })

  it('renders ordered tabs, auto Other tab, multi-group membership, dynamic grid columns, and preserves active tab on cancel', async () => {
    const gHot: PlanDisplayGroup = { id: 10, name: 'Hot', sort_order: 0 }
    const gClaude: PlanDisplayGroup = { id: 20, name: 'Claude', sort_order: 1 }
    const gCodex: PlanDisplayGroup = { id: 30, name: 'Codex', sort_order: 2 }
    const gEmpty: PlanDisplayGroup = { id: 40, name: 'Empty', sort_order: 3 }

    getCheckoutInfo.mockResolvedValueOnce(
      checkoutFixture(
        [
          makePlan(1, 'Multi Plan', [gHot, gClaude]),
          makePlan(2, 'Claude Only', [gClaude]),
          makePlan(3, 'Codex Only', [gCodex]),
          makePlan(4, 'Ungrouped Plan', []),
        ],
        [gEmpty, gCodex, gHot, gClaude],
      ),
    )

    const wrapper = mountPaymentView()
    await flushPromises()

    const tabs = wrapper.findAll('[data-testid="plan-display-group-tab"]')
    expect(tabs.map(t => t.attributes('data-tab-key'))).toEqual(['all', 'group:10', 'group:20', 'group:30', 'other'])
    expect(tabs.map(t => t.text())).toEqual(['全部4', 'Hot1', 'Claude2', 'Codex1', '其他1'])

    // "All" deduplicates Multi Plan and uses 3-column grid for 4 cards
    const allCards = wrapper.findAll('[data-testid="plan-card-stub"]')
    expect(allCards).toHaveLength(4)
    expect(allCards[0].element.parentElement?.className).toContain('lg:grid-cols-3')

    // Multi Plan appears under Hot (1 card -> 2-column grid without lg:grid-cols-3)
    await wrapper.get('[data-tab-key="group:10"]').trigger('click')
    const hotCards = wrapper.findAll('[data-testid="plan-card-stub"]')
    expect(hotCards.map(c => c.text())).toEqual(['Multi Plan'])
    expect(hotCards[0].element.parentElement?.className).not.toContain('lg:grid-cols-3')
    expect(hotCards[0].element.parentElement?.className).toContain('sm:grid-cols-2')

    // Multi Plan also appears under Claude
    await wrapper.get('[data-tab-key="group:20"]').trigger('click')
    expect(wrapper.findAll('[data-testid="plan-card-stub"]').map(c => c.text())).toEqual(['Multi Plan', 'Claude Only'])

    // Enter confirm panel then cancel -> preserves selected Claude tab
    await wrapper.findAll('[data-testid="plan-card-stub"]')[0].trigger('click')
    await flushPromises()
    expect(wrapper.find('[data-testid="plan-display-group-tabs"]').exists()).toBe(false)
    await wrapper.findAll('button').find(b => b.text() === '取消')!.trigger('click')
    await flushPromises()
    expect(wrapper.get('[data-tab-key="group:20"]').attributes('aria-pressed')).toBe('true')
    expect(wrapper.findAll('[data-testid="plan-card-stub"]').map(c => c.text())).toEqual(['Multi Plan', 'Claude Only'])

    // Other tab shows only ungrouped plan
    await wrapper.get('[data-tab-key="other"]').trigger('click')
    expect(wrapper.findAll('[data-testid="plan-card-stub"]').map(c => c.text())).toEqual(['Ungrouped Plan'])
  })

  it('hides the Other tab when every for-sale plan belongs to at least one display group', async () => {
    const gHot: PlanDisplayGroup = { id: 10, name: 'Hot', sort_order: 0 }
    getCheckoutInfo.mockResolvedValueOnce(
      checkoutFixture([makePlan(1, 'Plan A', [gHot]), makePlan(2, 'Plan B', [gHot])], [gHot]),
    )

    const wrapper = mountPaymentView()
    await flushPromises()

    const tabKeys = wrapper.findAll('[data-testid="plan-display-group-tab"]').map(t => t.attributes('data-tab-key'))
    expect(tabKeys).toEqual(['all', 'group:10'])
  })
})
