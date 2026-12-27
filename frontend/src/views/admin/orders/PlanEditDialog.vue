<template>
  <BaseDialog :show="show" :title="plan ? t('payment.admin.editPlan') : t('payment.admin.createPlan')" width="wide" @close="emit('close')">
    <form id="plan-form" @submit.prevent="handleSavePlan" class="space-y-4">
      <!-- Optional Subscription Template -->
      <div v-if="templateOptions.length > 1">
        <label class="input-label">{{ t('payment.admin.subscriptionTemplate') }}</label>
        <Select
          v-model="planForm.template_id"
          :options="templateOptions"
          :placeholder="t('payment.admin.selectTemplateOptional')"
          class="w-full"
          data-testid="plan-template-select"
          @change="handleTemplateChange"
        />
        <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
          {{ t('payment.admin.templateHint') }}
        </p>
      </div>

      <div>
        <label class="input-label">{{ t('payment.admin.planName') }} <span class="text-red-500">*</span></label>
        <input v-model="planForm.name" type="text" class="input" data-testid="plan-name-input" required />
      </div>

      <!-- Optional Storefront Display Groups (multi-select, decoupled from billing groups) -->
      <div class="space-y-2" data-testid="plan-display-groups-field">
        <label class="input-label">
          {{ t('payment.admin.displayGroupsOptional') }}
          <span v-if="planForm.display_group_ids.length > 0" class="font-normal text-gray-400">
            {{ t('common.selectedCount', { count: planForm.display_group_ids.length }) }}
          </span>
        </label>

        <!-- Selected chips -->
        <div v-if="selectedDisplayGroups.length > 0" class="flex flex-wrap gap-1.5">
          <span
            v-for="dg in selectedDisplayGroups"
            :key="dg.id"
            data-testid="selected-display-group-chip"
            class="inline-flex items-center gap-1 rounded-full border border-primary-200 bg-primary-50 px-2.5 py-0.5 text-xs font-medium text-primary-700 dark:border-primary-700/60 dark:bg-primary-900/30 dark:text-primary-300"
          >
            <span>{{ dg.name }}</span>
            <button
              type="button"
              data-testid="remove-display-group-btn"
              class="rounded-full p-0.5 text-primary-500 transition-colors hover:bg-primary-100 hover:text-primary-700 dark:text-primary-300 dark:hover:bg-primary-800/50"
              :aria-label="t('payment.admin.removeDisplayGroup', { name: dg.name })"
              @click="removeDisplayGroup(dg.id)"
            >
              <Icon name="x" size="xs" />
            </button>
          </span>
        </div>

        <!-- Search / quick-create input -->
        <div class="rounded-lg border border-gray-200 bg-gray-50 p-2.5 dark:border-dark-600 dark:bg-dark-800">
          <div class="flex items-center gap-2">
            <div class="relative flex-1">
              <Icon name="search" size="sm" class="pointer-events-none absolute left-2.5 top-1/2 -translate-y-1/2 text-gray-400" />
              <input
                v-model="displayGroupSearch"
                type="text"
                maxlength="64"
                class="input py-1.5 pl-8 text-sm"
                data-testid="display-group-search-input"
                :placeholder="t('payment.admin.displayGroupsSearchPlaceholder')"
                @keydown.enter.prevent="handleDisplayGroupEnter"
              />
            </div>
            <button
              v-if="canQuickCreateDisplayGroup"
              type="button"
              data-testid="quick-create-display-group-btn"
              class="btn btn-secondary btn-sm shrink-0 whitespace-nowrap"
              :disabled="creatingDisplayGroup"
              @click="handleQuickCreateDisplayGroup"
            >
              <Icon name="plus" size="xs" class="mr-1" />
              {{ t('payment.admin.displayGroupsQuickCreate', { name: trimmedDisplayGroupSearch }) }}
            </button>
          </div>

          <div v-if="filteredDisplayGroupOptions.length > 0" class="mt-2 flex flex-wrap gap-1.5">
            <button
              v-for="dg in filteredDisplayGroupOptions"
              :key="dg.id"
              type="button"
              data-testid="display-group-option"
              :data-group-id="dg.id"
              :class="[
                'inline-flex items-center gap-1 rounded-full border px-2.5 py-1 text-xs font-medium transition-colors',
                planForm.display_group_ids.includes(dg.id)
                  ? 'border-primary-500 bg-primary-500 text-white dark:border-primary-400 dark:bg-primary-500'
                  : 'border-gray-200 bg-white text-gray-700 hover:border-primary-300 hover:text-primary-600 dark:border-dark-600 dark:bg-dark-700 dark:text-gray-200 dark:hover:border-primary-500 dark:hover:text-primary-300'
              ]"
              @click="toggleDisplayGroup(dg.id)"
            >
              <Icon v-if="planForm.display_group_ids.includes(dg.id)" name="check" size="xs" />
              <span>{{ dg.name }}</span>
            </button>
          </div>
          <p
            v-else-if="!canQuickCreateDisplayGroup"
            class="mt-2 text-xs text-gray-500 dark:text-gray-400"
          >
            {{ t('payment.admin.displayGroupsEmpty') }}
          </p>
        </div>

        <p class="text-xs text-gray-500 dark:text-gray-400">
          {{ t('payment.admin.displayGroupsHint') }}
        </p>
      </div>

      <div>
        <div v-if="selectedTemplate" class="space-y-1.5">
          <label class="input-label">{{ t('payment.admin.group') }}</label>
          <div class="flex flex-wrap items-center gap-2 rounded-lg border border-gray-200 bg-gray-50 px-3 py-2 dark:border-dark-600 dark:bg-dark-800">
            <SubscriptionGroupsBadges
              :items="selectedGroupItems"
              show-all
              show-rate
            />
            <span class="badge badge-primary text-xs">{{ selectedTemplate.name }}</span>
          </div>
          <p class="text-xs text-gray-500 dark:text-gray-400">
            {{ t('payment.admin.templateGroupsReadonlyHint') }}
          </p>
        </div>
        <div v-else>
          <GroupSelector
            v-model="planForm.group_ids"
            :groups="activeGroups"
            data-testid="plan-group-selector"
          />
          <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
            {{ t('payment.admin.directGroupsHint') }}
          </p>
        </div>
      </div>

      <!-- Group / Template Info Preview -->
      <div v-if="selectedGroupItems.length > 0" class="rounded-lg border border-gray-200 bg-gray-50 p-3 dark:border-dark-600 dark:bg-dark-800">
        <div v-if="!selectedTemplate" class="mb-2 flex flex-wrap items-center gap-2">
          <SubscriptionGroupsBadges
            :items="selectedGroupItems"
            show-all
            show-rate
          />
        </div>
        <div class="grid grid-cols-2 gap-2 text-xs">
          <div><span class="text-gray-500">{{ t('payment.admin.dailyLimit') }}:</span> <span class="ml-1 font-medium text-gray-700 dark:text-gray-300">{{ previewLimits.daily_limit_usd != null ? '$' + previewLimits.daily_limit_usd : t('payment.admin.unlimited') }}</span></div>
          <div><span class="text-gray-500">{{ t('payment.admin.weeklyLimit') }}:</span> <span class="ml-1 font-medium text-gray-700 dark:text-gray-300">{{ previewLimits.weekly_limit_usd != null ? '$' + previewLimits.weekly_limit_usd : t('payment.admin.unlimited') }}</span></div>
          <div><span class="text-gray-500">{{ t('payment.admin.monthlyLimit') }}:</span> <span class="ml-1 font-medium text-gray-700 dark:text-gray-300">{{ previewLimits.monthly_limit_usd != null ? '$' + previewLimits.monthly_limit_usd : t('payment.admin.unlimited') }}</span></div>
          <div v-if="previewLimits.hourly_limit_usd"><span class="text-gray-500">{{ t('payment.admin.hourlyLimit', { hours: previewLimits.hourly_window_hours || 5 }) }}:</span> <span class="ml-1 font-medium text-gray-700 dark:text-gray-300">${{ previewLimits.hourly_limit_usd }}</span></div>
        </div>
      </div>

      <div><label class="input-label">{{ t('payment.admin.planDescription') }} <span class="text-red-500">*</span></label><textarea v-model="planForm.description" rows="2" class="input" data-testid="plan-description-input" required></textarea></div>
      <div class="grid grid-cols-2 gap-4">
        <div>
          <label class="input-label">{{ t('payment.admin.price') }} <span class="text-red-500">*</span></label>
          <input v-model.number="planForm.price" type="number" step="0.01" min="0.01" class="input" required />
          <p v-if="subscriptionCnyPreview" class="mt-1 text-xs font-medium text-primary-600 dark:text-primary-400">
            {{ t('payment.admin.subscriptionCnyPayPreview', { amount: subscriptionCnyPreview.amount }) }}
            <span v-if="subscriptionCnyPreview.feeRate > 0">
              {{ t('payment.admin.subscriptionCnyPayPreviewWithFee', { feeRate: subscriptionCnyPreview.feeRate, total: subscriptionCnyPreview.total }) }}
            </span>
          </p>
        </div>
        <div><label class="input-label">{{ t('payment.admin.originalPrice') }}</label><input v-model.number="planForm.original_price" type="number" step="0.01" min="0" class="input" /></div>
      </div>
      <div class="grid grid-cols-2 gap-4">
        <div><label class="input-label">{{ t('payment.admin.validity') }} <span class="text-red-500">*</span></label><input v-model.number="planForm.validity_days" type="number" min="1" class="input" required /></div>
        <div><label class="input-label">{{ t('payment.admin.validityUnit') }} <span class="text-red-500">*</span></label><Select v-model="planForm.validity_unit" :options="validityUnitOptions" /></div>
      </div>
      <div class="grid grid-cols-2 gap-4">
        <div><label class="input-label">{{ t('payment.admin.sortOrder') }}</label><input v-model.number="planForm.sort_order" type="number" min="0" class="input" /></div>
        <div>
          <label class="input-label">{{ t('payment.admin.currency') }}</label>
          <input v-model="planForm.currency" type="text" maxlength="3" class="input uppercase" :placeholder="t('payment.admin.currencyPlaceholder')" />
          <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">{{ t('payment.admin.currencyHint') }}</p>
        </div>
      </div>
      <div>
        <label class="input-label">{{ t('payment.admin.features') }}</label>
        <textarea v-model="planFeaturesText" rows="3" class="input" :placeholder="t('payment.admin.featuresPlaceholder')"></textarea>
        <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">{{ t('payment.admin.featuresHint') }}</p>
      </div>
      <div class="flex items-center gap-3">
        <label class="text-sm text-gray-700 dark:text-gray-300">{{ t('payment.admin.forSale') }}</label>
        <button
          type="button"
          :class="[
            'relative inline-flex h-6 w-11 flex-shrink-0 cursor-pointer rounded-full border-2 border-transparent transition-colors duration-200 ease-in-out focus:outline-none focus:ring-2 focus:ring-primary-500 focus:ring-offset-2',
            planForm.for_sale ? 'bg-primary-500' : 'bg-gray-300 dark:bg-dark-600'
          ]"
          @click="planForm.for_sale = !planForm.for_sale"
        >
          <span :class="[
            'pointer-events-none inline-block h-5 w-5 transform rounded-full bg-white shadow ring-0 transition duration-200 ease-in-out',
            planForm.for_sale ? 'translate-x-5' : 'translate-x-0'
          ]" />
        </button>
      </div>
    </form>
    <template #footer>
      <div class="flex justify-end gap-3">
        <button type="button" @click="emit('close')" class="btn btn-secondary">{{ t('common.cancel') }}</button>
        <button type="submit" form="plan-form" :disabled="saving" class="btn btn-primary">{{ saving ? t('common.saving') : t('common.save') }}</button>
      </div>
    </template>
  </BaseDialog>
</template>

<script setup lang="ts">
import { ref, reactive, computed, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useAppStore } from '@/stores/app'
import { adminPaymentAPI } from '@/api/admin/payment'
import type { AdminPaymentConfig } from '@/api/admin/payment'
import { extractApiErrorMessage, extractI18nErrorMessage } from '@/utils/apiError'
import { formatPaymentAmount } from '@/components/payment/currency'
import type { PlanDisplayGroup, SubscriptionPlan } from '@/types/payment'
import type { AdminGroup } from '@/types'
import type { SubscriptionTemplate } from '@/api/admin/subscriptionTemplates'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Select from '@/components/common/Select.vue'
import GroupSelector from '@/components/common/GroupSelector.vue'
import SubscriptionGroupsBadges from '@/components/common/SubscriptionGroupsBadges.vue'
import Icon from '@/components/icons/Icon.vue'
import { formatGroupNamesCompact, normalizeGroupDisplayItems } from '@/utils/subscriptionGroups'

const props = defineProps<{
  show: boolean
  plan: SubscriptionPlan | null
  groups: AdminGroup[]
  templates?: SubscriptionTemplate[]
  displayGroups?: PlanDisplayGroup[]
  paymentConfig?: AdminPaymentConfig | null
}>()

const emit = defineEmits<{
  close: []
  saved: []
  displayGroupCreated: [group: PlanDisplayGroup]
}>()

const { t } = useI18n()
const appStore = useAppStore()

const saving = ref(false)
const creatingDisplayGroup = ref(false)
const displayGroupSearch = ref('')
const localDisplayGroups = ref<PlanDisplayGroup[]>([])
const planForm = reactive({ name: '', group_ids: [] as number[], display_group_ids: [] as number[], template_id: null as number | null, description: '', price: 0, original_price: 0, currency: '', validity_days: 30, validity_unit: 'days', sort_order: 0, for_sale: true })
const planFeaturesText = ref('')
const autoFilledFromTemplate = reactive<{
  name: string | null
  description: string | null
}>({
  name: null,
  description: null,
})

function resetAutoFilledFromTemplate() {
  autoFilledFromTemplate.name = null
  autoFilledFromTemplate.description = null
}

const validityUnitOptions = computed(() => [
  { value: 'days', label: t('payment.admin.days') },
  { value: 'weeks', label: t('payment.admin.weeks') },
  { value: 'months', label: t('payment.admin.months') },
])

const activeTemplates = computed(() =>
  (props.templates || []).filter(tpl => tpl.status === 'active'),
)

const templateOptions = computed(() => [
  { value: null as number | null, label: t('payment.admin.selectTemplateOptional') },
  ...activeTemplates.value.map(tpl => {
    const items = normalizeGroupDisplayItems({
      groups: tpl.groups,
      groupIds: tpl.group_ids,
      fallbackGroup: tpl.group,
      fallbackGroupId: tpl.group_id
    })
    const summary = formatGroupNamesCompact(items, t)
    return {
      value: tpl.id,
      label: summary ? `${tpl.name} (${summary})` : tpl.name,
    }
  }),
])

const selectedTemplate = computed(() => {
  if (!planForm.template_id) return null
  return (props.templates || []).find(tpl => tpl.id === planForm.template_id) || null
})

const activeGroups = computed(() =>
  props.groups.filter(g => g.status === 'active'),
)

const selectedGroupItems = computed(() => {
  if (selectedTemplate.value) {
    return normalizeGroupDisplayItems({
      groups: selectedTemplate.value.groups,
      groupIds: selectedTemplate.value.group_ids,
      fallbackGroup: selectedTemplate.value.group,
      fallbackGroupId: selectedTemplate.value.group_id
    })
  }
  const byId = new Map(props.groups.map(g => [g.id, g]))
  return normalizeGroupDisplayItems({
    groups: planForm.group_ids.map(id => byId.get(id)).filter((g): g is AdminGroup => Boolean(g)),
    groupIds: planForm.group_ids
  })
})

const selectedGroupInfo = computed(() => {
  const firstId = selectedTemplate.value
    ? (selectedTemplate.value.group_ids?.[0] ?? selectedTemplate.value.group_id)
    : planForm.group_ids[0]
  if (!firstId) return null
  return props.groups.find(g => g.id === firstId) || null
})

const previewLimits = computed(() => {
  if (selectedTemplate.value) {
    return {
      daily_limit_usd: selectedTemplate.value.daily_limit_usd,
      weekly_limit_usd: selectedTemplate.value.weekly_limit_usd,
      monthly_limit_usd: selectedTemplate.value.monthly_limit_usd,
      hourly_limit_usd: selectedTemplate.value.hourly_limit_usd,
      hourly_window_hours: selectedTemplate.value.hourly_window_hours || 5,
    }
  }
  return {
    daily_limit_usd: selectedGroupInfo.value?.daily_limit_usd ?? null,
    weekly_limit_usd: selectedGroupInfo.value?.weekly_limit_usd ?? null,
    monthly_limit_usd: selectedGroupInfo.value?.monthly_limit_usd ?? null,
    hourly_limit_usd: selectedGroupInfo.value?.hourly_limit_usd ?? null,
    hourly_window_hours: selectedGroupInfo.value?.hourly_window_hours || 5,
  }
})

function handleTemplateChange() {
  if (selectedTemplate.value) {
    planForm.group_ids = selectedTemplate.value.group_ids?.length
      ? [...selectedTemplate.value.group_ids]
      : (selectedTemplate.value.group_id ? [selectedTemplate.value.group_id] : [])
    if (!props.plan) {
      if (selectedTemplate.value.default_validity_days > 0) {
        planForm.validity_days = selectedTemplate.value.default_validity_days
        planForm.validity_unit = 'days'
      }

      const nextName = selectedTemplate.value.name ?? ''
      const nextDescription = selectedTemplate.value.description ?? ''

      if (
        planForm.name.trim() === '' ||
        (autoFilledFromTemplate.name !== null && planForm.name === autoFilledFromTemplate.name)
      ) {
        planForm.name = nextName
        autoFilledFromTemplate.name = nextName
      } else {
        autoFilledFromTemplate.name = null
      }

      if (
        planForm.description.trim() === '' ||
        (autoFilledFromTemplate.description !== null && planForm.description === autoFilledFromTemplate.description)
      ) {
        planForm.description = nextDescription
        autoFilledFromTemplate.description = nextDescription
      } else {
        autoFilledFromTemplate.description = null
      }
    }
  } else {
    if (planForm.group_ids.length === 1) {
      const onlyGroup = props.groups.find(g => g.id === planForm.group_ids[0])
      if (onlyGroup && onlyGroup.subscription_type !== 'subscription') {
        planForm.group_ids = []
      }
    }
    if (!props.plan) {
      if (autoFilledFromTemplate.name !== null && planForm.name === autoFilledFromTemplate.name) {
        planForm.name = ''
      }
      if (
        autoFilledFromTemplate.description !== null &&
        planForm.description === autoFilledFromTemplate.description
      ) {
        planForm.description = ''
      }
      resetAutoFilledFromTemplate()
    }
  }
}

function roundCnyAmount(value: number): number {
  return Math.round(value * 100) / 100
}

function ceilCnyAmount(value: number): number {
  return Math.ceil(value * 100) / 100
}

const subscriptionCnyPreview = computed(() => {
  const price = Number(planForm.price) || 0
  const rate = Number(props.paymentConfig?.subscription_usd_to_cny_rate) || 0
  if (price <= 0 || rate <= 0) return null

  const amount = roundCnyAmount(price * rate)
  const feeRate = Number(props.paymentConfig?.recharge_fee_rate) || 0
  const fee = feeRate > 0 ? ceilCnyAmount((amount * feeRate) / 100) : 0
  const total = feeRate > 0 ? roundCnyAmount(amount + fee) : amount

  return {
    amount: formatPaymentAmount(amount, 'CNY'),
    feeRate,
    total: formatPaymentAmount(total, 'CNY'),
  }
})

function mergeDisplayGroups(...lists: Array<PlanDisplayGroup[] | undefined>) {
  const map = new Map<number, PlanDisplayGroup>()
  for (const existing of localDisplayGroups.value) {
    if (existing?.id > 0) map.set(existing.id, existing)
  }
  for (const list of lists) {
    for (const item of list || []) {
      if (item?.id > 0) map.set(item.id, item)
    }
  }
  localDisplayGroups.value = Array.from(map.values()).sort((a, b) => {
    if (a.sort_order !== b.sort_order) return a.sort_order - b.sort_order
    return a.id - b.id
  })
}

const sortedDisplayGroups = computed(() =>
  [...localDisplayGroups.value].sort((a, b) => {
    if (a.sort_order !== b.sort_order) return a.sort_order - b.sort_order
    return a.id - b.id
  }),
)

const trimmedDisplayGroupSearch = computed(() => displayGroupSearch.value.trim())

const exactDisplayGroupMatch = computed(() => {
  const q = trimmedDisplayGroupSearch.value.toLowerCase()
  if (!q) return null
  return sortedDisplayGroups.value.find(g => g.name.trim().toLowerCase() === q) || null
})

const canQuickCreateDisplayGroup = computed(
  () => trimmedDisplayGroupSearch.value.length > 0 && !exactDisplayGroupMatch.value,
)

const filteredDisplayGroupOptions = computed(() => {
  const q = trimmedDisplayGroupSearch.value.toLowerCase()
  if (!q) return sortedDisplayGroups.value
  return sortedDisplayGroups.value.filter(g => g.name.toLowerCase().includes(q))
})

const selectedDisplayGroups = computed(() => {
  const byId = new Map(sortedDisplayGroups.value.map(g => [g.id, g]))
  return planForm.display_group_ids
    .map(id => byId.get(id))
    .filter((g): g is PlanDisplayGroup => Boolean(g))
})

function toggleDisplayGroup(id: number) {
  const idx = planForm.display_group_ids.indexOf(id)
  if (idx >= 0) {
    planForm.display_group_ids.splice(idx, 1)
  } else {
    planForm.display_group_ids.push(id)
  }
}

function removeDisplayGroup(id: number) {
  planForm.display_group_ids = planForm.display_group_ids.filter(gid => gid !== id)
}

async function handleQuickCreateDisplayGroup() {
  const name = trimmedDisplayGroupSearch.value
  if (!name || creatingDisplayGroup.value) return
  if (name.length > 64) {
    appStore.showError(t('payment.admin.displayGroupNameTooLong'))
    return
  }
  if (exactDisplayGroupMatch.value) {
    if (!planForm.display_group_ids.includes(exactDisplayGroupMatch.value.id)) {
      planForm.display_group_ids.push(exactDisplayGroupMatch.value.id)
    }
    displayGroupSearch.value = ''
    return
  }
  creatingDisplayGroup.value = true
  try {
    const res = await adminPaymentAPI.createPlanDisplayGroup({ name, get_or_create: true })
    const created = res?.data
    if (created?.id) {
      mergeDisplayGroups([created])
      if (!planForm.display_group_ids.includes(created.id)) {
        planForm.display_group_ids.push(created.id)
      }
      displayGroupSearch.value = ''
      emit('displayGroupCreated', created)
    }
  } catch (err: unknown) {
    appStore.showError(extractI18nErrorMessage(err, t, 'payment.errors', extractApiErrorMessage(err, t('common.error'))))
  } finally {
    creatingDisplayGroup.value = false
  }
}

async function handleDisplayGroupEnter() {
  if (!trimmedDisplayGroupSearch.value) return
  if (exactDisplayGroupMatch.value) {
    if (!planForm.display_group_ids.includes(exactDisplayGroupMatch.value.id)) {
      planForm.display_group_ids.push(exactDisplayGroupMatch.value.id)
    }
    displayGroupSearch.value = ''
    return
  }
  await handleQuickCreateDisplayGroup()
}

async function loadDisplayGroupsIfNeeded() {
  if (typeof adminPaymentAPI.getPlanDisplayGroups !== 'function') return
  try {
    const res = await adminPaymentAPI.getPlanDisplayGroups()
    if (Array.isArray(res?.data)) {
      const map = new Map<number, PlanDisplayGroup>()
      for (const item of res.data) {
        if (item?.id > 0) map.set(item.id, item)
      }
      for (const item of props.plan?.display_groups || []) {
        if (item?.id > 0 && !map.has(item.id)) map.set(item.id, item)
      }
      localDisplayGroups.value = Array.from(map.values()).sort((a, b) => {
        if (a.sort_order !== b.sort_order) return a.sort_order - b.sort_order
        return a.id - b.id
      })
    }
  } catch { /* optional fallback */ }
}

watch(
  () => props.displayGroups,
  (next) => {
    if (next) {
      const map = new Map<number, PlanDisplayGroup>()
      for (const item of next) {
        if (item?.id > 0) map.set(item.id, item)
      }
      for (const item of props.plan?.display_groups || []) {
        if (item?.id > 0 && !map.has(item.id)) map.set(item.id, item)
      }
      localDisplayGroups.value = Array.from(map.values()).sort((a, b) => {
        if (a.sort_order !== b.sort_order) return a.sort_order - b.sort_order
        return a.id - b.id
      })
    }
  },
  { immediate: true, deep: true },
)

// Reset form when dialog opens
watch([() => props.show, () => props.plan], ([visible]) => {
  if (!visible) return
  resetAutoFilledFromTemplate()
  displayGroupSearch.value = ''
  mergeDisplayGroups(props.displayGroups, props.plan?.display_groups)
  if (!props.displayGroups || props.displayGroups.length === 0) {
    void loadDisplayGroupsIfNeeded()
  }
  if (props.plan) {
    const initialIds = props.plan.group_ids?.length
      ? [...props.plan.group_ids]
      : (props.plan.group_id ? [props.plan.group_id] : [])
    const initialDisplayGroupIds = Array.from(new Set(
      (props.plan.display_group_ids?.length
        ? props.plan.display_group_ids
        : (props.plan.display_groups || []).map(g => g.id)
      ).filter(id => id > 0)
    ))
    Object.assign(planForm, { name: props.plan.name, group_ids: initialIds, display_group_ids: initialDisplayGroupIds, template_id: props.plan.template_id ?? null, description: props.plan.description, price: props.plan.price, original_price: props.plan.original_price || 0, currency: props.plan.currency || '', validity_days: props.plan.validity_days, validity_unit: props.plan.validity_unit || 'days', sort_order: props.plan.sort_order || 0, for_sale: props.plan.for_sale })
    planFeaturesText.value = (props.plan.features || []).join('\n')
  } else {
    Object.assign(planForm, { name: '', group_ids: [], display_group_ids: [], template_id: null, description: '', price: 0, original_price: 0, currency: '', validity_days: 30, validity_unit: 'days', sort_order: 0, for_sale: true })
    planFeaturesText.value = ''
  }
}, { immediate: true })

/** Build request payload with snake_case keys matching backend JSON tags */
function buildPlanPayload() {
  const features = planFeaturesText.value.split('\n').map(f => f.trim()).filter(Boolean).join('\n')
  const effectiveIds = selectedTemplate.value
    ? (selectedTemplate.value.group_ids?.length ? [...selectedTemplate.value.group_ids] : [selectedTemplate.value.group_id])
    : [...planForm.group_ids]
  const payload: Record<string, unknown> = {
    name: planForm.name,
    group_id: effectiveIds[0] ?? null,
    display_group_ids: [...new Set(planForm.display_group_ids.filter(id => id > 0))],
    description: planForm.description,
    price: planForm.price,
    original_price: planForm.original_price || 0,
    currency: planForm.currency.trim().toUpperCase(),
    validity_days: planForm.validity_days,
    validity_unit: planForm.validity_unit,
    sort_order: planForm.sort_order,
    for_sale: planForm.for_sale,
    features,
  }
  if (planForm.template_id) {
    payload.template_id = planForm.template_id
  } else {
    payload.group_ids = effectiveIds
    if (props.plan?.template_id) {
      payload.clear_template = true
    }
  }
  return payload
}

async function handleSavePlan() {
  if (!selectedTemplate.value && planForm.group_ids.length === 0) {
    appStore.showError(t('payment.admin.groupRequired'))
    return
  }
  if (!planForm.price || planForm.price <= 0) {
    appStore.showError(t('payment.admin.priceRequired'))
    return
  }
  if (!planForm.validity_days || planForm.validity_days < 1) {
    appStore.showError(t('payment.admin.validityRequired'))
    return
  }
  saving.value = true
  try {
    const data = buildPlanPayload()
    if (props.plan) { await adminPaymentAPI.updatePlan(props.plan.id, data) }
    else { await adminPaymentAPI.createPlan(data) }
    appStore.showSuccess(t('common.saved'))
    emit('close')
    emit('saved')
  } catch (err: unknown) { appStore.showError(extractApiErrorMessage(err, t('common.error'))) }
  finally { saving.value = false }
}
</script>
