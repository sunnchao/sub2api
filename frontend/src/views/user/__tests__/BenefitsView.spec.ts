import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, afterEach, describe, expect, it, vi } from 'vitest'
import { createI18n } from 'vue-i18n'
import { defineComponent, reactive } from 'vue'
import enBenefit from '@/i18n/locales/en/benefit'
import zhBenefit from '@/i18n/locales/zh/benefit'
import type { ApiKey, Group } from '@/types'
import type { Grant, TokenPack, UserTimedOpenItem } from '@/api/benefits'
import BenefitsView from '../BenefitsView.vue'

interface Deferred<T> {
  promise: Promise<T>
  resolve: (value: T) => void
  reject: (reason?: unknown) => void
}

function createDeferred<T>(): Deferred<T> {
  let resolve!: (value: T) => void
  let reject!: (reason?: unknown) => void
  const promise = new Promise<T>((res, rej) => {
    resolve = res
    reject = rej
  })
  return { promise, resolve, reject }
}

const {
  benefitsMock,
  chooseBenefitMock,
  getUserTimedOpenCampaignsMock,
  getAvailableGroupsMock,
  listKeysMock,
  showErrorMock,
  routeMock,
  routerReplaceMock
} = vi.hoisted(() => ({
  benefitsMock: vi.fn(),
  chooseBenefitMock: vi.fn(),
  getUserTimedOpenCampaignsMock: vi.fn(),
  getAvailableGroupsMock: vi.fn(),
  listKeysMock: vi.fn(),
  showErrorMock: vi.fn(),
  routeMock: { query: {} as Record<string, string> },
  routerReplaceMock: vi.fn()
}))

vi.mock('vue-router', () => ({
  useRoute: () => routeMock,
  useRouter: () => ({ replace: routerReplaceMock })
}))

vi.mock('@/stores/app', () => ({
  useAppStore: () => ({
    showError: showErrorMock
  })
}))

vi.mock('@/api', () => ({
  userGroupsAPI: {
    getAvailable: getAvailableGroupsMock
  },
  keysAPI: {
    list: listKeysMock
  }
}))

vi.mock('@/api/benefits', async () => {
  const actual = await vi.importActual<typeof import('@/api/benefits')>('@/api/benefits')
  return {
    ...actual,
    benefits: benefitsMock,
    chooseBenefit: chooseBenefitMock,
    getUserTimedOpenCampaigns: getUserTimedOpenCampaignsMock
  }
})

const BenefitPanelStub = defineComponent({
  name: 'BenefitPanel',
  props: {
    kind: { type: String, required: true },
    refreshKey: { type: Number, default: 0 },
    showSkeleton: { type: Boolean, default: false },
    showLink: { type: Boolean, default: true },
    expanded: { type: Boolean, default: false }
  },
  template:
    '<div :data-test="`benefit-panel-${kind}`" :data-refresh-key="refreshKey" :data-show-skeleton="String(showSkeleton)"></div>'
})

const RouterLinkStub = {
  props: ['to'],
  template: '<a :href="typeof to === \'string\' ? to : to.path"><slot /></a>'
}

const i18n = createI18n({
  legacy: false,
  locale: 'zh',
  messages: {
    zh: {
      benefit: zhBenefit,
      common: { loading: '加载中...' }
    },
    en: {
      benefit: enBenefit,
      common: { loading: 'Loading...' }
    }
  }
})

const sampleTimedOpenItem: UserTimedOpenItem = {
  campaign_id: 1,
  name: '晚间限时 VIP 体验',
  description: '每晚限时开放标准高速分组',
  group_id: 11,
  group_name: 'VIP Standard',
  group_platform: 'openai',
  rate_multiplier: 1.5,
  timezone: 'Asia/Shanghai',
  visibility_mode: 'advance_preview',
  blind_box: false,
  status: 'open',
  starts_at: '2026-12-30T00:00:00Z',
  ends_at: '2027-01-05T00:00:00Z',
  allow_prebind: true,
  can_bind_now: true,
  already_permanent: false,
  eligible: true,
  current_window_ends_at: new Date(Date.now() + 3600_000).toISOString(),
  next_window_starts_at: null,
  next_window_ends_at: null,
  today_windows: [
    {
      starts_at: '2026-12-31T08:00:00Z',
      ends_at: '2026-12-31T12:00:00Z'
    }
  ],
  bound_key_ids: [101],
  bound_key_names: ['Prod Key']
}

const samplePack: TokenPack = {
  id: 7,
  order_id: 42,
  scope: {
    name: '新客福利包',
    tokens: 100000,
    days: 30,
    routes: [
      {
        group: 5,
        platform: 'openai',
        model: 'gpt-5',
        input_limit: 8192,
        output_limit: 4096
      }
    ]
  },
  available: 80000,
  used: 15000,
  held: 5000,
  total: 100000,
  expired: 0,
  revoked: 0,
  blocked: false,
  expires_at: '2027-01-30T00:00:00Z'
}

const sampleGroups = [
  { id: 5, name: 'Standard OpenAI', platform: 'openai', rate_multiplier: 1, subscription_type: 'standard' }
] as Group[]

const sampleKeys = {
  items: [
    {
      id: 10,
      name: 'Main App Key',
      status: 'active',
      group_id: 5,
      group_ids: [5],
      benefit_mode: 'auto'
    }
  ] as ApiKey[],
  pages: 1,
  page: 1,
  page_size: 100,
  total: 1
}

function mountBenefits(tab: 'packs' | 'timed-open' = 'timed-open') {
  const reactiveQuery = reactive<Record<string, string>>(tab === 'timed-open' ? { tab: 'timed-open' } : {})
  Object.assign(routeMock, { query: reactiveQuery })
  return mount(BenefitsView, {
    global: {
      plugins: [i18n],
      stubs: {
        AppLayout: { template: '<div><slot /></div>' },
        BenefitPanel: BenefitPanelStub,
        RouterLink: RouterLinkStub
      }
    }
  })
}

describe('BenefitsView', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    vi.useFakeTimers()
    i18n.global.locale.value = 'zh'
    routeMock.query = {}
    benefitsMock.mockResolvedValue([])
    getUserTimedOpenCampaignsMock.mockResolvedValue([])
    getAvailableGroupsMock.mockResolvedValue([])
    listKeysMock.mockResolvedValue({ items: [], pages: 1, page: 1, page_size: 100, total: 0 })
    chooseBenefitMock.mockResolvedValue({})
  })

  afterEach(() => {
    vi.useRealTimers()
  })

  it('picks up a republished campaign when returning to a previously empty tab', async () => {
    vi.setSystemTime(new Date('2026-12-31T17:20:41+08:00'))
    const hidden = vi.spyOn(document, 'hidden', 'get').mockReturnValue(true)
    const wrapper = mountBenefits()
    try {
      await flushPromises()
      expect(wrapper.find('[data-test="timed-open-empty"]').exists()).toBe(true)
      await vi.advanceTimersByTimeAsync(60_000)
      expect(getUserTimedOpenCampaignsMock).toHaveBeenCalledTimes(1)
      getUserTimedOpenCampaignsMock.mockResolvedValueOnce([sampleTimedOpenItem])
      hidden.mockReturnValue(false)
      document.dispatchEvent(new Event('visibilitychange'))
      await flushPromises()
      expect(wrapper.text()).toContain('16:00–20:00')
    } finally {
      wrapper.unmount()
      hidden.mockRestore()
    }
  })

  it('shows accessible skeleton while timed-open loads and renders cards immediately even while available and keys are pending', async () => {
    const timedOpenDef = createDeferred<UserTimedOpenItem[]>()
    const groupsDef = createDeferred<Group[]>()
    const keysDef = createDeferred<typeof sampleKeys>()

    getUserTimedOpenCampaignsMock.mockReturnValue(timedOpenDef.promise)
    getAvailableGroupsMock.mockReturnValue(groupsDef.promise)
    listKeysMock.mockReturnValue(keysDef.promise)

    const wrapper = mountBenefits('timed-open')

    // Frame 0: skeleton shown, empty state not flashed, refresh button disabled and spinning.
    const skeleton = wrapper.get('[data-test="timed-open-skeleton"]')
    expect(skeleton.attributes('role')).toBe('status')
    expect(skeleton.attributes('aria-busy')).toBe('true')
    expect(wrapper.find('[data-test="timed-open-empty"]').exists()).toBe(false)
    const refreshBtn = wrapper.get('[data-test="benefits-refresh-btn"]')
    expect(refreshBtn.attributes('disabled')).toBeDefined()
    expect(refreshBtn.find('svg').classes()).toContain('animate-spin')

    // Resolve ONLY timed-open while available & keys stay pending.
    timedOpenDef.resolve([sampleTimedOpenItem])
    await flushPromises()

    expect(wrapper.find('[data-test="timed-open-skeleton"]').exists()).toBe(false)
    expect(wrapper.findAll('[data-test="timed-open-card"]')).toHaveLength(1)
    expect(wrapper.text()).toContain('晚间限时 VIP 体验')
    expect(wrapper.text()).toContain('Prod Key')
    // Refresh button becomes enabled on timed-open tab because timed-open request completed.
    expect(refreshBtn.attributes('disabled')).toBeUndefined()
    expect(refreshBtn.find('svg').classes()).not.toContain('animate-spin')

    // Clean up pending promises.
    groupsDef.resolve(sampleGroups)
    keysDef.resolve(sampleKeys)
    await flushPromises()
  })

  it('shows timed-open empty state only after the request finishes with no campaigns', async () => {
    const timedOpenDef = createDeferred<UserTimedOpenItem[]>()
    getUserTimedOpenCampaignsMock.mockReturnValue(timedOpenDef.promise)

    const wrapper = mountBenefits('timed-open')
    expect(wrapper.find('[data-test="timed-open-empty"]').exists()).toBe(false)
    expect(wrapper.find('[data-test="timed-open-skeleton"]').exists()).toBe(true)

    timedOpenDef.resolve([])
    await flushPromises()

    expect(wrapper.find('[data-test="timed-open-skeleton"]').exists()).toBe(false)
    expect(wrapper.find('[data-test="timed-open-empty"]').exists()).toBe(true)
    expect(wrapper.text()).toContain(zhBenefit.timedOpen.emptyUser)
  })

  it('preserves existing timed-open cards during manual refresh and shows skeleton when refreshing empty data', async () => {
    getUserTimedOpenCampaignsMock.mockResolvedValueOnce([sampleTimedOpenItem])
    const wrapper = mountBenefits('timed-open')
    await flushPromises()

    expect(wrapper.findAll('[data-test="timed-open-card"]')).toHaveLength(1)

    const refreshDef = createDeferred<UserTimedOpenItem[]>()
    getUserTimedOpenCampaignsMock.mockReturnValueOnce(refreshDef.promise)
    await wrapper.get('[data-test="benefits-refresh-btn"]').trigger('click')

    // Existing cards remain visible, refreshing pill appears, no skeleton swap.
    expect(wrapper.find('[data-test="timed-open-skeleton"]').exists()).toBe(false)
    expect(wrapper.findAll('[data-test="timed-open-card"]')).toHaveLength(1)
    expect(wrapper.find('[data-test="benefits-refreshing-indicator"]').exists()).toBe(true)
    expect(wrapper.get('[data-test="benefits-refresh-btn"]').attributes('disabled')).toBeDefined()

    refreshDef.resolve([])
    await flushPromises()
    expect(wrapper.find('[data-test="benefits-refreshing-indicator"]').exists()).toBe(false)
    expect(wrapper.find('[data-test="timed-open-empty"]').exists()).toBe(true)

    // Refreshing when currently empty shows skeleton again.
    const secondRefreshDef = createDeferred<UserTimedOpenItem[]>()
    getUserTimedOpenCampaignsMock.mockReturnValueOnce(secondRefreshDef.promise)
    await wrapper.get('[data-test="benefits-refresh-btn"]').trigger('click')
    expect(wrapper.find('[data-test="timed-open-skeleton"]').exists()).toBe(true)
    expect(wrapper.find('[data-test="timed-open-empty"]').exists()).toBe(false)

    secondRefreshDef.resolve([sampleTimedOpenItem])
    await flushPromises()
    expect(wrapper.findAll('[data-test="timed-open-card"]')).toHaveLength(1)
  })

  it('shows error card with retry on timed-open failure and preserves cards on refresh failure', async () => {
    getUserTimedOpenCampaignsMock.mockRejectedValueOnce(new Error('network fail'))
    const wrapper = mountBenefits('timed-open')
    await flushPromises()

    expect(wrapper.find('[data-test="timed-open-skeleton"]').exists()).toBe(false)
    expect(wrapper.find('[data-test="timed-open-empty"]').exists()).toBe(false)
    const errorBox = wrapper.get('[data-test="timed-open-error"]')
    expect(errorBox.attributes('role')).toBe('alert')
    expect(showErrorMock).toHaveBeenCalledWith(zhBenefit.error)

    // Retry enters skeleton then succeeds.
    const retryDef = createDeferred<UserTimedOpenItem[]>()
    getUserTimedOpenCampaignsMock.mockReturnValueOnce(retryDef.promise)
    await wrapper.get('[data-test="timed-open-retry-btn"]').trigger('click')
    expect(wrapper.find('[data-test="timed-open-skeleton"]').exists()).toBe(true)

    retryDef.resolve([sampleTimedOpenItem])
    await flushPromises()
    expect(wrapper.findAll('[data-test="timed-open-card"]')).toHaveLength(1)

    // Refresh failure preserves cards and shows inline alert.
    getUserTimedOpenCampaignsMock.mockRejectedValueOnce(new Error('timeout'))
    await wrapper.get('[data-test="benefits-refresh-btn"]').trigger('click')
    await flushPromises()
    expect(wrapper.findAll('[data-test="timed-open-card"]')).toHaveLength(1)
    expect(wrapper.find('[data-test="timed-open-refresh-error"]').exists()).toBe(true)
  })

  it('renders token pack cards progressively while available and keys remain pending, with inline ledger loading', async () => {
    const packsDef = createDeferred<TokenPack[]>()
    const grantsDef = createDeferred<Grant[]>()
    const groupsDef = createDeferred<Group[]>()
    const keysDef = createDeferred<typeof sampleKeys>()
    const ledgerDef = createDeferred<Array<{ id: number; created_at: string; action: string; category: string; amount: number; event: string }>>()

    benefitsMock.mockImplementation((kind: string) => {
      if (kind === '') return packsDef.promise
      if (kind === 'grants') return grantsDef.promise
      if (kind === 'ledger') return ledgerDef.promise
      return Promise.resolve([])
    })
    getAvailableGroupsMock.mockReturnValue(groupsDef.promise)
    listKeysMock.mockReturnValue(keysDef.promise)

    const wrapper = mountBenefits('packs')

    expect(wrapper.get('[data-test="packs-skeleton"]').attributes('aria-busy')).toBe('true')
    expect(wrapper.find('[data-test="packs-empty"]').exists()).toBe(false)
    expect(wrapper.get('[data-test="benefit-panel-summary"]').attributes('data-show-skeleton')).toBe('true')
    expect(wrapper.get('[data-test="benefit-panel-usage"]').attributes('data-show-skeleton')).toBe('true')

    // Packs and grants arrive before groups and keys.
    packsDef.resolve([samplePack])
    grantsDef.resolve([])
    await flushPromises()

    expect(wrapper.find('[data-test="packs-skeleton"]').exists()).toBe(false)
    expect(wrapper.text()).toContain('新客福利包')
    expect(wrapper.find('[data-test="pack-keys-loading"]').exists()).toBe(true)

    // Resolve groups and keys.
    groupsDef.resolve(sampleGroups)
    keysDef.resolve(sampleKeys)
    await flushPromises()

    expect(wrapper.find('[data-test="pack-keys-loading"]').exists()).toBe(false)
    expect(wrapper.get('[data-test="pack-matching-keys"]').text()).toContain('Main App Key')

    // Open ledger details -> shows inline ledger skeleton then rows.
    const details = wrapper.get('details')
    ;(details.element as HTMLDetailsElement).open = true
    await details.trigger('toggle')
    expect(wrapper.find('[data-test="pack-ledger-loading"]').exists()).toBe(true)

    ledgerDef.resolve([
      { id: 1, created_at: '2026-12-31T08:00:00Z', action: 'issue', category: 'available', amount: 100000, event: 'evt-1' }
    ])
    await flushPromises()
    expect(wrapper.find('[data-test="pack-ledger-loading"]').exists()).toBe(false)
    expect(wrapper.text()).toContain('evt-1')
  })

  it('recovers from packs failure and increments BenefitPanel refreshKey without remounting', async () => {
    benefitsMock.mockRejectedValue(new Error('boom'))
    const wrapper = mountBenefits('packs')
    await flushPromises()

    expect(wrapper.find('[data-test="packs-skeleton"]').exists()).toBe(false)
    expect(wrapper.find('[data-test="packs-empty"]').exists()).toBe(false)
    expect(wrapper.get('[data-test="packs-error"]').attributes('role')).toBe('alert')

    const summaryEl = wrapper.get('[data-test="benefit-panel-summary"]')
    expect(summaryEl.attributes('data-refresh-key')).toBe('0')

    benefitsMock.mockImplementation((kind: string) => {
      if (kind === '') return Promise.resolve([samplePack])
      return Promise.resolve([])
    })
    getAvailableGroupsMock.mockResolvedValue(sampleGroups)
    listKeysMock.mockResolvedValue(sampleKeys)

    await wrapper.get('[data-test="packs-retry-btn"]').trigger('click')
    await flushPromises()

    expect(wrapper.find('[data-test="packs-error"]').exists()).toBe(false)
    expect(wrapper.text()).toContain('新客福利包')
    expect(wrapper.get('[data-test="benefit-panel-summary"]').attributes('data-refresh-key')).toBe('1')
    expect(wrapper.get('[data-test="benefit-panel-usage"]').attributes('data-refresh-key')).toBe('1')
  })

  it('updates an open page after a window is republished and never lets a late poll undo refresh', async () => {
    vi.setSystemTime(new Date('2026-12-31T17:20:41+08:00'))
    const updated = {
      ...sampleTimedOpenItem,
      status: 'upcoming' as const,
      current_window_ends_at: null,
      today_windows: [{ starts_at: '2026-12-31T13:00:00Z', ends_at: '2026-12-31T14:00:00Z' }]
    }
    getUserTimedOpenCampaignsMock.mockResolvedValueOnce([sampleTimedOpenItem]).mockResolvedValueOnce([updated])
    const wrapper = mountBenefits()
    await flushPromises()
    expect(wrapper.text()).toContain('16:00–20:00')

    await vi.advanceTimersByTimeAsync(30_000)
    expect(wrapper.text()).toContain('21:00–22:00')
    expect(wrapper.text()).not.toContain('16:00–20:00')
    expect(wrapper.find('[data-test="benefits-tab-timed-open-live"]').exists()).toBe(false)

    const delayed = createDeferred<UserTimedOpenItem[]>()
    getUserTimedOpenCampaignsMock.mockReturnValueOnce(delayed.promise).mockResolvedValueOnce([])
    await vi.advanceTimersByTimeAsync(30_000)
    expect(wrapper.find('[data-test="benefits-refreshing-indicator"]').exists()).toBe(false)
    await wrapper.get('[data-test="benefits-refresh-btn"]').trigger('click')
    await flushPromises()
    delayed.resolve([updated])
    await flushPromises()
    expect(wrapper.find('[data-test="timed-open-empty"]').exists()).toBe(true)
    wrapper.unmount()
  })

  it('cleans up the countdown interval timer on unmount', async () => {
    const clearSpy = vi.spyOn(globalThis, 'clearInterval')
    const wrapper = mountBenefits('timed-open')
    await flushPromises()
    wrapper.unmount()
    expect(clearSpy).toHaveBeenCalled()
    clearSpy.mockRestore()
  })

  it('renders accurate status, next open hint, deduplicated description, and clean layout when today window has ended', async () => {
    vi.setSystemTime(new Date('2026-12-31T17:20:41+08:00'))
    getUserTimedOpenCampaignsMock.mockResolvedValueOnce([
      {
        campaign_id: 21,
        name: 'Codex 福利特惠',
        description: 'Codex 福利特惠',
        group_id: 11,
        group_name: 'Codex Plus',
        group_platform: 'openai',
        rate_multiplier: 0.25,
        timezone: 'Asia/Shanghai',
        visibility_mode: 'advance_preview',
        blind_box: false,
        status: 'closed_today',
        starts_at: '2026-12-31T16:27:00+08:00',
        ends_at: '2027-01-07T16:27:00+08:00',
        allow_prebind: true,
        can_bind_now: true,
        already_permanent: true,
        eligible: true,
        current_window_ends_at: null,
        next_window_starts_at: '2027-01-01T11:00:00+08:00',
        next_window_ends_at: '2027-01-01T12:00:00+08:00',
        today_windows: [
          {
            starts_at: '2026-12-31T16:27:00+08:00',
            ends_at: '2026-12-31T17:00:00+08:00'
          }
        ],
        bound_key_ids: [10],
        bound_key_names: ['Codex Plus']
      }
    ])

    const wrapper = mountBenefits('timed-open')
    await flushPromises()

    expect(wrapper.get('[data-test="timed-open-status-badge"]').text()).toBe('今日已结束')
    expect(wrapper.text()).not.toContain('今日即将开放')
    expect(wrapper.text()).not.toContain('距开放')
    expect(wrapper.text()).not.toContain('按分组原价计费 · 不额外补贴或打折')
    expect(wrapper.text()).not.toContain('支持开窗前预绑定')
    expect(wrapper.find('[data-test="timed-open-description"]').exists()).toBe(false)
    expect(wrapper.text()).toContain('Codex Plus · openai · 0.25x 原价')
    expect(wrapper.get('[data-test="timed-open-window-item"]').text()).toContain('16:27–17:00')
    expect(wrapper.get('[data-test="timed-open-window-item"]').attributes('data-window-state')).toBe('ended')
    expect(wrapper.get('[data-test="timed-open-next-open"]').text()).toBe('下次开放：明日 11:00')
    expect(wrapper.get('[data-test="timed-open-period"]').text()).toBe('活动期 12/31 – 01/07')
    expect(wrapper.get('[data-test="timed-open-bind-cta"]').text()).toBe('管理绑定')
  })

  it('previews multiple today windows with per-window states, no-window state, and blind-box privacy', async () => {
    vi.setSystemTime(new Date('2026-12-31T17:20:41+08:00'))
    getUserTimedOpenCampaignsMock.mockResolvedValueOnce([
      {
        campaign_id: 31,
        name: '多时段体验活动',
        description: '每日三段限时开放',
        group_id: 12,
        group_name: 'Standard Pro',
        group_platform: 'openai',
        rate_multiplier: 1,
        timezone: 'Asia/Shanghai',
        visibility_mode: 'advance_preview',
        blind_box: false,
        status: 'open',
        starts_at: '2026-12-30T00:00:00+08:00',
        ends_at: '2027-01-05T00:00:00+08:00',
        allow_prebind: true,
        can_bind_now: true,
        already_permanent: false,
        eligible: true,
        current_window_ends_at: '2026-12-31T18:30:00+08:00',
        next_window_starts_at: null,
        next_window_ends_at: null,
        today_windows: [
          { starts_at: '2026-12-31T10:00:00+08:00', ends_at: '2026-12-31T12:00:00+08:00' },
          { starts_at: '2026-12-31T16:30:00+08:00', ends_at: '2026-12-31T18:30:00+08:00' },
          { starts_at: '2026-12-31T20:00:00+08:00', ends_at: '2026-12-31T21:00:00+08:00' }
        ],
        bound_key_ids: [],
        bound_key_names: []
      },
      {
        campaign_id: 32,
        name: '周末关闭活动',
        description: '',
        group_id: 13,
        group_name: 'Weekend Group',
        group_platform: 'anthropic',
        rate_multiplier: 0.8,
        timezone: 'Asia/Shanghai',
        visibility_mode: 'advance_preview',
        blind_box: false,
        status: 'closed_today',
        starts_at: '2026-12-30T00:00:00+08:00',
        ends_at: '2027-01-10T00:00:00+08:00',
        allow_prebind: true,
        can_bind_now: true,
        already_permanent: false,
        eligible: true,
        current_window_ends_at: null,
        next_window_starts_at: '2027-01-03T10:00:00+08:00',
        next_window_ends_at: '2027-01-03T12:00:00+08:00',
        today_windows: [],
        bound_key_ids: [],
        bound_key_names: []
      },
      {
        campaign_id: 33,
        name: '神秘盲盒开放',
        description: '',
        group_id: 14,
        group_name: 'Mystery Group',
        group_platform: 'openai',
        rate_multiplier: 0.5,
        timezone: 'Asia/Shanghai',
        visibility_mode: 'blind_box',
        blind_box: true,
        status: 'blind_box',
        starts_at: '2026-12-30T00:00:00+08:00',
        ends_at: '2027-01-10T00:00:00+08:00',
        allow_prebind: true,
        can_bind_now: true,
        already_permanent: false,
        eligible: true,
        current_window_ends_at: null,
        next_window_starts_at: '2026-12-31T19:00:00+08:00',
        next_window_ends_at: '2026-12-31T20:00:00+08:00',
        today_windows: [
          { starts_at: '2026-12-31T19:00:00+08:00', ends_at: '2026-12-31T20:00:00+08:00' }
        ],
        bound_key_ids: [],
        bound_key_names: []
      }
    ])

    const wrapper = mountBenefits('timed-open')
    await flushPromises()

    const cards = wrapper.findAll('[data-test="timed-open-card"]')
    expect(cards).toHaveLength(3)

    // Multi-window active card
    expect(cards[0].get('[data-test="timed-open-description"]').text()).toBe('每日三段限时开放')
    expect(cards[0].get('[data-test="timed-open-countdown"]').text()).toContain('距结束')
    const chips = cards[0].findAll('[data-test="timed-open-window-item"]')
    expect(chips.map((c) => c.attributes('data-window-state'))).toEqual(['ended', 'active', 'upcoming'])
    expect(cards[0].get('[data-test="timed-open-bind-cta"]').text()).toBe('绑定到 API Key')

    // Closed today (no windows)
    expect(cards[1].get('[data-test="timed-open-status-badge"]').text()).toBe('今日暂不开放')
    expect(cards[1].find('[data-test="timed-open-no-window-today"]').exists()).toBe(true)
    expect(cards[1].get('[data-test="timed-open-next-open"]').text()).toBe('下次开放：01/03 10:00')

    // Blind-box privacy
    expect(cards[2].get('[data-test="timed-open-status-badge"]').text()).toBe('今日随机开放')
    expect(cards[2].text()).not.toContain('19:00')
    expect(cards[2].text()).not.toContain('20:00')
    expect(cards[2].find('[data-test="timed-open-countdown"]').exists()).toBe(false)
  })

  it('renders clear Benefit 1 and Benefit 2 card tabs with accessible tablist semantics and deduplicated intro', async () => {
    getUserTimedOpenCampaignsMock.mockResolvedValueOnce([sampleTimedOpenItem])
    const wrapper = mountBenefits('timed-open')
    await flushPromises()

    const tablist = wrapper.get('[role="tablist"]')
    const packsTab = tablist.get('[data-test="benefits-tab-packs"]')
    const timedOpenTab = tablist.get('[data-test="benefits-tab-timed-open"]')

    expect(packsTab.attributes('role')).toBe('tab')
    expect(packsTab.attributes('aria-selected')).toBe('false')
    expect(packsTab.attributes('tabindex')).toBe('-1')
    expect(packsTab.attributes('aria-controls')).toBe('benefits-panel-packs')
    expect(packsTab.get('[data-test="benefits-tab-packs-index"]').text()).toBe('福利一')
    expect(packsTab.text()).toContain('Token 福利包')
    expect(packsTab.text()).toContain(zhBenefit.switcher.packsSubtitle)
    expect(packsTab.classes()).not.toContain('btn')
    expect(packsTab.classes()).toContain('focus-visible:ring-2')
    expect(packsTab.classes()).not.toContain('focus:ring-2')

    expect(timedOpenTab.attributes('role')).toBe('tab')
    expect(timedOpenTab.attributes('aria-selected')).toBe('true')
    expect(timedOpenTab.attributes('tabindex')).toBe('0')
    expect(timedOpenTab.attributes('aria-controls')).toBe('benefits-panel-timed-open')
    expect(timedOpenTab.get('[data-test="benefits-tab-timed-open-index"]').text()).toBe('福利二')
    expect(timedOpenTab.text()).toContain('分组限时开放')
    expect(timedOpenTab.text()).toContain(zhBenefit.switcher.timedOpenSubtitle)
    expect(timedOpenTab.classes()).not.toContain('btn')
    expect(timedOpenTab.classes()).toContain('focus-visible:ring-2')
    expect(timedOpenTab.classes()).not.toContain('focus:ring-2')

    const panel = wrapper.get('[role="tabpanel"]')
    expect(panel.attributes('id')).toBe('benefits-panel-timed-open')
    expect(wrapper.get('[data-test="timed-open-fallback-tip"]').text()).toContain(
      zhBenefit.timedOpen.multiGroupTip
    )
    expect(panel.text()).not.toContain(zhBenefit.timedOpen.subtitle)

    // English locale check including singular campaign label.
    i18n.global.locale.value = 'en'
    await flushPromises()
    expect(packsTab.get('[data-test="benefits-tab-packs-index"]').text()).toBe('Benefit 1')
    expect(packsTab.text()).toContain('Token benefit packs')
    expect(timedOpenTab.get('[data-test="benefits-tab-timed-open-index"]').text()).toBe('Benefit 2')
    expect(timedOpenTab.text()).toContain('Timed-open groups')
    expect(timedOpenTab.get('[data-test="benefits-tab-timed-open-count"]').text()).toBe('1 campaign')

    // Plural campaign label check.
    getUserTimedOpenCampaignsMock.mockResolvedValueOnce([
      sampleTimedOpenItem,
      { ...sampleTimedOpenItem, campaign_id: 2, name: 'Weekend Open', status: 'closed_today' }
    ])
    await wrapper.get('[data-test="benefits-refresh-btn"]').trigger('click')
    await flushPromises()
    expect(timedOpenTab.get('[data-test="benefits-tab-timed-open-count"]').text()).toBe('2 campaigns')
  })

  it('syncs tab switching with URL query parameters and supports keyboard navigation', async () => {
    const wrapper = mountBenefits('packs')
    await flushPromises()

    expect(wrapper.get('[data-test="benefits-tab-packs"]').attributes('aria-selected')).toBe('true')
    expect(wrapper.get('[role="tabpanel"]').attributes('id')).toBe('benefits-panel-packs')

    await wrapper.get('[data-test="benefits-tab-timed-open"]').trigger('click')
    expect(routerReplaceMock).toHaveBeenCalledWith({ query: { tab: 'timed-open' } })
    expect(wrapper.get('[data-test="benefits-tab-timed-open"]').attributes('aria-selected')).toBe('true')
    expect(wrapper.get('[role="tabpanel"]').attributes('id')).toBe('benefits-panel-timed-open')

    await wrapper.get('[data-test="benefits-tab-packs"]').trigger('click')
    expect(routerReplaceMock).toHaveBeenCalledWith({ query: {} })
    expect(wrapper.get('[data-test="benefits-tab-packs"]').attributes('aria-selected')).toBe('true')

    // External route query mutation updates active tab.
    routeMock.query.tab = 'timed-open'
    await flushPromises()
    expect(wrapper.get('[data-test="benefits-tab-timed-open"]').attributes('aria-selected')).toBe('true')

    // Keyboard ArrowLeft / ArrowRight toggles between Benefit 1 and Benefit 2.
    await wrapper.get('[role="tablist"]').trigger('keydown', { key: 'ArrowLeft' })
    expect(wrapper.get('[data-test="benefits-tab-packs"]').attributes('aria-selected')).toBe('true')
    await wrapper.get('[role="tablist"]').trigger('keydown', { key: 'ArrowRight' })
    expect(wrapper.get('[data-test="benefits-tab-timed-open"]').attributes('aria-selected')).toBe('true')
  })

  it('shows accurate dynamic badges without flashing zero during initial load', async () => {
    vi.setSystemTime(new Date('2026-12-31T17:20:41+08:00'))
    const packsDef = createDeferred<TokenPack[]>()
    const grantsDef = createDeferred<Grant[]>()
    const timedOpenDef = createDeferred<UserTimedOpenItem[]>()

    benefitsMock.mockImplementation((kind: string) => {
      if (kind === '') return packsDef.promise
      if (kind === 'grants') return grantsDef.promise
      return Promise.resolve([])
    })
    getUserTimedOpenCampaignsMock.mockReturnValueOnce(timedOpenDef.promise)

    const wrapper = mountBenefits('packs')

    // Frame 0: no count or status badges flash before initial fetch settles.
    expect(wrapper.find('[data-test="benefits-tab-packs-count"]').exists()).toBe(false)
    expect(wrapper.find('[data-test="benefits-tab-packs-pending"]').exists()).toBe(false)
    expect(wrapper.find('[data-test="benefits-tab-timed-open-count"]').exists()).toBe(false)
    expect(wrapper.find('[data-test="benefits-tab-timed-open-live"]').exists()).toBe(false)

    packsDef.resolve([
      samplePack,
      { ...samplePack, id: 8, blocked: true },
      { ...samplePack, id: 9, expires_at: '2026-12-01T00:00:00Z' }
    ])
    grantsDef.resolve([
      {
        id: 101,
        order_id: 201,
        state: 'granted',
        status: 'choice',
        frozen: false,
        mode: 'choice',
        tier: { cents: 1000, rewards: [] },
        choose_by: '2027-01-10T00:00:00Z'
      },
      {
        id: 102,
        order_id: 202,
        state: 'granted',
        status: 'choice',
        frozen: true,
        mode: 'choice',
        tier: { cents: 1000, rewards: [] },
        choose_by: '2027-01-10T00:00:00Z'
      }
    ])
    timedOpenDef.resolve([
      {
        ...sampleTimedOpenItem,
        campaign_id: 1,
        status: 'open',
        current_window_ends_at: '2026-12-31T18:30:00+08:00',
        today_windows: [
          { starts_at: '2026-12-31T16:30:00+08:00', ends_at: '2026-12-31T18:30:00+08:00' }
        ]
      },
      {
        ...sampleTimedOpenItem,
        campaign_id: 2,
        status: 'closed_today',
        current_window_ends_at: null,
        today_windows: [
          { starts_at: '2026-12-31T10:00:00+08:00', ends_at: '2026-12-31T12:00:00+08:00' }
        ]
      }
    ])
    await flushPromises()

    expect(wrapper.get('[data-test="benefits-tab-packs-count"]').text()).toBe('1 个可用')
    expect(wrapper.get('[data-test="benefits-tab-packs-pending"]').text()).toBe('1 项待领取')
    expect(wrapper.get('[data-test="benefits-tab-timed-open-count"]').text()).toBe('2 个活动')
    expect(wrapper.get('[data-test="benefits-tab-timed-open-live"]').text()).toBe('开放中')

    // Refresh to only a closed campaign -> live badge disappears while count stays visible.
    getUserTimedOpenCampaignsMock.mockResolvedValueOnce([
      {
        ...sampleTimedOpenItem,
        campaign_id: 2,
        status: 'closed_today',
        current_window_ends_at: null,
        today_windows: [
          { starts_at: '2026-12-31T10:00:00+08:00', ends_at: '2026-12-31T12:00:00+08:00' }
        ]
      }
    ])
    await wrapper.get('[data-test="benefits-tab-timed-open"]').trigger('click')
    await wrapper.get('[data-test="benefits-refresh-btn"]').trigger('click')
    await flushPromises()

    expect(wrapper.get('[data-test="benefits-tab-timed-open-count"]').text()).toBe('1 个活动')
    expect(wrapper.find('[data-test="benefits-tab-timed-open-live"]').exists()).toBe(false)
  })

  it('displays all dynamic eligibility checks without short-circuiting and distinguishes failed vs passed states', async () => {
    getUserTimedOpenCampaignsMock.mockResolvedValueOnce([
      {
        ...sampleTimedOpenItem,
        campaign_id: 41,
        can_bind_now: false,
        already_permanent: false,
        eligible: false,
        ineligible_reason: 'require_real_payment',
        eligibility_checks: [
          { code: 'min_account_age_days', passed: true, required_days: 7, current_days: 20 },
          { code: 'require_real_payment', passed: false },
          { code: 'min_balance', passed: false, required_amount: 900000, current_amount: 99141.57 }
        ]
      }
    ])

    const wrapper = mountBenefits('timed-open')
    await flushPromises()

    expect(wrapper.get('[data-test="timed-open-ineligible-badge"]').text()).toBe('暂不符合')
    const panel = wrapper.get('[data-test="timed-open-eligibility-panel"]')
    const items = panel.findAll('[data-test="timed-open-eligibility-check"]')
    expect(items).toHaveLength(3)
    expect(items.map((el) => [el.attributes('data-check-code'), el.attributes('data-check-passed')])).toEqual([
      ['require_real_payment', 'false'],
      ['min_balance', 'false'],
      ['min_account_age_days', 'true']
    ])
    expect(items[0].text()).toContain('需至少完成过一次真实外部支付')
    expect(items[1].text()).toContain('最低余额需保持在 $900,000 以上（当前 $99,141.57）')
    expect(items[2].text()).toContain('账号需注册满 7 天（当前已注册 20 天）')

    // Switch to English -> dynamic messages and bound label colon switch cleanly.
    i18n.global.locale.value = 'en'
    await flushPromises()
    expect(panel.text()).toContain('Minimum balance of $900,000 required (current: $99,141.57)')
    expect(wrapper.get('[data-test="timed-open-binding-row"]').text()).toContain('Bound: Prod Key')
    expect(wrapper.get('[data-test="timed-open-binding-row"]').text()).not.toContain('Bound：')
  })

  it('prioritizes already_permanent over !eligible and falls back to static reason when checks are absent', async () => {
    getUserTimedOpenCampaignsMock.mockResolvedValueOnce([
      {
        ...sampleTimedOpenItem,
        campaign_id: 51,
        name: 'Permanent Overrides Ineligible',
        already_permanent: true,
        can_bind_now: true,
        eligible: false,
        ineligible_reason: 'min_balance',
        eligibility_checks: [
          { code: 'min_balance', passed: false, required_amount: 900000, current_amount: 10 }
        ]
      },
      {
        ...sampleTimedOpenItem,
        campaign_id: 52,
        name: 'Legacy Ineligible Fallback',
        already_permanent: false,
        can_bind_now: false,
        eligible: false,
        ineligible_reason: 'min_balance'
      }
    ])

    const wrapper = mountBenefits('timed-open')
    await flushPromises()

    const cards = wrapper.findAll('[data-test="timed-open-card"]')
    expect(cards).toHaveLength(2)

    // Card 1: already_permanent wins -> blue pill shown, no red ineligible badge or checklist.
    expect(cards[0].get('[data-test="timed-open-already-permanent"]').text()).toBe('已有永久权限')
    expect(cards[0].find('[data-test="timed-open-ineligible-badge"]').exists()).toBe(false)
    expect(cards[0].find('[data-test="timed-open-eligibility-panel"]').exists()).toBe(false)
    expect(cards[0].get('[data-test="timed-open-bind-cta"]').exists()).toBe(true)

    // Card 2: static fallback works cleanly when eligibility_checks is absent.
    expect(cards[1].get('[data-test="timed-open-ineligible-badge"]').text()).toBe('暂不符合')
    expect(cards[1].get('[data-test="timed-open-eligibility-panel"]').text()).toContain('未满足最低余额要求')
  })
})
