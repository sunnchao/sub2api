import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import NewApiMigrationView from '../NewApiMigrationView.vue'

const mockGetInfo = vi.hoisted(() => vi.fn())
const mockFinish = vi.hoisted(() => vi.fn())
const mockAuthorize = vi.hoisted(() => vi.fn())
const mockReconcile = vi.hoisted(() => vi.fn())
const mockConfirm = vi.hoisted(() => vi.fn())
const mockQuote = vi.hoisted(() => vi.fn())
const mockPreview = vi.hoisted(() => vi.fn())
const mockExecute = vi.hoisted(() => vi.fn())
const mockListRecords = vi.hoisted(() => vi.fn())
const mockRefreshUser = vi.hoisted(() => vi.fn())
const mockShowSuccess = vi.hoisted(() => vi.fn())
const mockShowError = vi.hoisted(() => vi.fn())

vi.mock('vue-i18n', async () => {
  const actual = await vi.importActual<typeof import('vue-i18n')>('vue-i18n')
  return {
    ...actual,
    useI18n: () => ({
      t: (key: string) => key
    })
  }
})

vi.mock('@/stores/auth', () => ({
  useAuthStore: () => ({
    user: { id: 10, email: 'alice@sub2api.test', balance: 2.5 },
    refreshUser: mockRefreshUser
  })
}))

vi.mock('@/stores/app', () => ({
  useAppStore: () => ({
    showSuccess: mockShowSuccess,
    showError: mockShowError
  })
}))

vi.mock('@/api/newApiMigration', () => ({
  newApiMigrationAPI: {
    getInfo: mockGetInfo,
    finish: mockFinish,
    authorize: mockAuthorize,
    reconcile: mockReconcile,
    confirm: mockConfirm,
    quote: mockQuote,
    preview: mockPreview,
    execute: mockExecute,
    listRecords: mockListRecords
  }
}))

function mountMigration() {
  return mount(NewApiMigrationView, {
    global: {
      stubs: {
        AppLayout: { template: '<div><slot /></div>' },
        Icon: true,
        Pagination: true,
        ConfirmDialog: true
      }
    }
  })
}

const emptyAccount = {
  oauth: true,
  enabled: true,
  migrate_from_enabled: true,
  state: 'ready',
  site_name: 'Chirou API',
  account: { subject: '42', username: 'alice' },
  balance: {
    available_quota: 0, available_usd: '0.000000', quota_per_unit_decimal: '500000',
    can_migrate: false, min_migrate_quota: 1, max_migrate_quota: 0
  }
}
const pending = { ...emptyAccount, pending_transaction: 'original-key' }
const completed = {
  id: 3, transaction_id: 'original-key', status: 'completed', sub2api_balance_delta: 3.086418,
  new_api_quota_delta: 1234567, created_at: '2026-11-19T00:00:00Z'
}

describe('NewApiMigrationView', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    mockReconcile.mockReset()
    mockGetInfo.mockResolvedValue({
      enabled: true,
      migrate_from_enabled: true,
      migrate_to_enabled: false,
      site_name: 'My NewAPI',
      site_url: 'https://newapi.example.com',
      quota_per_unit: 500000,
      exchange_rate: 1.0
    })
    mockListRecords.mockResolvedValue({
      items: [],
      total: 0,
      page: 1,
      page_size: 20,
      pages: 0
    })
    mockRefreshUser.mockResolvedValue({ id: 10, balance: 12.5 })
  })

  it.each(['', '?oauth=complete'])('recovers a full debit on entry %s and reloads history and balance after settlement', async (query) => {
    window.history.replaceState({}, '', '/new-api-migration' + query)
    mockFinish.mockResolvedValue({ intent: 'balance_migrate' })
    mockGetInfo.mockResolvedValueOnce(pending).mockResolvedValue(emptyAccount)
    mockReconcile.mockResolvedValue({ record: completed })
    mockListRecords.mockImplementation(async () => ({
      items: mockReconcile.mock.calls.length ? [completed] : [], total: 1, page: 1
    }))
    const wrapper = mountMigration()
    await flushPromises()
    expect(mockReconcile.mock.calls).toEqual([['original-key']])
    expect(mockGetInfo).toHaveBeenCalledTimes(2)
    expect(mockRefreshUser.mock.invocationCallOrder.at(-1)).toBeGreaterThan(mockReconcile.mock.invocationCallOrder[0])
    expect(wrapper.text()).toContain('+$3.086418')
    expect(wrapper.text()).not.toContain('newApiMigration.transfer.pending')
    expect(mockConfirm).not.toHaveBeenCalled()
    expect(mockQuote).not.toHaveBeenCalled()
  })

  it('keeps an uncertain debit locked and makes one lookup per explicit retry', async () => {
    mockGetInfo.mockResolvedValue(pending)
    mockReconcile.mockRejectedValue({ reason: 'NEWAPI_TRANSFER_PENDING' })
    const wrapper = mountMigration()
    await flushPromises()
    expect(mockReconcile).toHaveBeenCalledTimes(1)
    expect(wrapper.find('#transfer-amount').exists()).toBe(false)
    await wrapper.findAll('button').find(b => b.text() === 'newApiMigration.transfer.reconcile')!.trigger('click')
    await flushPromises()
    expect(mockReconcile.mock.calls).toEqual([['original-key'], ['original-key']])
    expect(wrapper.text()).toContain('original-key')
    expect(wrapper.find('#transfer-amount').exists()).toBe(false)
    expect(mockConfirm).not.toHaveBeenCalled()
    expect(mockQuote).not.toHaveBeenCalled()
  })

  it('preserves pending banner and allows retry when reconcile returns 5xx', async () => {
    mockGetInfo
      .mockResolvedValueOnce(pending)
      .mockResolvedValueOnce(pending)
      .mockResolvedValueOnce(pending)
      .mockResolvedValue(emptyAccount)
    mockReconcile
      .mockRejectedValueOnce({ status: 500, reason: 'NEWAPI_TRANSFER_SETTLEMENT_FAILED' })
      .mockRejectedValueOnce({ status: 500, reason: 'NEWAPI_TRANSFER_SETTLEMENT_FAILED' })
      .mockResolvedValueOnce({ record: completed })
    mockListRecords.mockImplementation(async () => ({
      items: mockReconcile.mock.calls.length >= 3 ? [completed] : [],
      total: mockReconcile.mock.calls.length >= 3 ? 1 : 0,
      page: 1,
      page_size: 20,
      pages: 1
    }))

    const wrapper = mountMigration()
    await flushPromises()
    expect(mockReconcile).toHaveBeenCalledTimes(1)
    expect(wrapper.text()).toContain('newApiMigration.transfer.pending')
    expect(wrapper.text()).toContain('original-key')
    expect(wrapper.find('#transfer-amount').exists()).toBe(false)
    const reconcileBtn = () => wrapper.findAll('button').find(b => b.text() === 'newApiMigration.transfer.reconcile')
    expect(reconcileBtn()).toBeDefined()

    await reconcileBtn()!.trigger('click')
    await flushPromises()
    expect(mockReconcile).toHaveBeenCalledTimes(2)
    expect(mockShowError).toHaveBeenCalledWith('newApiMigration.transfer.failed')
    expect(wrapper.text()).toContain('newApiMigration.transfer.pending')
    expect(wrapper.text()).toContain('original-key')
    expect(wrapper.find('#transfer-amount').exists()).toBe(false)
    expect(reconcileBtn()).toBeDefined()

    await reconcileBtn()!.trigger('click')
    await flushPromises()
    expect(mockReconcile.mock.calls).toEqual([['original-key'], ['original-key'], ['original-key']])
    expect(wrapper.text()).toContain('+$3.086418')
    expect(wrapper.text()).not.toContain('newApiMigration.transfer.pending')
    expect(mockConfirm).not.toHaveBeenCalled()
    expect(mockQuote).not.toHaveBeenCalled()
  })

  it.each(['original-key', undefined])('blocks migration and asks for administrator review for an incompatible order (%s)', async (key) => {
    mockGetInfo.mockResolvedValue({ ...pending, pending_transaction: key, state: 'review', balance: undefined })
    const wrapper = mountMigration()
    await flushPromises()
    expect(wrapper.text()).toContain('newApiMigration.transfer.pendingReview')
    expect(wrapper.text()).not.toContain('newApiMigration.transfer.grant')
    expect(wrapper.find('#transfer-amount').exists()).toBe(false)
    if (key) expect(wrapper.text()).toContain(key)
    expect(mockReconcile).not.toHaveBeenCalled()
  })

  it.each([
    ['NEWAPI_REAUTHORIZE', 'pendingGrant'],
    ['NEWAPI_CONNECTION_CHANGED', 'pendingReview'],
    ['NEWAPI_CONNECTION_INVALID', 'pendingReview'],
    ['NEW_API_MIGRATION_NEEDS_REVIEW', 'pendingReview']
  ])('preserves the original transaction and directs the user after %s', async (reason, message) => {
    mockGetInfo.mockResolvedValue(pending)
    mockReconcile.mockRejectedValue({ reason })
    const wrapper = mountMigration()
    await flushPromises()
    expect(mockReconcile.mock.calls).toEqual([['original-key']])
    expect(wrapper.text()).toContain('newApiMigration.transfer.' + message)
    expect(wrapper.text()).toContain('original-key')
    expect(wrapper.find('#transfer-amount').exists()).toBe(false)
    expect(mockConfirm).not.toHaveBeenCalled()
  })

  it('rereads the local result when a reconciliation response is lost', async () => {
    mockGetInfo.mockResolvedValueOnce({ ...pending, state: 'unavailable', balance: undefined }).mockResolvedValue(emptyAccount)
    mockReconcile.mockRejectedValue({ status: 0 })
    mockListRecords.mockResolvedValue({ items: [completed], total: 1, page: 1 })
    const wrapper = mountMigration()
    await flushPromises()
    expect(mockReconcile.mock.calls).toEqual([['original-key']])
    expect(wrapper.text()).toContain('+$3.086418')
    expect(wrapper.text()).not.toContain('newApiMigration.transfer.pending')
  })

  it('ignores a history response from before manual settlement', async () => {
    mockGetInfo.mockResolvedValueOnce(pending).mockResolvedValue(emptyAccount)
    mockReconcile.mockRejectedValueOnce({ reason: 'NEWAPI_TRANSFER_PENDING' }).mockResolvedValue({ record: completed })
    let releaseHistory!: () => void
    const delay = new Promise<void>(resolve => { releaseHistory = resolve })
    mockListRecords.mockImplementationOnce(async () => {
      await delay
      return { items: [{ ...completed, status: 'pending' }], total: 1, page: 1 }
    }).mockResolvedValue({ items: [completed], total: 1, page: 1 })
    const wrapper = mountMigration()
    await flushPromises()
    await wrapper.findAll('button').find(b => b.text() === 'newApiMigration.transfer.reconcile')!.trigger('click')
    await flushPromises()
    expect(wrapper.text()).toContain('+$3.086418')
    releaseHistory()
    await flushPromises()
    expect(wrapper.text()).toContain('+$3.086418')
  })

  it('waits for authorization and synchronizes a stale pending card when refreshing history', async () => {
    mockGetInfo.mockResolvedValueOnce({ ...pending, state: 'authorize', balance: undefined }).mockResolvedValue(emptyAccount)
    const wrapper = mountMigration()
    await flushPromises()
    expect(mockReconcile).not.toHaveBeenCalled()
    expect(wrapper.text()).toContain('newApiMigration.transfer.grant')
    expect(wrapper.text()).toContain('original-key')
    mockListRecords.mockResolvedValue({ items: [completed], total: 1, page: 1 })
    await wrapper.get('h3 + button').trigger('click')
    await flushPromises()
    expect(mockGetInfo).toHaveBeenCalledTimes(2)
    expect(mockRefreshUser).toHaveBeenCalled()
    expect(wrapper.text()).toContain('+$3.086418')
    expect(wrapper.text()).not.toContain('newApiMigration.transfer.pending')
    expect(mockReconcile).not.toHaveBeenCalled()
  })

  it('previews regular & gift quota and executes one-time full migration after confirmation', async () => {
    mockPreview.mockResolvedValue({
      site_url: 'https://newapi.example.com',
      site_name: 'My NewAPI',
      new_api_user_id: 42,
      new_api_username: 'alice',
      new_api_display_name: 'Alice',
      new_api_email: 'alice@newapi.test',
      new_api_role: 1,
      new_api_status: 1,
      regular_quota: 5000000,
      gift_quota: 1000000,
      total_quota: 6000000,
      used_quota: 100000,
      quota_per_unit: 500000,
      exchange_rate: 1.0,
      raw_usd: 10,
      estimated_credit: 10,
      current_balance: 2.5,
      estimated_new_balance: 12.5,
      already_migrated: false,
      can_migrate: true
    })

    mockExecute.mockResolvedValue({
      new_balance: 12.5,
      record: {
        id: 1,
        direction: 'from_new_api',
        status: 'completed',
        site_url: 'https://newapi.example.com',
        sub2api_user_id: 10,
        sub2api_user_email: 'alice@sub2api.test',
        new_api_user_id: 42,
        new_api_username: 'alice',
        new_api_display_name: 'Alice',
        new_api_email: 'alice@newapi.test',
        new_api_quota_before: 5000000,
        new_api_quota_delta: 5000000,
        new_api_quota_after: 0,
        new_api_gift_quota: 1000000,
        quota_per_unit: 500000,
        exchange_rate: 1,
        sub2api_balance_before: 2.5,
        sub2api_balance_delta: 10,
        sub2api_balance_after: 12.5,
        created_at: '2026-11-19T00:00:00Z',
        updated_at: '2026-11-19T00:00:00Z'
      }
    })

    const wrapper = mount(NewApiMigrationView, {
      global: {
        stubs: {
          AppLayout: { template: '<div><slot /></div>' },
          Icon: true,
          Pagination: true,
          ConfirmDialog: {
            props: ['show'],
            emits: ['confirm', 'cancel'],
            template: '<button v-if="show" data-test="confirm-btn" @click="$emit(\'confirm\')">confirm</button>'
          }
        }
      }
    })

    await flushPromises()

    const tokenInput = wrapper.find('#new-api-access-token')
    await tokenInput.setValue('nap_user_alice')
    await wrapper.find('form').trigger('submit.prevent')
    await flushPromises()

    expect(mockPreview).toHaveBeenCalledWith('nap_user_alice')
    expect(wrapper.text()).toContain('newApiMigration.user.giftQuotaNotice')
    expect(wrapper.text()).toContain('newApiMigration.user.oneTimeWarning')

    // Click confirm migration button to open dialog, then confirm
    const openConfirmBtn = wrapper
      .findAll('button')
      .find((b) => b.text().includes('newApiMigration.user.confirmButton'))
    expect(openConfirmBtn).toBeDefined()
    await openConfirmBtn!.trigger('click')
    await wrapper.find('[data-test="confirm-btn"]').trigger('click')
    await flushPromises()

    expect(mockExecute).toHaveBeenCalledWith('nap_user_alice', 42)
    expect(mockRefreshUser).toHaveBeenCalled()
    expect(mockShowSuccess).toHaveBeenCalledWith('newApiMigration.user.successTitle')
    expect(wrapper.text()).toContain('newApiMigration.user.successTitle')
  })

  it('renders disabled notice when migration is turned off', async () => {
    mockGetInfo.mockResolvedValue({
      enabled: false,
      migrate_from_enabled: false,
      migrate_to_enabled: false,
      site_name: 'New API',
      site_url: '',
      quota_per_unit: 500000,
      exchange_rate: 1.0
    })

    const wrapper = mount(NewApiMigrationView, {
      global: {
        stubs: {
          AppLayout: { template: '<div><slot /></div>' },
          Icon: true,
          Pagination: true,
          ConfirmDialog: true
        }
      }
    })

    await flushPromises()
    expect(wrapper.text()).toContain('newApiMigration.user.disabledTitle')
    expect(wrapper.find('#new-api-access-token').exists()).toBe(false)
  })

  it('renders OAuth transfer view without access token input and handles linkedAndAuthorized callback', async () => {
    window.history.replaceState({}, '', '/new-api-migration?oauth=complete')
    mockFinish.mockResolvedValue({ intent: 'balance_migrate', linked: true })
    mockGetInfo.mockResolvedValue({
      oauth: true,
      state: 'ready',
      link_enabled: true,
      enabled: true,
      migrate_from_enabled: true,
      migrate_to_enabled: false,
      site_name: 'Chirou API',
      site_url: 'https://issuer.test',
      quota_per_unit: 500000,
      exchange_rate: 1.0,
      account: { subject: '42', username: 'alice' },
      balance: {
        preferred_username: 'alice',
        available_quota: 500000,
        available_usd: '1.000000',
        quota_per_unit_decimal: '500000',
        min_migrate_quota: 1,
        max_migrate_quota: 500000,
        can_migrate: true
      }
    })

    const wrapper = mount(NewApiMigrationView, {
      global: {
        stubs: {
          AppLayout: { template: '<div><slot /></div>' },
          Icon: true,
          Pagination: true,
          ConfirmDialog: true
        }
      }
    })

    await flushPromises()
    expect(mockFinish).toHaveBeenCalledTimes(1)
    expect(wrapper.find('#new-api-access-token').exists()).toBe(false)
    expect(wrapper.get('[role="status"]').text()).toBe('newApiMigration.transfer.linkedAndAuthorized')
    window.history.replaceState({}, '', '/')
  })

  it('shows conflict error as alert when OAuth finish returns NEWAPI_IDENTITY_CONFLICT', async () => {
    window.history.replaceState({}, '', '/new-api-migration?oauth=complete')
    mockFinish.mockRejectedValue({ reason: 'NEWAPI_IDENTITY_CONFLICT' })
    mockGetInfo.mockResolvedValue({
      oauth: true,
      state: 'unlinked',
      link_enabled: true,
      enabled: true,
      migrate_from_enabled: true,
      migrate_to_enabled: false,
      site_name: 'Chirou API',
      site_url: 'https://issuer.test',
      quota_per_unit: 500000,
      exchange_rate: 1.0
    })

    const wrapper = mount(NewApiMigrationView, {
      global: {
        stubs: {
          AppLayout: { template: '<div><slot /></div>' },
          Icon: true,
          Pagination: true,
          ConfirmDialog: true
        }
      }
    })

    await flushPromises()
    expect(wrapper.find('#new-api-access-token').exists()).toBe(false)
    expect(wrapper.get('[role="alert"]').text()).toBe('newApiMigration.transfer.conflict')
    window.history.replaceState({}, '', '/')
  })
})
