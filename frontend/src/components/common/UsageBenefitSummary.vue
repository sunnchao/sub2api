<template>
  <div class="flex flex-wrap items-center justify-between gap-x-6 gap-y-2 text-sm tabular-nums text-gray-700 dark:text-gray-200">
    <div>
      <p class="font-medium">{{ title }}</p>
      <div class="mt-1 flex flex-wrap gap-x-3 gap-y-1 text-xs text-amber-700 dark:text-amber-300">
        <span v-for="source in sources" :key="source.label">
          {{ t(source.label) }} × {{ source.count.toLocaleString() }}
        </span>
      </div>
    </div>
    <dl class="grid grid-cols-2 gap-x-5 gap-y-2 sm:grid-cols-4">
      <div v-for="item in amounts" :key="item.label">
        <dt class="text-xs text-gray-500 dark:text-gray-400">{{ t(item.label) }}</dt>
        <dd class="mt-0.5 whitespace-nowrap font-medium">{{ item.value }}</dd>
      </div>
    </dl>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { BenefitSummary } from '@/types'
import { formatBenefitUSD } from '@/utils/usageBenefit'

const props = defineProps<{ title: string; summary: BenefitSummary }>()
const { t } = useI18n()
const sources = computed(() => [
  { label: 'usage.billingSourceBenefit', count: props.summary.only_requests },
  { label: 'usage.billingSourceBenefitBalance', count: props.summary.balance_requests },
  { label: 'usage.billingSourceBenefitSubscription', count: props.summary.subscription_requests },
  { label: 'usage.billingSourceBenefitUnknown', count: props.summary.unknown_requests },
].filter(source => source.count > 0))
const amounts = computed(() => [
  { label: 'benefit.consumed', value: props.summary.tokens.toLocaleString() },
  { label: 'benefit.before', value: '$' + formatBenefitUSD(props.summary.original_usd) },
  { label: 'benefit.saving', value: '$' + formatBenefitUSD(props.summary.saved_usd) },
  { label: 'benefit.netCharge', value: '$' + formatBenefitUSD(props.summary.net_usd) },
])
</script>
