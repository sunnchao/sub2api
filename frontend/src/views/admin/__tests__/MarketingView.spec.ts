import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import zhBenefit from '@/i18n/locales/zh/benefit'
import MarketingView from '../MarketingView.vue'

const list = vi.fn()
const edit = vi.fn()
vi.mock('@/api/benefits', async (original) => ({
  ...(await original<typeof import('@/api/benefits')>()),
  marketing: (...args: unknown[]) => list(...args),
  editMarketing: (...args: unknown[]) => edit(...args)
}))
vi.mock('@/api/admin/groups', async (original) => ({
  ...(await original<typeof import('@/api/admin/groups')>()),
  getAll: async () => [{ id: 11, name: 'Standard', subscription_type: 'standard', status: 'active' }]
}))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showSuccess: vi.fn(), showError: vi.fn() }) }))

async function mountMarketing() {
  const i18n = createI18n({ legacy: false, locale: 'zh', messages: { zh: { benefit: zhBenefit } } })
  const wrapper = mount(MarketingView, {
    global: {
      plugins: [i18n],
      stubs: {
        AppLayout: { template: '<div><slot /></div>' },
        BaseDialog: { props: ['show'], template: '<div v-if="show"><slot /></div>' },
        TimedOpenScheduleDrawer: true
      }
    }
  })
  await flushPromises()
  const action = (name: string) => wrapper.findAll('tbody button').find((b) => b.text() === name)!
  return { wrapper, action }
}

describe('MarketingView', () => {
  beforeEach(() => {
    list.mockReset()
    edit.mockReset()
  })

  it('publishes the new draft version even when the campaigns readback is slow', async () => {
    const row = {
      id: 5,
      version: 3,
      published_version: 3,
      status: 'published',
      campaign_type: 'group_timed_open',
      spec: {
        name: 'Windows',
        group_id: 11,
        timezone: 'Asia/Shanghai',
        schedule_mode: 'manual',
        starts_at: '2027-01-01T00:00:00Z',
        ends_at: '2027-02-01T00:00:00Z',
        manual_rule: { default_windows: [{ start: '05:00', end: '10:00' }] }
      }
    }
    let finishRead!: (rows: typeof row[]) => void
    const slowRead = new Promise<typeof row[]>((resolve) => {
      finishRead = resolve
    })
    list.mockResolvedValueOnce([row]).mockReturnValueOnce(slowRead).mockResolvedValue([])
    const { wrapper, action } = await mountMarketing()
    await action('编辑').trigger('click')
    await flushPromises()
    const inputs = wrapper.findAll('input[type="time"]')
    await inputs[0].setValue('16:00')
    await inputs[1].setValue('18:00')
    expect(action('发布').attributes('disabled')).toBeDefined()
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    const [kind, draft] = edit.mock.calls[0]
    expect(kind).toBe('campaigns')
    expect(draft).not.toHaveProperty('reason')
    expect(draft.timed_open.manual_rule.default_windows).toEqual([{ start: '16:00', end: '18:00' }])
    expect(action('发布').attributes('disabled')).toBeDefined()
    finishRead([{ ...row, version: 4, spec: draft.timed_open }])
    await flushPromises()
    await action('发布').trigger('click')
    expect(wrapper.get('form').text()).not.toContain('操作原因')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(edit).toHaveBeenLastCalledWith('publish', expect.objectContaining({ id: 5, version: 4 }))
    expect(edit.mock.calls[1][1]).not.toHaveProperty('reason')
    wrapper.unmount()
  })

  it('submits the recharge editor and confirmation dialog without an audit reason', async () => {
    const row = {
      id: 6,
      version: 2,
      status: 'published',
      campaign_type: 'recharge_token_benefit',
      spec: {
        name: 'Recharge',
        mode: 'shared',
        first: false,
        priority: 1,
        budget: 0,
        count: 0,
        per_user: 0,
        daily: 0,
        tiers: [{ cents: 100, rewards: [{ name: 'Pack', tokens: 1000, days: 30, routes: [{ model: 'deepseek-chat' }] }] }],
        starts: '2027-01-01T00:00:00Z',
        ends: '2027-02-01T00:00:00Z'
      }
    }
    list.mockImplementation(async (tab) => (tab === 'campaigns' ? [row] : []))
    const { wrapper, action } = await mountMarketing()
    for (const [label, command] of [['编辑', 'campaigns'], ['暂停', 'pause']]) {
      await action(label).trigger('click')
      await flushPromises()
      expect(wrapper.get('form').text()).not.toContain('操作原因')
      expect(wrapper.get<HTMLFormElement>('form').element.checkValidity()).toBe(true)
      await wrapper.get('form').trigger('submit')
      await flushPromises()
      expect(edit).toHaveBeenLastCalledWith(command, expect.objectContaining({ id: row.id }))
      expect(edit.mock.lastCall?.[1]).not.toHaveProperty('reason')
    }
    wrapper.unmount()
  })
})
