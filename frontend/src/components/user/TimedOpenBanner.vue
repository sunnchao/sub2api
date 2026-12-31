<template>
  <section
    v-if="highlighted.length"
    data-test="timed-open-banner"
    class="card min-w-0 space-y-3 border-l-4 border-l-emerald-500 p-4 text-sm text-gray-800 dark:text-gray-100"
  >
    <div class="flex flex-wrap items-center justify-between gap-2">
      <div class="flex items-center gap-2 font-semibold text-gray-900 dark:text-white">
        <span class="inline-block h-2 w-2 rounded-full bg-emerald-500"></span>
        <span>{{ t('benefit.timedOpen.title') }}</span>
      </div>
      <router-link
        to="/benefits?tab=timed-open"
        class="text-xs font-medium text-primary-600 hover:underline dark:text-primary-400"
      >
        {{ t('benefit.timedOpen.viewDetails') }} →
      </router-link>
    </div>

    <div class="grid gap-3 md:grid-cols-2">
      <article
        v-for="item in highlighted"
        :key="item.campaign_id"
        class="flex min-w-0 flex-col justify-between gap-2 rounded-xl border border-gray-100 bg-gray-50/70 p-3 dark:border-dark-700 dark:bg-dark-800/60"
      >
        <div class="space-y-1">
          <div class="flex flex-wrap items-center gap-2">
            <span class="font-semibold text-gray-900 dark:text-white">{{ item.group_name }}</span>
            <span
              class="rounded-md px-1.5 py-0.5 text-[11px] font-medium"
              :class="statusClass(item.status)"
            >
              {{ statusLabel(item.status) }}
            </span>
            <span class="rounded bg-gray-200/70 px-1.5 py-0.5 text-[10px] font-medium text-gray-700 dark:bg-dark-700 dark:text-gray-300">
              {{ t('benefit.timedOpen.rateLabel', { rate: item.rate_multiplier }) }}
            </span>
          </div>
          <p class="text-xs text-gray-600 dark:text-gray-300">
            {{ t('benefit.timedOpen.originalPriceNote') }}
          </p>
          <p
            v-if="item.blind_box && item.status !== 'open'"
            class="text-xs font-medium text-amber-700 dark:text-amber-300"
          >
            {{ t('benefit.timedOpen.blindBoxHint') }}
          </p>
          <p v-else-if="countdownText(item)" class="text-xs font-medium tabular-nums text-emerald-700 dark:text-emerald-300">
            {{ countdownText(item) }}
          </p>
        </div>
        <div class="flex flex-wrap items-center gap-2">
          <router-link
            v-if="item.can_bind_now"
            :to="{ path: '/keys', query: { timed_open_group: String(item.group_id) } }"
            class="btn btn-primary px-3 py-1 text-xs"
          >
            {{ t('benefit.timedOpen.bindNow') }}
          </router-link>
          <span v-else-if="item.already_permanent" class="text-xs text-gray-500">
            {{ t('benefit.timedOpen.alreadyPermanent') }}
          </span>
          <span v-else-if="!item.eligible" class="text-xs text-amber-700 dark:text-amber-300">
            {{ reasonLabel(item.ineligible_reason) }}
          </span>
        </div>
      </article>
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { getUserTimedOpenCampaigns, type UserTimedOpenItem } from '@/api/benefits'

const { t, te } = useI18n()
const items = ref<UserTimedOpenItem[]>([])
const nowMs = ref(Date.now())
let timer: ReturnType<typeof setInterval> | null = null

const highlighted = computed(() =>
  items.value.filter((i) => i.status !== 'ended').slice(0, 4)
)

function statusLabel(status: UserTimedOpenItem['status']): string {
  const map: Record<UserTimedOpenItem['status'], string> = {
    open: t('benefit.timedOpen.statusOpen'),
    upcoming: t('benefit.timedOpen.statusUpcoming'),
    blind_box: t('benefit.timedOpen.statusBlindBox'),
    prewarm: t('benefit.timedOpen.statusPrewarm'),
    closed_today: t('benefit.timedOpen.statusClosedToday'),
    ended: t('benefit.timedOpen.statusEnded')
  }
  return map[status] || status
}

function statusClass(status: UserTimedOpenItem['status']): string {
  if (status === 'open') return 'bg-emerald-100 text-emerald-700 dark:bg-emerald-900/40 dark:text-emerald-300'
  if (status === 'blind_box') return 'bg-purple-100 text-purple-700 dark:bg-purple-900/40 dark:text-purple-300'
  if (status === 'upcoming' || status === 'prewarm') {
    return 'bg-amber-100 text-amber-700 dark:bg-amber-900/40 dark:text-amber-300'
  }
  return 'bg-gray-100 text-gray-600 dark:bg-dark-700 dark:text-gray-300'
}

function reasonLabel(reason?: string): string {
  if (reason && te('benefit.timedOpen.reasons.' + reason)) {
    return t('benefit.timedOpen.reasons.' + reason)
  }
  return t('benefit.timedOpen.reasons.default')
}

function formatDuration(ms: number): string {
  const sec = Math.max(0, Math.floor(ms / 1000))
  const h = Math.floor(sec / 3600)
  const m = Math.floor((sec % 3600) / 60)
  const s = sec % 60
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${pad(h)}:${pad(m)}:${pad(s)}`
}

function countdownText(item: UserTimedOpenItem): string {
  // Never compute or show countdown to opening in blind-box mode before open.
  if (item.blind_box && item.status !== 'open') return ''
  if (item.status === 'open' && item.current_window_ends_at) {
    const diff = Date.parse(item.current_window_ends_at) - nowMs.value
    if (diff > 0) return t('benefit.timedOpen.countdownClose', { time: formatDuration(diff) })
  }
  if ((item.status === 'upcoming' || item.status === 'prewarm') && item.next_window_starts_at) {
    const diff = Date.parse(item.next_window_starts_at) - nowMs.value
    if (diff > 0) return t('benefit.timedOpen.countdownOpen', { time: formatDuration(diff) })
  }
  return ''
}

onMounted(async () => {
  try {
    items.value = (await getUserTimedOpenCampaigns()) || []
    if (items.value.length > 0) {
      timer = setInterval(() => {
        nowMs.value = Date.now()
      }, 1000)
    }
  } catch {
    items.value = []
  }
})

onUnmounted(() => {
  if (timer) clearInterval(timer)
})
</script>
