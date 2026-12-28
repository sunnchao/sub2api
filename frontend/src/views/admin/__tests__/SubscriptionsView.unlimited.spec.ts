import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import SubscriptionsView from '../SubscriptionsView.vue'

const { list, extend, showError, showSuccess } = vi.hoisted(() => ({
  list: vi.fn(),
  extend: vi.fn(),
  showError: vi.fn(),
  showSuccess: vi.fn()
}))

vi.mock('@/api/admin', () => ({
  adminAPI: {
    subscriptions: { list, extend },
    groups: { getAll: vi.fn().mockResolvedValue([]) },
    users: { list: vi.fn().mockResolvedValue({ items: [] }) }
  }
}))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showError, showSuccess }) }))
vi.mock('vue-i18n', async () => ({
  ...await vi.importActual<typeof import('vue-i18n')>('vue-i18n'),
  useI18n: () => ({ t: (key: string) => key })
}))

const finiteSub = {
  id: 1,
  user_id: 11,
  group_id: 1,
  status: 'active',
  starts_at: '2026-12-01T00:00:00Z',
  expires_at: '2027-01-15T00:00:00Z',
  user: { email: 'finite@example.com' },
  group: { name: 'Pro' }
}

const unlimitedSub = {
  id: 2,
  user_id: 22,
  group_id: 1,
  status: 'active',
  starts_at: '2026-12-01T00:00:00Z',
  expires_at: null,
  user: { email: 'forever@example.com' },
  group: { name: 'Pro' }
}

function mountView() {
  return mount(SubscriptionsView, {
    global: {
      stubs: {
        AppLayout: { template: '<div><slot /></div>' },
        TablePageLayout: { template: '<div><slot name="filters" /><slot name="table" /><slot name="pagination" /></div>' },
        DataTable: {
          name: 'DataTable',
          props: ['data'],
          template: '<div><div v-for="row in data" :key="row.id" :data-row="row.id"><slot name="cell-expires_at" :value="row.expires_at" :row="row" /><slot name="cell-actions" :row="row" /></div></div>'
        },
        BaseDialog: { props: ['show'], template: '<div v-if="show"><slot /><slot name="footer" /></div>' },
        Pagination: true, Select: true, ConfirmDialog: true, Icon: true,
        GroupBadge: true, GroupOptionItem: true, GroupSelector: true,
        SubscriptionGroupsBadges: true, EmptyState: true, Teleport: true, RouterLink: true
      }
    }
  })
}

let wrapper: ReturnType<typeof mountView>

beforeEach(async () => {
  vi.clearAllMocks()
  list.mockResolvedValue({ items: [finiteSub, unlimitedSub], total: 2, pages: 1 })
  extend.mockResolvedValue({})
  wrapper = mountView()
  await flushPromises()
})

afterEach(() => {
  wrapper.unmount()
})

describe('admin SubscriptionsView unlimited adjustment', () => {
  it('displays noExpiration for unlimited row and switches finite subscription to unlimited', async () => {
    expect(wrapper.get('[data-row="2"]').text()).toContain('admin.subscriptions.noExpiration')

    const adjustBtn = wrapper.get('[data-row="1"]').findAll('button').find(b => b.text().includes('admin.subscriptions.adjust'))!
    await adjustBtn.trigger('click')
    await wrapper.get('[data-test="adjust-mode-unlimited"]').trigger('click')
    expect(wrapper.find('[data-test="adjust-days-input"]').exists()).toBe(false)
    expect(wrapper.get('[data-test="adjust-unlimited-hint"]').text()).toContain('admin.subscriptions.adjustUnlimitedHint')

    await wrapper.get('#extend-subscription-form').trigger('submit')
    await flushPromises()
    expect(extend).toHaveBeenCalledWith(1, { unlimited: true })
    expect(showSuccess).toHaveBeenCalledWith('admin.subscriptions.subscriptionAdjusted')
  })

  it('switches unlimited subscription back to finite term and rejects non-positive days', async () => {
    const adjustBtn = wrapper.get('[data-row="2"]').findAll('button').find(b => b.text().includes('admin.subscriptions.adjust'))!
    await adjustBtn.trigger('click')

    const input = wrapper.get('[data-test="adjust-finite-days-input"]')
    await input.setValue(-5)
    await wrapper.get('#extend-subscription-form').trigger('submit')
    expect(showError).toHaveBeenCalledWith('admin.subscriptions.setFiniteInvalidDays')
    expect(extend).not.toHaveBeenCalled()

    await input.setValue(0)
    await wrapper.get('#extend-subscription-form').trigger('submit')
    expect(extend).not.toHaveBeenCalled()

    await input.setValue(30)
    await wrapper.get('#extend-subscription-form').trigger('submit')
    await flushPromises()
    expect(extend).toHaveBeenCalledWith(2, { days: 30 })
  })
})
