<template>
  <AppLayout>
    <div class="space-y-4">
      <!-- Actions & Display Group Filter -->
      <div class="flex flex-wrap items-center justify-between gap-3">
        <div
          v-if="displayGroups.length > 0"
          data-testid="admin-plan-display-group-filter"
          class="flex flex-wrap items-center gap-1.5"
        >
          <button
            type="button"
            data-testid="admin-filter-pill"
            data-filter-key="all"
            :class="filterPillClass(selectedDisplayGroupFilter === 'all')"
            @click="selectedDisplayGroupFilter = 'all'"
          >
            {{ t('payment.admin.displayGroupsFilterAll') }}
          </button>
          <button
            v-for="dg in displayGroups"
            :key="dg.id"
            type="button"
            data-testid="admin-filter-pill"
            :data-filter-key="`group:${dg.id}`"
            :class="filterPillClass(selectedDisplayGroupFilter === `group:${dg.id}`)"
            @click="selectedDisplayGroupFilter = `group:${dg.id}`"
          >
            {{ dg.name }}
          </button>
          <button
            type="button"
            data-testid="admin-filter-pill"
            data-filter-key="ungrouped"
            :class="filterPillClass(selectedDisplayGroupFilter === 'ungrouped')"
            @click="selectedDisplayGroupFilter = 'ungrouped'"
          >
            {{ t('payment.admin.displayGroupsFilterUngrouped') }}
          </button>
        </div>
        <div v-else />
        <div class="flex items-center gap-2">
          <button
            type="button"
            data-testid="open-display-groups-dialog-btn"
            class="btn btn-secondary"
            @click="showDisplayGroupsDialog = true"
          >
            {{ t('payment.admin.manageDisplayGroups') }}
          </button>
          <button @click="refreshAll" :disabled="plansLoading" class="btn btn-secondary" :title="t('common.refresh')">
            <Icon name="refresh" size="md" :class="plansLoading ? 'animate-spin' : ''" />
          </button>
          <button @click="openPlanEdit(null)" class="btn btn-primary">{{ t('payment.admin.createPlan') }}</button>
        </div>
      </div>

      <!-- Plans Table -->
      <DataTable :columns="planColumns" :data="filteredPlans" :loading="plansLoading">
        <template #cell-name="{ value, row }">
          <span class="text-sm font-medium" :class="getPlanNameClass(row.group_id)">{{ value }}</span>
        </template>
        <template #cell-display_groups="{ row }">
          <div
            v-if="planDisplayGroupItems(row).length > 0"
            class="flex flex-wrap items-center gap-1"
            :title="planDisplayGroupItems(row).map(g => g.name).join('、')"
            data-testid="plan-row-display-groups"
          >
            <span
              v-for="dg in planDisplayGroupItems(row).slice(0, 2)"
              :key="dg.id"
              class="inline-flex rounded-full bg-primary-50 px-2 py-0.5 text-xs font-medium text-primary-700 dark:bg-primary-900/30 dark:text-primary-300"
            >
              {{ dg.name }}
            </span>
            <span
              v-if="planDisplayGroupItems(row).length > 2"
              class="inline-flex rounded-full bg-gray-100 px-1.5 py-0.5 text-[11px] font-medium text-gray-600 dark:bg-dark-600 dark:text-gray-300"
            >
              +{{ planDisplayGroupItems(row).length - 2 }}
            </span>
          </div>
          <span v-else class="text-xs text-gray-400 dark:text-dark-500">-</span>
        </template>
        <template #cell-group_id="{ row }">
          <div class="flex flex-wrap items-center gap-1.5">
            <SubscriptionGroupsBadges
              :items="planDisplayGroups(row)"
              :max-visible="2"
              :show-rate="false"
            />
            <span v-if="row.template_name" class="badge badge-primary text-[11px]">{{ row.template_name }}</span>
          </div>
        </template>
        <template #cell-price="{ value, row }">
          <div class="text-sm">
            <span class="font-medium text-gray-900 dark:text-white">{{ planCurrencySymbol(row.currency) }}{{ (value ?? 0).toFixed(2) }}</span>
            <span v-if="row.currency" class="ml-1 text-xs text-gray-400">{{ row.currency }}</span>
            <span v-if="row.original_price" class="ml-1 text-xs text-gray-400 line-through">{{ planCurrencySymbol(row.currency) }}{{ row.original_price.toFixed(2) }}</span>
          </div>
        </template>
        <template #cell-validity_days="{ value, row }">
          <span class="text-sm">{{ value }} {{ t('payment.admin.' + (row.validity_unit || 'days')) }}</span>
        </template>
        <template #cell-for_sale="{ value, row }">
          <button
            type="button"
            :class="[
              'relative inline-flex h-5 w-9 flex-shrink-0 cursor-pointer rounded-full border-2 border-transparent transition-colors duration-200 ease-in-out focus:outline-none focus:ring-2 focus:ring-primary-500 focus:ring-offset-2',
              value ? 'bg-primary-500' : 'bg-gray-300 dark:bg-dark-600'
            ]"
            @click="toggleForSale(row)"
          >
            <span :class="[
              'pointer-events-none inline-block h-4 w-4 transform rounded-full bg-white shadow ring-0 transition duration-200 ease-in-out',
              value ? 'translate-x-4' : 'translate-x-0'
            ]" />
          </button>
        </template>
        <template #cell-actions="{ row }">
          <div class="flex items-center gap-2">
            <button @click="openPlanEdit(row)" class="flex flex-col items-center gap-0.5 rounded-lg p-1.5 text-gray-500 transition-colors hover:bg-blue-50 hover:text-blue-600 dark:hover:bg-blue-900/20 dark:hover:text-blue-400">
              <Icon name="edit" size="sm" />
              <span class="text-xs">{{ t('common.edit') }}</span>
            </button>
            <button @click="confirmDeletePlan(row)" class="flex flex-col items-center gap-0.5 rounded-lg p-1.5 text-gray-500 transition-colors hover:bg-red-50 hover:text-red-600 dark:hover:bg-red-900/20 dark:hover:text-red-400">
              <Icon name="trash" size="sm" />
              <span class="text-xs">{{ t('common.delete') }}</span>
            </button>
          </div>
        </template>
      </DataTable>
    </div>

    <!-- Plan Edit Dialog -->
    <PlanEditDialog
      :show="showPlanDialog"
      :plan="editingPlan"
      :groups="groups"
      :templates="templates"
      :display-groups="displayGroups"
      :payment-config="paymentConfig"
      @close="showPlanDialog = false"
      @saved="refreshAll"
      @display-group-created="loadDisplayGroups"
    />

    <!-- Plan Display Groups Manager Dialog -->
    <PlanDisplayGroupsDialog
      :show="showDisplayGroupsDialog"
      :groups="displayGroups"
      @close="showDisplayGroupsDialog = false"
      @changed="refreshAll"
    />

    <ConfirmDialog :show="showDeletePlanDialog" :title="t('payment.admin.deletePlan')" :message="t('payment.admin.deletePlanConfirm')" :confirm-text="t('common.delete')" danger @confirm="handleDeletePlan" @cancel="showDeletePlanDialog = false" />
  </AppLayout>
</template>

<script setup lang="ts">
import { ref, computed, onMounted, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useAppStore } from '@/stores/app'
import { adminPaymentAPI } from '@/api/admin/payment'
import type { AdminPaymentConfig } from '@/api/admin/payment'
import { extractI18nErrorMessage } from '@/utils/apiError'
import adminAPI from '@/api/admin'
import type { PlanDisplayGroup, SubscriptionPlan } from '@/types/payment'
import type { AdminGroup } from '@/types'
import type { SubscriptionTemplate } from '@/api/admin/subscriptionTemplates'
import type { Column } from '@/components/common/types'
import AppLayout from '@/components/layout/AppLayout.vue'
import DataTable from '@/components/common/DataTable.vue'
import ConfirmDialog from '@/components/common/ConfirmDialog.vue'
import Icon from '@/components/icons/Icon.vue'
import SubscriptionGroupsBadges from '@/components/common/SubscriptionGroupsBadges.vue'
import { normalizeGroupDisplayItems } from '@/utils/subscriptionGroups'
import PlanEditDialog from './PlanEditDialog.vue'
import PlanDisplayGroupsDialog from './PlanDisplayGroupsDialog.vue'
import { currencySymbol } from '@/components/payment/currency'
import { platformTextClass } from '@/utils/platformColors'

const { t } = useI18n()
const appStore = useAppStore()

function planCurrencySymbol(currency?: string): string {
  return currencySymbol(currency || 'USD')
}

// ==================== Groups ====================

const groups = ref<AdminGroup[]>([])
const templates = ref<SubscriptionTemplate[]>([])
const displayGroups = ref<PlanDisplayGroup[]>([])
const paymentConfig = ref<AdminPaymentConfig | null>(null)
const selectedDisplayGroupFilter = ref<string>('all')
const showDisplayGroupsDialog = ref(false)

async function loadGroups() {
  try {
    groups.value = await adminAPI.groups.getAll()
  } catch { /* ignore */ }
}

async function loadTemplates() {
  try {
    templates.value = await adminAPI.subscriptionTemplates.list()
  } catch { /* optional */ }
}

async function loadDisplayGroups() {
  if (typeof adminPaymentAPI.getPlanDisplayGroups !== 'function') return
  try {
    const res = await adminPaymentAPI.getPlanDisplayGroups()
    displayGroups.value = (Array.isArray(res?.data) ? [...res.data] : []).sort((a, b) => {
      if (a.sort_order !== b.sort_order) return a.sort_order - b.sort_order
      return a.id - b.id
    })
  } catch { /* optional */ }
}

watch(displayGroups, (list) => {
  if (selectedDisplayGroupFilter.value.startsWith('group:')) {
    const id = Number(selectedDisplayGroupFilter.value.slice(6))
    if (!list.some(g => g.id === id)) {
      selectedDisplayGroupFilter.value = 'all'
    }
  }
})

function filterPillClass(active: boolean): string {
  return [
    'rounded-full border px-3 py-1 text-xs font-medium transition-colors',
    active
      ? 'border-primary-500 bg-primary-500 text-white shadow-sm dark:border-primary-400 dark:bg-primary-500'
      : 'border-gray-200 bg-white text-gray-600 hover:border-gray-300 hover:text-gray-900 dark:border-dark-600 dark:bg-dark-800 dark:text-gray-300 dark:hover:border-dark-500 dark:hover:text-white'
  ].join(' ')
}

function planDisplayGroupItems(plan: SubscriptionPlan): PlanDisplayGroup[] {
  if (plan.display_groups?.length) {
    return [...plan.display_groups].sort((a, b) => {
      if (a.sort_order !== b.sort_order) return a.sort_order - b.sort_order
      return a.id - b.id
    })
  }
  if (!plan.display_group_ids?.length) return []
  const byId = new Map(displayGroups.value.map(g => [g.id, g]))
  return plan.display_group_ids
    .map(id => byId.get(id))
    .filter((g): g is PlanDisplayGroup => Boolean(g))
    .sort((a, b) => {
      if (a.sort_order !== b.sort_order) return a.sort_order - b.sort_order
      return a.id - b.id
    })
}

async function refreshAll() {
  await Promise.all([loadDisplayGroups(), loadPlans()])
}

async function loadPaymentConfig() {
  try {
    const res = await adminPaymentAPI.getConfig()
    paymentConfig.value = res.data
  } catch { /* preview only */ }
}

function getGroup(id: number): AdminGroup | undefined {
  return groups.value.find(g => g.id === id)
}

function planDisplayGroups(plan: SubscriptionPlan) {
  const gids = plan.group_ids?.length ? plan.group_ids : (plan.group_id > 0 ? [plan.group_id] : [])
  const loadedGroups = gids
    .map(id => getGroup(id))
    .filter((g): g is AdminGroup => Boolean(g))
  return normalizeGroupDisplayItems({
    groups: loadedGroups.length > 0 ? loadedGroups : plan.groups,
    groupIds: gids
  })
}

function getPlanNameClass(groupId: number): string {
  const group = getGroup(groupId)
  return group ? platformTextClass(group.platform) : 'text-gray-900 dark:text-white'
}


// ==================== Plans ====================

const plansLoading = ref(false)
const plans = ref<SubscriptionPlan[]>([])
const showPlanDialog = ref(false)
const showDeletePlanDialog = ref(false)
const editingPlan = ref<SubscriptionPlan | null>(null)
const deletingPlanId = ref<number | null>(null)

const planColumns = computed((): Column[] => [
  { key: 'id', label: 'ID' },
  { key: 'name', label: t('payment.admin.planName') },
  { key: 'display_groups', label: t('payment.admin.displayGroups') },
  { key: 'group_id', label: t('payment.admin.group') },
  { key: 'price', label: t('payment.admin.price') },
  { key: 'validity_days', label: t('payment.admin.validity') },
  { key: 'for_sale', label: t('payment.admin.forSale') },
  { key: 'sort_order', label: t('payment.admin.sortOrder') },
  { key: 'actions', label: t('common.actions') },
])

const filteredPlans = computed(() => {
  const filter = selectedDisplayGroupFilter.value
  if (filter === 'all') return plans.value
  if (filter === 'ungrouped') {
    return plans.value.filter(plan => planDisplayGroupItems(plan).length === 0)
  }
  if (filter.startsWith('group:')) {
    const id = Number(filter.slice(6))
    return plans.value.filter(plan => planDisplayGroupItems(plan).some(g => g.id === id))
  }
  return plans.value
})

async function loadPlans() {
  plansLoading.value = true
  try {
    const res = await adminPaymentAPI.getPlans()
    // Backend returns features as newline-separated string; parse to array
    plans.value = (res.data || []).map((p: Omit<SubscriptionPlan, 'features'> & { features: string | string[] }) => ({
      ...p,
      features: typeof p.features === 'string'
        ? p.features.split('\n').map((f: string) => f.trim()).filter(Boolean)
        : (p.features || []),
    }))
  }
  catch (err: unknown) { appStore.showError(extractI18nErrorMessage(err, t, 'payment.errors', t('common.error'))) }
  finally { plansLoading.value = false }
}

function openPlanEdit(plan: SubscriptionPlan | null) {
  editingPlan.value = plan
  showPlanDialog.value = true
}


/** Quick toggle for_sale from the list */
async function toggleForSale(plan: SubscriptionPlan) {
  try {
    await adminPaymentAPI.updatePlan(plan.id, { for_sale: !plan.for_sale })
    plan.for_sale = !plan.for_sale
  } catch (err: unknown) {
    appStore.showError(extractI18nErrorMessage(err, t, 'payment.errors', t('common.error')))
  }
}

function confirmDeletePlan(plan: SubscriptionPlan) { deletingPlanId.value = plan.id; showDeletePlanDialog.value = true }
async function handleDeletePlan() {
  if (!deletingPlanId.value) return
  try { await adminPaymentAPI.deletePlan(deletingPlanId.value); appStore.showSuccess(t('common.deleted')); showDeletePlanDialog.value = false; refreshAll() }
  catch (err: unknown) { appStore.showError(extractI18nErrorMessage(err, t, 'payment.errors', t('common.error'))) }
}

// ==================== Lifecycle ====================

onMounted(() => {
  loadGroups()
  loadTemplates()
  loadDisplayGroups()
  loadPaymentConfig()
  loadPlans()
})
</script>
