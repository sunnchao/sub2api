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
                  <Skeleton width="52%" height="20px" class="rounded" />
                  <Skeleton width="68%" height="14px" class="rounded" />
                </div>
                <Skeleton width="76px" height="22px" class="shrink-0 rounded-md" />
              </div>
              <div class="space-y-2.5 rounded-xl border border-gray-100 bg-gray-50/80 p-3.5 dark:border-dark-700/80 dark:bg-dark-800/60">
                <div class="flex items-center justify-between gap-2">
                  <Skeleton width="42%" height="14px" class="rounded" />
                  <Skeleton width="92px" height="14px" class="rounded" />
                </div>
                <div class="flex flex-wrap gap-2">
                  <Skeleton width="132px" height="26px" class="rounded-lg" />
                  <Skeleton width="132px" height="26px" class="rounded-lg" />
                </div>
              </div>
              <div class="flex items-center justify-between gap-2">
                <Skeleton width="46%" height="14px" class="rounded" />
                <Skeleton width="84px" height="18px" class="rounded" />
              </div>
            </div>
            <div class="flex items-center justify-between gap-2 border-t border-gray-100 pt-3 dark:border-dark-700">
              <Skeleton width="124px" height="12px" class="rounded" />
              <Skeleton width="104px" height="30px" class="rounded-md" />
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
            v-for="{ item, view } in timedOpenCardEntries"
            :key="item.campaign_id"
            data-test="timed-open-card"
            class="card flex min-w-0 flex-col justify-between gap-4 border-t-4 p-5"
            :class="timedCardBorderClass(view.effectiveStatus)"
          >
            <div class="min-w-0 space-y-3.5">
              <!-- Header -->
              <div class="space-y-1.5">
                <div class="flex items-start justify-between gap-2.5">
                  <h2 class="min-w-0 break-words text-base font-semibold leading-snug text-gray-900 dark:text-white">
                    {{ item.name }}
                  </h2>
                  <span
                    data-test="timed-open-status-badge"
                    class="inline-flex shrink-0 items-center gap-1.5 whitespace-nowrap rounded-md px-2 py-0.5 text-xs font-medium"
                    :class="timedStatusClass(view.effectiveStatus)"
                  >
                    <span
                      v-if="view.effectiveStatus === 'open'"
                      class="h-1.5 w-1.5 animate-pulse rounded-full bg-emerald-500"
                    ></span>
                    {{ timedStatusLabel(view) }}
                  </span>
                </div>
                <p class="break-words text-xs text-gray-500 dark:text-gray-400">
                  {{ item.group_name }} · {{ item.group_platform }} ·
                  {{ t('benefit.timedOpen.rateOriginalPrice', { rate: item.rate_multiplier }) }}
                </p>
                <p
                  v-if="view.showDescription"
                  data-test="timed-open-description"
                  class="line-clamp-2 break-words text-xs text-gray-500 dark:text-gray-400"
                >
                  {{ item.description }}
                </p>
              </div>

              <!-- Core Schedule Preview -->
              <div
                v-if="view.effectiveStatus === 'blind_box'"
                data-test="timed-open-schedule-box"
                class="rounded-xl border border-purple-100 bg-purple-50/70 px-3.5 py-3 text-xs text-purple-800 dark:border-purple-900/40 dark:bg-purple-900/20 dark:text-purple-200"
              >
                <p class="font-medium">{{ t('benefit.timedOpen.blindBoxShortHint') }}</p>
              </div>
              <div
                v-else-if="view.effectiveStatus === 'prewarm'"
                data-test="timed-open-schedule-box"
                class="space-y-2 rounded-xl border border-sky-100 bg-sky-50/70 p-3.5 text-xs dark:border-sky-900/40 dark:bg-sky-900/20"
              >
                <div class="flex flex-wrap items-center justify-between gap-2">
                  <span class="flex items-center gap-1.5 font-medium text-sky-900 dark:text-sky-200">
                    <span>{{ t('benefit.timedOpen.statusPrewarm') }}</span>
                    <span class="text-[11px] font-normal text-sky-700/70 dark:text-sky-300/70">
                      {{ item.timezone }}
                    </span>
                  </span>
                  <span class="font-semibold tabular-nums text-sky-800 dark:text-sky-200">
                    {{ t('benefit.timedOpen.startsAtShort', { time: formatDateTimeShort(item.starts_at, item.timezone) }) }}
                  </span>
                </div>
                <div v-if="!item.blind_box && view.todayWindows.length" data-test="timed-open-today-windows" class="flex flex-wrap gap-1.5">
                  <span
                    v-for="w in view.todayWindows"
                    :key="w.startsAt + '-' + w.endsAt"
                    data-test="timed-open-window-item"
                    :data-window-state="w.state"
                    class="inline-flex items-center gap-1.5 rounded-lg border px-2.5 py-1 text-xs tabular-nums"
                    :class="timedWindowChipClass(w.state)"
                  >
                    <span class="h-1.5 w-1.5 shrink-0 rounded-full" :class="timedWindowDotClass(w.state)"></span>
                    <span class="font-medium">{{ w.spanLabel }}</span>
                    <span class="text-[11px] opacity-80">{{ timedWindowStateLabel(w.state) }}</span>
                  </span>
                </div>
              </div>
              <div
                v-else
                data-test="timed-open-schedule-box"
                class="space-y-2.5 rounded-xl border border-gray-100 bg-gray-50/80 p-3.5 text-xs dark:border-dark-700/80 dark:bg-dark-800/60"
              >
                <div class="flex flex-wrap items-center justify-between gap-2">
                  <div class="flex min-w-0 flex-wrap items-baseline gap-1.5">
                    <span class="font-medium text-gray-700 dark:text-gray-200">
                      {{
                        item.blind_box
                          ? t('benefit.timedOpen.currentOpenWindowLabel')
                          : t('benefit.timedOpen.todayScheduleLabel')
                      }}
                    </span>
                    <span class="text-[11px] text-gray-400 dark:text-gray-500">
                      {{ item.timezone }}
                    </span>
                  </div>
                  <span
                    v-if="view.countdownKind"
                    data-test="timed-open-countdown"
                    class="font-semibold tabular-nums"
                    :class="
                      view.countdownKind === 'close'
                        ? 'text-emerald-700 dark:text-emerald-300'
                        : 'text-amber-700 dark:text-amber-300'
                    "
                  >
                    {{ timedCountdownText(view) }}
                  </span>
                </div>

                <div
                  v-if="view.todayWindows.length"
                  data-test="timed-open-today-windows"
                  class="flex flex-wrap gap-1.5"
                >
                  <span
                    v-for="w in view.todayWindows"
                    :key="w.startsAt + '-' + w.endsAt"
                    data-test="timed-open-window-item"
                    :data-window-state="w.state"
                    class="inline-flex items-center gap-1.5 rounded-lg border px-2.5 py-1 text-xs tabular-nums"
                    :class="timedWindowChipClass(w.state)"
                  >
                    <span class="h-1.5 w-1.5 shrink-0 rounded-full" :class="timedWindowDotClass(w.state)"></span>
                    <span class="font-medium">{{ w.spanLabel }}</span>
                    <span class="text-[11px] opacity-80">{{ timedWindowStateLabel(w.state) }}</span>
                  </span>
                </div>
                <p
                  v-else
                  data-test="timed-open-no-window-today"
                  class="text-xs text-gray-500 dark:text-gray-400"
                >
                  {{ t('benefit.timedOpen.noWindowToday') }}
                </p>

                <div
                  v-if="view.effectiveStatus === 'closed_today' && view.nextFutureOpen && !item.blind_box"
                  data-test="timed-open-next-open"
                  class="border-t border-gray-200/70 pt-2 text-xs font-medium tabular-nums text-gray-600 dark:border-dark-700 dark:text-gray-300"
                >
                  {{ formatNextOpenLabel(view.nextFutureOpen) }}
                </div>
              </div>

              <!-- Compact Binding & Single Status Note -->
              <div
                data-test="timed-open-binding-row"
                class="flex flex-wrap items-center justify-between gap-x-3 gap-y-1.5 text-xs"
              >
                <span class="min-w-0 break-words text-gray-600 dark:text-gray-300">
                  <template v-if="item.bound_key_names?.length">
                    <span class="text-gray-400 dark:text-gray-500">{{ t('benefit.timedOpen.boundShort') }}：</span>
                    <span class="font-medium">{{ item.bound_key_names.join(' / ') }}</span>
                  </template>
                  <span v-else class="text-gray-400 dark:text-gray-500">
                    {{ t('benefit.timedOpen.unboundShort') }}
                  </span>
                </span>
                <span
                  v-if="!item.eligible"
                  class="shrink-0 text-red-600 dark:text-red-400"
                >
                  {{ t('benefit.timedOpen.ineligible') }} · {{ timedReasonLabel(item.ineligible_reason) }}
                </span>
                <span
                  v-else-if="item.already_permanent"
                  class="shrink-0 rounded bg-blue-50 px-1.5 py-0.5 text-[11px] font-medium text-blue-700 dark:bg-blue-900/30 dark:text-blue-300"
                >
                  {{ t('benefit.timedOpen.alreadyPermanent') }}
                </span>
                <span
                  v-else-if="!item.can_bind_now && view.effectiveStatus === 'prewarm'"
                  class="shrink-0 text-gray-400 dark:text-gray-500"
                >
                  {{ t('benefit.timedOpen.prewarmBindHint') }}
                </span>
                <span
                  v-else-if="!item.can_bind_now && !item.allow_prebind"
                  class="shrink-0 text-gray-400 dark:text-gray-500"
                >
                  {{ t('benefit.timedOpen.prebindClosedNote') }}
                </span>
              </div>
            </div>

            <!-- Footer -->
            <div class="flex flex-wrap items-center justify-between gap-2 border-t border-gray-100 pt-3 dark:border-dark-700">
              <span
                data-test="timed-open-period"
                class="text-[11px] tabular-nums text-gray-400 dark:text-gray-500"
                :title="`${benefitDate(item.starts_at)} – ${benefitDate(item.ends_at)}`"
              >
                {{ t('benefit.timedOpen.periodShort', formatPeriodShort(item.starts_at, item.ends_at, item.timezone)) }}
              </span>
              <router-link
                v-if="item.can_bind_now"
                :to="{ path: '/keys', query: { timed_open_group: String(item.group_id) } }"
                data-test="timed-open-bind-cta"
                class="btn px-3 py-1.5 text-xs"
                :class="item.bound_key_names?.length ? 'btn-secondary' : 'btn-primary'"
              >
                {{
                  item.bound_key_names?.length
                    ? t('benefit.timedOpen.manageBind')
                    : t('benefit.timedOpen.bindNow')
                }}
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
import {
  formatCountdownDuration,
  formatDateTimeShort,
  formatPeriodShort,
  resolveTimedOpenViewState,
  type TimedOpenEffectiveStatus,
  type TimedOpenNextOpenInfo,
  type TimedOpenViewState,
  type TimedOpenWindowState
} from '@/utils/timedOpen'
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
function timedCardBorderClass(status: TimedOpenEffectiveStatus): string {
  if (status === 'open') return 'border-t-emerald-500'
  if (status === 'upcoming') return 'border-t-amber-400'
  if (status === 'blind_box') return 'border-t-purple-500'
  if (status === 'prewarm') return 'border-t-sky-400'
  return 'border-t-gray-300 dark:border-t-dark-600'
}
function timedStatusLabel(view: TimedOpenViewState): string {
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
function timedStatusClass(status: TimedOpenEffectiveStatus): string {
  if (status === 'open') return 'bg-emerald-100 text-emerald-700 dark:bg-emerald-900/40 dark:text-emerald-300'
  if (status === 'blind_box') return 'bg-purple-100 text-purple-700 dark:bg-purple-900/40 dark:text-purple-300'
  if (status === 'upcoming') return 'bg-amber-100 text-amber-700 dark:bg-amber-900/40 dark:text-amber-300'
  if (status === 'prewarm') return 'bg-sky-100 text-sky-700 dark:bg-sky-900/40 dark:text-sky-300'
  return 'bg-gray-100 text-gray-600 dark:bg-dark-700 dark:text-gray-300'
}
function timedWindowChipClass(state: TimedOpenWindowState): string {
  if (state === 'active') {
    return 'border-emerald-200 bg-emerald-50 text-emerald-800 dark:border-emerald-800/70 dark:bg-emerald-900/35 dark:text-emerald-200'
  }
  if (state === 'upcoming') {
    return 'border-amber-200 bg-amber-50/80 text-amber-800 dark:border-amber-800/60 dark:bg-amber-900/25 dark:text-amber-200'
  }
  return 'border-gray-200/80 bg-gray-100/80 text-gray-400 dark:border-dark-600 dark:bg-dark-700/50 dark:text-gray-500'
}
function timedWindowDotClass(state: TimedOpenWindowState): string {
  if (state === 'active') return 'bg-emerald-500'
  if (state === 'upcoming') return 'bg-amber-500'
  return 'bg-gray-300 dark:bg-dark-500'
}
function timedWindowStateLabel(state: TimedOpenWindowState): string {
  if (state === 'active') return t('benefit.timedOpen.windowStateActive')
  if (state === 'upcoming') return t('benefit.timedOpen.windowStateUpcoming')
  return t('benefit.timedOpen.windowStateEnded')
}
function timedReasonLabel(reason?: string): string {
  if (reason && te('benefit.timedOpen.reasons.' + reason)) {
    return t('benefit.timedOpen.reasons.' + reason)
  }
  return t('benefit.timedOpen.reasons.default')
}
function timedCountdownText(view: TimedOpenViewState): string {
  if (!view.countdownKind || view.countdownMs <= 0) return ''
  const formatted = formatCountdownDuration(view.countdownMs)
  return view.countdownKind === 'close'
    ? t('benefit.timedOpen.countdownClose', { time: formatted })
    : t('benefit.timedOpen.countdownOpen', { time: formatted })
}
function formatNextOpenLabel(next: TimedOpenNextOpenInfo): string {
  return next.isTomorrow
    ? t('benefit.timedOpen.nextOpenTomorrow', { time: next.timeLabel })
    : t('benefit.timedOpen.nextOpenDate', { date: next.dateLabel, time: next.timeLabel })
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
const timedOpenCardEntries = computed(() => {
  const labels = {
    prevDay: t('benefit.timedOpen.windowPrevDay'),
    nextDay: t('benefit.timedOpen.windowNextDay')
  }
  return timedOpenItems.value.map((item) => ({
    item,
    view: resolveTimedOpenViewState(item, nowMs.value, labels)
  }))
})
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
