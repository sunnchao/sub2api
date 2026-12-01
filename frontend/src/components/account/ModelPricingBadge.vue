<template>
  <span
    v-if="status"
    data-testid="model-pricing-badge"
    :data-pricing-source="status.source"
    :title="tooltip"
    class="inline-flex shrink-0 items-center rounded px-1.5 py-0.5 text-[10px] font-medium leading-none"
    :class="badgeClass"
  >
    {{ label }}
  </span>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { ModelPricingStatusItem } from '@/api/admin/channels'
import { formatScaled } from '@/utils/pricing'

const props = defineProps<{
  status?: ModelPricingStatusItem
}>()

const { t } = useI18n()

const PER_MILLION = 1_000_000

const badgeClass = computed(() => {
  switch (props.status?.source) {
    case 'group':
    case 'channel':
      return 'bg-emerald-50 text-emerald-700 dark:bg-emerald-900/30 dark:text-emerald-300'
    case 'default':
      return 'bg-gray-200/80 text-gray-600 dark:bg-dark-500 dark:text-gray-300'
    default:
      return 'bg-amber-100 text-amber-800 dark:bg-amber-900/40 dark:text-amber-300'
  }
})

const label = computed(() => {
  switch (props.status?.source) {
    case 'group':
      return t('admin.accounts.modelPricingStatus.badgeGroup')
    case 'channel':
      return t('admin.accounts.modelPricingStatus.badgeChannel')
    case 'default':
      return t('admin.accounts.modelPricingStatus.badgeDefault')
    case 'partial':
      return t('admin.accounts.modelPricingStatus.badgePartial')
    default:
      return t('admin.accounts.modelPricingStatus.badgeMissing')
  }
})

const priceDetail = computed(() => {
  const s = props.status
  if (!s || !s.configured) return ''
  if (s.billing_mode && s.billing_mode !== 'token') {
    if (s.per_request_price == null) return ''
    return formatScaled(s.per_request_price, 1, 2)
  }
  const input = formatScaled(s.input_price ?? null, PER_MILLION, 2)
  const output = formatScaled(s.output_price ?? null, PER_MILLION, 2)
  return `${input} / ${output} /M`
})

const tooltip = computed(() => {
  const s = props.status
  if (!s) return ''
  switch (s.source) {
    case 'group':
      return t('admin.accounts.modelPricingStatus.tooltipGroup', { price: priceDetail.value })
    case 'channel':
      return t('admin.accounts.modelPricingStatus.tooltipChannel', { price: priceDetail.value })
    case 'default':
      return t('admin.accounts.modelPricingStatus.tooltipDefault', { price: priceDetail.value })
    case 'partial':
      return t('admin.accounts.modelPricingStatus.tooltipPartial')
    default:
      return t('admin.accounts.modelPricingStatus.tooltipMissing')
  }
})
</script>
