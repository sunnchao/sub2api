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

      <div class="grid grid-cols-2 gap-4">
        <div>
          <label class="input-label">{{ t('payment.admin.planName') }} <span class="text-red-500">*</span></label>
          <input v-model="planForm.name" type="text" class="input" data-testid="plan-name-input" required />
        </div>
        <div>
          <label class="input-label">{{ t('payment.admin.group') }} <span class="text-red-500">*</span></label>
          <Select
            v-model="planForm.group_id"
            :options="groupOptions"
            :disabled="Boolean(selectedTemplate)"
            :placeholder="t('payment.admin.selectGroup')"
            class="w-full"
          >
            <template #selected="{ option }">
              <span v-if="option?.platform" :class="platformTextClass(String(option.platform))">{{ option.label }}</span>
              <span v-else>{{ option?.label || t('payment.admin.selectGroup') }}</span>
            </template>
            <template #option="{ option, selected }">
              <span class="flex-1 truncate text-left" :class="option.platform ? platformTextClass(String(option.platform)) : ''">{{ option.label }}</span>
              <Icon v-if="selected" name="check" size="sm" class="text-primary-500" :stroke-width="2" />
            </template>
          </Select>
        </div>
      </div>

      <!-- Group / Template Info Preview -->
      <div v-if="selectedGroupInfo" class="rounded-lg border border-gray-200 bg-gray-50 p-3 dark:border-dark-600 dark:bg-dark-800">
        <div class="mb-2 flex flex-wrap items-center gap-2">
          <GroupBadge :name="selectedGroupInfo.name" :platform="selectedGroupInfo.platform" :rate-multiplier="selectedGroupInfo.rate_multiplier" />
          <span v-if="selectedTemplate" class="badge badge-primary text-xs">{{ selectedTemplate.name }}</span>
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
import { extractApiErrorMessage } from '@/utils/apiError'
import { formatPaymentAmount } from '@/components/payment/currency'
import type { SubscriptionPlan } from '@/types/payment'
import type { AdminGroup } from '@/types'
import type { SubscriptionTemplate } from '@/api/admin/subscriptionTemplates'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Select from '@/components/common/Select.vue'
import Icon from '@/components/icons/Icon.vue'
import GroupBadge from '@/components/common/GroupBadge.vue'
import { platformTextClass } from '@/utils/platformColors'

const props = defineProps<{
  show: boolean
  plan: SubscriptionPlan | null
  groups: AdminGroup[]
  templates?: SubscriptionTemplate[]
  paymentConfig?: AdminPaymentConfig | null
}>()

const emit = defineEmits<{
  close: []
  saved: []
}>()

const { t } = useI18n()
const appStore = useAppStore()

const saving = ref(false)
const planForm = reactive({ name: '', group_id: null as number | null, template_id: null as number | null, description: '', price: 0, original_price: 0, currency: '', validity_days: 30, validity_unit: 'days', sort_order: 0, for_sale: true })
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
  ...activeTemplates.value.map(tpl => ({
    value: tpl.id,
    label: tpl.group ? `${tpl.name} (${tpl.group.name})` : tpl.name,
  })),
])

const selectedTemplate = computed(() => {
  if (!planForm.template_id) return null
  return (props.templates || []).find(tpl => tpl.id === planForm.template_id) || null
})

const groupOptions = computed(() =>
  props.groups
    .filter(g => selectedTemplate.value ? g.id === selectedTemplate.value.group_id : g.subscription_type === 'subscription')
    .map(g => ({
      value: g.id,
      label: `${g.name} — ${g.platform} (${g.rate_multiplier}x)`,
      platform: g.platform,
    })),
)

const selectedGroupInfo = computed(() => {
  if (!planForm.group_id) return null
  return props.groups.find(g => g.id === planForm.group_id) || null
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
    planForm.group_id = selectedTemplate.value.group_id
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
    if (selectedGroupInfo.value && selectedGroupInfo.value.subscription_type !== 'subscription') {
      planForm.group_id = null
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

// Reset form when dialog opens
watch([() => props.show, () => props.plan], ([visible]) => {
  if (!visible) return
  resetAutoFilledFromTemplate()
  if (props.plan) {
    Object.assign(planForm, { name: props.plan.name, group_id: props.plan.group_id, template_id: props.plan.template_id ?? null, description: props.plan.description, price: props.plan.price, original_price: props.plan.original_price || 0, currency: props.plan.currency || '', validity_days: props.plan.validity_days, validity_unit: props.plan.validity_unit || 'days', sort_order: props.plan.sort_order || 0, for_sale: props.plan.for_sale })
    planFeaturesText.value = (props.plan.features || []).join('\n')
  } else {
    Object.assign(planForm, { name: '', group_id: null, template_id: null, description: '', price: 0, original_price: 0, currency: '', validity_days: 30, validity_unit: 'days', sort_order: 0, for_sale: true })
    planFeaturesText.value = ''
  }
}, { immediate: true })

/** Build request payload with snake_case keys matching backend JSON tags */
function buildPlanPayload() {
  const features = planFeaturesText.value.split('\n').map(f => f.trim()).filter(Boolean).join('\n')
  const payload: Record<string, unknown> = {
    name: planForm.name,
    group_id: planForm.group_id,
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
  } else if (props.plan?.template_id) {
    payload.clear_template = true
  }
  return payload
}

async function handleSavePlan() {
  if (!planForm.group_id) {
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
