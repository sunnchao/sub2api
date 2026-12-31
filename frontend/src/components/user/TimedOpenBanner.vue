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
        v-for="{ item, view, eligibility } in highlighted"
        :key="item.campaign_id"
        class="flex min-w-0 flex-col justify-between gap-2 rounded-xl border border-gray-100 bg-gray-50/70 p-3 dark:border-dark-700 dark:bg-dark-800/60"
      >
        <div class="space-y-1">
          <div class="flex flex-wrap items-center gap-2">
            <span class="font-semibold text-gray-900 dark:text-white">{{ item.group_name }}</span>
            <span
              data-test="timed-open-banner-status"
              class="rounded-md px-1.5 py-0.5 text-[11px] font-medium"
              :class="statusClass(view.effectiveStatus)"
            >
              {{ statusLabel(view) }}
            </span>
            <span class="rounded bg-gray-200/70 px-1.5 py-0.5 text-[10px] font-medium text-gray-700 dark:bg-dark-700 dark:text-gray-300">
              {{ t('benefit.timedOpen.rateOriginalPrice', { rate: item.rate_multiplier }) }}
            </span>
          </div>
          <p class="text-xs text-gray-600 dark:text-gray-300">
            {{ t('benefit.timedOpen.originalPriceNote') }}
          </p>
          <p
            v-if="view.effectiveStatus === 'blind_box'"
            class="text-xs font-medium text-purple-700 dark:text-purple-300"
          >
            {{ t('benefit.timedOpen.blindBoxHint') }}
          </p>
          <p
            v-else-if="view.effectiveStatus === 'prewarm'"
            class="text-xs font-medium tabular-nums text-sky-700 dark:text-sky-300"
          >
            {{ t('benefit.timedOpen.startsAtShort', { time: formatDateTimeShort(item.starts_at, item.timezone) }) }}
          </p>
          <p
            v-else-if="countdownText(view)"
            class="text-xs font-medium tabular-nums"
            :class="
              view.countdownKind === 'close'
                ? 'text-emerald-700 dark:text-emerald-300'
                : 'text-amber-700 dark:text-amber-300'
            "
          >
            {{ countdownText(view) }}
          </p>
          <p
            v-else-if="view.effectiveStatus === 'closed_today' && view.nextFutureOpen"
            class="text-xs font-medium tabular-nums text-gray-600 dark:text-gray-300"
          >
            {{ formatNextOpen(view.nextFutureOpen) }}
          </p>
          <p
            v-else-if="view.effectiveStatus === 'closed_today' && !view.hasTodayWindows"
            class="text-xs text-gray-500 dark:text-gray-400"
          >
            {{ t('benefit.timedOpen.noWindowToday') }}
          </p>
        </div>
        <div class="flex min-w-0 flex-wrap items-center gap-2">
          <template v-if="item.already_permanent">
            <span
              data-test="timed-open-banner-permanent"
              class="rounded bg-blue-50 px-1.5 py-0.5 text-[11px] font-medium text-blue-700 dark:bg-blue-900/30 dark:text-blue-300"
            >
              {{ t('benefit.timedOpen.alreadyPermanent') }}
            </span>
            <router-link
              v-if="item.can_bind_now"
              :to="{ path: '/keys', query: { timed_open_group: String(item.group_id) } }"
              data-test="timed-open-banner-bind-cta"
              class="btn px-3 py-1 text-xs"
              :class="item.bound_key_names?.length ? 'btn-secondary' : 'btn-primary'"
            >
              {{
                item.bound_key_names?.length
                  ? t('benefit.timedOpen.manageBind')
                  : t('benefit.timedOpen.bindNow')
              }}
            </router-link>
          </template>
          <div
            v-else-if="!item.eligible"
            data-test="timed-open-banner-ineligible"
            class="min-w-0 flex-1 space-y-0.5 text-xs text-amber-700 dark:text-amber-300"
          >
            <p
              v-for="chk in eligibility.failedChecks"
              :key="chk.code"
              data-test="timed-open-banner-ineligible-item"
              :data-check-code="chk.code"
              class="flex min-w-0 items-start gap-1.5 leading-snug"
            >
              <span class="mt-1.5 h-1.5 w-1.5 shrink-0 rounded-full bg-amber-500 dark:bg-amber-400"></span>
              <span class="min-w-0 flex-1 break-words tabular-nums">{{ chk.text }}</span>
            </p>
          </div>
          <router-link
            v-else-if="item.can_bind_now"
            :to="{ path: '/keys', query: { timed_open_group: String(item.group_id) } }"
            data-test="timed-open-banner-bind-cta"
            class="btn px-3 py-1 text-xs"
            :class="item.bound_key_names?.length ? 'btn-secondary' : 'btn-primary'"
          >
            {{
              item.bound_key_names?.length
                ? t('benefit.timedOpen.manageBind')
                : t('benefit.timedOpen.bindNow')
            }}
          </router-link>
          <span
            v-else-if="view.effectiveStatus === 'prewarm'"
            class="text-xs text-gray-500 dark:text-gray-400"
          >
            {{ t('benefit.timedOpen.prewarmBindHint') }}
          </span>
          <span
            v-else-if="!item.allow_prebind"
            class="text-xs text-gray-500 dark:text-gray-400"
          >
            {{ t('benefit.timedOpen.prebindClosedNote') }}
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
import {
  formatCountdownDuration,
  formatDateTimeShort,
  resolveTimedOpenViewState,
  type TimedOpenEffectiveStatus,
  type TimedOpenNextOpenInfo,
  type TimedOpenViewState
} from '@/utils/timedOpen'
import { resolveTimedOpenEligibilitySummary } from '@/utils/timedOpenEligibility'

const { t, te } = useI18n()
const items = ref<UserTimedOpenItem[]>([])
const nowMs = ref(Date.now())
let timer: ReturnType<typeof setInterval> | null = null

const highlighted = computed(() => {
  const labels = {
    prevDay: t('benefit.timedOpen.windowPrevDay'),
    nextDay: t('benefit.timedOpen.windowNextDay')
  }
  const i18nFns = { t, te }
  return items.value
    .map((item) => ({
      item,
      view: resolveTimedOpenViewState(item, nowMs.value, labels),
      eligibility: resolveTimedOpenEligibilitySummary(item, i18nFns)
    }))
    .filter(({ view }) => view.effectiveStatus !== 'ended')
    .slice(0, 4)
})

function statusLabel(view: TimedOpenViewState): string {
  if (view.effectiveStatus === 'closed_today') {
    return view.hasTodayWindows
      ? t('benefit.timedOpen.statusClosedToday')
      : t('benefit.timedOpen.statusNoWindowToday')
  }
  const map: Record<TimedOpenEffectiveStatus, string> = {
    open: t('benefit.timedOpen.statusOpen'),
    upcoming: t('benefit.timedOpen.statusUpcoming'),
    blind_box: t('benefit.timedOpen.statusBlindBox'),
    prewarm: t('benefit.timedOpen.statusPrewarm'),
    closed_today: t('benefit.timedOpen.statusClosedToday'),
    ended: t('benefit.timedOpen.statusEnded')
  }
  return map[view.effectiveStatus] || view.effectiveStatus
}

function statusClass(status: TimedOpenEffectiveStatus): string {
  if (status === 'open') return 'bg-emerald-100 text-emerald-700 dark:bg-emerald-900/40 dark:text-emerald-300'
  if (status === 'blind_box') return 'bg-purple-100 text-purple-700 dark:bg-purple-900/40 dark:text-purple-300'
  if (status === 'upcoming') return 'bg-amber-100 text-amber-700 dark:bg-amber-900/40 dark:text-amber-300'
  if (status === 'prewarm') return 'bg-sky-100 text-sky-700 dark:bg-sky-900/40 dark:text-sky-300'
  return 'bg-gray-100 text-gray-600 dark:bg-dark-700 dark:text-gray-300'
}

function countdownText(view: TimedOpenViewState): string {
  if (!view.countdownKind || view.countdownMs <= 0) return ''
  const formatted = formatCountdownDuration(view.countdownMs)
  return view.countdownKind === 'close'
    ? t('benefit.timedOpen.countdownClose', { time: formatted })
    : t('benefit.timedOpen.countdownOpen', { time: formatted })
}

function formatNextOpen(next: TimedOpenNextOpenInfo): string {
  return next.isTomorrow
    ? t('benefit.timedOpen.nextOpenTomorrow', { time: next.timeLabel })
    : t('benefit.timedOpen.nextOpenDate', { date: next.dateLabel, time: next.timeLabel })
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
