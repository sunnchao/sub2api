import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import UserApiKeyCreateModal from '../UserApiKeyCreateModal.vue'
import type { AdminGroup, AdminUser } from '@/types'

const { createUserApiKey, getUserById, listSubscriptions, showError, showSuccess } = vi.hoisted(() => ({
  createUserApiKey: vi.fn(),
  getUserById: vi.fn(),
  listSubscriptions: vi.fn(),
  showError: vi.fn(),
  showSuccess: vi.fn()
}))

vi.mock('@/api/admin', () => ({
  adminAPI: {
    users: {
      createUserApiKey,
      getById: getUserById
    },
    subscriptions: {
      list: listSubscriptions
    }
  }
}))
vi.mock('@/stores/app', () => ({
  useAppStore: () => ({
    showError,
    showSuccess,
    cachedPublicSettings: null
  })
}))
vi.mock('vue-i18n', () => ({
  useI18n: () => ({
    t: (key: string) => key
  })
}))
vi.mock('vue-draggable-plus', () => ({
  VueDraggable: { template: '<div><slot /></div>' }
}))

enableAutoUnmount(afterEach)

const makeGroup = (overrides: Partial<AdminGroup>): AdminGroup => ({
  id: 1,
  name: 'Group',
  description: '',
  platform: 'openai',
  rate_multiplier: 1,
  is_exclusive: false,
  show_in_model_plaza: true,
  status: 'active',
  subscription_type: 'standard',
  daily_limit_usd: null,
  weekly_limit_usd: null,
  monthly_limit_usd: null,
  hourly_limit_usd: null,
  hourly_window_hours: 5,
  long_context_pricing_enabled: false,
  image_price_1k: null,
  image_price_2k: null,
  image_price_4k: null,
  image_price_8k: null,
  video_price_480p: null,
  video_price_720p: null,
  video_price_1080p: null,
  web_search_price_per_call: null,
  search_price_per_1k: null,
  audio_tts_price_per_million_chars: null,
  audio_stt_price_per_hour: null,
  audio_realtime_price_per_min: null,
  allow_image_generation: false,
  allow_batch_image_generation: false,
  image_count_billing: false,
  batch_image_discount_multiplier: 1,
  batch_image_hold_multiplier: 1,
  image_rate_independent: false,
  image_rate_multiplier: 1,
  video_rate_independent: false,
  video_rate_multiplier: 1,
  peak_rate_enabled: false,
  peak_start: '',
  peak_end: '',
  peak_rate_multiplier: 1,
  claude_code_only: false,
  allow_messages_dispatch: false,
  allow_live: false,
  fallback_group_id: null,
  fallback_group_id_on_invalid_request: null,
  require_oauth_only: false,
  require_privacy_set: false,
  max_reasoning_effort: '',
  max_reasoning_effort_over_limit: '',
  reasoning_effort_mappings: [],
  rpm_limit: 0,
  force_openai_fast: false,
  force_openai_ultrafast: false,
  free_openai_fast: false,
  model_pricing: [],
  profit_control_enabled: false,
  profit_min_margin: 0,
  profit_safety_buffer: 0,
  model_routing: null,
  model_routing_enabled: false,
  mcp_xml_inject: false,
  sort_order: 0,
  created_at: '2026-01-01T00:00:00Z',
  updated_at: '2026-01-01T00:00:00Z',
  ...overrides
})

const makeUser = (overrides: Partial<AdminUser> = {}): AdminUser => ({
  id: 7,
  email: 'u@example.com',
  username: 'u',
  role: 'user',
  balance: 100,
  concurrency: 5,
  status: 'active',
  allowed_groups: [],
  restrict_public_groups: false,
  balance_notify_enabled: false,
  balance_notify_threshold: null,
  balance_notify_extra_emails: [],
  created_at: '2026-01-01T00:00:00Z',
  updated_at: '2026-01-01T00:00:00Z',
  notes: '',
  last_used_at: null,
  ...overrides
})

const groupsFixture: AdminGroup[] = [
  makeGroup({ id: 1, name: 'Public-Allowed', is_exclusive: false, subscription_type: 'standard' }),
  makeGroup({ id: 2, name: 'Public-Denied', is_exclusive: false, subscription_type: 'standard' }),
  makeGroup({ id: 10, name: 'Exclusive-Denied', is_exclusive: true, subscription_type: 'standard' }),
  makeGroup({ id: 20, name: 'Sub-Active', subscription_type: 'subscription' }),
  makeGroup({ id: 30, name: 'Sub-Missing', subscription_type: 'subscription' })
]

const mountModal = (user: AdminUser) =>
  mount(UserApiKeyCreateModal, {
    props: {
      show: true,
      user,
      groups: groupsFixture
    },
    global: {
      stubs: {
        BaseDialog: {
          props: ['show'],
          template: '<div v-if="show"><slot /><slot name="footer" /></div>'
        },
        Select: true,
        Icon: true,
        GroupBadge: true,
        GroupOptionItem: {
          props: ['name'],
          template: '<span>{{ name }}</span>'
        },
        PlatformIcon: true
      }
    }
  })

beforeEach(() => {
  createUserApiKey.mockReset().mockResolvedValue({ id: 50, name: 'created', key: 'sk-created-1234567890' })
  getUserById.mockReset()
  listSubscriptions.mockReset()
  showError.mockReset()
  showSuccess.mockReset()
})

describe('UserApiKeyCreateModal', () => {
  it('strictly disables unauthorized standard, restricted public, and unsubscribed groups while allowing active multi-group subscriptions', async () => {
    const user = makeUser({ restrict_public_groups: true, allowed_groups: [1] })
    getUserById.mockResolvedValue(user)
    listSubscriptions.mockResolvedValue({
      items: [
        {
          id: 1,
          user_id: 7,
          group_id: 20,
          group_ids: [20],
          status: 'active',
          expires_at: new Date(Date.now() + 86400_000).toISOString()
        }
      ],
      total: 1,
      page: 1,
      page_size: 100,
      pages: 1
    })

    const wrapper = mountModal(user)
    await flushPromises()

    const opt = (id: number) => wrapper.get(`[data-test="admin-form-group-option"][data-group-id="${id}"]`)
    expect(opt(1).attributes('disabled')).toBeUndefined()
    expect(opt(20).attributes('disabled')).toBeUndefined()
    expect(opt(2).attributes('disabled')).toBeDefined()
    expect(opt(2).text()).toContain('admin.users.groupDisabledUnauthorized')
    expect(opt(10).attributes('disabled')).toBeDefined()
    expect(opt(10).text()).toContain('admin.users.groupDisabledUnauthorized')
    expect(opt(30).attributes('disabled')).toBeDefined()
    expect(opt(30).text()).toContain('admin.users.groupDisabledNoSubscription')
  })

  it('shows disabled user hint and submits ordered groups with advanced settings and idempotency key', async () => {
    const user = makeUser({ status: 'disabled', allowed_groups: [] })
    getUserById.mockResolvedValue(user)
    listSubscriptions.mockResolvedValue({ items: [], total: 0, page: 1, page_size: 100, pages: 1 })

    const wrapper = mountModal(user)
    await flushPromises()

    expect(wrapper.find('[data-test="disabled-user-hint"]').exists()).toBe(true)
    await wrapper.get('[data-test="admin-key-name-input"]').setValue('delivery-key')
    await wrapper.get('[data-test="admin-form-group-option"][data-group-id="2"]').trigger('click')
    await wrapper.get('[data-test="admin-form-group-option"][data-group-id="1"]').trigger('click')

    // Open advanced settings
    await wrapper.get('[data-test="toggle-advanced-settings"]').trigger('click')
    await wrapper.get('[data-test="toggle-custom-key"]').trigger('click')
    await wrapper.get('[data-test="admin-custom-key-input"]').setValue('a'.repeat(129))
    await flushPromises()
    expect(wrapper.get('[data-test="custom-key-error"]').text()).toBe('admin.users.customKeyTooLong')

    const validCustomKey = 'sk-valid-custom-key-123456'
    await wrapper.get('[data-test="admin-custom-key-input"]').setValue(validCustomKey)
    await wrapper.get('[data-test="admin-quota-input"]').setValue('42')
    await wrapper.get('[data-test="toggle-rate-limit"]').trigger('click')
    await wrapper.get('[data-test="admin-rate-5h-input"]').setValue('5')
    await wrapper.get('[data-test="toggle-expiration"]').trigger('click')
    const futureLocal = new Date(Date.now() + 72 * 3600_000)
    const pad = (n: number) => n.toString().padStart(2, '0')
    const futureStr = `${futureLocal.getFullYear()}-${pad(futureLocal.getMonth() + 1)}-${pad(futureLocal.getDate())}T${pad(futureLocal.getHours())}:${pad(futureLocal.getMinutes())}`
    await wrapper.get('[data-test="admin-expiration-date-input"]').setValue(futureStr)
    await wrapper.get('[data-test="toggle-ip-restriction"]').trigger('click')
    await wrapper.get('[data-test="admin-ip-whitelist-input"]').setValue('192.168.1.1\n10.0.0.0/8')

    await wrapper.get('#admin-user-key-form').trigger('submit.prevent')
    await flushPromises()

    expect(createUserApiKey).toHaveBeenCalledTimes(1)
    const [targetUserId, payload, idempotencyKey] = createUserApiKey.mock.calls[0]
    expect(targetUserId).toBe(7)
    expect(idempotencyKey).toMatch(/^admin-user-apikey-/)
    expect(payload).toMatchObject({
      name: 'delivery-key',
      group_id: 2,
      group_ids: [2, 1],
      custom_key: validCustomKey,
      quota: 42,
      rate_limit_5h: 5,
      ip_whitelist: ['192.168.1.1', '10.0.0.0/8']
    })
    expect(payload.expires_at).toBeTruthy()
    expect(wrapper.emitted('created')).toHaveLength(1)
    expect(wrapper.emitted('close')).toHaveLength(1)
  })
})
