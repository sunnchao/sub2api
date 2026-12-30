<template>
  <section v-if="visible" class="card min-w-0 space-y-3 p-4 text-sm text-gray-700 dark:text-gray-200">
    <router-link v-if="showLink" class="font-semibold text-primary-600 dark:text-primary-400" to="/benefits"
      >{{ t('benefit.title') }} →</router-link
    >
    <p v-if="order">{{ t('benefit.' + orderBenefitState(order)) }}</p>
    <div v-if="summary" class="grid grid-cols-2 gap-3 tabular-nums sm:grid-cols-4">
      <div v-for="key in summaryFields" :key="key">
        <div class="text-xs text-gray-500 dark:text-gray-400">{{ t('benefit.' + key) }}</div>
        <strong class="text-lg">{{
          (summary[key] || 0).toLocaleString(undefined, { maximumFractionDigits: 12 })
        }}</strong>
      </div>
    </div>
    <details v-if="usage.length || offset" :open="expanded">
      <summary class="cursor-pointer font-medium">{{ t('benefit.usage') }}</summary>
      <div class="mt-2 overflow-x-auto">
        <table class="block w-full text-left tabular-nums min-[1800px]:table min-[1800px]:whitespace-nowrap">
          <thead class="hidden min-[1800px]:table-header-group">
            <tr>
              <th v-for="field in fields" :key="field" class="px-3 py-2 text-xs text-gray-500 dark:text-gray-400">
                {{ t('benefit.' + field) }}
              </th>
            </tr>
          </thead>
          <tbody class="block min-[1800px]:table-row-group">
            <tr
              v-for="row in usageRows"
              :key="row.request_id"
              class="grid grid-cols-2 gap-x-3 gap-y-2 border-t border-gray-100 py-3 dark:border-dark-700 sm:grid-cols-4 sm:gap-4 min-[1350px]:grid-cols-8 min-[1800px]:table-row"
            >
              <td
                v-for="field in fields"
                :key="field"
                :data-field="field"
                class="min-w-0 break-words min-[1800px]:px-3 min-[1800px]:py-2"
                :class="{
                  'col-span-2': field === 'created_at' || field === 'model' || field === 'request_id',
                  'font-medium': field === 'model' || field === 'source',
                  'select-all break-all whitespace-normal font-mono text-xs min-[1800px]:min-w-[12rem] min-[1800px]:max-w-[22rem]': field === 'request_id'
                }"
              >
                <span class="block font-sans text-xs font-normal text-gray-500 dark:text-gray-400 min-[1800px]:hidden">
                  {{ t('benefit.' + field) }}
                </span>
                {{ row[field] }}
              </td>
            </tr>
          </tbody>
        </table>
      </div>
      <div v-if="offset || usage.length === 100" class="flex gap-2">
        <button class="btn btn-secondary" :disabled="offset === 0" @click="page(offset - 100)">
          {{ t('benefit.previous') }}</button
        ><button class="btn btn-secondary" :disabled="usage.length < 100" @click="page(offset + 100)">
          {{ t('benefit.next') }}
        </button>
      </div>
    </details>
  </section>
</template>
<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import {
  benefits,
  benefitDate,
  orderBenefitState,
  type BenefitOrder,
  type BenefitUsage
} from '@/api/benefits'
import { formatBenefitUSD, usageBillingLabelKey } from '@/utils/usageBenefit'

const props = withDefaults(defineProps<{
  kind: 'order' | 'summary' | 'usage'
  orderId?: number
  expanded?: boolean
  showLink?: boolean
}>(), { showLink: true })
const { t } = useI18n()
const summaryFields = ['available', 'used', 'held', 'saved']
const fields = [
  'created_at',
  'model',
  'input',
  'cache_write',
  'cache_read',
  'output',
  'consumed',
  'original',
  'saved',
  'net',
  'source',
  'state',
  'request_id'
] as const
const order = ref<BenefitOrder>(),
  summary = ref<Record<string, number>>(),
  usage = ref<BenefitUsage[]>([]),
  offset = ref(0)
const visible = computed(
  () => order.value || usage.value.length > 0 || offset.value > 0 || summary.value?.used != null
)
const usageRows = computed(() => usage.value.map(row => {
  const settled = row.state === 'settled'
  const source = settled && row.consumed > 0
    ? t(usageBillingLabelKey({
        benefit_tokens: row.consumed,
        benefit_funding_source: row.benefit_funding_source,
        billing_type: 0
      }))
    : '—'
  return {
    created_at: benefitDate(row.created_at),
    model: row.model,
    input: row.input ?? '—',
    cache_write: row.cache_write ?? '—',
    cache_read: row.cache_read ?? '—',
    output: row.output ?? '—',
    consumed: settled ? row.consumed.toLocaleString() : '—',
    original: settled ? formatBenefitUSD(row.original_usd) : '—',
    saved: settled ? formatBenefitUSD(row.saved_usd) : '—',
    net: settled ? formatBenefitUSD(row.actual_cost ?? row.original_usd - row.saved_usd) : '—',
    source,
    state: t('benefit.' + row.state),
    request_id: row.request_id
  }
}))

async function page(start: number) {
  usage.value = await benefits<BenefitUsage>('usage', undefined, start)
  offset.value = start
}
watch(
  () => props.orderId,
  async (id, _, cleanup) => {
    let disposed = false
    let timer: ReturnType<typeof setTimeout>
    cleanup(() => {
      disposed = true
      clearTimeout(timer)
    })
    let attempts = 0
    async function refresh() {
      try {
        if (props.kind === 'order' && id) {
          const [row] = await benefits<BenefitOrder>('orders', id)
          if (disposed) return
          order.value = row
          if (
            row &&
            ['ready', 'pending', 'processing', 'failed', 'refund_hold'].includes(row.state) &&
            attempts++ < 15
          )
            timer = setTimeout(refresh, 2500)
        } else if (props.kind === 'summary')
          summary.value = (await benefits<Record<string, number>>('summary'))[0]
        else if (props.kind === 'usage') await page(0)
      } catch {
        /* Optional panel on an older server. */
      }
    }
    await refresh()
  },
  { immediate: true }
)
</script>
