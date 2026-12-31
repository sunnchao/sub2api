import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import enBenefit from '@/i18n/locales/en/benefit'
import zhBenefit from '@/i18n/locales/zh/benefit'
import TimedOpenScheduleDrawer from '../TimedOpenScheduleDrawer.vue'

const listSchedulesMock = vi.fn()
const emergencyToggleMock = vi.fn()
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

  it('defaults emergency open duration to 60 minutes and supports 60/120 min presets', async () => {
    const wrapper = mount(TimedOpenScheduleDrawer, {
      props: {
        show: true,
        campaignId: 7,
        campaignName: 'Codex 福利特惠',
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
    await flushPromises()

    const durationInput = wrapper.get('[data-test="emergency-duration-input"]')
    expect((durationInput.element as HTMLInputElement).value).toBe('60')
    expect(wrapper.get('[data-test="emergency-preset-60"]').text()).toBe('60 分钟（1 小时）')
    expect(wrapper.get('[data-test="emergency-preset-120"]').text()).toBe('120 分钟（2 小时）')

    await wrapper.get('[data-test="emergency-preset-120"]').trigger('click')
    expect((durationInput.element as HTMLInputElement).value).toBe('120')

    const reasonInput = wrapper.get('input[placeholder*="审计原因"]')
    await reasonInput.setValue('Manual 2h flash open')
    await wrapper.get('[data-test="emergency-open-btn"]').trigger('click')
    await flushPromises()

    expect(emergencyToggleMock).toHaveBeenCalledWith(7, {
      mode: 'open_now',
      duration_minutes: 120,
      reason: 'Manual 2h flash open'
    })
  })
})
