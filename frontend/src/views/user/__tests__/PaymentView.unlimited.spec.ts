import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import PaymentView from '../PaymentView.vue'
import GroupBadge from '@/components/common/GroupBadge.vue'
import type { CheckoutInfoResponse, SubscriptionPlan } from '@/types/payment'
import type { UserSubscription } from '@/types'

const subscriptionStoreMock = vi.hoisted(() => ({
  activeSubscriptions: [] as UserSubscription[],
  fetchActiveSubscriptions: vi.fn().mockResolvedValue([]),
  invalidateCache: vi.fn(),
}))

const getCheckoutInfo = vi.hoisted(() => vi.fn())

vi.mock('vue-router', async () => {
  const actual = await vi.importActual<typeof import('vue-router')>('vue-router')
  return {
    ...actual,
    useRoute: () => ({ path: '/purchase', query: { tab: 'subscription' } }),
    useRouter: () => ({ push: vi.fn(), replace: vi.fn(), resolve: () => ({ href: '' }) }),
  }
})

vi.mock('vue-i18n', async () => {
  const actual = await vi.importActual<typeof import('vue-i18n')>('vue-i18n')
  return {
    ...actual,
    useI18n: () => ({ t: (k: string) => k, locale: { value: 'zh' } }),
  }
})

vi.mock('@/stores/auth', () => ({
  useAuthStore: () => ({ user: { id: 1, balance: 100 }, refreshUser: vi.fn() }),
}))
vi.mock('@/stores/payment', () => ({
  usePaymentStore: () => ({ createOrder: vi.fn() }),
}))
vi.mock('@/stores/subscriptions', () => ({
  useSubscriptionStore: () => subscriptionStoreMock,
}))
vi.mock('@/stores/app', () => ({
  useAppStore: () => ({
    showError: vi.fn(),
    showSuccess: vi.fn(),
    cachedPublicSettings: { payment_enabled: true, subscription_enabled: true },
  }),
}))
vi.mock('@/stores', () => ({
  useAppStore: () => ({
    showError: vi.fn(),
    showSuccess: vi.fn(),
    showInfo: vi.fn(),
    showWarning: vi.fn(),
    cachedPublicSettings: { payment_enabled: true, subscription_enabled: true },
  }),
}))
vi.mock('@/api/payment', () => ({
  paymentAPI: {
    getCheckoutInfo,
    getMyOrders: vi.fn().mockResolvedValue({ data: { items: [], total: 0 } }),
    confirmTerms: vi.fn(),
  },
}))

const plan: SubscriptionPlan = {
  id: 11,
  group_id: 10,
  group_ids: [10],
  template_id: 5,
  template_name: 'Claude Pro',
  group_platform: 'anthropic',
  group_name: 'Claude Sub',
  rate_multiplier: 1,
  daily_limit_usd: 20,
  weekly_limit_usd: null,
  monthly_limit_usd: 300,
  hourly_limit_usd: null,
  hourly_window_hours: 5,
  name: 'Claude Pro 30d',
  description: 'Stackable plan',
  price: 29,
  validity_days: 30,
  validity_unit: 'days',
  features: [],
  for_sale: true,
  sort_order: 1,
}

const checkoutResponse: { data: CheckoutInfoResponse } = {
  data: {
    methods: { alipay: { daily_limit: 0, daily_used: 0, daily_remaining: 0, single_min: 1, single_max: 1000, fee_rate: 0, available: true } },
    global_min: 1,
    global_max: 1000,
    plans: [plan],
    plan_display_groups: [],
    balance_disabled: false,
    balance_recharge_multiplier: 1,
    subscription_usd_to_cny_rate: 0,
    recharge_fee_rate: 0,
    help_text: '',
    help_image_url: '',
    stripe_publishable_key: '',
  },
}

describe('unlimited subscription payment exclusion and GroupBadge', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    getCheckoutInfo.mockResolvedValue(checkoutResponse)
    subscriptionStoreMock.activeSubscriptions = [
      {
        id: 200,
        user_id: 1,
        group_id: 10,
        template_id: 5,
        status: 'active',
        starts_at: '2026-01-01T00:00:00Z',
        expires_at: null,
      } as UserSubscription,
      {
        id: 201,
        user_id: 1,
        group_id: 10,
        template_id: 5,
        status: 'active',
        starts_at: '2026-01-01T00:00:00Z',
        expires_at: '2027-02-01T00:00:00Z',
      } as UserSubscription,
    ]
  })

  it('excludes unlimited subscriptions from renewal targets while keeping finite ones selectable', async () => {
    const wrapper = mount(PaymentView, {
      global: {
        plugins: [createPinia()],
        stubs: {
          AppLayout: { template: '<div><slot /></div>' },
          Icon: true,
          Teleport: true,
          AmountInput: true,
          PaymentMethodSelector: true,
          PaymentStatusPanel: true,
          RechargeTermsModal: true,
          RedeemStoreModal: true,
          SubscriptionGroupsBadges: true,
          SubscriptionPlanCard: {
            name: 'SubscriptionPlanCard',
            props: ['plan'],
            emits: ['select'],
            template: '<button data-testid="pick-plan" @click="$emit(\'select\', plan)">pick</button>',
          },
        },
      },
    })
    await flushPromises()
    await wrapper.get('[data-testid="pick-plan"]').trigger('click')
    await flushPromises()
    await wrapper.get('[data-testid="purchase-mode-renew"]').trigger('click')
    await flushPromises()

    const options = wrapper.get('[data-testid="target-subscription-select"]').findAll('option')
    expect(options).toHaveLength(1)
    expect(options[0]!.attributes('value')).toBe('201')
  })

  it('hides purchase mode selector when the user only owns unlimited subscriptions', async () => {
    subscriptionStoreMock.activeSubscriptions = [
      {
        id: 200,
        user_id: 1,
        group_id: 10,
        template_id: 5,
        status: 'active',
        starts_at: '2026-01-01T00:00:00Z',
        expires_at: null,
      } as UserSubscription,
    ]
    const wrapper = mount(PaymentView, {
      global: {
        plugins: [createPinia()],
        stubs: {
          AppLayout: { template: '<div><slot /></div>' },
          Icon: true,
          Teleport: true,
          AmountInput: true,
          PaymentMethodSelector: true,
          PaymentStatusPanel: true,
          RechargeTermsModal: true,
          RedeemStoreModal: true,
          SubscriptionGroupsBadges: true,
          SubscriptionPlanCard: {
            name: 'SubscriptionPlanCard',
            props: ['plan'],
            emits: ['select'],
            template: '<button data-testid="pick-plan" @click="$emit(\'select\', plan)">pick</button>',
          },
        },
      },
    })
    await flushPromises()
    await wrapper.get('[data-testid="pick-plan"]').trigger('click')
    await flushPromises()

    expect(wrapper.find('[data-testid="subscription-purchase-mode"]').exists()).toBe(false)
  })

  it('renders never-expires badge in GroupBadge when unlimited is true', () => {
    const wrapper = mount(GroupBadge, {
      props: {
        name: 'Claude VIP',
        subscriptionType: 'subscription',
        platform: 'anthropic',
        unlimited: true,
      },
      global: {
        stubs: { PlatformIcon: true },
      },
    })
    expect(wrapper.text()).toContain('∞')
    expect(wrapper.text()).toContain('admin.users.neverExpires')
  })
})
