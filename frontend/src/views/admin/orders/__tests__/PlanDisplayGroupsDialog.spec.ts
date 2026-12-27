import { beforeEach, describe, expect, it, vi } from 'vitest'
import { defineComponent } from 'vue'
import { createPinia } from 'pinia'
import { flushPromises, mount } from '@vue/test-utils'
import PlanDisplayGroupsDialog from '../PlanDisplayGroupsDialog.vue'
import AdminPaymentPlansView from '../AdminPaymentPlansView.vue'
import type { PlanDisplayGroup } from '@/types/payment'

const {
  getPlans,
  getConfig,
  getGroups,
  getTemplates,
  getPlanDisplayGroups,
  createPlanDisplayGroup,
  updatePlanDisplayGroup,
  reorderPlanDisplayGroups,
  deletePlanDisplayGroup,
} = vi.hoisted(() => ({
  getPlans: vi.fn(),
  getConfig: vi.fn(),
  getGroups: vi.fn(),
  getTemplates: vi.fn(),
  getPlanDisplayGroups: vi.fn(),
  createPlanDisplayGroup: vi.fn(),
  updatePlanDisplayGroup: vi.fn(),
  reorderPlanDisplayGroups: vi.fn(),
  deletePlanDisplayGroup: vi.fn(),
}))

vi.mock('@/api/admin/payment', () => ({
  adminPaymentAPI: {
    getPlans,
    getConfig,
    getPlanDisplayGroups,
    createPlanDisplayGroup,
    updatePlanDisplayGroup,
    reorderPlanDisplayGroups,
    deletePlanDisplayGroup,
  },
}))

vi.mock('@/api/admin', () => ({
  default: {
    groups: { getAll: getGroups },
    subscriptionTemplates: { list: getTemplates },
  },
}))

vi.mock('@/stores/app', () => ({
  useAppStore: () => ({
    showError: vi.fn(),
    showSuccess: vi.fn(),
  }),
}))

vi.mock('vue-i18n', async (importOriginal) => {
  const actual = await importOriginal<typeof import('vue-i18n')>()
  return {
    ...actual,
    useI18n: () => ({
      t: (key: string, params?: Record<string, unknown>) =>
        params ? `${key}:${JSON.stringify(params)}` : key,
    }),
  }
})

const BaseDialogStub = defineComponent({
  props: { show: Boolean },
  template: '<div v-if="show"><slot /><slot name="footer" /></div>',
})

const ConfirmDialogStub = defineComponent({
  props: { show: Boolean, title: String, message: String },
  emits: ['confirm', 'cancel'],
  template: '<div v-if="show" data-testid="confirm-dialog-stub"><button data-testid="confirm-delete-btn" @click="$emit(\'confirm\')">confirm</button></div>',
})

const DataTableStub = defineComponent({
  props: ['data'],
  template: `
    <div>
      <div v-for="row in data" :key="row.id" data-testid="admin-plan-row">
        <span data-testid="plan-row-name">{{ row.name }}</span>
        <slot name="cell-display_groups" :row="row" />
      </div>
    </div>
  `,
})

const groupFixtures: PlanDisplayGroup[] = [
  { id: 1, name: 'Hot', sort_order: 0, plan_count: 2 },
  { id: 2, name: 'Claude', sort_order: 1, plan_count: 1 },
]

describe('PlanDisplayGroupsDialog', () => {
  beforeEach(() => {
    vi.clearAllMocks()
  })

  it('supports create, inline rename/sort edit, reorder, and delete confirmation', async () => {
    createPlanDisplayGroup.mockResolvedValueOnce({ data: { id: 3, name: 'Codex', sort_order: 2, plan_count: 0 } })
    updatePlanDisplayGroup.mockResolvedValueOnce({ data: { id: 1, name: 'Featured', sort_order: 5, plan_count: 2 } })
    reorderPlanDisplayGroups.mockResolvedValueOnce({
      data: [
        { id: 2, name: 'Claude', sort_order: 0, plan_count: 1 },
        { id: 1, name: 'Featured', sort_order: 1, plan_count: 2 },
        { id: 3, name: 'Codex', sort_order: 2, plan_count: 0 },
      ],
    })
    deletePlanDisplayGroup.mockResolvedValueOnce({ data: { message: 'deleted' } })

    const wrapper = mount(PlanDisplayGroupsDialog, {
      props: { show: true, groups: groupFixtures },
      global: {
        stubs: { BaseDialog: BaseDialogStub, ConfirmDialog: ConfirmDialogStub, Icon: true },
      },
    })

    // Create new display group
    await wrapper.get('[data-testid="new-display-group-input"]').setValue('Codex')
    await wrapper.get('[data-testid="create-display-group-btn"]').trigger('click')
    await flushPromises()
    expect(createPlanDisplayGroup).toHaveBeenCalledWith({ name: 'Codex' })
    expect(wrapper.findAll('[data-testid="display-group-manage-row"]')).toHaveLength(3)

    // Edit first group inline
    await wrapper.findAll('[data-testid="edit-display-group-btn"]')[0].trigger('click')
    await wrapper.get('[data-testid="edit-display-group-name-input"]').setValue('Featured')
    await wrapper.get('[data-testid="edit-display-group-sort-input"]').setValue('5')
    await wrapper.get('[data-testid="save-display-group-btn"]').trigger('click')
    await flushPromises()
    expect(updatePlanDisplayGroup).toHaveBeenCalledWith(1, { name: 'Featured', sort_order: 5 })

    // Reorder: move second row up
    await wrapper.findAll('[data-testid="move-display-group-up"]')[1].trigger('click')
    await flushPromises()
    expect(reorderPlanDisplayGroups).toHaveBeenCalledWith([3, 2, 1])

    // Delete: open confirm dialog then confirm
    await wrapper.findAll('[data-testid="delete-display-group-btn"]')[0].trigger('click')
    await wrapper.get('[data-testid="confirm-delete-btn"]').trigger('click')
    await flushPromises()
    expect(deletePlanDisplayGroup).toHaveBeenCalledWith(2)
    expect(wrapper.emitted('changed')?.length).toBeGreaterThanOrEqual(4)
  })
})

describe('AdminPaymentPlansView display groups column and filter', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    getGroups.mockResolvedValue([])
    getTemplates.mockResolvedValue([])
    getConfig.mockResolvedValue({ data: {} })
    getPlanDisplayGroups.mockResolvedValue({
      data: [
        { id: 1, name: 'Hot', sort_order: 0, plan_count: 1 },
        { id: 2, name: 'Claude', sort_order: 1, plan_count: 1 },
        { id: 3, name: 'Weekly', sort_order: 2, plan_count: 1 },
      ],
    })
    getPlans.mockResolvedValue({
      data: [
        {
          id: 10,
          name: 'Multi Tab Plan',
          group_id: 1,
          display_group_ids: [1, 2, 3],
          display_groups: [
            { id: 1, name: 'Hot', sort_order: 0 },
            { id: 2, name: 'Claude', sort_order: 1 },
            { id: 3, name: 'Weekly', sort_order: 2 },
          ],
          price: 49,
          validity_days: 30,
          validity_unit: 'days',
          sort_order: 0,
          for_sale: true,
          features: [],
        },
        {
          id: 11,
          name: 'Ungrouped Plan',
          group_id: 1,
          display_group_ids: [],
          display_groups: [],
          price: 19,
          validity_days: 30,
          validity_unit: 'days',
          sort_order: 1,
          for_sale: true,
          features: [],
        },
      ],
    })
  })

  it('renders overflow badge in display_groups column and filters by group or ungrouped', async () => {
    const wrapper = mount(AdminPaymentPlansView, {
      global: {
        plugins: [createPinia()],
        stubs: {
          AppLayout: { template: '<div><slot /></div>' },
          DataTable: DataTableStub,
          ConfirmDialog: true,
          Icon: true,
          PlanEditDialog: true,
          PlanDisplayGroupsDialog: { props: ['show'], template: '<div v-if="show" data-testid="groups-dialog-opened" />' },
          SubscriptionGroupsBadges: true,
        },
      },
    })
    await flushPromises()

    // Shows both plans initially; first plan collapses 3rd group into +1 badge
    expect(wrapper.findAll('[data-testid="admin-plan-row"]')).toHaveLength(2)
    expect(wrapper.get('[data-testid="plan-row-display-groups"]').text()).toContain('Hot')
    expect(wrapper.get('[data-testid="plan-row-display-groups"]').text()).toContain('Claude')
    expect(wrapper.get('[data-testid="plan-row-display-groups"]').text()).toContain('+1')

    // Filter by Claude
    await wrapper.get('[data-filter-key="group:2"]').trigger('click')
    expect(wrapper.findAll('[data-testid="admin-plan-row"]').map(r => r.text())).toEqual([
      expect.stringContaining('Multi Tab Plan'),
    ])

    // Filter by ungrouped
    await wrapper.get('[data-filter-key="ungrouped"]').trigger('click')
    expect(wrapper.findAll('[data-testid="admin-plan-row"]').map(r => r.text())).toEqual([
      expect.stringContaining('Ungrouped Plan'),
    ])

    // Open manage groups dialog
    await wrapper.get('[data-testid="open-display-groups-dialog-btn"]').trigger('click')
    expect(wrapper.find('[data-testid="groups-dialog-opened"]').exists()).toBe(true)
  })
})
