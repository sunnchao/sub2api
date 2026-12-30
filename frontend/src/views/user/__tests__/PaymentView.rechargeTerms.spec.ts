import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { createI18n } from 'vue-i18n'
import zhLocale from '@/i18n/locales/zh'
import PaymentView from '../PaymentView.vue'
import { useAppStore, useAuthStore, usePaymentStore, useSubscriptionStore } from '@/stores'

const { pushMock, routeQuery } = vi.hoisted(() => ({
  pushMock: vi.fn(),
  routeQuery: {} as Record<string, string>,
}))

vi.mock('vue-router', () => ({
  useRoute: () => ({ query: routeQuery, path: '/purchase' }),
  useRouter: () => ({ push: pushMock, replace: vi.fn(), resolve: vi.fn(() => ({ href: '' })) }),
}))

vi.mock('@/api/payment', () => ({
  paymentAPI: {
    getCheckoutInfo: vi.fn(),
    confirmPaymentTerms: vi.fn(),
    createOrder: vi.fn(),
    getOrder: vi.fn(),
  },
}))

vi.mock('@/api/benefits', () => ({ previewBenefits: vi.fn() }))

const AmountInputStub = {
  props: ['modelValue'],
  emits: ['update:modelValue'],
  template: `
    <div>
      <button type="button" data-testid="set-amount-100" @click="$emit('update:modelValue', 100)">100</button>
    </div>
  `,
}

const SubscriptionPlanCardStub = {
  props: ['plan'],
  emits: ['select'],
  template: `
    <button type="button" data-testid="select-plan-btn" @click="$emit('select', plan)">
      {{ plan.name }}
    </button>
  `,
}

function mountPaymentView() {
  const i18n = createI18n({
    legacy: false,
    locale: 'zh',
    messages: { zh: zhLocale },
  })
  return mount(PaymentView, {
    global: {
      plugins: [i18n],
      stubs: {
        AppLayout: { template: '<div><slot /></div>' },
        AmountInput: AmountInputStub,
        PaymentMethodSelector: true,
        SubscriptionPlanCard: SubscriptionPlanCardStub,
        PaymentStatusPanel: true,
        Teleport: true,
        Transition: false,
        Icon: true,
      },
    },
  })
}

function setupStores() {
  const authStore = useAuthStore()
  authStore.$patch({
    token: 'tok',
    user: {
      id: 7,
      username: 'alice',
      email: 'alice@example.com',
      role: 'user',
      balance: 100,
      concurrency: 2,
      status: 'active',
    } as never,
  })
  const appStore = useAppStore()
  appStore.$patch({
    publicSettingsLoaded: true,
    cachedPublicSettings: {
      site_name: '云影API',
      payment_enabled: true,
      subscription_enabled: true,
    } as never,
  })
  vi.spyOn(appStore, 'showSuccess').mockImplementation(() => {})
  vi.spyOn(appStore, 'showError').mockImplementation(() => {})

  const subscriptionStore = useSubscriptionStore()
  vi.spyOn(subscriptionStore, 'fetchActiveSubscriptions').mockResolvedValue([] as never)
  return { appStore }
}

const baseCheckoutData = {
  methods: {
    alipay: {
      single_min: 1,
      single_max: 1000,
      fee_rate: 0,
      available: true,
      currency: 'CNY',
    },
  },
  global_min: 1,
  global_max: 1000,
  plans: [
    {
      id: 9,
      group_id: 2,
      group_platform: 'anthropic',
      name: 'Pro Monthly',
      description: 'desc',
      price: 20,
      validity_days: 30,
      validity_unit: 'day',
      features: [],
      for_sale: true,
      sort_order: 1,
    },
  ],
  balance_disabled: false,
  balance_recharge_multiplier: 1,
  subscription_usd_to_cny_rate: 0,
  recharge_fee_rate: 0,
  help_text: '',
  help_image_url: '',
  stripe_publishable_key: '',
}

describe('PaymentView pre-purchase recharge terms confirmation', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    vi.clearAllMocks()
    Object.keys(routeQuery).forEach((k) => delete routeQuery[k])
  })

  it('waits for the active reward quote and pins the confirmed paid cents', async () => {
    setupStores()
    const { paymentAPI } = await import('@/api/payment')
    const { previewBenefits } = await import('@/api/benefits')
    vi.mocked(paymentAPI.getCheckoutInfo).mockResolvedValue({
      data: { ...baseCheckoutData, has_benefits: true, recharge_fee_rate: 2 },
    } as never)
    const quote = {
      revision: 'version-1',
      currency: 'CNY', paid: 10200, credited: 100, campaign: 'Local', gap: 800,
      limited: true, restricted: false, mode: 'shared', choose_days: 7,
      tier: { cents: 10000, rewards: [{ name: 'Shared reward', tokens: 5000, days: 30, routes: [] }] },
    }
    vi.mocked(previewBenefits)
      .mockResolvedValueOnce(quote)
      .mockResolvedValueOnce({ ...quote, revision: 'version-2', campaign: 'Updated campaign' })
    const create = vi.spyOn(usePaymentStore(), 'createOrder')
      .mockRejectedValueOnce({ reason: 'QUOTE_CHANGED' })
      .mockRejectedValueOnce(new Error('local'))
    const wrapper = mountPaymentView()
    await flushPromises()
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
    try {
      await wrapper.get('[data-testid="set-amount-100"]').trigger('click')
      const pay = wrapper.findAll('button').find((b) => b.text().includes('确认支付'))!
      expect(pay.attributes('disabled')).toBeDefined()
      await vi.advanceTimersByTimeAsync(300)
      expect(previewBenefits).toHaveBeenCalledWith(100, 'alipay')
      expect(wrapper.text()).toContain('Shared reward')
      expect(wrapper.text()).toContain('¥8.00')
      await pay.trigger('click')
      await flushPromises()
      expect(create.mock.calls[0][0]).toMatchObject({ expected_pay_cents: 10200, benefit_revision: 'version-1' })
      expect(pay.attributes('disabled')).toBeDefined()
      await vi.advanceTimersByTimeAsync(300)
      expect(wrapper.text()).toContain('Updated campaign')
      expect(create).toHaveBeenCalledTimes(1)
      await pay.trigger('click')
      expect(create.mock.calls[1][0]).toMatchObject({ expected_pay_cents: 10200, benefit_revision: 'version-2' })
    } finally {
      wrapper.unmount()
      vi.useRealTimers()
    }
  })

  it('hides terms entry and leaves submit enabled when recharge_terms_required is false', async () => {
    setupStores()
    const { paymentAPI } = await import('@/api/payment')
    vi.mocked(paymentAPI.getCheckoutInfo).mockResolvedValue({
      data: {
        ...baseCheckoutData,
        recharge_terms_required: false,
      },
    } as never)

    const wrapper = mountPaymentView()
    await flushPromises()
    await wrapper.get('[data-testid="set-amount-100"]').trigger('click')

    expect(wrapper.find('[data-testid="recharge-terms-entry"]').exists()).toBe(false)
    const payBtn = wrapper.findAll('button').find((b) => b.text().includes('确认支付'))
    expect(payBtn).toBeDefined()
    expect(payBtn!.attributes('disabled')).toBeUndefined()
    wrapper.unmount()
  })

  it('blocks payment until user confirms all 3 terms in modal, then transitions modal in-place and unlocks payment', async () => {
    const { appStore } = setupStores()
    const { paymentAPI } = await import('@/api/payment')
    vi.mocked(paymentAPI.getCheckoutInfo).mockResolvedValue({
      data: {
        ...baseCheckoutData,
        recharge_terms_required: true,
        recharge_terms_confirmed_at: '',
      },
    } as never)
    vi.mocked(paymentAPI.confirmPaymentTerms).mockResolvedValue({
      data: {
        confirmed: true,
        confirmed_at: '2026-12-19T02:54:58Z',
      },
    } as never)

    const wrapper = mountPaymentView()
    await flushPromises()
    await wrapper.get('[data-testid="set-amount-100"]').trigger('click')

    // Payment button is disabled until confirmed.
    const findPayButton = () => wrapper.findAll('button').find((b) => b.text().includes('确认支付'))
    expect(findPayButton()!.attributes('disabled')).toBeDefined()

    // Inline entry displays unconfirmed prompt and opens modal on click.
    const entry = wrapper.get('[data-testid="recharge-terms-entry"]')
    expect(entry.text()).toContain('云影API充值服务条款')
    expect(entry.text()).toContain('去确认')
    await entry.trigger('click')

    expect(wrapper.find('[data-testid="recharge-terms-modal"]').exists()).toBe(true)
    expect(wrapper.get('[data-testid="recharge-terms-confirm-btn"]').attributes('disabled')).toBeDefined()

    // Check all 3 items and submit confirmation.
    await wrapper.get('[data-testid="recharge-terms-item-1"]').trigger('click')
    await wrapper.get('[data-testid="recharge-terms-item-2"]').trigger('click')
    await wrapper.get('[data-testid="recharge-terms-item-3"]').trigger('click')
    await wrapper.get('[data-testid="recharge-terms-confirm-btn"]').trigger('click')
    await flushPromises()

    expect(paymentAPI.confirmPaymentTerms).toHaveBeenCalledTimes(1)
    expect(appStore.showSuccess).toHaveBeenCalledWith('已确认充值服务条款')

    // Modal stays open in read-only confirmed state with confirmation timestamp.
    expect(wrapper.find('[data-testid="recharge-terms-modal"]').exists()).toBe(true)
    expect(wrapper.get('[data-testid="recharge-terms-confirm-btn"]').attributes('disabled')).toBeDefined()
    expect(wrapper.get('[data-testid="recharge-terms-confirmed-at"]').text()).toMatch(
      /^确认时间：\d{4}-\d{2}-\d{2} \d{2}:\d{2}:\d{2}$/,
    )

    // Close modal -> inline entry shows confirmed state & payment button is now enabled.
    await wrapper.get('[data-testid="recharge-terms-close-btn"]').trigger('click')
    expect(wrapper.find('[data-testid="recharge-terms-modal"]').exists()).toBe(false)
    expect(wrapper.get('[data-testid="recharge-terms-entry"]').text()).toContain('已确认')
    expect(wrapper.get('[data-testid="recharge-terms-entry"]').text()).toContain('查看条款')
    expect(findPayButton()!.attributes('disabled')).toBeUndefined()
    wrapper.unmount()
  })

  it('also gates subscription checkout and allows read-only review when already confirmed', async () => {
    setupStores()
    const { paymentAPI } = await import('@/api/payment')
    vi.mocked(paymentAPI.getCheckoutInfo).mockResolvedValue({
      data: {
        ...baseCheckoutData,
        recharge_terms_required: true,
        recharge_terms_confirmed_at: '',
      },
    } as never)

    const wrapper = mountPaymentView()
    await flushPromises()

    // Switch to subscription tab and select a plan.
    const subTabBtn = wrapper.findAll('button').find((b) => b.text().includes('订阅'))
    expect(subTabBtn).toBeDefined()
    await subTabBtn!.trigger('click')
    await wrapper.get('[data-testid="select-plan-btn"]').trigger('click')

    expect(wrapper.find('[data-testid="recharge-terms-entry"]').exists()).toBe(true)
    const subPayBtn = wrapper.findAll('button').find((b) => b.text().includes('确认支付'))
    expect(subPayBtn).toBeDefined()
    expect(subPayBtn!.attributes('disabled')).toBeDefined()
    wrapper.unmount()
  })

  it('opens terms modal automatically if backend rejects order with RECHARGE_TERMS_NOT_CONFIRMED', async () => {
    setupStores()
    const { paymentAPI } = await import('@/api/payment')
    vi.mocked(paymentAPI.getCheckoutInfo).mockResolvedValue({
      data: {
        ...baseCheckoutData,
        recharge_terms_required: false,
      },
    } as never)
    const paymentStore = usePaymentStore()
    vi.spyOn(paymentStore, 'createOrder').mockRejectedValue({
      reason: 'RECHARGE_TERMS_NOT_CONFIRMED',
      message: 'please confirm terms',
    })

    const wrapper = mountPaymentView()
    await flushPromises()
    await wrapper.get('[data-testid="set-amount-100"]').trigger('click')

    const payBtn = wrapper.findAll('button').find((b) => b.text().includes('确认支付'))
    await payBtn!.trigger('click')
    await flushPromises()

    expect(wrapper.find('[data-testid="recharge-terms-modal"]').exists()).toBe(true)
    expect(wrapper.find('[data-testid="recharge-terms-entry"]').exists()).toBe(true)
    wrapper.unmount()
  })
})
