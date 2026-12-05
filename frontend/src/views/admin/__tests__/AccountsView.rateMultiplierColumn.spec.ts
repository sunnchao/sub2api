import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'

import AccountsView from '../AccountsView.vue'

const { listAccounts } = vi.hoisted(() => ({
  listAccounts: vi.fn()
}))

vi.mock('@/api/admin', () => ({
  adminAPI: {
    accounts: {
      list: listAccounts,
      listWithEtag: vi.fn(),
      getBatchTodayStats: vi.fn().mockResolvedValue({ stats: {} }),
      getUpstreamBillingProbeSettings: vi.fn().mockResolvedValue({ enabled: true, interval_minutes: 30 }),
      delete: vi.fn(),
      batchClearError: vi.fn(),
      batchRefresh: vi.fn(),
      toggleSchedulable: vi.fn()
    },
    proxies: { getAllWithCount: vi.fn().mockResolvedValue([]) },
    groups: { getAll: vi.fn().mockResolvedValue([]) }
  }
}))

vi.mock('@/stores/app', () => ({
  useAppStore: () => ({ showError: vi.fn(), showSuccess: vi.fn(), showInfo: vi.fn() })
}))

vi.mock('@/stores/auth', () => ({
  useAuthStore: () => ({ token: 'test-token', isSimpleMode: false })
}))

vi.mock('vue-i18n', async () => {
  const actual = await vi.importActual<typeof import('vue-i18n')>('vue-i18n')
  return {
    ...actual,
    useI18n: () => ({ t: (key: string) => key })
  }
})

const DataTableStub = {
  props: ['columns', 'data'],
  emits: ['sort'],
  template: `
    <div data-test="data-table">
      <span v-for="column in columns" :key="column.key" :data-column="column.key">
        {{ column.sortable ? 'sortable' : 'fixed' }}
      </span>
      <div v-for="row in data" :key="row.id" :data-test="'account-rate-' + row.id">
        <slot name="cell-rate_multiplier" :row="row" />
      </div>
      <button data-test="sort-rate-multiplier" @click="$emit('sort', 'rate_multiplier', 'desc')" />
    </div>
  `
}

function mountView() {
  return mount(AccountsView, {
    global: {
      stubs: {
        AppLayout: { template: '<div><slot /></div>' },
        TablePageLayout: {
          template: '<div><slot name="filters" /><slot name="table" /><slot name="pagination" /></div>'
        },
        DataTable: DataTableStub,
        AccountTableActions: { template: '<div><slot name="after" /></div>' },
        AccountTableFilters: true,
        AccountBulkActionsBar: true,
        Pagination: true,
        ConfirmDialog: true,
        AccountActionMenu: true,
        ImportDataModal: true,
        ReAuthAccountModal: true,
        AccountTestModal: true,
        AccountStatsModal: true,
        ScheduledTestsPanel: true,
        SyncFromCrsModal: true,
        TempUnschedStatusModal: true,
        ErrorPassthroughRulesModal: true,
        TLSFingerprintProfilesModal: true,
        CreateAccountModal: true,
        EditAccountModal: true,
        BulkEditAccountModal: true,
        PlatformTypeBadge: true,
        AccountCapacityCell: true,
        AccountStatusIndicator: true,
        AccountTodayStatsCell: true,
        AccountGroupsCell: true,
        AccountUsageCell: true,
        UpstreamBillingRateCell: true,
        AccountPriorityCell: true,
        HelpTooltip: true,
        Icon: true,
        Teleport: true
      }
    }
  })
}

const baseAccount = {
  platform: 'openai',
  type: 'apikey',
  status: 'active',
  schedulable: true,
  concurrency: 1,
  priority: 1,
  created_at: '2026-07-13T00:00:00Z',
  updated_at: '2026-07-13T00:00:00Z'
}

describe('admin AccountsView billing rate multiplier column', () => {
  beforeEach(() => {
    localStorage.clear()
    listAccounts.mockReset().mockResolvedValue({
      items: [],
      total: 0,
      page: 1,
      page_size: 20,
      pages: 0
    })
  })

  it('shows rate_multiplier by default, supports sorting, and formats configured values', async () => {
    listAccounts.mockResolvedValue({
      items: [
        { ...baseAccount, id: 1, name: 'acc-1', rate_multiplier: 1.5 },
        { ...baseAccount, id: 2, name: 'acc-2', rate_multiplier: 0.065 },
        { ...baseAccount, id: 3, name: 'acc-3', rate_multiplier: 0 },
        { ...baseAccount, id: 4, name: 'acc-4' }
      ],
      total: 4,
      page: 1,
      page_size: 20,
      pages: 1
    })

    const wrapper = mountView()
    await flushPromises()

    const columns = wrapper.getComponent(DataTableStub).props('columns') as Array<{
      key: string
      label: string
      sortable: boolean
    }>
    expect(columns.find(column => column.key === 'rate_multiplier')).toEqual({
      key: 'rate_multiplier',
      label: 'admin.accounts.columns.billingRateMultiplier',
      sortable: true
    })

    expect(wrapper.get('[data-test="account-rate-1"]').text()).toBe('1.50x')
    expect(wrapper.get('[data-test="account-rate-2"]').text()).toBe('0.065x')
    expect(wrapper.get('[data-test="account-rate-3"]').text()).toBe('0.0x')
    expect(wrapper.get('[data-test="account-rate-4"]').text()).toBe('1.00x')

    await wrapper.get('[data-test="sort-rate-multiplier"]').trigger('click')
    await flushPromises()

    expect(listAccounts).toHaveBeenLastCalledWith(
      1,
      20,
      expect.objectContaining({ sort_by: 'rate_multiplier', sort_order: 'desc' }),
      expect.objectContaining({ signal: expect.any(AbortSignal) })
    )
  })

  it('unhides rate_multiplier when migrating from scheduler-score-hidden-by-default', async () => {
    localStorage.setItem(
      'account-hidden-columns',
      JSON.stringify(['today_stats', 'proxy', 'notes', 'scheduler_score', 'rate_multiplier'])
    )
    localStorage.setItem('account-hidden-columns-version', 'scheduler-score-hidden-by-default')

    const wrapper = mountView()
    await flushPromises()

    expect(wrapper.find('[data-column="rate_multiplier"]').exists()).toBe(true)
    const savedHidden = JSON.parse(localStorage.getItem('account-hidden-columns') || '[]')
    expect(savedHidden).toEqual(['today_stats', 'proxy', 'notes', 'scheduler_score'])
    expect(savedHidden).not.toContain('rate_multiplier')
    expect(localStorage.getItem('account-hidden-columns-version')).toBe('rate-multiplier-visible-by-default')
  })

  it('migrates legacy unversioned preferences by hiding scheduler_score and unhiding rate_multiplier', async () => {
    localStorage.setItem('account-hidden-columns', JSON.stringify(['today_stats', 'rate_multiplier']))

    const wrapper = mountView()
    await flushPromises()

    expect(wrapper.find('[data-column="rate_multiplier"]').exists()).toBe(true)
    const savedHidden = JSON.parse(localStorage.getItem('account-hidden-columns') || '[]')
    expect(savedHidden).toEqual(expect.arrayContaining(['today_stats', 'scheduler_score']))
    expect(savedHidden).not.toContain('rate_multiplier')
    expect(localStorage.getItem('account-hidden-columns-version')).toBe('rate-multiplier-visible-by-default')
  })

  it('preserves an explicit opt-out once on rate-multiplier-visible-by-default', async () => {
    localStorage.setItem('account-hidden-columns', JSON.stringify(['rate_multiplier', 'today_stats']))
    localStorage.setItem('account-hidden-columns-version', 'rate-multiplier-visible-by-default')

    const wrapper = mountView()
    await flushPromises()

    expect(wrapper.find('[data-column="rate_multiplier"]').exists()).toBe(false)
    expect(JSON.parse(localStorage.getItem('account-hidden-columns') || '[]')).toEqual([
      'rate_multiplier',
      'today_stats'
    ])
    expect(localStorage.getItem('account-hidden-columns-version')).toBe('rate-multiplier-visible-by-default')
  })
})
