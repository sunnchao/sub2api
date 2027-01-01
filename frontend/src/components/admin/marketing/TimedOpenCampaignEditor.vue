<template>
  <form class="card space-y-6 p-5 text-sm text-gray-800 dark:text-gray-100" @submit.prevent="save">
    <div class="flex flex-wrap items-center justify-between gap-3 border-b border-gray-100 pb-3 dark:border-dark-700">
      <h2 class="text-base font-semibold">
        {{ existingId ? t('benefit.timedOpen.editor.editTitle') : t('benefit.timedOpen.editor.createTitle') }}
      </h2>
      <button type="button" class="btn btn-secondary" @click="emit('cancel')">{{ t('benefit.cancel') }}</button>
    </div>

    <!-- Basic Settings -->
    <fieldset class="space-y-4">
      <legend class="text-sm font-semibold text-gray-900 dark:text-white">
        {{ t('benefit.timedOpen.editor.basicSection') }}
      </legend>
      <div class="grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
        <label class="space-y-1">
          <span class="block text-xs font-medium text-gray-600 dark:text-gray-300">{{ t('benefit.name') }}</span>
          <input v-model.trim="form.name" class="input" required />
        </label>
        <label class="space-y-1 sm:col-span-2 lg:col-span-2">
          <span class="block text-xs font-medium text-gray-600 dark:text-gray-300">{{
            t('benefit.timedOpen.editor.targetGroup')
          }}</span>
          <select v-model.number="form.group_id" class="input" required data-test="timed-open-group-select">
            <option disabled :value="0">{{ t('benefit.timedOpen.editor.selectGroup') }}</option>
            <option
              v-for="g in groups"
              :key="g.id"
              :value="g.id"
              :disabled="!isEligibleStandardGroup(g)"
              :title="groupOptionTitle(g)"
            >
              #{{ g.id }} {{ g.name }} · {{ g.platform }} · {{ g.rate_multiplier }}x
              <template v-if="g.subscription_type === 'subscription'">
                — {{ t('benefit.timedOpen.editor.groupDisabledSubscription') }}
              </template>
              <template v-else-if="g.status !== 'active'">
                — {{ t('benefit.timedOpen.editor.groupDisabledInactive') }}
              </template>
            </option>
          </select>
          <span class="block text-xs text-amber-700 dark:text-amber-300">
            {{ t('benefit.timedOpen.editor.standardOnlyNote') }}
          </span>
        </label>
        <label class="space-y-1 sm:col-span-2 lg:col-span-3">
          <span class="block text-xs font-medium text-gray-600 dark:text-gray-300">{{
            t('benefit.timedOpen.editor.description')
          }}</span>
          <input v-model.trim="form.description" class="input" />
        </label>
        <label class="space-y-1">
          <span class="block text-xs font-medium text-gray-600 dark:text-gray-300">{{
            t('benefit.timedOpen.editor.starts', { timezone: form.timezone })
          }}</span>
          <input v-model="startsLocal" type="datetime-local" class="input" required />
        </label>
        <label class="space-y-1">
          <span class="block text-xs font-medium text-gray-600 dark:text-gray-300">{{
            t('benefit.timedOpen.editor.ends', { timezone: form.timezone })
          }}</span>
          <input v-model="endsLocal" type="datetime-local" class="input" required />
        </label>
        <label class="space-y-1">
          <span class="block text-xs font-medium text-gray-600 dark:text-gray-300">{{
            t('benefit.timedOpen.editor.timezone')
          }}</span>
          <select v-model="form.timezone" class="input" data-test="timed-open-timezone">
            <option v-for="zone in timezoneOptions" :key="zone" :value="zone">
              {{ zone === 'Asia/Shanghai' ? 'Asia/Shanghai (UTC+8)' : zone }}
            </option>
          </select>
        </label>
        <label class="space-y-1 sm:col-span-2">
          <span class="block text-xs font-medium text-gray-600 dark:text-gray-300">{{
            t('benefit.timedOpen.editor.visibilityMode')
          }}</span>
          <select v-model="form.visibility_mode" class="input" data-test="timed-open-visibility">
            <option value="advance_preview">{{ t('benefit.timedOpen.editor.advancePreview') }}</option>
            <option value="blind_box">{{ t('benefit.timedOpen.editor.blindBox') }}</option>
          </select>
        </label>
        <label class="space-y-1">
          <span class="block text-xs font-medium text-gray-600 dark:text-gray-300">{{
            t('benefit.timedOpen.editor.previewAheadHours')
          }}</span>
          <input v-model.number="form.preview_ahead_hours" type="number" min="0" max="720" class="input" />
        </label>
      </div>
      <label class="flex items-center gap-2 text-sm">
        <input v-model="allowPrebind" type="checkbox" class="rounded" />
        <span>{{ t('benefit.timedOpen.editor.allowPrebind') }}</span>
      </label>
    </fieldset>

    <!-- Schedule Rules -->
    <fieldset class="space-y-4 rounded-xl border border-gray-200 p-4 dark:border-dark-600">
      <legend class="px-1 text-sm font-semibold text-gray-900 dark:text-white">
        {{ t('benefit.timedOpen.editor.scheduleSection') }}
      </legend>
      <div class="flex flex-wrap gap-2">
        <button
          type="button"
          class="btn"
          :class="form.schedule_mode === 'manual' ? 'btn-primary' : 'btn-secondary'"
          @click="form.schedule_mode = 'manual'"
        >
          {{ t('benefit.timedOpen.editor.manualMode') }}
        </button>
        <button
          type="button"
          class="btn"
          :class="form.schedule_mode === 'auto_random' ? 'btn-primary' : 'btn-secondary'"
          @click="form.schedule_mode = 'auto_random'"
        >
          {{ t('benefit.timedOpen.editor.autoRandomMode') }}
        </button>
      </div>

      <template v-if="form.schedule_mode === 'manual'">
        <div class="space-y-2">
          <div class="flex flex-wrap items-center justify-between gap-2">
            <span class="font-medium">{{ t('benefit.timedOpen.editor.defaultWindows') }}</span>
            <button type="button" class="btn btn-secondary" @click="addDefaultWindow">
              + {{ t('benefit.timedOpen.editor.addWindow') }}
            </button>
          </div>
          <p class="text-xs text-gray-500 dark:text-gray-400">
            {{ t('benefit.timedOpen.editor.crossMidnightHint') }}
          </p>
          <div
            v-for="(seg, idx) in form.manual_rule.default_windows"
            :key="idx"
            class="flex flex-wrap items-center gap-2"
          >
            <input v-model="seg.start" type="time" class="input w-32" required />
            <span>–</span>
            <input v-model="seg.end" type="time" class="input w-32" required />
            <button
              v-if="form.manual_rule.default_windows.length > 1"
              type="button"
              class="btn btn-secondary"
              @click="form.manual_rule.default_windows.splice(idx, 1)"
            >
              {{ t('benefit.remove') }}
            </button>
          </div>
        </div>

        <div class="space-y-2 border-t border-gray-100 pt-3 dark:border-dark-700">
          <div class="flex flex-wrap items-center justify-between gap-2">
            <span class="font-medium">{{ t('benefit.timedOpen.editor.weekdayRules') }}</span>
            <div class="flex items-center gap-2">
              <select v-model="newWeekdayKey" class="input w-28">
                <option v-for="wd in weekdayOptions" :key="wd" :value="wd">
                  {{ t('benefit.timedOpen.editor.weekdays.' + wd) }}
                </option>
              </select>
              <button type="button" class="btn btn-secondary" @click="addWeekdayRule">
                + {{ t('benefit.timedOpen.editor.addWeekdayRule') }}
              </button>
            </div>
          </div>
          <div
            v-for="rule in weekdayEntries"
            :key="rule.day"
            class="space-y-2 rounded-lg bg-gray-50 p-3 dark:bg-dark-800/60"
          >
            <div class="flex flex-wrap items-center justify-between gap-2">
              <strong>{{ t('benefit.timedOpen.editor.weekdays.' + rule.day) }}</strong>
              <div class="flex flex-wrap items-center gap-3">
                <label class="flex items-center gap-1.5 text-xs">
                  <input
                    type="checkbox"
                    :checked="rule.windows.length === 0"
                    @change="toggleWeekdayClosed(rule.day, ($event.target as HTMLInputElement).checked)"
                  />
                  {{ t('benefit.timedOpen.editor.weekdayClosed') }}
                </label>
                <button type="button" class="text-xs text-red-600" @click="removeWeekdayRule(rule.day)">
                  {{ t('benefit.remove') }}
                </button>
              </div>
            </div>
            <div v-for="(seg, sIdx) in rule.windows" :key="sIdx" class="flex flex-wrap items-center gap-2">
              <input v-model="seg.start" type="time" class="input w-32" required />
              <span>–</span>
              <input v-model="seg.end" type="time" class="input w-32" required />
              <button
                type="button"
                class="btn btn-secondary"
                @click="form.manual_rule.weekday_rules?.[rule.day]?.splice(sIdx, 1)"
              >
                {{ t('benefit.remove') }}
              </button>
            </div>
            <button
              v-if="rule.windows.length > 0"
              type="button"
              class="text-xs font-medium text-primary-600 dark:text-primary-400"
              @click="form.manual_rule.weekday_rules?.[rule.day]?.push({ start: '14:00', end: '16:00' })"
            >
              + {{ t('benefit.timedOpen.editor.addWindow') }}
            </button>
          </div>
        </div>
      </template>

      <template v-else>
        <div class="grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
          <label class="space-y-1">
            <span class="block text-xs text-gray-600 dark:text-gray-300">{{
              t('benefit.timedOpen.editor.allowedStart')
            }}</span>
            <input v-model="form.random_rule.allowed_start" type="time" class="input" required />
          </label>
          <label class="space-y-1">
            <span class="block text-xs text-gray-600 dark:text-gray-300">{{
              t('benefit.timedOpen.editor.allowedEnd')
            }}</span>
            <input v-model="form.random_rule.allowed_end" type="time" class="input" required />
          </label>
          <label class="space-y-1">
            <span class="block text-xs text-gray-600 dark:text-gray-300">{{
              t('benefit.timedOpen.editor.segmentsMin')
            }}</span>
            <input v-model.number="form.random_rule.segments_min" type="number" min="1" max="8" class="input" />
          </label>
          <label class="space-y-1">
            <span class="block text-xs text-gray-600 dark:text-gray-300">{{
              t('benefit.timedOpen.editor.segmentsMax')
            }}</span>
            <input v-model.number="form.random_rule.segments_max" type="number" min="1" max="8" class="input" />
          </label>
          <div class="space-y-1">
            <label class="block space-y-1">
              <span class="block text-xs text-gray-600 dark:text-gray-300">{{
                t('benefit.timedOpen.editor.durationMin')
              }}</span>
              <input
                v-model.number="form.random_rule.duration_min_minutes"
                type="number"
                min="5"
                class="input"
                data-test="duration-min-input"
              />
            </label>
            <div class="flex flex-wrap gap-1">
              <button
                v-for="preset in DURATION_PRESETS"
                :key="'min-' + preset.value"
                type="button"
                :data-test="`duration-min-preset-${preset.value}`"
                class="rounded border px-1.5 py-0.5 text-[11px] transition-colors"
                :class="
                  form.random_rule.duration_min_minutes === preset.value
                    ? 'border-primary-500 bg-primary-50 font-medium text-primary-700 dark:border-primary-400 dark:bg-primary-900/30 dark:text-primary-300'
                    : 'border-gray-200 bg-white text-gray-600 hover:border-gray-300 dark:border-dark-600 dark:bg-dark-800 dark:text-gray-300'
                "
                @click="form.random_rule.duration_min_minutes = preset.value"
              >
                {{ preset.label }}
              </button>
            </div>
          </div>
          <div class="space-y-1">
            <label class="block space-y-1">
              <span class="block text-xs text-gray-600 dark:text-gray-300">{{
                t('benefit.timedOpen.editor.durationMax')
              }}</span>
              <input
                v-model.number="form.random_rule.duration_max_minutes"
                type="number"
                min="5"
                class="input"
                data-test="duration-max-input"
              />
            </label>
            <div class="flex flex-wrap gap-1">
              <button
                v-for="preset in DURATION_PRESETS"
                :key="'max-' + preset.value"
                type="button"
                :data-test="`duration-max-preset-${preset.value}`"
                class="rounded border px-1.5 py-0.5 text-[11px] transition-colors"
                :class="
                  form.random_rule.duration_max_minutes === preset.value
                    ? 'border-primary-500 bg-primary-50 font-medium text-primary-700 dark:border-primary-400 dark:bg-primary-900/30 dark:text-primary-300'
                    : 'border-gray-200 bg-white text-gray-600 hover:border-gray-300 dark:border-dark-600 dark:bg-dark-800 dark:text-gray-300'
                "
                @click="form.random_rule.duration_max_minutes = preset.value"
              >
                {{ preset.label }}
              </button>
            </div>
          </div>
          <label class="space-y-1">
            <span class="block text-xs text-gray-600 dark:text-gray-300">{{
              t('benefit.timedOpen.editor.dailyCap')
            }}</span>
            <input
              v-model.number="form.random_rule.total_daily_minutes_cap"
              type="number"
              min="0"
              class="input"
              data-test="daily-cap-input"
            />
          </label>
          <label class="space-y-1">
            <span class="block text-xs text-gray-600 dark:text-gray-300">{{
              t('benefit.timedOpen.editor.minGap')
            }}</span>
            <input v-model.number="form.random_rule.min_gap_minutes" type="number" min="0" class="input" />
          </label>
          <label class="space-y-1">
            <span class="block text-xs text-gray-600 dark:text-gray-300">{{
              t('benefit.timedOpen.editor.stepMinutes')
            }}</span>
            <select
              v-model.number="form.random_rule.step_minutes"
              class="input"
              data-test="timed-open-step-select"
            >
              <option v-for="opt in stepMinuteOptions" :key="opt.value" :value="opt.value">
                {{ opt.label }}
              </option>
            </select>
          </label>
          <label class="space-y-1">
            <span class="block text-xs text-gray-600 dark:text-gray-300">{{
              t('benefit.timedOpen.editor.generateAheadDays')
            }}</span>
            <input
              v-model.number="form.random_rule.generate_ahead_days"
              type="number"
              min="0"
              max="7"
              class="input"
            />
          </label>
        </div>
        <div class="space-y-1">
          <span class="block text-xs text-gray-600 dark:text-gray-300">{{
            t('benefit.timedOpen.editor.activeWeekdays')
          }}</span>
          <div class="flex flex-wrap gap-3">
            <label v-for="wd in [1, 2, 3, 4, 5, 6, 0]" :key="wd" class="flex items-center gap-1.5 text-xs">
              <input v-model="form.random_rule.active_weekdays" type="checkbox" :value="wd" class="rounded" />
              <span>{{ t('benefit.timedOpen.editor.weekdays.' + wd) }}</span>
            </label>
          </div>
        </div>
      </template>

      <p
        v-if="randomFeasibilityWarning"
        data-test="timed-open-feasibility-warning"
        class="rounded-lg border border-amber-200 bg-amber-50 px-3 py-2 text-xs text-amber-800 dark:border-amber-800/60 dark:bg-amber-900/25 dark:text-amber-200"
      >
        {{ randomFeasibilityWarning }}
      </p>

      <div class="flex flex-wrap items-center gap-3 pt-1">
        <button type="button" class="btn btn-secondary" :disabled="previewBusy" @click="runPreview">
          {{ previewBusy ? '…' : t('benefit.timedOpen.editor.previewBtn') }}
        </button>
        <span v-if="previewError" class="text-xs text-red-600 dark:text-red-400">{{ previewError }}</span>
      </div>

      <!-- 7-Day Visual Timeline Preview -->
      <div
        v-if="previewDays.length"
        data-test="timed-open-preview-timeline"
        class="space-y-2 rounded-lg bg-gray-50 p-3 dark:bg-dark-800/70"
      >
        <div class="text-xs font-semibold text-gray-700 dark:text-gray-200">
          {{ t('benefit.timedOpen.editor.previewTitle') }}
        </div>
        <div v-for="day in previewDays" :key="day.schedule_date" class="space-y-1">
          <div class="flex flex-wrap items-center justify-between gap-2 text-xs tabular-nums">
            <span class="font-medium">
              {{ day.schedule_date }} ({{ t('benefit.timedOpen.editor.weekdays.' + day.weekday) }})
            </span>
            <span class="text-gray-500 dark:text-gray-400">
              <template v-if="day.is_closed || !day.windows.length">
                {{ t('benefit.timedOpen.editor.previewClosed') }}
              </template>
              <template v-else>
                {{ day.windows.map((w) => formatWindowSpan(w, day.timezone)).join(' / ') }}
              </template>
              <template v-if="day.seed">
                · {{ t('benefit.timedOpen.editor.previewSeed', { seed: day.seed }) }}
              </template>
            </span>
          </div>
          <div class="relative h-3 w-full overflow-hidden rounded bg-gray-200 dark:bg-dark-700">
            <div
              v-for="(bar, bIdx) in timelineBars(day)"
              :key="bIdx"
              class="absolute top-0 h-full bg-emerald-500/85"
              :style="{ left: bar.left + '%', width: bar.width + '%' }"
              :title="bar.label"
            ></div>
          </div>
        </div>
        <div class="flex justify-between text-[10px] tabular-nums text-gray-400">
          <span>00:00</span><span>06:00</span><span>12:00</span><span>18:00</span><span>24:00</span>
        </div>
      </div>
    </fieldset>

    <!-- Audience Targeting -->
    <fieldset class="space-y-4 rounded-xl border border-gray-200 p-4 dark:border-dark-600">
      <legend class="px-1 text-sm font-semibold text-gray-900 dark:text-white">
        {{ t('benefit.timedOpen.editor.audienceSection') }}
      </legend>
      <div class="grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
        <label class="space-y-1">
          <span class="block text-xs text-gray-600 dark:text-gray-300">{{
            t('benefit.timedOpen.editor.audienceMode')
          }}</span>
          <select v-model="form.audience.mode" class="input" data-test="timed-open-audience-mode">
            <option value="all">{{ t('benefit.timedOpen.editor.audienceAll') }}</option>
            <option value="filtered">{{ t('benefit.timedOpen.editor.audienceFiltered') }}</option>
            <option value="whitelist">{{ t('benefit.timedOpen.editor.audienceWhitelist') }}</option>
          </select>
        </label>
        <label
          v-if="form.audience.mode !== 'whitelist'"
          class="flex items-center gap-2 sm:pt-5"
          data-test="timed-open-include-restricted-wrap"
        >
          <input
            v-model="form.audience.include_restricted_public_users"
            type="checkbox"
            class="rounded"
            data-test="timed-open-include-restricted"
          />
          <span class="text-xs">{{ t('benefit.timedOpen.editor.includeRestricted') }}</span>
        </label>
        <p
          v-else
          data-test="timed-open-whitelist-bypass-hint"
          class="flex items-center rounded-lg border border-sky-200/80 bg-sky-50/70 px-3 py-2 text-xs text-sky-800 sm:col-span-1 lg:col-span-2 dark:border-sky-900/50 dark:bg-sky-950/30 dark:text-sky-200"
        >
          {{ t('benefit.timedOpen.editor.whitelistBypassHint') }}
        </p>
      </div>

      <div
        v-if="form.audience.mode === 'filtered'"
        data-test="timed-open-filtered-section"
        class="space-y-4 rounded-lg border border-gray-100 bg-gray-50/60 p-3.5 dark:border-dark-700 dark:bg-dark-800/40"
      >
        <div class="grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
          <label class="space-y-1">
            <span class="block text-xs text-gray-600 dark:text-gray-300">{{
              t('benefit.timedOpen.editor.minAccountAgeDays')
            }}</span>
            <input v-model.number="form.audience.min_account_age_days" type="number" min="0" class="input" />
          </label>
          <label class="space-y-1">
            <span class="block text-xs text-gray-600 dark:text-gray-300">{{
              t('benefit.timedOpen.editor.minTotalRecharged')
            }}</span>
            <input
              v-model.number="form.audience.min_total_recharged"
              type="number"
              min="0"
              step="0.01"
              class="input"
            />
          </label>
          <label class="space-y-1">
            <span class="block text-xs text-gray-600 dark:text-gray-300">{{
              t('benefit.timedOpen.editor.minBalance')
            }}</span>
            <input v-model.number="form.audience.min_balance" type="number" min="0" step="0.01" class="input" />
          </label>
          <label class="flex items-center gap-2 sm:col-span-2 lg:col-span-3">
            <input
              v-model="form.audience.require_real_payment"
              type="checkbox"
              class="rounded"
              data-test="timed-open-require-real-payment"
            />
            <span class="text-xs font-medium">{{ t('benefit.timedOpen.editor.requireRealPayment') }}</span>
          </label>
          <div class="space-y-1.5 sm:col-span-2 lg:col-span-3">
            <span class="block text-xs text-gray-600 dark:text-gray-300">{{
              t('benefit.timedOpen.editor.allowedSignupSources')
            }}</span>
            <div class="flex flex-wrap gap-2" data-test="timed-open-signup-sources">
              <button
                v-for="source in TIMED_OPEN_SIGNUP_SOURCES"
                :key="source"
                type="button"
                :data-test="`timed-open-signup-source-${source}`"
                :aria-pressed="selectedSignupSources.includes(source)"
                class="rounded-lg border px-2.5 py-1 text-xs font-medium transition-colors"
                :class="
                  selectedSignupSources.includes(source)
                    ? 'border-primary-500 bg-primary-50 text-primary-700 dark:border-primary-400 dark:bg-primary-900/30 dark:text-primary-300'
                    : 'border-gray-200 bg-white text-gray-600 hover:border-gray-300 hover:bg-gray-50 dark:border-dark-600 dark:bg-dark-800 dark:text-gray-300 dark:hover:bg-dark-700'
                "
                @click="toggleSignupSource(source)"
              >
                {{ signupSourceLabel(source) }}
              </button>
              <button
                v-for="legacySrc in legacyCustomSignupSources"
                :key="'legacy-' + legacySrc"
                type="button"
                :data-test="`timed-open-signup-source-legacy-${legacySrc}`"
                :aria-pressed="selectedSignupSources.includes(legacySrc)"
                class="rounded-lg border px-2.5 py-1 text-xs font-medium transition-colors"
                :class="
                  selectedSignupSources.includes(legacySrc)
                    ? 'border-amber-500 bg-amber-50 text-amber-800 dark:border-amber-400 dark:bg-amber-900/30 dark:text-amber-200'
                    : 'border-dashed border-gray-300 bg-white text-gray-500 dark:border-dark-600 dark:bg-dark-800 dark:text-gray-400'
                "
                @click="toggleSignupSource(legacySrc)"
              >
                {{ t('benefit.timedOpen.editor.signupSourceLegacy', { source: legacySrc }) }}
              </button>
            </div>
            <p class="text-[11px] text-gray-500 dark:text-gray-400">
              {{ t('benefit.timedOpen.editor.allowedSignupSourcesHint') }}
            </p>
          </div>
          <label class="space-y-1">
            <span class="block text-xs text-gray-600 dark:text-gray-300">{{
              t('benefit.timedOpen.editor.subscriptionFilter')
            }}</span>
            <select
              v-model="form.audience.subscription_filter"
              class="input"
              data-test="timed-open-sub-filter"
            >
              <option value="any">{{ t('benefit.timedOpen.editor.subAny') }}</option>
              <option value="has_active">{{ t('benefit.timedOpen.editor.subHasActive') }}</option>
              <option value="no_active">{{ t('benefit.timedOpen.editor.subNoActive') }}</option>
            </select>
          </label>
          <label class="space-y-1 sm:col-span-1 lg:col-span-2">
            <span class="block text-xs text-gray-600 dark:text-gray-300">{{
              t('benefit.timedOpen.editor.subGroupIDs')
            }}</span>
            <input
              v-model="subGroupIdsText"
              class="input disabled:cursor-not-allowed disabled:opacity-50"
              placeholder="1, 2"
              :disabled="form.audience.subscription_filter === 'any'"
              data-test="timed-open-sub-group-ids"
            />
            <span
              data-test="timed-open-sub-group-ids-hint"
              class="block text-[11px] text-gray-500 dark:text-gray-400"
            >
              {{ t('benefit.timedOpen.editor.subGroupIDsHint') }}
            </span>
          </label>
        </div>
      </div>

      <div class="grid gap-4 sm:grid-cols-2">
        <label class="space-y-1">
          <span class="block text-xs text-gray-600 dark:text-gray-300">{{
            t('benefit.timedOpen.editor.whitelistIDs')
          }}</span>
          <input v-model="whitelistText" class="input" placeholder="101, 102" />
          <span class="block text-[11px] text-gray-500 dark:text-gray-400">
            {{ t('benefit.timedOpen.editor.whitelistIDsHint') }}
          </span>
        </label>
        <label class="space-y-1">
          <span class="block text-xs text-gray-600 dark:text-gray-300">{{
            t('benefit.timedOpen.editor.blacklistIDs')
          }}</span>
          <input v-model="blacklistText" class="input" placeholder="201, 202" />
        </label>
      </div>
    </fieldset>

    <div class="flex flex-wrap gap-2">
      <button type="submit" class="btn btn-primary" :disabled="saving || !form.group_id">
        {{ t('benefit.timedOpen.editor.saveDraft') }}
      </button>
      <button type="button" class="btn btn-secondary" @click="emit('cancel')">{{ t('benefit.cancel') }}</button>
    </div>
  </form>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useAppStore } from '@/stores/app'
import { formatLocalHHMM, localDateKey } from '@/utils/timedOpen'
import type { Group } from '@/types'
import {
  editMarketing,
  previewTimedOpenSchedule,
  type TimedOpenCampaignSpec,
  type TimedOpenDayPreview,
  type TimedOpenMaterializedWindow
} from '@/api/benefits'
import {
  formatSignupSourceLabel,
  TIMED_OPEN_SIGNUP_SOURCES
} from '@/utils/timedOpenEligibility'

const props = defineProps<{
  groups: Group[]
  initialRow?: { id?: number; version?: number; spec?: TimedOpenCampaignSpec } | null
}>()

const emit = defineEmits<{
  (e: 'saved'): void
  (e: 'cancel'): void
}>()

const { t, te } = useI18n()
const app = useAppStore()

const weekdayOptions = ['1', '2', '3', '4', '5', '6', '0']
const existingId = computed(() => props.initialRow?.id ?? 0)
const existingVersion = computed(() => props.initialRow?.version ?? 0)
const timezoneOptions = computed(() => {
  const zones = ['Asia/Shanghai', 'UTC', 'America/New_York', 'Europe/London', 'Asia/Tokyo']
  const saved = props.initialRow?.spec?.timezone
  if (saved && !zones.includes(saved)) zones.push(saved)
  return zones
})

function defaultSpec(): TimedOpenCampaignSpec {
  const now = Math.floor(Date.now() / 60000) * 60000
  return {
    name: '',
    description: '',
    group_id: 0,
    starts_at: new Date(now).toISOString(),
    ends_at: new Date(now + 7 * 86400000).toISOString(),
    timezone: 'Asia/Shanghai',
    visibility_mode: 'advance_preview',
    allow_prebind: true,
    preview_ahead_hours: 24,
    schedule_mode: 'manual',
    manual_rule: {
      default_windows: [{ start: '10:00', end: '12:00' }],
      weekday_rules: {}
    },
    random_rule: {
      allowed_start: '09:00',
      allowed_end: '22:00',
      segments_min: 1,
      segments_max: 2,
      duration_min_minutes: 60,
      duration_max_minutes: 120,
      total_daily_minutes_cap: 240,
      min_gap_minutes: 30,
      step_minutes: 60,
      active_weekdays: [1, 2, 3, 4, 5, 6, 0],
      generate_ahead_days: 7
    },
    audience: {
      mode: 'all',
      include_restricted_public_users: false,
      min_account_age_days: 0,
      min_total_recharged: 0,
      require_real_payment: false,
      min_balance: 0,
      subscription_filter: 'any'
    }
  }
}

function dateTimeInput(instant: string | number, timezone: string): string {
  const date = localDateKey(instant, timezone)
  return date ? `${date}T${formatLocalHHMM(instant, timezone)}` : ''
}

// Retain the original instant (including seconds) until this field is edited.
// On a DST transition try both offsets and reject nonexistent local times.
function campaignBound(field: 'starts_at' | 'ends_at') {
  return computed({
    get: () => dateTimeInput(form.value[field], form.value.timezone),
    set(value: string) {
      const { timezone } = form.value
      if (value) {
        const wallTime = Date.parse(value + 'Z')
        for (const sample of [wallTime - 86400000, wallTime + 86400000]) {
          const offset = Date.parse(dateTimeInput(sample, timezone) + 'Z') - sample
          const instant = wallTime - offset
          if (dateTimeInput(instant, timezone) === value) {
            form.value[field] = new Date(instant).toISOString()
            return
          }
        }
        app.showError(t('benefit.timedOpen.editor.invalidLocalTime', { timezone }))
      }
      form.value[field] = ''
    }
  })
}

const form = ref<TimedOpenCampaignSpec>(defaultSpec())
const legacyStepMinute = ref<number | null>(null)
const DURATION_PRESETS = computed(() => [
  { value: 60, label: t('benefit.timedOpen.editor.durationOption60') },
  { value: 120, label: t('benefit.timedOpen.editor.durationOption120') }
])
const stepMinuteOptions = computed(() => {
  const opts = [...DURATION_PRESETS.value]
  if (
    legacyStepMinute.value !== null &&
    legacyStepMinute.value > 0 &&
    !opts.some((opt) => opt.value === legacyStepMinute.value)
  ) {
    opts.unshift({
      value: legacyStepMinute.value,
      label: t('benefit.timedOpen.editor.durationOptionLegacy', {
        minutes: legacyStepMinute.value
      })
    })
  }
  return opts
})

function parseHHMM(raw: string): number | null {
  const match = /^(\d{2}):(\d{2})$/.exec((raw || '').trim())
  if (!match) return null
  const hh = Number(match[1])
  const mm = Number(match[2])
  if (!Number.isInteger(hh) || !Number.isInteger(mm) || hh < 0 || hh > 23 || mm < 0 || mm > 59) {
    return null
  }
  return hh * 60 + mm
}

const randomFeasibilityWarning = computed(() => {
  if (form.value.schedule_mode !== 'auto_random') return ''
  const rule = form.value.random_rule
  const st = parseHHMM(rule.allowed_start)
  const enRaw = parseHHMM(rule.allowed_end)
  if (st === null || enRaw === null || st === enRaw) return ''
  const en = enRaw < st ? enRaw + 1440 : enRaw
  const rangeMinutes = en - st
  const segMin = Number(rule.segments_min)
  const segMax = Number(rule.segments_max)
  if (!Number.isFinite(segMin) || !Number.isFinite(segMax) || segMin < 1 || segMax < segMin || segMax > 8) {
    return t('benefit.timedOpen.editor.feasibilityInvalidSegments')
  }
  const durMin = Number(rule.duration_min_minutes)
  const durMax = Number(rule.duration_max_minutes)
  if (!Number.isFinite(durMin) || !Number.isFinite(durMax) || durMin < 1 || durMax < durMin || durMax > rangeMinutes) {
    return t('benefit.timedOpen.editor.feasibilityInvalidDuration')
  }
  const step = Number(rule.step_minutes)
  if (!Number.isFinite(step) || step <= 0) return ''
  const rangeSteps = Math.floor(rangeMinutes / step)
  const minDurSteps = Math.ceil(durMin / step)
  const maxDurSteps = Math.floor(durMax / step)
  const gapSteps = Math.ceil(Math.max(0, Number(rule.min_gap_minutes) || 0) / step)
  if (minDurSteps <= 0 || maxDurSteps < minDurSteps) {
    return t('benefit.timedOpen.editor.feasibilityNoStepMultiple', { step })
  }
  const requiredSteps = segMax * minDurSteps + (segMax - 1) * gapSteps
  if (requiredSteps > rangeSteps) {
    return t('benefit.timedOpen.editor.feasibilityRangeTooShort', { segments: segMax })
  }
  const cap = Number(rule.total_daily_minutes_cap) || 0
  if (cap > 0) {
    const capSteps = Math.floor(cap / step)
    const minCapSteps = segMax * minDurSteps
    if (capSteps < minCapSteps) {
      return t('benefit.timedOpen.editor.feasibilityCapTooSmall', {
        cap,
        segments: segMax,
        required: minCapSteps * step
      })
    }
  }
  return ''
})

const allowPrebind = ref(true)
const startsLocal = campaignBound('starts_at')
const endsLocal = campaignBound('ends_at')
const selectedSignupSources = ref<string[]>([])
const legacyCustomSignupSources = ref<string[]>([])
const subGroupIdsText = ref('')
const whitelistText = ref('')
const blacklistText = ref('')
const newWeekdayKey = ref('6')
const saving = ref(false)
const previewBusy = ref(false)
const previewError = ref('')
const previewDays = ref<TimedOpenDayPreview[]>([])

function signupSourceLabel(source: string): string {
  return formatSignupSourceLabel(source, { t, te })
}

function toggleSignupSource(source: string) {
  const idx = selectedSignupSources.value.indexOf(source)
  if (idx >= 0) {
    selectedSignupSources.value.splice(idx, 1)
  } else {
    selectedSignupSources.value.push(source)
  }
}

function hydrateFromProps() {
  const src = props.initialRow?.spec
  const next = src ? (JSON.parse(JSON.stringify(src)) as TimedOpenCampaignSpec) : defaultSpec()
  if (!next.manual_rule) next.manual_rule = { default_windows: [{ start: '10:00', end: '12:00' }] }
  if (!next.manual_rule.default_windows) next.manual_rule.default_windows = []
  if (!next.manual_rule.weekday_rules) next.manual_rule.weekday_rules = {}
  if (!next.random_rule) next.random_rule = defaultSpec().random_rule
  const savedStep = Number(next.random_rule.step_minutes)
  legacyStepMinute.value =
    src && Number.isFinite(savedStep) && savedStep > 0 && savedStep !== 60 && savedStep !== 120
      ? savedStep
      : null
  if (!next.audience) next.audience = defaultSpec().audience
  if (!next.timezone) next.timezone = 'Asia/Shanghai'
  form.value = next
  allowPrebind.value = next.allow_prebind !== false
  const normalizedSources = Array.from(
    new Set(
      (next.audience.allowed_signup_sources || [])
        .map((s) => (s || '').trim().toLowerCase())
        .filter(Boolean)
    )
  )
  selectedSignupSources.value = normalizedSources
  legacyCustomSignupSources.value = normalizedSources.filter(
    (s) => !(TIMED_OPEN_SIGNUP_SOURCES as readonly string[]).includes(s)
  )
  subGroupIdsText.value = (next.audience.subscription_group_ids || []).join(', ')
  whitelistText.value = (next.audience.whitelist_user_ids || []).join(', ')
  blacklistText.value = (next.audience.blacklist_user_ids || []).join(', ')
  previewDays.value = []
  previewError.value = ''
}

watch(() => props.initialRow, hydrateFromProps, { immediate: true })

function isEligibleStandardGroup(g: Group): boolean {
  return g.subscription_type === 'standard' && g.status === 'active'
}

function groupOptionTitle(g: Group): string {
  if (g.subscription_type === 'subscription') return t('benefit.timedOpen.editor.groupDisabledSubscription')
  if (g.status !== 'active') return t('benefit.timedOpen.editor.groupDisabledInactive')
  return g.name
}

const weekdayEntries = computed(() =>
  Object.entries(form.value.manual_rule.weekday_rules || {}).map(([day, windows]) => ({
    day,
    windows: windows || []
  }))
)

function addDefaultWindow() {
  form.value.manual_rule.default_windows.push({ start: '14:00', end: '16:00' })
}

function addWeekdayRule() {
  if (!form.value.manual_rule.weekday_rules) form.value.manual_rule.weekday_rules = {}
  if (!form.value.manual_rule.weekday_rules[newWeekdayKey.value]) {
    form.value.manual_rule.weekday_rules[newWeekdayKey.value] = [{ start: '12:00', end: '14:00' }]
  }
}

function removeWeekdayRule(day: string) {
  if (form.value.manual_rule.weekday_rules) delete form.value.manual_rule.weekday_rules[day]
}

function toggleWeekdayClosed(day: string, closed: boolean) {
  if (!form.value.manual_rule.weekday_rules) form.value.manual_rule.weekday_rules = {}
  form.value.manual_rule.weekday_rules[day] = closed ? [] : [{ start: '12:00', end: '14:00' }]
}

function parseIds(text: string): number[] | undefined {
  const ids = text
    .split(',')
    .map((s) => Number(s.trim()))
    .filter((n) => Number.isInteger(n) && n > 0)
  return ids.length ? ids : undefined
}

function buildPayloadSpec(): TimedOpenCampaignSpec {
  const spec = JSON.parse(JSON.stringify(form.value)) as TimedOpenCampaignSpec
  spec.allow_prebind = allowPrebind.value
  if (spec.audience.mode === 'whitelist') {
    spec.audience.include_restricted_public_users = false
  }
  if (spec.audience.mode === 'filtered') {
    spec.audience.allowed_signup_sources = selectedSignupSources.value.length
      ? [...selectedSignupSources.value]
      : undefined
    spec.audience.subscription_group_ids =
      spec.audience.subscription_filter === 'any' ? undefined : parseIds(subGroupIdsText.value)
  } else {
    spec.audience.min_account_age_days = 0
    spec.audience.min_total_recharged = 0
    spec.audience.min_balance = 0
    spec.audience.require_real_payment = false
    spec.audience.allowed_signup_sources = undefined
    spec.audience.subscription_filter = 'any'
    spec.audience.subscription_group_ids = undefined
  }
  spec.audience.whitelist_user_ids = parseIds(whitelistText.value)
  spec.audience.blacklist_user_ids = parseIds(blacklistText.value)
  return spec
}

function formatWindowSpan(w: TimedOpenMaterializedWindow, tz: string): string {
  return `${formatLocalHHMM(w.starts_at, tz)}–${formatLocalHHMM(w.ends_at, tz)}`
}

function minutesOfDay(isoStr: string, tz: string): number {
  const hhmm = formatLocalHHMM(isoStr, tz)
  const [h, m] = hhmm.split(':').map(Number)
  return h * 60 + m
}

function timelineBars(day: TimedOpenDayPreview) {
  return day.windows.map((w) => {
    const startMin = minutesOfDay(w.starts_at, day.timezone)
    let endMin = minutesOfDay(w.ends_at, day.timezone)
    if (endMin <= startMin) endMin = 1440
    return {
      left: Math.max(0, Math.min(100, (startMin / 1440) * 100)),
      width: Math.max(1, Math.min(100, ((endMin - startMin) / 1440) * 100)),
      label: formatWindowSpan(w, day.timezone)
    }
  })
}

async function runPreview() {
  previewBusy.value = true
  previewError.value = ''
  try {
    const spec = buildPayloadSpec()
    previewDays.value = await previewTimedOpenSchedule(spec, 7)
  } catch (err) {
    previewDays.value = []
    previewError.value = (err as Error)?.message || t('benefit.error')
  } finally {
    previewBusy.value = false
  }
}

async function save() {
  if (saving.value) return
  saving.value = true
  try {
    const spec = buildPayloadSpec()
    const payload: Record<string, unknown> = {
      campaign_type: 'group_timed_open',
      timed_open: spec
    }
    if (existingId.value > 0) {
      payload.id = existingId.value
      payload.version = existingVersion.value
    }
    await editMarketing('campaigns', payload)
    app.showSuccess(t('benefit.timedOpen.editor.savedSuccess'))
    emit('saved')
  } catch (err) {
    app.showError((err as Error)?.message || t('benefit.error'))
  } finally {
    saving.value = false
  }
}
</script>
