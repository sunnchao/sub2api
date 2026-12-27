import { beforeEach, describe, expect, it, vi } from 'vitest'
import { defineComponent } from 'vue'
import { flushPromises, mount } from '@vue/test-utils'
import SubscriptionLimitsEditDialog from '../SubscriptionLimitsEditDialog.vue'
import type { Group, UserSubscription } from '@/types'

const { updateGroupsMock, updateLimitsMock, showSuccessMock, showErrorMock } = vi.hoisted(() => ({
  updateGroupsMock: vi.fn(),
  updateLimitsMock: vi.fn(),
  showSuccessMock: vi.fn(),
  showErrorMock: vi.fn(),
}))

vi.mock('vue-i18n', async () => {
  const actual = await vi.importActual<typeof import('vue-i18n')>('vue-i18n')
  return { ...actual, useI18n: () => ({ t: (k: string) => k }) }
})

vi.mock('@/stores/app', () => ({
  useAppStore: () => ({ showSuccess: showSuccessMock, showError: showErrorMock }),
}))

vi.mock('@/api/admin', () => {
  const api = {
    subscriptions: {
      updateGroups: updateGroupsMock,
      updateLimits: updateLimitsMock,
    },
  }
  return { default: api, adminAPI: api }
})

const GroupSelectorStub = defineComponent({
  name: 'GroupSelector',
  props: { modelValue: { type: Array, default: () => [] }, groups: { type: Array, default: () => [] } },
  emits: ['update:modelValue'],
  template: '<div data-testid="group-selector-stub" />',
})

const BaseDialogStub = defineComponent({
  name: 'BaseDialog',
  props: { show: Boolean },
  template: '<div v-if="show"><slot /><slot name="footer" /></div>',
})

const groups: Group[] = [
  { id: 10, name: 'Claude Sub', description: null, platform: 'anthropic', rate_multiplier: 1, is_exclusive: false, status: 'active', subscription_type: 'subscription', daily_limit_usd: null, weekly_limit_usd: null, monthly_limit_usd: null, created_at: '', updated_at: '' },
  { id: 20, name: 'OpenAI Std', description: null, platform: 'openai', rate_multiplier: 1.2, is_exclusive: false, status: 'active', subscription_type: 'standard', daily_limit_usd: null, weekly_limit_usd: null, monthly_limit_usd: null, created_at: '', updated_at: '' },
]

const subscription: UserSubscription = {
  id: 88,
  user_id: 7,
  group_id: 10,
  group_ids: [10],
  groups: [groups[0]],
  status: 'active',
  starts_at: '2026-01-01T00:00:00Z',
  expires_at: '2026-02-01T00:00:00Z',
  daily_usage_usd: 0,
  weekly_usage_usd: 0,
  monthly_usage_usd: 0,
  hourly_usage_usd: 0,
  daily_window_start: null,
  weekly_window_start: null,
  monthly_window_start: null,
  hourly_window_start: null,
  has_custom_limits: true,
  daily_limit_usd: 15,
  hourly_window_hours: 5,
  created_at: '',
  updated_at: '',
}

describe('SubscriptionLimitsEditDialog multi-group editing', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    updateGroupsMock.mockResolvedValue({ ...subscription, group_ids: [10, 20] })
    updateLimitsMock.mockResolvedValue({ ...subscription, group_ids: [10, 20] })
  })

  it('calls updateGroups before updateLimits when bound groups change', async () => {
    const wrapper = mount(SubscriptionLimitsEditDialog, {
      props: { show: true, subscription, groups },
      global: {
        stubs: {
          BaseDialog: BaseDialogStub,
          GroupSelector: GroupSelectorStub,
          SubscriptionGroupsBadges: true,
          SubscriptionQuotaFields: true,
        },
      },
    })

    wrapper.getComponent(GroupSelectorStub).vm.$emit('update:modelValue', [10, 20])
    await wrapper.get('#edit-subscription-limits-form').trigger('submit')
    await flushPromises()

    expect(updateGroupsMock).toHaveBeenCalledWith(88, { group_ids: [10, 20] })
    expect(updateLimitsMock).toHaveBeenCalledTimes(1)
    expect(updateGroupsMock.mock.invocationCallOrder[0]).toBeLessThan(updateLimitsMock.mock.invocationCallOrder[0])
  })

  it('skips updateGroups when bound group set is unchanged', async () => {
    const wrapper = mount(SubscriptionLimitsEditDialog, {
      props: { show: true, subscription, groups },
      global: {
        stubs: {
          BaseDialog: BaseDialogStub,
          GroupSelector: GroupSelectorStub,
          SubscriptionGroupsBadges: true,
          SubscriptionQuotaFields: true,
        },
      },
    })

    await wrapper.get('#edit-subscription-limits-form').trigger('submit')
    await flushPromises()

    expect(updateGroupsMock).not.toHaveBeenCalled()
    expect(updateLimitsMock).toHaveBeenCalledTimes(1)
  })
})
