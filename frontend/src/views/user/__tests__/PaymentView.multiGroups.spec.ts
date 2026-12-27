import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, shallowMount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { createI18n } from 'vue-i18n'
import PaymentView from '../PaymentView.vue'
import type { CheckoutInfoResponse, SubscriptionPlan } from '@/types/payment'
import type { UserSubscription } from '@/types'

const routeState = vi.hoisted(() => ({
  path: '/purchase',
  query: {} as Record<string, unknown>,
}))
const getCheckoutInfo = vi.hoisted(() => vi.fn())
const activeSubsState = vi.hoisted(() => ({
  items: [] as UserSubscription[],
}))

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
    user: { username: 'demo-user', balance: 100 },
    refreshUser: vi.fn(),
  }),
}))

vi.mock('@/stores/payment', () => ({
  usePaymentStore: () => ({ createOrder: vi.fn() }),
}))

vi.mock('@/stores/subscriptions', () => ({
  useSubscriptionStore: () => ({
    get activeSubscriptions() {
      return activeSubsState.items
    },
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
      server_utc_offset: '+08:00',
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
      payment: {
        activeSubscription: '当前有效订阅',
        multiPlatform: '多平台',
        partialPeakRate: '部分分组含高峰倍率',
        boundGroupsCount: '共绑定 {count} 个分组',
        groupFallback: '分组 #{id}',
        planCard: {
          quota: '额度',
          rate: '倍率',
          peakRate: '高峰倍率',
          unlimited: '不限',
          hourlyLimit: '{hours}小时限额',
          dailyLimit: '日限额',
          weeklyLimit: '周限额',
          monthlyLimit: '月限额',
        },
        purchaseMode: {
          title: '购买方式',
          stackLabel: '叠加新订阅',
          stackDesc: '新开一条',
          renewLabel: '续期已有订阅',
          renewDesc: '延长到期时间',
          selectTarget: '选择要续期的订阅',
        },
      },
      userSubscriptions: {
        daysRemaining: '剩余 {days} 天',
        noExpiration: '永久有效',
        status: { active: '生效中' },
      },
    },
  },
})

const comboPlan: SubscriptionPlan = {
  id: 77,
  group_id: 10,
  group_ids: [10, 20, 30],
  template_id: 5,
  template_name: 'Combo Pro',
  group_platform: 'anthropic',
  group_name: 'Claude Sub',
  groups: [
    { id: 10, name: 'Claude Sub', platform: 'anthropic', subscription_type: 'subscription', status: 'active', rate_multiplier: 1.0 },
    { id: 20, name: 'OpenAI Std', platform: 'openai', subscription_type: 'standard', status: 'active', rate_multiplier: 1.5, peak_rate_enabled: true, peak_start: '09:00', peak_end: '18:00', peak_rate_multiplier: 2.0 },
    { id: 30, name: 'Gemini Std', platform: 'gemini', subscription_type: 'standard', status: 'active', rate_multiplier: 0.8 },
  ],
  rate_multiplier: 1.0,
  name: 'Combo Pro Monthly',
  description: 'Cross-platform plan',
  price: 59,
  validity_days: 30,
  validity_unit: 'days',
  features: [],
  for_sale: true,
  sort_order: 1,
}

const activeSub = {
  id: 88,
  user_id: 1,
  group_id: 10,
  group_ids: [10, 20, 30],
  template_id: 5,
  template_name: 'Combo Pro',
  status: 'active',
  starts_at: '2026-01-01T00:00:00Z',
  expires_at: new Date(Date.now() + 10 * 24 * 60 * 60 * 1000).toISOString(),
  daily_usage_usd: 0,
  weekly_usage_usd: 0,
  monthly_usage_usd: 0,
  hourly_usage_usd: 0,
  daily_window_start: null,
  weekly_window_start: null,
  monthly_window_start: null,
  hourly_window_start: null,
  created_at: '',
  updated_at: '',
  groups: [
    { id: 10, name: 'Claude Sub', platform: 'anthropic', rate_multiplier: 1.0, status: 'active' },
    { id: 20, name: 'OpenAI Std', platform: 'openai', rate_multiplier: 1.5, status: 'active' },
    { id: 30, name: 'Gemini Std', platform: 'gemini', rate_multiplier: 0.8, status: 'active' },
  ],
} as UserSubscription

describe('PaymentView multi-group regions B, C, and D', () => {
  beforeEach(() => {
    routeState.path = '/purchase'
    routeState.query = { tab: 'subscription' }
    activeSubsState.items = [activeSub]
    getCheckoutInfo.mockResolvedValue({
      data: {
        methods: { alipay: { min_amount: 1, max_amount: 1000, fee_rate: 0 } },
        global_min: 1,
        global_max: 1000,
        plans: [comboPlan],
        balance_disabled: false,
        balance_recharge_multiplier: 1,
        subscription_usd_to_cny_rate: 0,
        recharge_fee_rate: 0,
        recharge_bonus_tiers: [],
        recharge_bonus_mode: 'fixed',
        recharge_bonus_notice: '',
        help_text: '',
        help_image_url: '',
        stripe_publishable_key: '',
        alipay_force_qrcode: false,
        alipay_mobile_precreate_deep_link: false,
        recharge_terms_required: false,
      } as CheckoutInfoResponse,
    })
  })

  it('shows bound groups beside template_name in Region B, expands groups in Region C, and formats Region D renewal label', async () => {
    const wrapper = shallowMount(PaymentView, {
      global: {
        plugins: [i18n, createPinia()],
        stubs: {
          AppLayout: { template: '<div><slot /></div>' },
          SubscriptionPlanCard: {
            props: ['plan'],
            emits: ['select'],
            template: '<button data-testid="pick-plan-btn" @click="$emit(\'select\', plan)">{{ plan.name }}</button>',
          },
          SubscriptionGroupsBadges: {
            props: { items: Array, showAll: Boolean, showRate: Boolean },
            template: '<div data-testid="badges-stub" :data-show-all="String(showAll)" :data-show-rate="String(showRate)"><span v-for="i in items" :key="i.id">{{ i.name }}</span></div>',
          },
          PaymentMethodSelector: true,
          PaymentStatusPanel: true,
          RechargeTermsModal: true,
          RedeemStoreModal: true,
          Icon: true,
        },
      },
    })
    await flushPromises()

    // Region B: active subscriptions list keeps template_name AND renders bound group badges + multi-platform badge
    const activeSection = wrapper.get('[data-testid="active-subscriptions-section"]')
    expect(activeSection.text()).toContain('Combo Pro')
    expect(activeSection.text()).toContain('Claude Sub')
    expect(activeSection.text()).toContain('OpenAI Std')
    expect(activeSection.text()).toContain('Gemini Std')
    expect(activeSection.text()).toContain('多平台')
    expect(activeSection.text()).toContain('×0.8–×1.5')

    // Select plan to enter Region C (confirm purchase card)
    await wrapper.get('[data-testid="pick-plan-btn"]').trigger('click')
    await flushPromises()

    const confirmGroups = wrapper.get('[data-testid="confirm-plan-bound-groups"]')
    const confirmBadges = confirmGroups.get('[data-testid="badges-stub"]')
    expect(confirmBadges.attributes('data-show-all')).toBe('true')
    expect(confirmBadges.attributes('data-show-rate')).toBe('true')
    expect(confirmGroups.text()).toContain('共绑定 3 个分组')
    expect(confirmGroups.text()).toContain('Claude Sub')
    expect(confirmGroups.text()).toContain('OpenAI Std')
    expect(confirmGroups.text()).toContain('Gemini Std')

    // Switch to renew mode to verify Region D dropdown option label
    await wrapper.get('[data-testid="purchase-mode-renew"]').trigger('click')
    await flushPromises()
    const optionText = wrapper.get('[data-testid="target-subscription-select"] option').text()
    expect(optionText).toContain('#88 · Combo Pro (Claude Sub、OpenAI Std +1)')
  })
})
