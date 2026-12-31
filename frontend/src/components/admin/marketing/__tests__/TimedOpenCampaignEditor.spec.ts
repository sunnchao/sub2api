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

  it('defaults to 60/120 min options in auto_random mode and validates feasibility', async () => {
    const wrapper = mount(TimedOpenCampaignEditor, {
      props: { groups },
      global: { plugins: [i18n] }
    })

    const autoBtn = wrapper.findAll('button').find((b) => b.text().includes('自动随机生成'))
    expect(autoBtn).toBeDefined()
    await autoBtn!.trigger('click')

    const stepSelect = wrapper.get('[data-test="timed-open-step-select"]')
    const stepOptions = stepSelect.findAll('option').map((o) => ({
      value: o.attributes('value'),
      text: o.text()
    }))
    expect(stepOptions).toEqual([
      { value: '60', text: '60 分钟（1 小时）' },
      { value: '120', text: '120 分钟（2 小时）' }
    ])
    expect((stepSelect.element as HTMLSelectElement).value).toBe('60')
    expect((wrapper.get('[data-test="duration-min-input"]').element as HTMLInputElement).value).toBe('60')
    expect((wrapper.get('[data-test="duration-max-input"]').element as HTMLInputElement).value).toBe('120')
    expect((wrapper.get('[data-test="daily-cap-input"]').element as HTMLInputElement).value).toBe('240')
    expect(wrapper.find('[data-test="timed-open-feasibility-warning"]').exists()).toBe(false)

    // Switch step to 120 min -> still feasible with cap=240.
    await stepSelect.setValue('120')
    expect(wrapper.find('[data-test="timed-open-feasibility-warning"]').exists()).toBe(false)

    // Reduce cap to 180 -> warning appears because 2 segments at 120m require >= 240m.
    await wrapper.get('[data-test="daily-cap-input"]').setValue('180')
    expect(wrapper.find('[data-test="timed-open-feasibility-warning"]').exists()).toBe(true)

    // Preset buttons update min/max duration inputs.
    await wrapper.get('[data-test="duration-min-preset-120"]').trigger('click')
    expect((wrapper.get('[data-test="duration-min-input"]').element as HTMLInputElement).value).toBe('120')
    await wrapper.get('[data-test="duration-max-preset-60"]').trigger('click')
    expect((wrapper.get('[data-test="duration-max-input"]').element as HTMLInputElement).value).toBe('60')
  })

  it('preserves legacy step_minutes when editing an existing campaign', async () => {
    editMock.mockResolvedValue({})
    const wrapper = mount(TimedOpenCampaignEditor, {
      props: {
        groups,
        initialRow: {
          id: 42,
          version: 2,
          spec: {
            name: 'Legacy Random',
            group_id: 11,
            starts_at: '2026-12-31T00:00:00Z',
            ends_at: '2027-01-07T00:00:00Z',
            timezone: 'Asia/Shanghai',
            visibility_mode: 'advance_preview',
            allow_prebind: true,
            preview_ahead_hours: 24,
            schedule_mode: 'auto_random',
            manual_rule: { default_windows: [{ start: '10:00', end: '12:00' }] },
            random_rule: {
              allowed_start: '09:00',
              allowed_end: '22:00',
              segments_min: 1,
              segments_max: 2,
              duration_min_minutes: 30,
              duration_max_minutes: 90,
              total_daily_minutes_cap: 180,
              min_gap_minutes: 30,
              step_minutes: 15,
              active_weekdays: [1, 2, 3, 4, 5],
              generate_ahead_days: 7
            },
            audience: {
              mode: 'all',
              include_restricted_public_users: false,
              min_account_age_days: 0,
              min_total_recharged: 0,
              require_real_payment: false,
              min_balance: 0,
              subscription_filter: 'any'
            }
          }
        }
      },
      global: { plugins: [i18n] }
    })

    const stepSelect = wrapper.get('[data-test="timed-open-step-select"]')
    const optionValues = stepSelect.findAll('option').map((o) => o.attributes('value'))
    expect(optionValues).toEqual(['15', '60', '120'])
    expect((stepSelect.element as HTMLSelectElement).value).toBe('15')
    expect(stepSelect.text()).toContain('15 分钟（旧配置）')

    const reasonInput = wrapper.findAll('input').find((el) => el.attributes('required') !== undefined && el.attributes('type') === undefined)
    expect(reasonInput).toBeDefined()
    await wrapper.find('form input[required]:not([type="datetime-local"])').setValue('Legacy')
    // Set the last required input (reason).
    const allInputs = wrapper.findAll('input[required]')
    await allInputs[allInputs.length - 1].setValue('Keep legacy step')
    await wrapper.find('form').trigger('submit')
    await flushPromises()

    expect(editMock).toHaveBeenCalledTimes(1)
    const payload = editMock.mock.calls[0][1] as { timed_open: { random_rule: { step_minutes: number } } }
    expect(payload.timed_open.random_rule.step_minutes).toBe(15)
  })

  it('links audience controls with mode & subscription_filter and provides multi-select for all 8 signup sources plus legacy custom values', async () => {
    editMock.mockResolvedValue({})
    const wrapper = mount(TimedOpenCampaignEditor, {
      props: {
        groups,
        initialRow: {
          id: 55,
          version: 1,
          spec: {
            name: 'Filtered Audience Campaign',
            group_id: 11,
            starts_at: '2026-12-31T00:00:00Z',
            ends_at: '2027-01-07T00:00:00Z',
            timezone: 'Asia/Shanghai',
            visibility_mode: 'advance_preview',
            allow_prebind: true,
            preview_ahead_hours: 24,
            schedule_mode: 'manual',
            manual_rule: { default_windows: [{ start: '10:00', end: '12:00' }] },
            random_rule: {
              allowed_start: '09:00',
              allowed_end: '22:00',
              segments_min: 1,
              segments_max: 2,
              duration_min_minutes: 60,
              duration_max_minutes: 120,
              total_daily_minutes_cap: 240,
              min_gap_minutes: 30,
              step_minutes: 60,
              active_weekdays: [1, 2, 3, 4, 5],
              generate_ahead_days: 7
            },
            audience: {
              mode: 'all',
              include_restricted_public_users: false,
              min_account_age_days: 0,
              min_total_recharged: 0,
              require_real_payment: false,
              min_balance: 0,
              allowed_signup_sources: ['email', 'legacy_custom'],
              subscription_filter: 'any'
            }
          }
        }
      },
      global: { plugins: [i18n] }
    })

    // In mode='all': include_restricted is visible, require_real_payment & filtered controls are hidden.
    expect(wrapper.find('[data-test="timed-open-include-restricted"]').exists()).toBe(true)
    expect(wrapper.find('[data-test="timed-open-require-real-payment"]').exists()).toBe(false)
    expect(wrapper.find('[data-test="timed-open-filtered-section"]').exists()).toBe(false)

    // Switch to mode='whitelist': include_restricted is hidden and whitelist bypass hint is displayed.
    await wrapper.get('[data-test="timed-open-audience-mode"]').setValue('whitelist')
    expect(wrapper.find('[data-test="timed-open-include-restricted"]').exists()).toBe(false)
    expect(wrapper.find('[data-test="timed-open-whitelist-bypass-hint"]').exists()).toBe(true)
    expect(wrapper.find('[data-test="timed-open-require-real-payment"]').exists()).toBe(false)

    // Switch to mode='filtered': require_real_payment, all 8 signup sources + legacy custom chip appear.
    await wrapper.get('[data-test="timed-open-audience-mode"]').setValue('filtered')
    expect(wrapper.find('[data-test="timed-open-include-restricted"]').exists()).toBe(true)
    expect(wrapper.find('[data-test="timed-open-require-real-payment"]').exists()).toBe(true)

    for (const src of ['email', 'linuxdo', 'wechat', 'oidc', 'github', 'google', 'dingtalk', 'newapi']) {
      expect(wrapper.find(`[data-test="timed-open-signup-source-${src}"]`).exists()).toBe(true)
    }
    const legacyChip = wrapper.get('[data-test="timed-open-signup-source-legacy-legacy_custom"]')
    expect(legacyChip.attributes('aria-pressed')).toBe('true')
    // Uncheck legacy custom value and toggle linuxdo on.
    await legacyChip.trigger('click')
    expect(legacyChip.attributes('aria-pressed')).toBe('false')
    await wrapper.get('[data-test="timed-open-signup-source-linuxdo"]').trigger('click')

    // subscription_group_ids is disabled when subscription_filter === 'any', enabled for 'has_active'.
    const subGroupInput = wrapper.get('[data-test="timed-open-sub-group-ids"]')
    expect(subGroupInput.attributes('disabled')).toBeDefined()
    await wrapper.get('[data-test="timed-open-sub-filter"]').setValue('has_active')
    expect(subGroupInput.attributes('disabled')).toBeUndefined()
    await subGroupInput.setValue('12, 14')

    await wrapper.get('[data-test="timed-open-require-real-payment"]').setValue(true)
    const allInputs = wrapper.findAll('input[required]')
    await allInputs[allInputs.length - 1].setValue('Update audience filters')
    await wrapper.find('form').trigger('submit')
    await flushPromises()

    expect(editMock).toHaveBeenCalledTimes(1)
    const payload = editMock.mock.calls[0][1] as {
      timed_open: {
        audience: {
          mode: string
          require_real_payment: boolean
          allowed_signup_sources?: string[]
          subscription_filter: string
          subscription_group_ids?: number[]
        }
      }
    }
    expect(payload.timed_open.audience.mode).toBe('filtered')
    expect(payload.timed_open.audience.require_real_payment).toBe(true)
    expect(payload.timed_open.audience.allowed_signup_sources).toEqual(['email', 'linuxdo'])
    expect(payload.timed_open.audience.subscription_filter).toBe('has_active')
    expect(payload.timed_open.audience.subscription_group_ids).toEqual([12, 14])
  })
})
