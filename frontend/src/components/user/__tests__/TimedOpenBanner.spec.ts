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
    expect(wrapper.text()).toContain('立即绑定到 API Key')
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
    expect(wrapper.text()).toContain('距关闭')
  })
})
