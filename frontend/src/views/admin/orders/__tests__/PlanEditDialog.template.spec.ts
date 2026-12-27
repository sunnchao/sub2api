import { beforeEach, describe, expect, it, vi } from 'vitest'
import { defineComponent } from 'vue'
import { flushPromises, mount } from '@vue/test-utils'
import PlanEditDialog from '../PlanEditDialog.vue'
import { adminPaymentAPI } from '@/api/admin/payment'
import type { AdminGroup } from '@/types'
import type { SubscriptionPlan } from '@/types/payment'
import type { SubscriptionTemplate } from '@/api/admin/subscriptionTemplates'

vi.mock('vue-i18n', async () => {
  const actual = await vi.importActual<typeof import('vue-i18n')>('vue-i18n')
  return {
    ...actual,
    useI18n: () => ({ t: (k: string) => k })
  }
})

vi.mock('@/stores/app', () => ({
  useAppStore: () => ({ showError: vi.fn(), showSuccess: vi.fn() })
}))

vi.mock('@/api/admin/payment', () => {
  const api = {
    createPlan: vi.fn().mockResolvedValue({ data: { id: 1 } }),
    updatePlan: vi.fn().mockResolvedValue({ data: { id: 1 } })
  }
  return { default: api, adminPaymentAPI: api }
})

const BaseDialogStub = defineComponent({
  name: 'BaseDialog',
  props: { show: Boolean },
  template: '<div v-if="show"><slot /><slot name="footer" /></div>'
})

const SelectStub = defineComponent({
  name: 'SelectStub',
  props: { modelValue: [String, Number, null], options: { type: Array, default: () => [] }, disabled: Boolean },
  emits: ['update:modelValue', 'change'],
  template: `
    <select
      :value="modelValue ?? ''"
      :disabled="disabled"
      @change="$emit('update:modelValue', $event.target.value === '' ? null : Number($event.target.value)); $emit('change')"
    >
      <option v-for="o in options" :key="String(o.value)" :value="o.value ?? ''">{{ o.label }}</option>
    </select>
  `
})

const stdGroup = {
  id: 10,
  name: 'Standard Claude',
  platform: 'anthropic',
  rate_multiplier: 1,
  status: 'active',
  subscription_type: 'standard',
  daily_limit_usd: null,
  weekly_limit_usd: null,
  monthly_limit_usd: null
} as unknown as AdminGroup

const otherGroup = {
  id: 11,
  name: 'Standard OpenAI',
  platform: 'openai',
  rate_multiplier: 1.5,
  status: 'active',
  subscription_type: 'standard',
  daily_limit_usd: null,
  weekly_limit_usd: null,
  monthly_limit_usd: null
} as unknown as AdminGroup

const templateFixture: SubscriptionTemplate = {
  id: 7,
  name: 'Claude Pro Template',
  description: '',
  group_id: 10,
  daily_limit_usd: 30,
  weekly_limit_usd: 150,
  monthly_limit_usd: 400,
  hourly_limit_usd: 8,
  hourly_window_hours: 4,
  default_validity_days: 30,
  status: 'active',
  sort_order: 0,
  created_at: '',
  updated_at: '',
  group: stdGroup
}

const templateWithDescFixture: SubscriptionTemplate = {
  ...templateFixture,
  id: 8,
  name: 'Claude Pro',
  description: 'High quota plan',
}

const templateWithoutDescFixture: SubscriptionTemplate = {
  ...templateFixture,
  id: 9,
  name: 'Claude Lite',
  description: '',
  group_id: 11,
  group: otherGroup,
}

const templateOtherWithDescFixture: SubscriptionTemplate = {
  ...templateFixture,
  id: 12,
  name: 'OpenAI Team',
  description: 'Team shared quota',
  group_id: 11,
  group: otherGroup,
}

const existingPlanFixture: SubscriptionPlan = {
  id: 42,
  group_id: 10,
  template_id: 8,
  name: 'Existing Saved Plan',
  description: 'Existing Saved Description',
  price: 99,
  original_price: 120,
  currency: 'USD',
  validity_days: 30,
  validity_unit: 'days',
  features: ['Feature A'],
  for_sale: true,
  sort_order: 1,
}

const dialogStubs = {
  BaseDialog: BaseDialogStub,
  Select: SelectStub,
  GroupBadge: true,
  GroupSelector: true,
  SubscriptionGroupsBadges: {
    props: ['items'],
    template: '<div data-testid="inherited-groups"><span v-for="i in items" :key="i.id">{{ i.name }}</span></div>'
  },
  Icon: true
}

describe('PlanEditDialog subscription template binding', () => {
  beforeEach(() => {
    vi.clearAllMocks()
  })

  it('auto-binds standard group from selected template, previews template limits, and sends template_id', async () => {
    const wrapper = mount(PlanEditDialog, {
      props: {
        show: true,
        plan: null,
        groups: [stdGroup],
        templates: [templateFixture]
      },
      global: {
        stubs: dialogStubs
      }
    })

    // Select template #7 -> auto-sets group_id = 10 & previews template limits
    await wrapper.get('[data-testid="plan-template-select"]').setValue('7')
    expect(wrapper.text()).toContain('$30')
    expect(wrapper.text()).toContain('$150')
    expect(wrapper.text()).toContain('$400')

    // Fill required fields & save
    const textInputs = wrapper.findAll('input[type="text"]')
    await textInputs[0].setValue('Pro Monthly')
    await wrapper.find('textarea').setValue('Pro plan desc')
    const numberInputs = wrapper.findAll('input[type="number"]')
    await numberInputs[0].setValue('29.9')

    await wrapper.get('#plan-form').trigger('submit')
    await flushPromises()

    expect(adminPaymentAPI.createPlan).toHaveBeenCalledWith(
      expect.objectContaining({
        name: 'Pro Monthly',
        group_id: 10,
        template_id: 7,
        price: 29.9
      })
    )
  })

  it('auto-fills name and description from selected template in create mode and submits them', async () => {
    const wrapper = mount(PlanEditDialog, {
      props: {
        show: true,
        plan: null,
        groups: [stdGroup],
        templates: [templateWithDescFixture]
      },
      global: {
        stubs: dialogStubs
      }
    })

    await wrapper.get('[data-testid="plan-template-select"]').setValue('8')

    expect((wrapper.get('[data-testid="plan-name-input"]').element as HTMLInputElement).value).toBe('Claude Pro')
    expect((wrapper.get('[data-testid="plan-description-input"]').element as HTMLTextAreaElement).value).toBe('High quota plan')

    const numberInputs = wrapper.findAll('input[type="number"]')
    await numberInputs[0].setValue('49.9')
    await wrapper.get('#plan-form').trigger('submit')
    await flushPromises()

    expect(adminPaymentAPI.createPlan).toHaveBeenCalledWith(
      expect.objectContaining({
        name: 'Claude Pro',
        description: 'High quota plan',
        group_id: 10,
        template_id: 8,
        price: 49.9
      })
    )
  })

  it('syncs name and clears description when switching from a described template to one without description', async () => {
    const wrapper = mount(PlanEditDialog, {
      props: {
        show: true,
        plan: null,
        groups: [stdGroup, otherGroup],
        templates: [templateWithDescFixture, templateWithoutDescFixture]
      },
      global: {
        stubs: dialogStubs
      }
    })

    const templateSelect = wrapper.get('[data-testid="plan-template-select"]')
    const nameInput = wrapper.get('[data-testid="plan-name-input"]')
    const descInput = wrapper.get('[data-testid="plan-description-input"]')

    // Template A (with description)
    await templateSelect.setValue('8')
    expect((nameInput.element as HTMLInputElement).value).toBe('Claude Pro')
    expect((descInput.element as HTMLTextAreaElement).value).toBe('High quota plan')

    // Switch to Template B (empty description) -> description must be cleared, not stale
    await templateSelect.setValue('9')
    expect((nameInput.element as HTMLInputElement).value).toBe('Claude Lite')
    expect((descInput.element as HTMLTextAreaElement).value).toBe('')

    // Switch back to Template A -> both fields re-populate
    await templateSelect.setValue('8')
    expect((nameInput.element as HTMLInputElement).value).toBe('Claude Pro')
    expect((descInput.element as HTMLTextAreaElement).value).toBe('High quota plan')
  })

  it('preserves manually edited fields on template switch/clear and resets snapshot on dialog reopen', async () => {
    const wrapper = mount(PlanEditDialog, {
      props: {
        show: true,
        plan: null,
        groups: [stdGroup, otherGroup],
        templates: [templateWithDescFixture, templateOtherWithDescFixture]
      },
      global: {
        stubs: dialogStubs
      }
    })

    const templateSelect = wrapper.get('[data-testid="plan-template-select"]')
    const nameInput = wrapper.get('[data-testid="plan-name-input"]')
    const descInput = wrapper.get('[data-testid="plan-description-input"]')

    // Select Template A, customize name only -> switching to Template B preserves name, updates description
    await templateSelect.setValue('8')
    await nameInput.setValue('Custom Plan Name')
    await templateSelect.setValue('12')
    expect((nameInput.element as HTMLInputElement).value).toBe('Custom Plan Name')
    expect((descInput.element as HTMLTextAreaElement).value).toBe('Team shared quota')

    // Clearing template clears unedited auto-filled description, keeps custom name
    await templateSelect.setValue('')
    expect((nameInput.element as HTMLInputElement).value).toBe('Custom Plan Name')
    expect((descInput.element as HTMLTextAreaElement).value).toBe('')

    // Customize description as well -> switching templates preserves both custom fields
    await templateSelect.setValue('8')
    expect((nameInput.element as HTMLInputElement).value).toBe('Custom Plan Name')
    expect((descInput.element as HTMLTextAreaElement).value).toBe('High quota plan')
    await descInput.setValue('Custom Plan Desc')
    await templateSelect.setValue('12')
    expect((nameInput.element as HTMLInputElement).value).toBe('Custom Plan Name')
    expect((descInput.element as HTMLTextAreaElement).value).toBe('Custom Plan Desc')

    // Clearing template preserves both manually customized fields
    await templateSelect.setValue('')
    expect((nameInput.element as HTMLInputElement).value).toBe('Custom Plan Name')
    expect((descInput.element as HTMLTextAreaElement).value).toBe('Custom Plan Desc')

    // Reopening create dialog resets form and snapshot cleanly
    await wrapper.setProps({ show: false })
    await wrapper.setProps({ show: true })
    expect((wrapper.get('[data-testid="plan-name-input"]').element as HTMLInputElement).value).toBe('')
    expect((wrapper.get('[data-testid="plan-description-input"]').element as HTMLTextAreaElement).value).toBe('')

    await wrapper.get('[data-testid="plan-template-select"]').setValue('8')
    expect((wrapper.get('[data-testid="plan-name-input"]').element as HTMLInputElement).value).toBe('Claude Pro')
    expect((wrapper.get('[data-testid="plan-description-input"]').element as HTMLTextAreaElement).value).toBe('High quota plan')
  })

  it('does not overwrite saved name and description when opening or switching templates in edit mode', async () => {
    // Case 1: direct mount with show=true and existing plan
    const directWrapper = mount(PlanEditDialog, {
      props: {
        show: true,
        plan: existingPlanFixture,
        groups: [stdGroup, otherGroup],
        templates: [templateWithDescFixture, templateOtherWithDescFixture]
      },
      global: {
        stubs: dialogStubs
      }
    })

    expect((directWrapper.get('[data-testid="plan-name-input"]').element as HTMLInputElement).value).toBe('Existing Saved Plan')
    expect((directWrapper.get('[data-testid="plan-description-input"]').element as HTMLTextAreaElement).value).toBe('Existing Saved Description')

    // Case 2: show false -> true transition in edit mode
    const toggleWrapper = mount(PlanEditDialog, {
      props: {
        show: false,
        plan: existingPlanFixture,
        groups: [stdGroup, otherGroup],
        templates: [templateWithDescFixture, templateOtherWithDescFixture]
      },
      global: {
        stubs: dialogStubs
      }
    })

    await toggleWrapper.setProps({ show: true })
    expect((toggleWrapper.get('[data-testid="plan-name-input"]').element as HTMLInputElement).value).toBe('Existing Saved Plan')
    expect((toggleWrapper.get('[data-testid="plan-description-input"]').element as HTMLTextAreaElement).value).toBe('Existing Saved Description')

    // Switching template in edit mode updates group_id but preserves saved name & description
    await toggleWrapper.get('[data-testid="plan-template-select"]').setValue('12')
    expect((toggleWrapper.get('[data-testid="plan-name-input"]').element as HTMLInputElement).value).toBe('Existing Saved Plan')
    expect((toggleWrapper.get('[data-testid="plan-description-input"]').element as HTMLTextAreaElement).value).toBe('Existing Saved Description')

    await toggleWrapper.get('#plan-form').trigger('submit')
    await flushPromises()

    expect(adminPaymentAPI.updatePlan).toHaveBeenCalledWith(
      42,
      expect.objectContaining({
        name: 'Existing Saved Plan',
        description: 'Existing Saved Description',
        group_id: 11,
        template_id: 12,
      })
    )
  })

  it('renders inherited multi-groups and auto-fills name and description together when selecting a multi-group template', async () => {
    const multiGroupTemplateFixture: SubscriptionTemplate = {
      ...templateFixture,
      id: 15,
      name: 'Multi Bundle',
      description: 'Claude + OpenAI bundle',
      group_id: 10,
      group_ids: [10, 11],
      groups: [stdGroup, otherGroup],
      group: stdGroup,
    }

    const wrapper = mount(PlanEditDialog, {
      props: {
        show: true,
        plan: null,
        groups: [stdGroup, otherGroup],
        templates: [multiGroupTemplateFixture]
      },
      global: {
        stubs: dialogStubs
      }
    })

    const templateSelect = wrapper.get('[data-testid="plan-template-select"]')
    const nameInput = wrapper.get('[data-testid="plan-name-input"]')
    const descInput = wrapper.get('[data-testid="plan-description-input"]')

    // Initially no template selected -> direct GroupSelector is shown, template readonly hint absent
    expect(wrapper.find('[data-testid="plan-group-selector"]').exists()).toBe(true)
    expect(wrapper.text()).not.toContain('payment.admin.templateGroupsReadonlyHint')

    // Select multi-group template -> shows readonly inherited groups (hides direct selector) and auto-fills name + description
    await templateSelect.setValue('15')
    expect(wrapper.find('[data-testid="plan-group-selector"]').exists()).toBe(false)
    expect(wrapper.text()).toContain('payment.admin.templateGroupsReadonlyHint')
    const inheritedGroups = wrapper.get('[data-testid="inherited-groups"]')
    expect(inheritedGroups.text()).toContain('Standard Claude')
    expect(inheritedGroups.text()).toContain('Standard OpenAI')
    expect((nameInput.element as HTMLInputElement).value).toBe('Multi Bundle')
    expect((descInput.element as HTMLTextAreaElement).value).toBe('Claude + OpenAI bundle')

    // Clear template -> switches back to direct GroupSelector (hiding readonly template hint) and clears unedited auto-filled fields
    await templateSelect.setValue('')
    expect(wrapper.find('[data-testid="plan-group-selector"]').exists()).toBe(true)
    expect(wrapper.text()).not.toContain('payment.admin.templateGroupsReadonlyHint')
    expect((nameInput.element as HTMLInputElement).value).toBe('')
    expect((descInput.element as HTMLTextAreaElement).value).toBe('')
  })
})
