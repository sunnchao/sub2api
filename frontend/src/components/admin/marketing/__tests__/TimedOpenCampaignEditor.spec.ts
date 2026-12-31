import { describe, expect, it, vi, beforeEach } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import enBenefit from '@/i18n/locales/en/benefit'
import zhBenefit from '@/i18n/locales/zh/benefit'
import TimedOpenCampaignEditor from '../TimedOpenCampaignEditor.vue'
import type { Group } from '@/types'

const showSuccess = vi.fn()
const showError = vi.fn()
const previewMock = vi.fn()
const editMock = vi.fn()

vi.mock('@/stores/app', () => ({
  useAppStore: () => ({ showSuccess, showError })
}))

vi.mock('@/api/benefits', async () => {
  const actual = await vi.importActual<typeof import('@/api/benefits')>('@/api/benefits')
  return {
    ...actual,
    previewTimedOpenSchedule: (...args: unknown[]) => previewMock(...args),
    editMarketing: (...args: unknown[]) => editMock(...args)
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

const groups: Group[] = [
  {
    id: 11,
    name: 'VIP Standard',
    description: 'Standard exclusive group',
    platform: 'openai',
    rate_multiplier: 1,
    is_exclusive: true,
    status: 'active',
    subscription_type: 'standard'
  } as Group,
  {
    id: 12,
    name: 'Pro Subscription',
    description: 'Subscription group',
    platform: 'anthropic',
    rate_multiplier: 1,
    is_exclusive: true,
    status: 'active',
    subscription_type: 'subscription'
  } as Group,
  {
    id: 13,
    name: 'Inactive Std',
    description: null,
    platform: 'openai',
    rate_multiplier: 1,
    is_exclusive: false,
    status: 'inactive',
    subscription_type: 'standard'
  } as Group
]

describe('TimedOpenCampaignEditor', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    previewMock.mockResolvedValue([
      {
        schedule_date: '2026-12-31',
        weekday: 4,
        timezone: 'Asia/Shanghai',
        source: 'manual',
        is_closed: false,
        windows: [
          {
            starts_at: '2026-12-31T02:00:00Z',
            ends_at: '2026-12-31T04:00:00Z'
          }
        ]
      }
    ])
  })

  it('disables subscription and inactive groups in target group selector', () => {
    const wrapper = mount(TimedOpenCampaignEditor, {
      props: { groups },
      global: { plugins: [i18n] }
    })
    const options = wrapper.findAll('[data-test="timed-open-group-select"] option')
    const stdOpt = options.find((o) => o.attributes('value') === '11')
    const subOpt = options.find((o) => o.attributes('value') === '12')
    const inactiveOpt = options.find((o) => o.attributes('value') === '13')

    expect(stdOpt?.attributes('disabled')).toBeUndefined()
    expect(subOpt?.attributes('disabled')).toBeDefined()
    expect(inactiveOpt?.attributes('disabled')).toBeDefined()
  })

  it('renders 7-day schedule preview timeline', async () => {
    const wrapper = mount(TimedOpenCampaignEditor, {
      props: { groups },
      global: { plugins: [i18n] }
    })
    await wrapper.find('select[data-test="timed-open-group-select"]').setValue('11')
    const buttons = wrapper.findAll('button')
    const previewBtn = buttons.find((b) => b.text().includes('试算预览'))
    expect(previewBtn).toBeDefined()
    await previewBtn!.trigger('click')
    await flushPromises()

    expect(previewMock).toHaveBeenCalledTimes(1)
    expect(wrapper.find('[data-test="timed-open-preview-timeline"]').exists()).toBe(true)
    expect(wrapper.text()).toContain('2026-12-31')
  })
})
