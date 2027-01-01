<template>
  <div class="space-y-5 text-sm text-gray-800 dark:text-gray-100">
    <div class="card flex flex-wrap items-end gap-3 p-4">
      <label class="min-w-[220px] flex-1 space-y-1">
        <span class="block text-xs text-gray-500 dark:text-gray-400">{{
          t('benefit.timedOpen.stats.selectCampaign')
        }}</span>
        <select v-model.number="selectedCampaignId" class="input" @change="load">
          <option v-if="!campaigns.length" :value="0">{{ t('benefit.timedOpen.stats.noCampaigns') }}</option>
          <option v-for="c in campaigns" :key="c.id" :value="c.id">
            #{{ c.id }} {{ c.spec?.name || '—' }} ({{ t('benefit.' + c.status) }})
          </option>
        </select>
      </label>
      <label class="space-y-1">
        <span class="block text-xs text-gray-500 dark:text-gray-400">{{
          t('benefit.timedOpen.stats.from')
        }}</span>
        <input v-model="fromDate" type="date" class="input" />
      </label>
      <label class="space-y-1">
        <span class="block text-xs text-gray-500 dark:text-gray-400">{{
          t('benefit.timedOpen.stats.to')
        }}</span>
        <input v-model="toDate" type="date" class="input" />
      </label>
      <button type="button" class="btn btn-secondary" :disabled="loading || !selectedCampaignId" @click="load">
        {{ t('benefit.refresh') }}
      </button>
    </div>

    <template v-if="stats">
      <div class="grid gap-4 lg:grid-cols-2">
        <section class="card space-y-3 border-l-4 border-l-emerald-500 p-4">
          <h3 class="font-semibold text-emerald-700 dark:text-emerald-300">
            {{ t('benefit.timedOpen.stats.grantedTitle') }}
          </h3>
          <div class="grid grid-cols-2 gap-3 tabular-nums sm:grid-cols-3">
            <div>
              <div class="text-xs text-gray-500">{{ t('benefit.timedOpen.stats.requests') }}</div>
              <strong class="text-lg">{{ stats.summary.granted_requests.toLocaleString() }}</strong>
            </div>
            <div>
              <div class="text-xs text-gray-500">{{ t('benefit.timedOpen.stats.users') }}</div>
              <strong class="text-lg">{{ stats.summary.granted_users.toLocaleString() }}</strong>
            </div>
            <div>
              <div class="text-xs text-gray-500">{{ t('benefit.timedOpen.stats.actualUSD') }}</div>
              <strong class="text-lg">${{ stats.summary.granted_actual_usd.toFixed(4) }}</strong>
            </div>
            <div>
              <div class="text-xs text-gray-500">{{ t('benefit.timedOpen.stats.originalUSD') }}</div>
              <strong class="text-lg">${{ stats.summary.granted_original_usd.toFixed(4) }}</strong>
            </div>
            <div class="col-span-2">
              <div class="text-xs text-gray-500">{{ t('benefit.timedOpen.stats.tokens') }}</div>
              <strong class="text-lg">{{ stats.summary.granted_tokens.toLocaleString() }}</strong>
            </div>
          </div>
        </section>

        <section class="card space-y-3 border-l-4 border-l-slate-400 p-4">
          <h3 class="font-semibold text-slate-700 dark:text-slate-300">
            {{ t('benefit.timedOpen.stats.baselineTitle') }}
          </h3>
          <div class="grid grid-cols-2 gap-3 tabular-nums sm:grid-cols-3">
            <div>
              <div class="text-xs text-gray-500">{{ t('benefit.timedOpen.stats.requests') }}</div>
              <strong class="text-lg">{{ stats.summary.baseline_requests.toLocaleString() }}</strong>
            </div>
            <div>
              <div class="text-xs text-gray-500">{{ t('benefit.timedOpen.stats.users') }}</div>
              <strong class="text-lg">{{ stats.summary.baseline_users.toLocaleString() }}</strong>
            </div>
            <div>
              <div class="text-xs text-gray-500">{{ t('benefit.timedOpen.stats.actualUSD') }}</div>
              <strong class="text-lg">${{ stats.summary.baseline_actual_usd.toFixed(4) }}</strong>
            </div>
          </div>
        </section>
      </div>

      <section class="card overflow-x-auto">
        <div class="border-b border-gray-100 px-4 py-3 font-semibold dark:border-dark-700">
          {{ t('benefit.timedOpen.stats.windowTable') }}
          <span v-if="stats.summary.group_name" class="ml-2 text-xs font-normal text-gray-500">
            · {{ stats.summary.group_name }}
          </span>
        </div>
        <table class="w-full whitespace-nowrap text-left text-xs tabular-nums">
          <thead class="bg-gray-50 text-gray-500 dark:bg-dark-800 dark:text-gray-300">
            <tr>
              <th class="p-3">{{ t('benefit.timedOpen.drawer.date') }}</th>
              <th class="p-3">{{ t('benefit.timedOpen.stats.windowTime') }} ({{ timezone }})</th>
              <th class="p-3">{{ t('benefit.status') }}</th>
              <th class="p-3">{{ t('benefit.timedOpen.stats.grantedCol') }}</th>
              <th class="p-3">{{ t('benefit.timedOpen.stats.baselineCol') }}</th>
            </tr>
          </thead>
          <tbody class="divide-y divide-gray-100 dark:divide-dark-700">
            <tr v-for="w in stats.windows" :key="w.window_id">
              <td class="p-3 font-medium">{{ w.schedule_date }}</td>
              <td class="p-3">
                {{ formatDateTimeShort(w.starts_at, timezone) }} – {{ formatDateTimeShort(w.ends_at, timezone) }}
              </td>
              <td class="p-3">
                {{
                  w.status === 'cancelled'
                    ? t('benefit.timedOpen.drawer.statusCancelled')
                    : t('benefit.timedOpen.drawer.statusScheduled')
                }}
              </td>
              <td class="p-3 font-medium text-emerald-700 dark:text-emerald-300">
                {{ w.granted_requests }} / {{ w.granted_users }} / ${{ w.granted_actual_usd.toFixed(4) }} /
                {{ w.granted_tokens.toLocaleString() }}
              </td>
              <td class="p-3 text-gray-600 dark:text-gray-300">
                {{ w.baseline_requests }} / {{ w.baseline_users }} / ${{ w.baseline_actual_usd.toFixed(4) }}
              </td>
            </tr>
          </tbody>
        </table>
        <div v-if="!stats.windows.length" class="p-6 text-center text-gray-500">
          {{ t('benefit.timedOpen.stats.emptyWindows') }}
        </div>
      </section>
    </template>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useAppStore } from '@/stores/app'
import { addDaysToDateKey, formatDateTimeShort, localDateKey } from '@/utils/timedOpen'
import {
  getTimedOpenStats,
  marketing,
  type Definition,
  type TimedOpenCampaignSpec,
  type TimedOpenStatsResponse
} from '@/api/benefits'

const props = defineProps<{
  initialCampaignId?: number
}>()

const { t } = useI18n()
const app = useAppStore()

const campaigns = ref<Definition<TimedOpenCampaignSpec>[]>([])
const selectedCampaignId = ref(0)
const loading = ref(false)
const stats = ref<TimedOpenStatsResponse | null>(null)

const timezone = computed(() => {
  const campaign = campaigns.value.find((row) => row.id === selectedCampaignId.value)
  return campaign?.published?.timezone || campaign?.spec?.timezone || 'Asia/Shanghai'
})
const fromDate = ref('')
const toDate = ref('')

const defaultRange = computed(() => {
  const today = localDateKey(Date.now(), timezone.value)
  return { from: addDaysToDateKey(today, -13), to: addDaysToDateKey(today, 1) }
})
watch(
  defaultRange,
  (range, previous) => {
    if (previous && (fromDate.value !== previous.from || toDate.value !== previous.to)) return
    fromDate.value = range.from
    toDate.value = range.to
  },
  { immediate: true, flush: 'sync' }
)

async function loadCampaigns() {
  try {
    campaigns.value = await marketing<Definition<TimedOpenCampaignSpec>>('campaigns', undefined, 0, {
      type: 'group_timed_open'
    })
    if (props.initialCampaignId && campaigns.value.some((c) => c.id === props.initialCampaignId)) {
      selectedCampaignId.value = props.initialCampaignId
    } else if (!selectedCampaignId.value && campaigns.value.length) {
      selectedCampaignId.value = campaigns.value[0].id
    }
    if (selectedCampaignId.value) await load()
  } catch (err) {
    app.showError((err as Error)?.message || t('benefit.error'))
  }
}

async function load() {
  if (!selectedCampaignId.value) return
  loading.value = true
  try {
    stats.value = await getTimedOpenStats(selectedCampaignId.value, fromDate.value, toDate.value)
  } catch (err) {
    app.showError((err as Error)?.message || t('benefit.error'))
  } finally {
    loading.value = false
  }
}

watch(
  () => props.initialCampaignId,
  (id) => {
    if (id && id !== selectedCampaignId.value) {
      selectedCampaignId.value = id
      void load()
    }
  }
)

onMounted(loadCampaigns)
</script>
