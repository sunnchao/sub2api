import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'

import AccountsView from '../AccountsView.vue'

const {
  listAccounts,
  getBatchTodayStats,
  getUpstreamBillingProbeSettings,
  getAllProxies,
  getAllGroups
} = vi.hoisted(() => ({
  listAccounts: vi.fn(),
  getBatchTodayStats: vi.fn(),
  getUpstreamBillingProbeSettings: vi.fn(),
  getAllProxies: vi.fn(),
  getAllGroups: vi.fn()
}))

vi.mock('@/api/admin', () => ({
  adminAPI: {
    accounts: {
      list: listAccounts,
      listWithEtag: vi.fn(),
      getBatchTodayStats,
      getUpstreamBillingProbeSettings,
      batchDelete: vi.fn(),
      batchClearError: vi.fn(),
      batchRefresh: vi.fn(),
      bulkUpdate: vi.fn()
    },
    proxies: {
      getAllWithCount: getAllProxies
    },
    groups: {
      getAll: getAllGroups
    }
  }
}))

vi.mock('@/stores/app', () => ({
  useAppStore: () => ({
    showError: vi.fn(),
    showSuccess: vi.fn(),
    showInfo: vi.fn()
  })
}))

vi.mock('@/stores/auth', () => ({
  useAuthStore: () => ({
    token: 'test-token'
  })
}))

vi.mock('vue-i18n', async () => {
  const actual = await vi.importActual<typeof import('vue-i18n')>('vue-i18n')
  return {
    ...actual,
    useI18n: () => ({
      t: (key: string) => key
    })
  }
})

const AccountTableFiltersStub = {
  props: ['filters'],
  emits: ['change', 'update:filters'],
  template: `
    <div>
      <button data-test="set-model-exact" @click="$emit('update:filters', { ...filters, model: '  gpt-5.4  ' })">set exact</button>
    </div>
  `
}

const EditAccountModalStub = {
  emits: ['updated', 'close'],
  template: `
    <div>
      <button
        data-test="emit-updated-sibling"
        @click="$emit('updated', {
          id: 1,
          name: 'openai-acc',
          platform: 'openai',
          type: 'apikey',
          status: 'active',
          schedulable: true,
          credentials: { model_mapping: { 'gpt-5.4-mini': 'gpt-5.4-mini' } }
        })"
      >sibling</button>
      <button
        data-test="emit-updated-exact"
        @click="$emit('updated', {
          id: 1,
          name: 'openai-acc-renamed',
          platform: 'openai',
          type: 'apikey',
          status: 'active',
          schedulable: true,
          credentials: { model_mapping: { 'GPT-5.4': 'gpt-5.4' } }
        })"
      >exact</button>
    </div>
  `
}

const mountView = () => mount(AccountsView, {
  global: {
    stubs: {
      AppLayout: { template: '<div><slot /></div>' },
      TablePageLayout: {
        template: '<div><slot name="filters" /><slot name="table" /><slot name="pagination" /></div>'
      },
      DataTable: {
        props: ['data'],
        template: '<div data-test="rows"><span v-for="row in data" :key="row.id" :data-row-id="row.id">{{ row.name }}</span></div>'
      },
      Pagination: true,
      ConfirmDialog: true,
      AccountTableActions: { template: '<div><slot name="beforeCreate" /><slot name="after" /></div>' },
      AccountTableFilters: AccountTableFiltersStub,
      AccountBulkActionsBar: true,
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
      EditAccountModal: EditAccountModalStub,
      BulkEditAccountModal: true,
      PlatformTypeBadge: true,
      AccountCapacityCell: true,
      AccountStatusIndicator: true,
      AccountTodayStatsCell: true,
      AccountGroupsCell: true,
      AccountUsageCell: true,
      Icon: true
    }
  }
})

describe('admin AccountsView exact local model filter reconciliation', () => {
  beforeEach(() => {
    localStorage.clear()
    listAccounts.mockReset()
    getBatchTodayStats.mockReset()
    getUpstreamBillingProbeSettings.mockReset()
    getAllProxies.mockReset()
    getAllGroups.mockReset()

    listAccounts.mockResolvedValue({
      items: [
        {
          id: 1,
          name: 'openai-acc',
          platform: 'openai',
          type: 'apikey',
          status: 'active',
          schedulable: true,
          credentials: { model_mapping: { 'gpt-5.4': 'gpt-5.4' } },
          created_at: '2026-07-23T00:00:00Z',
          updated_at: '2026-07-23T00:00:00Z'
        }
      ],
      total: 1,
      page: 1,
      page_size: 20,
      pages: 1
    })
    getBatchTodayStats.mockResolvedValue({ stats: {} })
    getUpstreamBillingProbeSettings.mockResolvedValue({ enabled: false, interval_minutes: 30 })
    getAllProxies.mockResolvedValue([])
    getAllGroups.mockResolvedValue([])
  })

  it('keeps row on exact match update and removes row when updated mapping only matches by substring', async () => {
    const wrapper = mountView()
    await flushPromises()

    await wrapper.get('[data-test="set-model-exact"]').trigger('click')
    expect(wrapper.findAll('[data-row-id]')).toHaveLength(1)

    await wrapper.get('[data-test="emit-updated-exact"]').trigger('click')
    expect(wrapper.findAll('[data-row-id]')).toHaveLength(1)
    expect(wrapper.get('[data-row-id="1"]').text()).toBe('openai-acc-renamed')

    await wrapper.get('[data-test="emit-updated-sibling"]').trigger('click')
    expect(wrapper.findAll('[data-row-id]')).toHaveLength(0)

    wrapper.unmount()
  })
})
