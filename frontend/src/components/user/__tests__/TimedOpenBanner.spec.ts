import { describe, expect, it, vi, beforeEach } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import enBenefit from '@/i18n/locales/en/benefit'
import zhBenefit from '@/i18n/locales/zh/benefit'
import TimedOpenBanner from '../TimedOpenBanner.vue'
import type { UserTimedOpenItem } from '@/api/benefits'

const listMock = vi.fn<() => Promise<UserTimedOpenItem[]>>()

vi.mock('@/api/benefits', async () => {
  const actual = await vi.importActual<typeof import('@/api/benefits')>('@/api/benefits')
  return {
    ...actual,
    getUserTimedOpenCampaigns: () => listMock()
  }
})

const i18n = createI18n({
  legacy: false,
  locale: 'zh',
  messages: {
    zh: { benefit: zhBenefit },
    en: { benefit: enBenefit }
  }
})

const RouterLinkStub = {
  template: '<a :href="typeof to === \'string\' ? to : to.path"><slot /></a>',
  props: ['to']
}

describe('TimedOpenBanner', () => {
  beforeEach(() => {
    vi.clearAllMocks()
  })

  it('hides exact opening times in blind-box mode before opening while allowing pre-bind CTA', async () => {
    listMock.mockResolvedValue([
      {
        campaign_id: 9,
        name: 'Mystery VIP',
        group_id: 11,
        group_name: 'VIP Exclusive',
        group_platform: 'openai',
        rate_multiplier: 1.5,
        timezone: 'Asia/Shanghai',
        visibility_mode: 'blind_box',
        blind_box: true,
        status: 'blind_box',
        starts_at: '2026-12-31T00:00:00Z',
        ends_at: '2027-01-07T00:00:00Z',
        allow_prebind: true,
        can_bind_now: true,
        already_permanent: false,
        eligible: true,
        current_window_ends_at: null,
        next_window_starts_at: null,
        next_window_ends_at: null,
        today_windows: [],
        bound_key_ids: [],
        bound_key_names: []
      }
    ])

    const wrapper = mount(TimedOpenBanner, {
      global: {
        plugins: [i18n],
        stubs: { RouterLink: RouterLinkStub }
      }
    })
    await flushPromises()

    expect(wrapper.find('[data-test="timed-open-banner"]').exists()).toBe(true)
    expect(wrapper.text()).toContain('今日将随机限时开放，敬请期待')
    expect(wrapper.text()).toContain('按分组原价计费')
    expect(wrapper.text()).toContain('绑定到 API Key')
    expect(wrapper.text()).not.toContain('距开放')
  })

  it('shows live countdown for open window', async () => {
    const endsAt = new Date(Date.now() + 3600_000).toISOString()
    listMock.mockResolvedValue([
      {
        campaign_id: 10,
        name: 'Open VIP',
        group_id: 11,
        group_name: 'VIP Open',
        group_platform: 'openai',
        rate_multiplier: 1,
        timezone: 'Asia/Shanghai',
        visibility_mode: 'advance_preview',
        blind_box: false,
        status: 'open',
        starts_at: '2026-12-31T00:00:00Z',
        ends_at: '2027-01-07T00:00:00Z',
        allow_prebind: true,
        can_bind_now: true,
        already_permanent: false,
        eligible: true,
        current_window_ends_at: endsAt,
        next_window_starts_at: null,
        next_window_ends_at: null,
        today_windows: [],
        bound_key_ids: [],
        bound_key_names: []
      }
    ])

    const wrapper = mount(TimedOpenBanner, {
      global: {
        plugins: [i18n],
        stubs: { RouterLink: RouterLinkStub }
      }
    })
    await flushPromises()

    expect(wrapper.text()).toContain('开放中')
    expect(wrapper.text()).toContain('距结束')
  })

  it('shows closed today and next tomorrow open instead of upcoming when today window has ended', async () => {
    vi.useFakeTimers()
    vi.setSystemTime(new Date('2026-12-31T17:20:41+08:00'))
    try {
      listMock.mockResolvedValue([
        {
          campaign_id: 11,
          name: 'Ended Today VIP',
          group_id: 11,
          group_name: 'Codex Plus',
          group_platform: 'openai',
          rate_multiplier: 0.25,
          timezone: 'Asia/Shanghai',
          visibility_mode: 'advance_preview',
          blind_box: false,
          status: 'upcoming',
          starts_at: '2026-12-31T08:00:00+08:00',
          ends_at: '2027-01-07T08:00:00+08:00',
          allow_prebind: true,
          can_bind_now: true,
          already_permanent: false,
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
          bound_key_ids: [],
          bound_key_names: []
        }
      ])

      const wrapper = mount(TimedOpenBanner, {
        global: {
          plugins: [i18n],
          stubs: { RouterLink: RouterLinkStub }
        }
      })
      await flushPromises()

      expect(wrapper.get('[data-test="timed-open-banner-status"]').text()).toBe('今日已结束')
      expect(wrapper.text()).toContain('下次开放：明日 11:00')
      expect(wrapper.text()).not.toContain('今日即将开放')
      expect(wrapper.text()).not.toContain('距开放')
    } finally {
      vi.useRealTimers()
    }
  })

  it('shows all dynamic failed checks in banner and prioritizes already_permanent over !eligible', async () => {
    i18n.global.locale.value = 'zh'
    listMock.mockResolvedValue([
      {
        campaign_id: 21,
        name: 'Filtered Multi Fail',
        group_id: 11,
        group_name: 'VIP Gold',
        group_platform: 'openai',
        rate_multiplier: 1,
        timezone: 'Asia/Shanghai',
        visibility_mode: 'advance_preview',
        blind_box: false,
        status: 'open',
        starts_at: '2026-12-31T00:00:00Z',
        ends_at: '2027-01-07T00:00:00Z',
        allow_prebind: true,
        can_bind_now: false,
        already_permanent: false,
        eligible: false,
        ineligible_reason: 'require_real_payment',
        eligibility_checks: [
          { code: 'min_account_age_days', passed: true, required_days: 7, current_days: 15 },
          { code: 'require_real_payment', passed: false },
          { code: 'min_balance', passed: false, required_amount: 900000, current_amount: 99141.57 }
        ],
        current_window_ends_at: new Date(Date.now() + 3600_000).toISOString(),
        next_window_starts_at: null,
        next_window_ends_at: null,
        today_windows: [],
        bound_key_ids: [],
        bound_key_names: []
      },
      {
        campaign_id: 22,
        name: 'Permanent User Card',
        group_id: 12,
        group_name: 'VIP Permanent',
        group_platform: 'anthropic',
        rate_multiplier: 1,
        timezone: 'Asia/Shanghai',
        visibility_mode: 'advance_preview',
        blind_box: false,
        status: 'open',
        starts_at: '2026-12-31T00:00:00Z',
        ends_at: '2027-01-07T00:00:00Z',
        allow_prebind: true,
        can_bind_now: true,
        already_permanent: true,
        eligible: false,
        ineligible_reason: 'min_balance',
        eligibility_checks: [
          { code: 'min_balance', passed: false, required_amount: 900000, current_amount: 10 }
        ],
        current_window_ends_at: new Date(Date.now() + 3600_000).toISOString(),
        next_window_starts_at: null,
        next_window_ends_at: null,
        today_windows: [],
        bound_key_ids: [1],
        bound_key_names: ['Main Key']
      }
    ])

    const wrapper = mount(TimedOpenBanner, {
      global: {
        plugins: [i18n],
        stubs: { RouterLink: RouterLinkStub }
      }
    })
    await flushPromises()

    const articles = wrapper.findAll('article')
    expect(articles).toHaveLength(2)

    // First card renders both failed dynamic reasons without short-circuiting.
    const failItems = articles[0].findAll('[data-test="timed-open-banner-ineligible-item"]')
    expect(failItems).toHaveLength(2)
    expect(failItems[0].text()).toContain('需至少完成过一次真实外部支付')
    expect(failItems[1].text()).toContain('最低余额需保持在 $900,000 以上（当前 $99,141.57）')

    // Second card prioritizes already_permanent + manage bind CTA, with no ineligible warning.
    expect(articles[1].get('[data-test="timed-open-banner-permanent"]').text()).toBe('已有永久权限')
    expect(articles[1].get('[data-test="timed-open-banner-bind-cta"]').text()).toBe('管理绑定')
    expect(articles[1].find('[data-test="timed-open-banner-ineligible"]').exists()).toBe(false)
  })
})
