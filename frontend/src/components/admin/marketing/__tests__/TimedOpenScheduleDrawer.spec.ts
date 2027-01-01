import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import enBenefit from '@/i18n/locales/en/benefit'
import zhBenefit from '@/i18n/locales/zh/benefit'
import TimedOpenScheduleDrawer from '../TimedOpenScheduleDrawer.vue'

const listSchedulesMock = vi.fn()
const emergencyToggleMock = vi.fn()
const overrideMock = vi.fn()
const regenerateMock = vi.fn()
const showSuccess = vi.fn()
const showError = vi.fn()

vi.mock('@/stores/app', () => ({
  useAppStore: () => ({ showSuccess, showError })
}))

vi.mock('@/api/benefits', async () => {
  const actual = await vi.importActual<typeof import('@/api/benefits')>('@/api/benefits')
  return {
    ...actual,
    listTimedOpenSchedules: (...args: unknown[]) => listSchedulesMock(...args),
    overrideTimedOpenSchedule: (...args: unknown[]) => overrideMock(...args),
    regenerateTimedOpenSchedule: (...args: unknown[]) => regenerateMock(...args),
    emergencyToggleTimedOpen: (...args: unknown[]) => emergencyToggleMock(...args)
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

describe('TimedOpenScheduleDrawer', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    listSchedulesMock.mockResolvedValue([])
    emergencyToggleMock.mockResolvedValue({})
  })

  function mountDrawer(timezone = 'Asia/Shanghai') {
    return mount(TimedOpenScheduleDrawer, {
      props: {
        show: true,
        campaignId: 7,
        campaignName: 'Codex 福利特惠',
        timezone,
        scheduleMode: 'auto_random'
      },
      global: {
        plugins: [i18n],
        stubs: {
          BaseDialog: {
            props: ['show', 'title'],
            template: '<div v-if="show"><slot /></div>'
          }
        }
      }
    })
  }

  it('queries the 14-day range from today in the published timezone', async () => {
    const clock = vi.spyOn(Date, 'now').mockReturnValue(Date.parse('2027-01-02T03:00:00Z'))
    try {
      mountDrawer('America/New_York')
      await flushPromises()
      expect(listSchedulesMock).toHaveBeenCalledWith(7, '2027-01-01', '2027-01-14')
    } finally {
      clock.mockRestore()
    }
  })

  it('defaults emergency open duration to 60 minutes and supports 60/120 min presets', async () => {
    const wrapper = mountDrawer()
    await flushPromises()

    const durationInput = wrapper.get('[data-test="emergency-duration-input"]')
    expect((durationInput.element as HTMLInputElement).value).toBe('60')
    expect(wrapper.get('[data-test="emergency-preset-60"]').text()).toBe('60 分钟（1 小时）')
    expect(wrapper.get('[data-test="emergency-preset-120"]').text()).toBe('120 分钟（2 小时）')

    await wrapper.get('[data-test="emergency-preset-120"]').trigger('click')
    expect((durationInput.element as HTMLInputElement).value).toBe('120')

    expect(wrapper.text()).not.toContain('操作原因')
    expect(wrapper.find('input[placeholder*="审计原因"]').exists()).toBe(false)
    await wrapper.get('[data-test="emergency-open-btn"]').trigger('click')
    await flushPromises()

    expect(emergencyToggleMock).toHaveBeenCalledWith(7, {
      mode: 'open_now',
      duration_minutes: 120
    })
    await wrapper.get('[data-test="emergency-close-btn"]').trigger('click')
    await flushPromises()
    expect(emergencyToggleMock).toHaveBeenLastCalledWith(7, { mode: 'close_now' })
  })

  it('prefills only the published windows and submits overrides and regeneration without a reason', async () => {
    listSchedulesMock.mockResolvedValue([{
      id: 8,
      schedule_date: '2027-01-02',
      timezone: 'Asia/Shanghai',
      source: 'auto_random',
      locked: false,
      is_closed: false,
      windows: [
        { id: 1, starts_at: '2027-01-01T21:00:00Z', ends_at: '2027-01-02T02:00:00Z', status: 'cancelled' },
        { id: 2, starts_at: '2027-01-02T08:00:00Z', ends_at: '2027-01-02T10:00:00Z', status: 'scheduled' }
      ]
    }])
    const wrapper = mountDrawer()
    await flushPromises()
    await wrapper.get('tbody button').trigger('click')
    expect(wrapper.text()).not.toContain('操作原因')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(overrideMock).toHaveBeenCalledWith(7, {
      schedule_date: '2027-01-02',
      is_closed: false,
      windows: [{ start: '16:00', end: '18:00' }]
    })
    await wrapper.findAll('tbody button')[1].trigger('click')
    expect(wrapper.text()).not.toContain('操作原因')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(regenerateMock).toHaveBeenCalledWith(7, {
      schedule_date: '2027-01-02',
      force: false
    })
  })
})
