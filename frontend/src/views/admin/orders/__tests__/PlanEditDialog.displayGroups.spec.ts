import { beforeEach, describe, expect, it, vi } from 'vitest'
import { defineComponent } from 'vue'
import { flushPromises, mount } from '@vue/test-utils'
import PlanEditDialog from '../PlanEditDialog.vue'
import { adminPaymentAPI } from '@/api/admin/payment'
import type { AdminGroup } from '@/types'
import type { PlanDisplayGroup, SubscriptionPlan } from '@/types/payment'
import type { SubscriptionTemplate } from '@/api/admin/subscriptionTemplates'

vi.mock('vue-i18n', async () => {
  const actual = await vi.importActual<typeof import('vue-i18n')>('vue-i18n')
  return {
    ...actual,
    useI18n: () => ({ t: (k: string, params?: Record<string, unknown>) => (params ? `${k}:${JSON.stringify(params)}` : k) }),
  }
})

vi.mock('@/stores/app', () => ({
  useAppStore: () => ({ showError: vi.fn(), showSuccess: vi.fn() }),
}))

vi.mock('@/api/admin/payment', () => {
  const api = {
    createPlan: vi.fn().mockResolvedValue({ data: { id: 100 } }),
    updatePlan: vi.fn().mockResolvedValue({ data: { id: 42 } }),
    getPlanDisplayGroups: vi.fn().mockResolvedValue({ data: [] }),
    createPlanDisplayGroup: vi.fn(),
  }
  return { default: api, adminPaymentAPI: api }
})

const BaseDialogStub = defineComponent({
  name: 'BaseDialog',
  props: { show: Boolean },
  template: '<div v-if="show"><slot /><slot name="footer" /></div>',
})

const SelectStub = defineComponent({
  name: 'SelectStub',
  props: { modelValue: [String, Number, null], options: { type: Array, default: () => [] } },
  emits: ['update:modelValue', 'change'],
  template: `
    <select :value="modelValue ?? ''" @change="$emit('update:modelValue', $event.target.value === '' ? null : Number($event.target.value)); $emit('change')">
      <option v-for="o in options" :key="String(o.value)" :value="o.value ?? ''">{{ o.label }}</option>
    </select>
  `,
})

const GroupSelectorStub = defineComponent({
  name: 'GroupSelector',
  props: { modelValue: { type: Array, default: () => [] } },
  emits: ['update:modelValue'],
  template: '<div data-testid="plan-group-selector-stub"><button type="button" data-testid="select-billing-group" @click="$emit(\'update:modelValue\', [10])">pick</button></div>',
})

const billingGroup = {
  id: 10,
  name: 'Claude Sub',
  platform: 'anthropic',
  rate_multiplier: 1,
  status: 'active',
  subscription_type: 'subscription',
  daily_limit_usd: null,
  weekly_limit_usd: null,
  monthly_limit_usd: null,
} as unknown as AdminGroup

const templateFixture: SubscriptionTemplate = {
  id: 7,
  name: 'Claude Template',
  description: 'Template desc',
  group_id: 10,
  group_ids: [10],
  groups: [billingGroup],
  daily_limit_usd: 20,
  weekly_limit_usd: 100,
  monthly_limit_usd: 300,
  hourly_limit_usd: null,
  hourly_window_hours: 5,
  default_validity_days: 30,
  status: 'active',
  sort_order: 0,
  created_at: '',
  updated_at: '',
  group: billingGroup,
}

const initialDisplayGroups: PlanDisplayGroup[] = [
  { id: 1, name: 'Hot', sort_order: 0 },
  { id: 2, name: 'Claude', sort_order: 1 },
]

const dialogStubs = {
  BaseDialog: BaseDialogStub,
  Select: SelectStub,
  GroupSelector: GroupSelectorStub,
  SubscriptionGroupsBadges: true,
  Icon: true,
}

describe('PlanEditDialog display groups multi-select', () => {
  beforeEach(() => {
    vi.clearAllMocks()
  })

  it('supports multi-selecting, removing, quick-creating, and keeping display groups when switching templates', async () => {
    vi.mocked(adminPaymentAPI.createPlanDisplayGroup).mockResolvedValueOnce({
      data: { id: 3, name: 'Monthly', sort_order: 2 },
    } as never)

    const wrapper = mount(PlanEditDialog, {
      props: {
        show: true,
        plan: null,
        groups: [billingGroup],
        templates: [templateFixture],
        displayGroups: initialDisplayGroups,
      },
      global: { stubs: dialogStubs },
    })

    // Select both existing display groups
    const options = wrapper.findAll('[data-testid="display-group-option"]')
    expect(options).toHaveLength(2)
    await options[0].trigger('click')
    await options[1].trigger('click')
    expect(wrapper.findAll('[data-testid="selected-display-group-chip"]')).toHaveLength(2)

    // Remove first chip ("Hot")
    await wrapper.findAll('[data-testid="remove-display-group-btn"]')[0].trigger('click')
    expect(wrapper.findAll('[data-testid="selected-display-group-chip"]')).toHaveLength(1)
    expect(wrapper.get('[data-testid="selected-display-group-chip"]').text()).toContain('Claude')

    // Exact case-insensitive match on Enter selects existing "Hot" without API creation call
    const searchInput = wrapper.get('[data-testid="display-group-search-input"]')
    await searchInput.setValue('hot')
    expect(wrapper.find('[data-testid="quick-create-display-group-btn"]').exists()).toBe(false)
    await searchInput.trigger('keydown.enter')
    expect(adminPaymentAPI.createPlanDisplayGroup).not.toHaveBeenCalled()
    expect(wrapper.findAll('[data-testid="selected-display-group-chip"]')).toHaveLength(2)

    // Typing a new name shows quick-create button and adds it on click
    await searchInput.setValue('Monthly')
    await wrapper.get('[data-testid="quick-create-display-group-btn"]').trigger('click')
    await flushPromises()
    expect(adminPaymentAPI.createPlanDisplayGroup).toHaveBeenCalledWith({
      name: 'Monthly',
      get_or_create: true,
    })
    expect(wrapper.findAll('[data-testid="selected-display-group-chip"]')).toHaveLength(3)
    expect(wrapper.emitted('displayGroupCreated')?.[0]?.[0]).toEqual({ id: 3, name: 'Monthly', sort_order: 2 })

    // Selecting a subscription template preserves all selected display groups
    await wrapper.get('[data-testid="plan-template-select"]').setValue('7')
    expect(wrapper.find('[data-testid="plan-display-groups-field"]').exists()).toBe(true)
    expect(wrapper.findAll('[data-testid="selected-display-group-chip"]')).toHaveLength(3)

    // Submit includes display_group_ids alongside template_id
    await wrapper.findAll('input[type="number"]')[0].setValue('39')
    await wrapper.get('#plan-form').trigger('submit')
    await flushPromises()

    expect(adminPaymentAPI.createPlan).toHaveBeenCalledWith(
      expect.objectContaining({
        template_id: 7,
        display_group_ids: [2, 1, 3],
      }),
    )
  })

  it('hydrates existing display groups in edit mode and submits empty array when all chips are removed', async () => {
    const existingPlan: SubscriptionPlan = {
      id: 42,
      group_id: 10,
      group_ids: [10],
      display_group_ids: [1, 2],
      display_groups: initialDisplayGroups,
      name: 'Existing Plan',
      description: 'Desc',
      price: 29,
      validity_days: 30,
      validity_unit: 'days',
      features: [],
      for_sale: true,
      sort_order: 0,
    }

    const wrapper = mount(PlanEditDialog, {
      props: {
        show: true,
        plan: existingPlan,
        groups: [billingGroup],
        displayGroups: initialDisplayGroups,
      },
      global: { stubs: dialogStubs },
    })

    expect(wrapper.findAll('[data-testid="selected-display-group-chip"]')).toHaveLength(2)

    // Remove both chips
    await wrapper.findAll('[data-testid="remove-display-group-btn"]')[0].trigger('click')
    await wrapper.findAll('[data-testid="remove-display-group-btn"]')[0].trigger('click')
    expect(wrapper.findAll('[data-testid="selected-display-group-chip"]')).toHaveLength(0)

    await wrapper.get('#plan-form').trigger('submit')
    await flushPromises()

    expect(adminPaymentAPI.updatePlan).toHaveBeenCalledWith(
      42,
      expect.objectContaining({
        display_group_ids: [],
      }),
    )
  })
})
