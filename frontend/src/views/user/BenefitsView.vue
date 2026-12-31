<template>
  <AppLayout>
    <div class="min-w-0 space-y-5 text-sm text-gray-800 dark:text-gray-100">
      <div class="flex flex-wrap items-center justify-between gap-3">
        <div class="flex flex-wrap gap-2">
          <button
            type="button"
            class="btn"
            :class="activeTab === 'packs' ? 'btn-primary' : 'btn-secondary'"
            data-test="benefits-tab-packs"
            @click="switchBenefitTab('packs')"
          >
            {{ t('benefit.timedOpen.tabTokenPacks') }}
          </button>
          <button
            type="button"
            class="btn"
            :class="activeTab === 'timed-open' ? 'btn-primary' : 'btn-secondary'"
            data-test="benefits-tab-timed-open"
            @click="switchBenefitTab('timed-open')"
          >
            {{ t('benefit.timedOpen.tabTimedOpen') }}
            <span
              v-if="timedOpenItems.length"
              class="ml-1 rounded-full bg-white/25 px-1.5 text-[11px] tabular-nums"
            >
              {{ timedOpenItems.length }}
            </span>
          </button>
        </div>
        <div class="flex items-center gap-2.5">
          <span
            v-if="isRefreshingWithData"
            data-test="benefits-refreshing-indicator"
            role="status"
            aria-live="polite"
            class="inline-flex items-center gap-1.5 text-xs text-gray-500 dark:text-gray-400"
          >
            <span class="h-1.5 w-1.5 animate-pulse rounded-full bg-primary-500"></span>
            {{ t('benefit.refreshing') }}
          </span>
          <button
            type="button"
            class="btn btn-secondary"
            data-test="benefits-refresh-btn"
            :disabled="activeTabLoading"
            :aria-busy="activeTabLoading"
            @click="refreshActiveTab"
          >
            <Icon name="refresh" size="sm" :class="activeTabLoading ? 'animate-spin' : ''" />
            <span>{{ t('benefit.refresh') }}</span>
          </button>
        </div>
      </div>

      <template v-if="activeTab === 'timed-open'">
        <div class="space-y-1 text-gray-600 dark:text-gray-300">
          <p class="font-medium text-gray-900 dark:text-white">{{ t('benefit.timedOpen.subtitle') }}</p>
          <p class="text-xs">{{ t('benefit.timedOpen.multiGroupTip') }}</p>
        </div>
        <div
          v-if="showTimedOpenSkeleton"
          data-test="timed-open-skeleton"
          role="status"
          aria-busy="true"
          :aria-label="t('benefit.timedOpen.loading')"
          class="grid gap-4 md:grid-cols-2"
        >
          <span class="sr-only">{{ t('benefit.timedOpen.loading') }}</span>
          <div
            v-for="i in 2"
            :key="i"
            class="card flex min-w-0 flex-col justify-between gap-4 border-t-4 border-t-gray-200 p-5 dark:border-t-dark-700"
          >
            <div class="space-y-3">
              <div class="flex items-start justify-between gap-3">
                <div class="min-w-0 flex-1 space-y-2">
                  <Skeleton width="55%" height="20px" class="rounded" />
                  <Skeleton width="72%" height="14px" class="rounded" />
                </div>
                <Skeleton width="68px" height="22px" class="shrink-0 rounded-md" />
              </div>
              <Skeleton width="88%" height="14px" class="rounded" />
              <Skeleton width="210px" height="24px" class="max-w-full rounded" />
              <div class="space-y-2 rounded-lg bg-gray-50 p-3 dark:bg-dark-800/60">
                <Skeleton width="46%" height="14px" class="rounded" />
                <Skeleton width="78%" height="12px" class="rounded" />
              </div>
              <div class="flex flex-wrap gap-2">
                <Skeleton width="76px" height="20px" class="rounded" />
                <Skeleton width="108px" height="20px" class="rounded" />
              </div>
              <Skeleton width="52%" height="14px" class="rounded" />
            </div>
            <div class="flex items-center justify-between gap-2 border-t border-gray-100 pt-3 dark:border-dark-700">
              <Skeleton width="160px" height="12px" class="rounded" />
              <Skeleton width="108px" height="30px" class="rounded-md" />
            </div>
          </div>
        </div>
        <div
          v-else-if="timedOpenError && !timedOpenItems.length"
          data-test="timed-open-error"
          role="alert"
          class="card flex flex-col items-center justify-center gap-3 p-8 text-center"
        >
          <Icon name="exclamationCircle" size="lg" class="text-red-500 dark:text-red-400" />
          <div class="space-y-1">
            <p class="font-medium text-gray-900 dark:text-white">{{ t('benefit.loadFailed') }}</p>
            <p class="text-xs text-gray-500 dark:text-gray-400">{{ t('benefit.loadFailedHint') }}</p>
          </div>
          <button
            type="button"
            class="btn btn-secondary btn-sm"
            data-test="timed-open-retry-btn"
            @click="loadTimedOpen"
          >
            {{ t('benefit.retryLoad') }}
          </button>
        </div>
        <template v-else-if="timedOpenItems.length">
          <div
            v-if="timedOpenError"
            data-test="timed-open-refresh-error"
            role="alert"
            class="flex flex-wrap items-center justify-between gap-3 rounded-lg border border-red-200 bg-red-50 px-4 py-2.5 text-xs text-red-700 dark:border-red-900/50 dark:bg-red-900/20 dark:text-red-300"
          >
            <span>{{ t('benefit.loadFailed') }} · {{ t('benefit.loadFailedHint') }}</span>
            <button
              type="button"
              class="font-medium underline underline-offset-2 hover:opacity-80"
              data-test="timed-open-retry-btn"
              @click="loadTimedOpen"
            >
              {{ t('benefit.retryLoad') }}
            </button>
          </div>
          <div
            class="grid gap-4 transition-opacity duration-200 md:grid-cols-2"
            :class="timedOpenLoading ? 'opacity-80' : ''"
          >
          <article
            v-for="item in timedOpenItems"
            :key="item.campaign_id"
            data-test="timed-open-card"
            class="card flex min-w-0 flex-col justify-between gap-4 border-t-4 p-5"
            :class="item.status === 'open' ? 'border-t-emerald-500' : item.blind_box ? 'border-t-purple-500' : 'border-t-amber-400'"
          >
            <div class="space-y-2">
              <div class="flex flex-wrap items-start justify-between gap-2">
                <div class="min-w-0">
                  <h2 class="break-words text-base font-semibold text-gray-900 dark:text-white">
                    {{ item.name }}
                  </h2>
                  <p class="text-xs text-gray-500 dark:text-gray-400">
                    {{ item.group_name }} · {{ item.group_platform }} ·
                    {{ t('benefit.timedOpen.rateLabel', { rate: item.rate_multiplier }) }}
                  </p>
                </div>
                <span
                  class="shrink-0 rounded-md px-2 py-0.5 text-xs font-medium"
                  :class="timedStatusClass(item.status)"
                >
                  {{ timedStatusLabel(item.status) }}
                </span>
              </div>

              <p v-if="item.description" class="break-words text-xs text-gray-600 dark:text-gray-300">
                {{ item.description }}
              </p>

              <p class="inline-flex rounded bg-amber-50 px-2 py-1 text-xs font-medium text-amber-800 dark:bg-amber-900/30 dark:text-amber-200">
                {{ t('benefit.timedOpen.originalPriceNote') }}
              </p>

              <!-- Strict blind-box gate: never show future timestamps before opening -->
              <div
                v-if="item.blind_box && item.status !== 'open'"
                class="rounded-lg bg-purple-50 p-3 text-xs text-purple-800 dark:bg-purple-900/25 dark:text-purple-200"
              >
                <p class="font-medium">{{ t('benefit.timedOpen.blindBoxHint') }}</p>
                <p v-if="item.allow_prebind" class="mt-1 opacity-90">
                  {{ t('benefit.timedOpen.blindBoxPrebindHint') }}
                </p>
              </div>
              <div v-else class="space-y-1 text-xs tabular-nums">
                <p
                  v-if="timedCountdown(item)"
                  class="font-semibold text-emerald-700 dark:text-emerald-300"
                >
                  {{ timedCountdown(item) }}
                </p>
                <p v-if="item.today_windows?.length" class="text-gray-600 dark:text-gray-300">
                  {{ t('benefit.timedOpen.todayWindows', { tz: item.timezone }) }}：
                  {{ item.today_windows.map((w) => formatWindow(w.starts_at, w.ends_at, item.timezone)).join(' / ') }}
                </p>
              </div>

              <div class="flex flex-wrap gap-2 text-xs">
                <span
                  class="rounded px-2 py-0.5 font-medium"
                  :class="
                    item.already_permanent
                      ? 'bg-blue-50 text-blue-700 dark:bg-blue-900/30 dark:text-blue-300'
                      : item.eligible
                        ? 'bg-emerald-50 text-emerald-700 dark:bg-emerald-900/30 dark:text-emerald-300'
                        : 'bg-red-50 text-red-700 dark:bg-red-900/30 dark:text-red-300'
                  "
                >
                  {{
                    item.already_permanent
                      ? t('benefit.timedOpen.alreadyPermanent')
                      : item.eligible
                        ? t('benefit.timedOpen.eligible')
                        : `${t('benefit.timedOpen.ineligible')} · ${timedReasonLabel(item.ineligible_reason)}`
                  }}
                </span>
                <span class="rounded bg-gray-100 px-2 py-0.5 text-gray-600 dark:bg-dark-700 dark:text-gray-300">
                  {{
                    item.allow_prebind
                      ? t('benefit.timedOpen.prebindAllowedNote')
                      : t('benefit.timedOpen.prebindClosedNote')
                  }}
                </span>
              </div>

              <p class="text-xs text-gray-500 dark:text-gray-400">
                {{ t('benefit.timedOpen.boundKeys') }}：
                {{ item.bound_key_names?.length ? item.bound_key_names.join(' / ') : t('benefit.timedOpen.noBoundKeys') }}
              </p>
            </div>

            <div class="flex flex-wrap items-center justify-between gap-2 border-t border-gray-100 pt-3 dark:border-dark-700">
              <span class="text-[11px] tabular-nums text-gray-400">
                {{ benefitDate(item.starts_at) }} – {{ benefitDate(item.ends_at) }}
              </span>
              <router-link
                v-if="item.can_bind_now"
                :to="{ path: '/keys', query: { timed_open_group: String(item.group_id) } }"
                class="btn btn-primary px-3 py-1.5 text-xs"
              >
                {{ t('benefit.timedOpen.bindNow') }}
              </router-link>
            </div>
          </article>
          </div>
        </template>
        <p v-else data-test="timed-open-empty" class="card p-8 text-center text-gray-500 dark:text-gray-400">
          {{ t('benefit.timedOpen.emptyUser') }}
        </p>
      </template>

      <template v-else>
      <div class="flex flex-wrap items-center gap-3">
        <router-link class="btn btn-primary" to="/keys?benefit=1">{{ t('benefit.createKey') }}</router-link>
        <router-link class="btn btn-secondary" to="/keys">{{ t('benefit.reorder') }}</router-link>
      </div>
      <div class="space-y-1 text-gray-600 dark:text-gray-300">
        <p>{{ t('benefit.autoHint') }}</p>
        <p>{{ t('benefit.onlyHint') }}</p>
      </div>
      <BenefitPanel kind="summary" :refresh-key="packsRefreshSeq" :show-link="false" :show-skeleton="true" />
      <div
        v-if="showPacksSkeleton"
        data-test="packs-skeleton"
        role="status"
        aria-busy="true"
        :aria-label="t('benefit.loadingPacks')"
        class="space-y-4"
      >
        <span class="sr-only">{{ t('benefit.loadingPacks') }}</span>
        <div v-for="i in 2" :key="i" class="card min-w-0 space-y-4 p-5">
          <div class="flex flex-wrap items-start justify-between gap-3">
            <div class="min-w-0 flex-1 space-y-2">
              <Skeleton width="220px" height="20px" class="max-w-full rounded" />
              <Skeleton width="65%" height="14px" class="rounded" />
            </div>
            <Skeleton width="150px" height="16px" class="rounded" />
          </div>
          <Skeleton width="100%" height="8px" class="rounded-full" />
          <div class="flex flex-wrap gap-6">
            <Skeleton v-for="j in 5" :key="j" width="76px" height="14px" class="rounded" />
          </div>
          <Skeleton width="42%" height="14px" class="rounded" />
          <Skeleton width="84px" height="14px" class="rounded" />
        </div>
      </div>
      <div
        v-else-if="packsError && !packs.length && !choices.length"
        data-test="packs-error"
        role="alert"
        class="card flex flex-col items-center justify-center gap-3 p-8 text-center"
      >
        <Icon name="exclamationCircle" size="lg" class="text-red-500 dark:text-red-400" />
        <div class="space-y-1">
          <p class="font-medium text-gray-900 dark:text-white">{{ t('benefit.loadFailed') }}</p>
          <p class="text-xs text-gray-500 dark:text-gray-400">{{ t('benefit.loadFailedHint') }}</p>
        </div>
        <button
          type="button"
          class="btn btn-secondary btn-sm"
          data-test="packs-retry-btn"
          @click="loadPacksTab(true)"
        >
          {{ t('benefit.retryLoad') }}
        </button>
      </div>
      <template v-else-if="choices.length || packs.length">
        <div
          v-if="packsError"
          data-test="packs-refresh-error"
          role="alert"
          class="flex flex-wrap items-center justify-between gap-3 rounded-lg border border-red-200 bg-red-50 px-4 py-2.5 text-xs text-red-700 dark:border-red-900/50 dark:bg-red-900/20 dark:text-red-300"
        >
          <span>{{ t('benefit.loadFailed') }} · {{ t('benefit.loadFailedHint') }}</span>
          <button
            type="button"
            class="font-medium underline underline-offset-2 hover:opacity-80"
            data-test="packs-retry-btn"
            @click="loadPacksTab(true)"
          >
            {{ t('benefit.retryLoad') }}
          </button>
        </div>
        <div
          class="space-y-5 transition-opacity duration-200"
          :class="packsLoading ? 'opacity-80' : ''"
        >
          <section v-for="g in choices" :key="g.id" class="card space-y-4 border-l-4 border-l-amber-400 p-5">
            <h2 class="font-semibold">#{{ g.order_id }} · {{ t('benefit.' + orderBenefitState(g)) }}</h2>
            <p>{{ t('benefit.chooseBy', { date: benefitDate(g.choose_by) }) }}</p>
            <div
              v-for="(item, i) in g.tier.rewards"
              :key="i"
              class="flex flex-wrap items-center justify-between gap-2"
            >
              <span
                >{{ item.name }} · {{ item.tokens.toLocaleString() }} Token ·
                {{ item.routes.map(routeName).join(' / ') }} · {{ t('benefit.valid', { days: item.days }) }}</span
              >
              <button
                type="button"
                class="btn btn-primary"
                :disabled="choosingGrantId !== null || packsLoading || g.frozen || Date.parse(g.choose_by) <= Date.now()"
                @click="choose(g.id, i, item)"
              >
                <Icon v-if="choosingGrantId === g.id" name="refresh" size="sm" class="animate-spin" />
                {{ t('benefit.choose') }}
              </button>
            </div>
          </section>
          <section v-for="pack in packs" :key="pack.id" class="card min-w-0 space-y-4 p-5">
            <div class="flex flex-wrap items-start justify-between gap-2">
              <div>
                <h2 class="text-base font-semibold">{{ pack.scope.name }} · #{{ pack.order_id }}</h2>
                <div
                  v-for="route in pack.scope.routes"
                  :key="route.group + route.model"
                  class="mt-1 text-gray-500 dark:text-gray-400"
                >
                  {{ routeName(route) }} · max_tokens ≤ {{ route.output_limit }} · {{ t('benefit.input_limit') }}
                  {{ route.input_limit }}
                </div>
              </div>
              <div>
                <span class="text-amber-600" v-if="pack.blocked">{{ t('benefit.blocked') }} · </span
                >{{ t('benefit.expires_at') }} {{ benefitDate(pack.expires_at) }}
              </div>
            </div>
            <div class="flex h-2 overflow-hidden rounded-full bg-gray-100 dark:bg-dark-700">
              <div
                v-for="field in fields"
                :key="field"
                :class="colors[field]"
                :style="{ width: (100 * pack[field]) / pack.total + '%' }"
              ></div>
            </div>
            <div class="flex flex-wrap gap-6 tabular-nums">
              <div v-for="field in fields" :key="field">
                <span class="inline-block h-2 w-2 rounded-full" :class="colors[field]"></span>
                {{ t('benefit.' + field) }} <strong>{{ pack[field].toLocaleString() }}</strong>
              </div>
            </div>
            <div data-test="pack-matching-keys" class="flex flex-wrap items-center gap-1.5">
              <span>{{ t('benefit.keys') }} ·</span>
              <span
                v-if="packAuxLoading && !packAuxLoaded"
                data-test="pack-keys-loading"
                role="status"
                aria-busy="true"
                class="inline-flex items-center"
              >
                <Skeleton width="128px" height="14px" class="rounded" />
                <span class="sr-only">{{ t('common.loading') }}</span>
              </span>
              <span
                v-else-if="packAuxFailed && !packAuxLoaded"
                class="inline-flex items-center gap-2 text-xs text-amber-700 dark:text-amber-300"
              >
                <span>{{ t('benefit.keysLoadFailed') }}</span>
                <button
                  type="button"
                  data-test="pack-keys-retry-btn"
                  class="font-medium underline underline-offset-2 hover:opacity-80"
                  @click="loadPackAux"
                >
                  {{ t('benefit.retryLoad') }}
                </button>
              </span>
              <span v-else>{{ matching(pack) || '—' }}</span>
            </div>
            <details @toggle="ledgerToggle(pack.id, $event)">
              <summary class="cursor-pointer text-primary-600 dark:text-primary-400">
                {{ t('benefit.ledger') }}
              </summary>
              <div
                v-if="ledgerLoading[pack.id] && !(ledgers[pack.id]?.length)"
                data-test="pack-ledger-loading"
                role="status"
                aria-busy="true"
                class="mt-2 space-y-2"
              >
                <span class="sr-only">{{ t('common.loading') }}</span>
                <div
                  v-for="row in 3"
                  :key="row"
                  class="h-8 animate-pulse rounded bg-gray-100 dark:bg-dark-800/70"
                ></div>
              </div>
              <div
                v-else-if="ledgerError[pack.id] && !(ledgers[pack.id]?.length)"
                role="alert"
                class="mt-2 flex flex-wrap items-center gap-2 text-xs text-red-600 dark:text-red-400"
              >
                <span>{{ t('benefit.ledgerLoadFailed') }}</span>
                <button
                  type="button"
                  class="font-medium underline underline-offset-2 hover:opacity-80"
                  @click="ledger(pack.id)"
                >
                  {{ t('benefit.retryLoad') }}
                </button>
              </div>
              <template v-else-if="ledgers[pack.id]?.length">
                <div class="overflow-x-auto">
                  <table class="w-full whitespace-nowrap text-left">
                    <tbody>
                      <tr
                        v-for="entry in ledgers[pack.id]"
                        :key="entry.id"
                        class="border-b border-gray-100 dark:border-dark-700"
                      >
                        <td class="px-3 py-2">{{ benefitDate(entry.created_at) }}</td>
                        <td class="px-3 py-2">{{ t('benefit.' + entry.action) }}</td>
                        <td class="px-3 py-2">{{ entry.category ? t('benefit.' + entry.category) : '—' }}</td>
                        <td class="px-3 py-2">{{ entry.amount.toLocaleString() }}</td>
                        <td class="select-all px-3 py-2 font-mono text-xs">{{ entry.event }}</td>
                      </tr>
                    </tbody>
                  </table>
                </div>
                <button
                  v-if="more[pack.id]"
                  type="button"
                  class="btn btn-secondary mt-2"
                  :disabled="ledgerLoading[pack.id]"
                  @click="ledger(pack.id)"
                >
                  <Icon v-if="ledgerLoading[pack.id]" name="refresh" size="xs" class="animate-spin" />
                  {{ t('benefit.next') }}
                </button>
              </template>
              <p v-else-if="ledgers[pack.id]" class="mt-2 text-xs text-gray-500 dark:text-gray-400">
                {{ t('benefit.empty') }}
              </p>
            </details>
          </section>
        </div>
      </template>
      <p v-else data-test="packs-empty" class="card p-8 text-center text-gray-500 dark:text-gray-400">
        {{ t('benefit.empty') }}
      </p>
      <BenefitPanel kind="usage" :refresh-key="packsRefreshSeq" expanded :show-link="false" :show-skeleton="true" />
      </template>
    </div>
  </AppLayout>
</template>
<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import AppLayout from '@/components/layout/AppLayout.vue'
import BenefitPanel from '@/components/user/BenefitPanel.vue'
import Skeleton from '@/components/common/Skeleton.vue'
import Icon from '@/components/icons/Icon.vue'
import { useAppStore } from '@/stores/app'
import { keysAPI, userGroupsAPI } from '@/api'
import type { ApiKey, Group } from '@/types'
import {
  benefits,
  chooseBenefit,
  benefitDate,
  getUserTimedOpenCampaigns,
  orderBenefitState,
  type BenefitRoute,
  type TokenPack,
  type Grant,
  type Reward,
  type UserTimedOpenItem
} from '@/api/benefits'
interface Entry {
  id: number
  created_at: string
  action: string
  category: string
  amount: number
  event: string
}
const { t, te } = useI18n(),
  app = useAppStore(),
  route = useRoute(),
  router = useRouter()
const activeTab = ref<'packs' | 'timed-open'>(
  route.query.tab === 'timed-open' ? 'timed-open' : 'packs'
)
const nowMs = ref(Date.now())
let tickTimer: ReturnType<typeof setInterval> | null = null
watch(
  () => route.query.tab,
  (val) => {
    activeTab.value = val === 'timed-open' ? 'timed-open' : 'packs'
  }
)
function switchBenefitTab(next: 'packs' | 'timed-open') {
  activeTab.value = next
  void router.replace({ query: next === 'timed-open' ? { tab: 'timed-open' } : {} })
}
function timedStatusLabel(status: UserTimedOpenItem['status']): string {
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
function timedStatusClass(status: UserTimedOpenItem['status']): string {
  if (status === 'open') return 'bg-emerald-100 text-emerald-700 dark:bg-emerald-900/40 dark:text-emerald-300'
  if (status === 'blind_box') return 'bg-purple-100 text-purple-700 dark:bg-purple-900/40 dark:text-purple-300'
  if (status === 'upcoming' || status === 'prewarm') {
    return 'bg-amber-100 text-amber-700 dark:bg-amber-900/40 dark:text-amber-300'
  }
  return 'bg-gray-100 text-gray-600 dark:bg-dark-700 dark:text-gray-300'
}
function timedReasonLabel(reason?: string): string {
  if (reason && te('benefit.timedOpen.reasons.' + reason)) {
    return t('benefit.timedOpen.reasons.' + reason)
  }
  return t('benefit.timedOpen.reasons.default')
}
function formatWindow(startIso: string, endIso: string, tz: string): string {
  const fmt = (iso: string) =>
    new Date(iso).toLocaleTimeString('en-GB', {
      timeZone: tz || 'Asia/Shanghai',
      hour: '2-digit',
      minute: '2-digit',
      hour12: false
    })
  return `${fmt(startIso)}–${fmt(endIso)}`
}
function timedCountdown(item: UserTimedOpenItem): string {
  if (item.blind_box && item.status !== 'open') return ''
  const fmt = (ms: number) => {
    const sec = Math.max(0, Math.floor(ms / 1000))
    const h = Math.floor(sec / 3600)
    const m = Math.floor((sec % 3600) / 60)
    const s = sec % 60
    const pad = (n: number) => String(n).padStart(2, '0')
    return `${pad(h)}:${pad(m)}:${pad(s)}`
  }
  if (item.status === 'open' && item.current_window_ends_at) {
    const diff = Date.parse(item.current_window_ends_at) - nowMs.value
    if (diff > 0) return t('benefit.timedOpen.countdownClose', { time: fmt(diff) })
  }
  if ((item.status === 'upcoming' || item.status === 'prewarm') && item.next_window_starts_at) {
    const diff = Date.parse(item.next_window_starts_at) - nowMs.value
    if (diff > 0) return t('benefit.timedOpen.countdownOpen', { time: fmt(diff) })
  }
  return ''
}
const colors = {
  available: 'bg-emerald-500',
  held: 'bg-amber-400',
  used: 'bg-primary-500',
  expired: 'bg-gray-400',
  revoked: 'bg-red-400'
}
const fields = Object.keys(colors) as (keyof typeof colors)[]
const timedOpenItems = ref<UserTimedOpenItem[]>([])
const timedOpenLoading = ref(true)
const timedOpenError = ref(false)
let timedOpenReqId = 0

const packs = ref<TokenPack[]>([])
const choices = ref<Grant[]>([])
const packsLoading = ref(true)
const packsError = ref(false)
const packsRefreshSeq = ref(0)
const choosingGrantId = ref<number | null>(null)
let packsReqId = 0

const groups = ref<Group[]>([])
const groupsLoading = ref(true)
const groupsLoaded = ref(false)
const groupsError = ref(false)
let groupsReqId = 0

const keys = ref<ApiKey[]>([])
const keysLoading = ref(true)
const keysLoaded = ref(false)
const keysError = ref(false)
let keysReqId = 0

const ledgers = ref<Record<number, Entry[]>>({})
const more = ref<Record<number, boolean>>({})
const ledgerLoading = ref<Record<number, boolean>>({})
const ledgerError = ref<Record<number, boolean>>({})

const packAuxLoading = computed(() => groupsLoading.value || keysLoading.value)
const packAuxLoaded = computed(() => groupsLoaded.value && keysLoaded.value)
const packAuxFailed = computed(() => !packAuxLoading.value && (groupsError.value || keysError.value))
const showTimedOpenSkeleton = computed(
  () => timedOpenLoading.value && timedOpenItems.value.length === 0
)
const showPacksSkeleton = computed(
  () => packsLoading.value && packs.value.length === 0 && choices.value.length === 0
)
const activeTabLoading = computed(() =>
  activeTab.value === 'timed-open'
    ? timedOpenLoading.value
    : packsLoading.value || packAuxLoading.value
)
const isRefreshingWithData = computed(() =>
  activeTab.value === 'timed-open'
    ? timedOpenLoading.value && timedOpenItems.value.length > 0
    : (packsLoading.value || packAuxLoading.value) &&
      (packs.value.length > 0 || choices.value.length > 0)
)

const routeName = (r: BenefitRoute) =>
  [
    groups.value.find((g) => g.id === r.group)?.name || '#' + r.group,
    r.platform,
    r.model,
    ...(r.aliases || [])
  ].join(' · ')
function matching(pack: TokenPack) {
  const ids = pack.scope.routes.map((r) => r.group).filter((id) => groups.value.some((g) => g.id === id))
  return keys.value
    .filter(
      (k) => k.status === 'active' && (k.group_ids || [k.group_id]).some((id) => id && ids.includes(id))
    )
    .map((k) => k.name + ' · ' + t(k.benefit_mode === 'benefit_only' ? 'benefit.dedicated' : 'benefit.auto'))
    .join(' / ')
}
async function all<T>(kind: string) {
  const rows: T[] = []
  do {
    const page = await benefits<T>(kind, undefined, rows.length)
    rows.push(...page)
    if (page.length < 100) return rows
  } while (true)
}
async function loadTimedOpen() {
  const reqId = ++timedOpenReqId
  timedOpenLoading.value = true
  timedOpenError.value = false
  try {
    const list = await getUserTimedOpenCampaigns()
    if (reqId !== timedOpenReqId) return
    timedOpenItems.value = list || []
  } catch {
    if (reqId !== timedOpenReqId) return
    timedOpenError.value = true
    if (activeTab.value === 'timed-open') {
      app.showError(t('benefit.error'))
    }
  } finally {
    if (reqId === timedOpenReqId) {
      timedOpenLoading.value = false
    }
  }
}
async function loadPacksCore() {
  const reqId = ++packsReqId
  packsLoading.value = true
  packsError.value = false
  try {
    const [list, grants] = await Promise.all([
      all<TokenPack>(''),
      all<Grant>('grants')
    ])
    if (reqId !== packsReqId) return
    packs.value = list
    choices.value = grants.filter((g) => g.status === 'choice')
    ledgers.value = {}
    more.value = {}
    ledgerLoading.value = {}
    ledgerError.value = {}
  } catch {
    if (reqId !== packsReqId) return
    packsError.value = true
    if (activeTab.value === 'packs') {
      app.showError(t('benefit.error'))
    }
  } finally {
    if (reqId === packsReqId) {
      packsLoading.value = false
    }
  }
}
async function loadAvailableGroups() {
  const reqId = ++groupsReqId
  groupsLoading.value = true
  groupsError.value = false
  try {
    const available = await userGroupsAPI.getAvailable()
    if (reqId !== groupsReqId) return
    groups.value = available || []
    groupsLoaded.value = true
  } catch {
    if (reqId !== groupsReqId) return
    groupsError.value = true
  } finally {
    if (reqId === groupsReqId) {
      groupsLoading.value = false
    }
  }
}
async function loadUserKeys() {
  const reqId = ++keysReqId
  keysLoading.value = true
  keysError.value = false
  try {
    const page = await keysAPI.list(1, 100)
    if (reqId !== keysReqId) return
    const collected = [...page.items]
    for (let i = 2; i <= page.pages; i++) {
      const nextPage = await keysAPI.list(i, 100)
      if (reqId !== keysReqId) return
      collected.push(...nextPage.items)
    }
    keys.value = collected
    keysLoaded.value = true
  } catch {
    if (reqId !== keysReqId) return
    keysError.value = true
  } finally {
    if (reqId === keysReqId) {
      keysLoading.value = false
    }
  }
}
function loadPackAux() {
  void loadAvailableGroups()
  void loadUserKeys()
}
function loadPacksTab(refreshPanels = false) {
  void loadPacksCore()
  loadPackAux()
  if (refreshPanels) {
    packsRefreshSeq.value++
  }
}
function refreshActiveTab() {
  if (activeTab.value === 'timed-open') {
    void loadTimedOpen()
  } else {
    loadPacksTab(true)
  }
}
async function choose(id: number, index: number, item: Reward) {
  if (
    !window.confirm(t('benefit.choose') + ' · ' + item.name + ' · ' + item.tokens.toLocaleString() + ' Token')
  )
    return
  choosingGrantId.value = id
  try {
    await chooseBenefit(id, index)
  } catch {
    app.showError(t('benefit.error'))
  } finally {
    choosingGrantId.value = null
    loadPacksTab(true)
  }
}
function ledgerToggle(id: number, event: Event) {
  if ((event.target as HTMLDetailsElement).open && !ledgers.value[id] && !ledgerLoading.value[id]) {
    void ledger(id)
  }
}
async function ledger(id: number) {
  if (ledgerLoading.value[id]) return
  ledgerLoading.value[id] = true
  ledgerError.value[id] = false
  try {
    const entries = ledgers.value[id] || []
    const page = await benefits<Entry>('ledger', id, entries.length)
    ledgers.value[id] = entries.concat(page)
    more.value[id] = page.length === 100
  } catch {
    ledgerError.value[id] = true
    app.showError(t('benefit.error'))
  } finally {
    ledgerLoading.value[id] = false
  }
}
onMounted(() => {
  void loadTimedOpen()
  loadPacksTab(false)
  tickTimer = setInterval(() => {
    nowMs.value = Date.now()
  }, 1000)
})
onUnmounted(() => {
  if (tickTimer) clearInterval(tickTimer)
})
</script>
