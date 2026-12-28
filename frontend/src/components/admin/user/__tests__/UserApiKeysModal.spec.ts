import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import UserApiKeysModal from '../UserApiKeysModal.vue'
import type { AdminUser, ApiKey } from '@/types'

const {
  getKeys,
  getAllGroups,
  updateApiKeyGroup,
  toggleApiKeyStatus,
  deleteApiKey,
  showError,
  showSuccess,
  copyToClipboard
} = vi.hoisted(() => ({
  getKeys: vi.fn(),
  getAllGroups: vi.fn(),
  updateApiKeyGroup: vi.fn(),
  toggleApiKeyStatus: vi.fn(),
  deleteApiKey: vi.fn(),
  showError: vi.fn(),
  showSuccess: vi.fn(),
  copyToClipboard: vi.fn()
}))

vi.mock('@/api/admin', () => ({
  adminAPI: {
    users: { getUserApiKeys: getKeys },
    groups: { getAll: getAllGroups },
    apiKeys: {
      updateApiKeyGroup,
      toggleApiKeyStatus,
      deleteApiKey
    }
  }
}))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showError, showSuccess }) }))
vi.mock('@/composables/useClipboard', () => ({ useClipboard: () => ({ copyToClipboard }) }))
vi.mock('@/utils/format', () => ({ formatDateTime: (value: string) => value }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))
enableAutoUnmount(afterEach)
beforeEach(() => {
  getKeys.mockReset()
  getAllGroups.mockReset().mockResolvedValue([])
  updateApiKeyGroup.mockReset()
  toggleApiKeyStatus.mockReset()
  deleteApiKey.mockReset()
  showError.mockReset()
  showSuccess.mockReset()
  copyToClipboard.mockReset().mockResolvedValue(true)
  vi.spyOn(console, 'error').mockImplementation(() => {})
})
afterEach(() => vi.restoreAllMocks())

function deferred() {
  let resolve!: (value: unknown) => void
  let reject!: (error: Error) => void
  const promise = new Promise((res, rej) => {
    resolve = res
    reject = rej
  })
  return { promise, resolve, reject }
}

const user = (id: number) => ({ id, email: `user${id}@example.com`, username: `user${id}` }) as AdminUser
const makeKey = (id: number, name: string, overrides: Partial<ApiKey> = {}): ApiKey => ({
  id,
  user_id: 1,
  name,
  key: `sk-example-key-${id}-for-tests`,
  status: 'active',
  created_at: '2026-09-20T00:00:00Z',
  updated_at: '2026-09-20T00:00:00Z',
  group_id: null,
  ip_whitelist: [],
  ip_blacklist: [],
  last_used_at: null,
  last_used_ip: null,
  quota: 0,
  quota_used: 0,
  expires_at: null,
  current_concurrency: 0,
  rate_limit_5h: 0,
  rate_limit_1d: 0,
  rate_limit_7d: 0,
  usage_5h: 0,
  usage_1d: 0,
  usage_7d: 0,
  window_5h_start: null,
  window_1d_start: null,
  window_7d_start: null,
  reset_5h_at: null,
  reset_1d_at: null,
  reset_7d_at: null,
  ...overrides
})
const keys = (id: number, name: string) => ({ items: [makeKey(id, name)] })

const createModalStub = {
  props: ['show', 'user', 'groups'],
  emits: ['close', 'created'],
  template: `
    <div v-if="show" data-test="create-modal-stub">
      <button
        data-test="emit-created"
        @click="$emit('created', { id: 99, user_id: user.id, name: 'new-key', key: 'sk-brand-new-full-key-123456', status: 'active', group_id: null, quota: 0, quota_used: 0, expires_at: null, created_at: '2026-12-28T00:00:00Z' })"
      >create</button>
    </div>
  `
}

const confirmDialogStub = {
  props: ['show', 'title', 'message'],
  emits: ['confirm', 'cancel'],
  template: `
    <div v-if="show" data-test="confirm-delete-dialog">
      <span>{{ message }}</span>
      <button data-test="confirm-delete-btn" @click="$emit('confirm')">confirm</button>
      <button data-test="cancel-delete-btn" @click="$emit('cancel')">cancel</button>
    </div>
  `
}

async function open() {
  const wrapper = mount(UserApiKeysModal, {
    props: { show: false, user: user(1) },
    global: {
      stubs: {
        BaseDialog: { props: ['show'], template: '<div v-if="show"><slot /></div>' },
        GroupBadge: true,
        GroupOptionItem: true,
        Icon: true,
        UserApiKeyCreateModal: createModalStub,
        ConfirmDialog: confirmDialogStub,
        Teleport: true
      }
    }
  })
  await wrapper.setProps({ show: true })
  return wrapper
}

async function switchUser(wrapper: Awaited<ReturnType<typeof open>>) {
  await wrapper.setProps({ show: false })
  await wrapper.setProps({ show: true, user: user(2) })
}

describe('user API key loading', () => {
  it('does not display the previous user keys when the next load fails', async () => {
    getKeys.mockResolvedValueOnce(keys(1, 'first-user-key')).mockRejectedValueOnce(new Error('unavailable'))
    const wrapper = await open()
    await flushPromises()
    expect(wrapper.text()).toContain('first-user-key')
    await switchUser(wrapper)
    await flushPromises()
    expect(wrapper.text()).toContain('user2@example.com')
    expect(wrapper.text()).not.toContain('first-user-key')
  })

  it('does not replace current keys with a late previous response', async () => {
    const old = deferred()
    getKeys.mockReturnValueOnce(old.promise).mockResolvedValueOnce(keys(2, 'current-user-key'))
    const wrapper = await open()
    await switchUser(wrapper)
    await flushPromises()
    old.resolve(keys(1, 'old-user-key'))
    await flushPromises()
    expect(wrapper.text()).toContain('current-user-key')
    expect(wrapper.text()).not.toContain('old-user-key')
  })

  it('keeps the current request loading when an obsolete request fails', async () => {
    const old = deferred()
    const current = deferred()
    getKeys.mockReturnValueOnce(old.promise).mockReturnValueOnce(current.promise)
    const wrapper = await open()
    await switchUser(wrapper)
    old.reject(new Error('obsolete'))
    await flushPromises()
    expect(wrapper.find('.animate-spin').exists()).toBe(true)
    current.resolve(keys(2, 'current-user-key'))
    await flushPromises()
    expect(wrapper.text()).toContain('current-user-key')
    expect(wrapper.find('.animate-spin').exists()).toBe(false)
  })

  it('loads keys when the selected user changes while the dialog is open', async () => {
    getKeys.mockResolvedValueOnce(keys(1, 'first-user-key')).mockResolvedValueOnce(keys(2, 'second-user-key'))
    const wrapper = await open()
    await flushPromises()
    await wrapper.setProps({ user: user(2) })
    await flushPromises()
    expect(getKeys).toHaveBeenLastCalledWith(2)
    expect(wrapper.text()).toContain('second-user-key')
    expect(wrapper.text()).not.toContain('first-user-key')
  })
})

describe('user API key management actions', () => {
  it('masks existing keys and copies the full key on click', async () => {
    const fullKey = 'sk-abcdefgh1234567890wxyz'
    getKeys.mockResolvedValueOnce({ items: [makeKey(10, 'copy-target', { key: fullKey })] })
    const wrapper = await open()
    await flushPromises()

    expect(wrapper.text()).toContain('sk-abc...wxyz')
    expect(wrapper.text()).not.toContain(fullKey)
    await wrapper.get('[data-test="copy-api-key"]').trigger('click')
    await flushPromises()
    expect(copyToClipboard).toHaveBeenCalledWith(fullKey, 'keys.copied')
  })

  it('toggles key status between active and inactive', async () => {
    const initial = makeKey(11, 'toggle-key', { status: 'active' })
    const disabled = { ...initial, status: 'inactive' as const }
    getKeys.mockResolvedValueOnce({ items: [initial] })
    toggleApiKeyStatus.mockResolvedValueOnce({ api_key: disabled, auto_granted_group_access: false })

    const wrapper = await open()
    await flushPromises()
    await wrapper.get('[data-test="toggle-api-key-status"]').trigger('click')
    await flushPromises()

    expect(toggleApiKeyStatus).toHaveBeenCalledWith(11, 'inactive')
    expect(wrapper.get('[data-test="api-key-row-11"]').text()).toContain('keys.status.inactive')
    expect(showSuccess).toHaveBeenCalledWith('keys.keyDisabledSuccess')
  })

  it('shows newly created key banner, supports copy/toggle visibility, and clears it on confirmed delete', async () => {
    getKeys.mockResolvedValueOnce({ items: [] })
    deleteApiKey.mockResolvedValueOnce({ message: 'API key deleted successfully' })

    const wrapper = await open()
    await flushPromises()
    await wrapper.get('[data-test="open-create-api-key"]').trigger('click')
    await wrapper.get('[data-test="emit-created"]').trigger('click')
    await flushPromises()

    expect(wrapper.get('[data-test="created-key-value"]').text()).toBe('sk-brand-new-full-key-123456')
    await wrapper.get('[data-test="toggle-created-key-visibility"]').trigger('click')
    expect(wrapper.get('[data-test="created-key-value"]').text()).toBe('sk-bra...3456')
    await wrapper.get('[data-test="copy-created-key"]').trigger('click')
    await flushPromises()
    expect(copyToClipboard).toHaveBeenCalledWith('sk-brand-new-full-key-123456', 'keys.copied')

    // Delete with confirmation removes row and clears banner
    await wrapper.get('[data-test="api-key-row-99"] [data-test="delete-api-key"]').trigger('click')
    expect(wrapper.find('[data-test="confirm-delete-dialog"]').exists()).toBe(true)
    await wrapper.get('[data-test="confirm-delete-btn"]').trigger('click')
    await flushPromises()

    expect(deleteApiKey).toHaveBeenCalledWith(99)
    expect(wrapper.find('[data-test="api-key-row-99"]').exists()).toBe(false)
    expect(wrapper.find('[data-test="created-key-banner"]').exists()).toBe(false)
    expect(showSuccess).toHaveBeenCalledWith('keys.keyDeletedSuccess')
  })
})
