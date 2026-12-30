<template>
  <section v-if="visible" class="card space-y-3 p-4 text-sm text-gray-700 dark:text-gray-200">
    <router-link class="font-semibold text-primary-600 dark:text-primary-400" to="/benefits"
      >{{ t('benefit.title') }} →</router-link
    >
    <p v-if="order">{{ t('benefit.' + orderBenefitState(order)) }}</p>
    <div v-if="summary" class="grid grid-cols-2 gap-3 tabular-nums sm:grid-cols-4">
      <div v-for="key in summaryFields" :key="key">
        <div class="text-xs text-gray-500 dark:text-gray-400">{{ t('benefit.' + key) }}</div>
        <strong class="text-lg">{{
          (summary[key] || 0).toLocaleString(undefined, { maximumFractionDigits: 8 })
        }}</strong>
      </div>
    </div>
    <details v-if="usage.length || offset" :open="expanded">
      <summary class="cursor-pointer font-medium">{{ t('benefit.usage') }}</summary>
      <div class="overflow-x-auto">
        <table class="w-full whitespace-nowrap text-left tabular-nums">
          <thead>
            <tr>
              <th v-for="field in fields" :key="field" class="p-2 text-xs text-gray-500">
                {{ t('benefit.' + field) }}
              </th>
            </tr>
          </thead>
          <tbody>
            <tr
              v-for="row in usage"
              :key="row.request_id"
              class="border-t border-gray-100 dark:border-dark-700"
            >
              <td class="p-2">{{ benefitDate(row.created_at) }}</td>
              <td>{{ row.model }}</td>
              <td>{{ row.input || '—' }}</td>
              <td>{{ row.cache_write || '—' }}</td>
              <td>{{ row.cache_read || '—' }}</td>
              <td>{{ row.output || '—' }}</td>
              <td>{{ row.consumed.toLocaleString() }}</td>
              <td>{{ row.original_usd }}</td>
              <td>{{ row.saved_usd }}</td>
              <td>{{ Number((row.original_usd - row.saved_usd).toFixed(12)) }}</td>
              <td>
                {{
                  t(
                    'benefit.' +
                      (row.state === 'settled' && row.saved_usd === row.original_usd ? 'benefit' : row.source)
                  )
                }}
              </td>
              <td>{{ t('benefit.' + row.state) }}</td>
              <td>{{ row.request_id }}</td>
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
const props = defineProps<{ kind: 'order' | 'summary' | 'usage'; orderId?: number; expanded?: boolean }>()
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
]
const order = ref<BenefitOrder>(),
  summary = ref<Record<string, number>>(),
  usage = ref<BenefitUsage[]>([]),
  offset = ref(0)
const visible = computed(
  () => order.value || usage.value.length > 0 || offset.value > 0 || summary.value?.used != null
)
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
