<template>
  <div class="space-y-4">
    <!-- Grok Batch Mode Notice -->
    <div
      v-if="isGrokAccount"
      class="flex items-start gap-2.5 rounded-xl border border-amber-200 bg-amber-50/80 px-3.5 py-2.5 text-xs text-amber-800 dark:border-amber-500/30 dark:bg-amber-900/20 dark:text-amber-200"
    >
      <Icon name="infoCircle" size="sm" class="mt-0.5 shrink-0 text-amber-600 dark:text-amber-400" />
      <span>{{ t('admin.accounts.batchTest.grokTextOnlyNotice') }}</span>
    </div>

    <!-- Model Selection Section -->
    <div class="rounded-xl border border-gray-200 bg-gray-50/60 p-3.5 dark:border-dark-600 dark:bg-dark-800/60">
      <div class="flex flex-wrap items-center justify-between gap-2">
        <div class="flex items-center gap-2">
          <span class="text-sm font-medium text-gray-800 dark:text-gray-200">
            {{ t('admin.accounts.batchTest.selectModels') }}
          </span>
          <span
            class="rounded-full bg-primary-100 px-2 py-0.5 text-xs font-semibold text-primary-700 dark:bg-primary-500/20 dark:text-primary-300"
          >
            {{ t('admin.accounts.batchTest.selectedCount', { selected: selectedModelIds.length, total: selectableModels.length }) }}
          </span>
        </div>

        <div class="flex flex-wrap items-center gap-1.5">
          <button
            type="button"
            class="rounded-lg border border-gray-200 bg-white px-2.5 py-1 text-xs font-medium text-gray-700 transition-colors hover:bg-gray-100 disabled:cursor-not-allowed disabled:opacity-50 dark:border-dark-500 dark:bg-dark-700 dark:text-gray-300 dark:hover:bg-dark-600"
            :disabled="isRunning || selectableFilteredModels.length === 0"
            @click="selectAllFiltered"
          >
            {{ t('admin.accounts.batchTest.selectAll') }}
          </button>
          <button
            type="button"
            class="rounded-lg border border-gray-200 bg-white px-2.5 py-1 text-xs font-medium text-gray-700 transition-colors hover:bg-gray-100 disabled:cursor-not-allowed disabled:opacity-50 dark:border-dark-500 dark:bg-dark-700 dark:text-gray-300 dark:hover:bg-dark-600"
            :disabled="isRunning || selectableFilteredModels.length === 0"
            @click="invertSelectionFiltered"
          >
            {{ t('admin.accounts.batchTest.invertSelection') }}
          </button>
          <button
            type="button"
            class="rounded-lg border border-gray-200 bg-white px-2.5 py-1 text-xs font-medium text-gray-700 transition-colors hover:bg-gray-100 disabled:cursor-not-allowed disabled:opacity-50 dark:border-dark-500 dark:bg-dark-700 dark:text-gray-300 dark:hover:bg-dark-600"
            :disabled="isRunning || selectedModelIds.length === 0"
            @click="clearSelection"
          >
            {{ t('admin.accounts.batchTest.clearSelection') }}
          </button>
        </div>
      </div>

      <!-- Search + Custom Model Input -->
      <div class="mt-3 grid grid-cols-1 gap-2.5 md:grid-cols-2">
        <div class="relative">
          <Icon
            name="search"
            size="sm"
            class="pointer-events-none absolute left-3 top-1/2 -translate-y-1/2 text-gray-400"
          />
          <input
            v-model="searchQuery"
            type="text"
            :disabled="isRunning"
            :placeholder="t('admin.accounts.batchTest.searchPlaceholder')"
            class="w-full rounded-lg border border-gray-200 bg-white py-1.5 pl-9 pr-8 text-sm text-gray-900 placeholder-gray-400 focus:border-primary-500 focus:outline-none focus:ring-2 focus:ring-primary-500/20 disabled:opacity-60 dark:border-dark-500 dark:bg-dark-700 dark:text-gray-100 dark:placeholder-dark-400"
          />
          <button
            v-if="searchQuery"
            type="button"
            class="absolute right-2 top-1/2 -translate-y-1/2 rounded p-0.5 text-gray-400 hover:text-gray-600 dark:hover:text-gray-200"
            @click="searchQuery = ''"
          >
            <Icon name="x" size="xs" />
          </button>
        </div>

        <div class="flex items-center gap-2">
          <input
            v-model="customModelInput"
            type="text"
            :disabled="isRunning"
            :placeholder="t('admin.accounts.batchTest.customModelPlaceholder')"
            class="min-w-0 flex-1 rounded-lg border border-gray-200 bg-white px-3 py-1.5 text-sm text-gray-900 placeholder-gray-400 focus:border-primary-500 focus:outline-none focus:ring-2 focus:ring-primary-500/20 disabled:opacity-60 dark:border-dark-500 dark:bg-dark-700 dark:text-gray-100 dark:placeholder-dark-400"
            @paste="onCustomModelPaste"
            @keydown.enter.prevent="addCustomModels"
          />
          <button
            type="button"
            class="inline-flex shrink-0 items-center gap-1 rounded-lg bg-gray-900 px-3 py-1.5 text-xs font-medium text-white transition-colors hover:bg-gray-800 disabled:cursor-not-allowed disabled:opacity-50 dark:bg-dark-500 dark:hover:bg-dark-400"
            :disabled="isRunning || !customModelInput.trim()"
            @click="addCustomModels"
          >
            <Icon name="plus" size="xs" :stroke-width="2" />
            {{ t('admin.accounts.batchTest.addCustomModels') }}
          </button>
        </div>
      </div>

      <!-- Loading Skeleton -->
      <div v-if="loadingModels" class="mt-3 grid grid-cols-1 gap-2 sm:grid-cols-2 lg:grid-cols-3">
        <div
          v-for="idx in 6"
          :key="idx"
          class="h-10 animate-pulse rounded-lg border border-gray-200 bg-gray-200/70 dark:border-dark-600 dark:bg-dark-700"
        />
      </div>

      <!-- Empty State -->
      <div
        v-else-if="filteredModelItems.length === 0"
        class="mt-3 rounded-lg border border-dashed border-gray-300 py-6 text-center text-xs text-gray-500 dark:border-dark-500 dark:text-dark-400"
      >
        {{
          allModelItems.length === 0
            ? t('admin.accounts.batchTest.emptyModelsHint')
            : t('admin.accounts.batchTest.noMatchingModels')
        }}
      </div>

      <!-- Checkbox Grid -->
      <div
        v-else
        class="mt-3 grid max-h-48 grid-cols-1 gap-1.5 overflow-y-auto pr-1 sm:grid-cols-2 lg:grid-cols-3"
      >
        <label
          v-for="item in filteredModelItems"
          :key="item.id"
          :title="item.disabledReason || item.id"
          :class="[
            'flex items-center justify-between gap-2 rounded-lg border px-2.5 py-2 text-xs transition-colors',
            item.disabled
              ? 'cursor-not-allowed border-gray-200/70 bg-gray-100/70 text-gray-400 dark:border-dark-600 dark:bg-dark-800/50 dark:text-dark-500'
              : isModelSelected(item.id)
                ? 'cursor-pointer border-primary-400 bg-primary-50/70 text-gray-900 dark:border-primary-500/60 dark:bg-primary-500/10 dark:text-gray-100'
                : 'cursor-pointer border-gray-200 bg-white text-gray-700 hover:border-gray-300 dark:border-dark-600 dark:bg-dark-700/70 dark:text-gray-200 dark:hover:border-dark-500'
          ]"
        >
          <div class="flex min-w-0 items-center gap-2">
            <input
              type="checkbox"
              class="h-3.5 w-3.5 rounded border-gray-300 text-primary-600 focus:ring-primary-500 disabled:cursor-not-allowed disabled:opacity-50 dark:border-dark-500 dark:bg-dark-700"
              :checked="isModelSelected(item.id)"
              :disabled="isRunning || item.disabled"
              @change="toggleModelSelection(item.id)"
            />
            <div class="min-w-0">
              <div class="truncate font-mono text-xs font-medium">{{ item.id }}</div>
              <div
                v-if="item.displayName && item.displayName !== item.id"
                class="truncate text-[11px] text-gray-500 dark:text-dark-400"
              >
                {{ item.displayName }}
              </div>
            </div>
          </div>

          <div class="flex shrink-0 items-center gap-1">
            <span
              v-if="item.isWildcard"
              class="rounded bg-gray-200 px-1.5 py-0.5 text-[10px] font-medium text-gray-600 dark:bg-dark-600 dark:text-dark-300"
            >
              {{ t('admin.accounts.batchTest.wildcardBadge') }}
            </span>
            <span
              v-else-if="item.isUnsupportedGrokMedia"
              class="rounded bg-amber-100 px-1.5 py-0.5 text-[10px] font-medium text-amber-700 dark:bg-amber-500/20 dark:text-amber-300"
            >
              {{ t('admin.accounts.batchTest.singleOnlyBadge') }}
            </span>
            <span
              v-else-if="item.isExplicit"
              class="rounded bg-sky-100 px-1.5 py-0.5 text-[10px] font-medium text-sky-700 dark:bg-sky-500/20 dark:text-sky-300"
            >
              {{ t('admin.accounts.batchTest.explicitBadge') }}
            </span>
            <span
              v-else-if="item.isCustom"
              class="rounded bg-purple-100 px-1.5 py-0.5 text-[10px] font-medium text-purple-700 dark:bg-purple-500/20 dark:text-purple-300"
            >
              {{ t('admin.accounts.batchTest.customBadge') }}
            </span>

            <button
              v-if="item.isCustom && !isRunning"
              type="button"
              class="rounded p-0.5 text-gray-400 hover:bg-gray-200 hover:text-gray-700 dark:hover:bg-dark-600 dark:hover:text-gray-200"
              :title="t('common.delete')"
              @click.stop.prevent="removeCustomModel(item.id)"
            >
              <Icon name="x" size="xs" />
            </button>
          </div>
        </label>
      </div>
    </div>

    <!-- Execution Controls -->
    <div class="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-gray-200 bg-white px-3.5 py-2.5 dark:border-dark-600 dark:bg-dark-800">
      <div class="flex flex-wrap items-center gap-3">
        <!-- Concurrency -->
        <div class="flex items-center gap-2">
          <span class="text-xs font-medium text-gray-600 dark:text-gray-300">
            {{ t('admin.accounts.batchTest.concurrency') }}
          </span>
          <div class="inline-flex rounded-lg border border-gray-200 bg-gray-100 p-0.5 dark:border-dark-500 dark:bg-dark-700">
            <button
              v-for="opt in concurrencyOptions"
              :key="opt.value"
              type="button"
              :disabled="isRunning"
              :class="[
                'rounded-md px-2.5 py-1 text-xs font-medium transition-colors disabled:cursor-not-allowed',
                concurrency === opt.value
                  ? 'bg-white text-primary-600 shadow-sm dark:bg-dark-600 dark:text-primary-400'
                  : 'text-gray-600 hover:text-gray-900 dark:text-gray-400 dark:hover:text-gray-200'
              ]"
              @click="concurrency = opt.value"
            >
              {{ opt.label }}
            </button>
          </div>
        </div>

        <!-- OpenAI Mode -->
        <div v-if="isOpenAIAccount" class="flex items-center gap-2">
          <span class="text-xs font-medium text-gray-600 dark:text-gray-300">
            {{ t('admin.accounts.openai.testMode') }}
          </span>
          <div class="inline-flex rounded-lg border border-gray-200 bg-gray-100 p-0.5 dark:border-dark-500 dark:bg-dark-700">
            <button
              type="button"
              :disabled="isRunning"
              :class="[
                'rounded-md px-2.5 py-1 text-xs font-medium transition-colors disabled:cursor-not-allowed',
                openAITestMode === 'default'
                  ? 'bg-white text-primary-600 shadow-sm dark:bg-dark-600 dark:text-primary-400'
                  : 'text-gray-600 hover:text-gray-900 dark:text-gray-400 dark:hover:text-gray-200'
              ]"
              @click="openAITestMode = 'default'"
            >
              {{ t('admin.accounts.openai.testModeDefault') }}
            </button>
            <button
              type="button"
              :disabled="isRunning"
              :class="[
                'rounded-md px-2.5 py-1 text-xs font-medium transition-colors disabled:cursor-not-allowed',
                openAITestMode === 'compact'
                  ? 'bg-white text-primary-600 shadow-sm dark:bg-dark-600 dark:text-primary-400'
                  : 'text-gray-600 hover:text-gray-900 dark:text-gray-400 dark:hover:text-gray-200'
              ]"
              @click="openAITestMode = 'compact'"
            >
              {{ t('admin.accounts.openai.testModeCompact') }}
            </button>
          </div>
        </div>

        <span class="text-xs text-gray-500 dark:text-dark-400">
          {{ t('admin.accounts.batchTest.readOnlySafetyHint') }}
        </span>
      </div>

      <!-- Primary Start / Stop Button -->
      <div class="flex items-center gap-2">
        <button
          v-if="isRunning"
          type="button"
          class="inline-flex items-center gap-1.5 rounded-lg bg-red-500 px-4 py-2 text-sm font-medium text-white transition-colors hover:bg-red-600"
          @click="stopTest"
        >
          <Icon name="ban" size="sm" :stroke-width="2" />
          {{ t('admin.accounts.stopTest') }}
        </button>
        <button
          v-else
          type="button"
          :disabled="loadingModels || targetModelsForRun.length === 0"
          class="inline-flex items-center gap-1.5 rounded-lg bg-primary-500 px-4 py-2 text-sm font-medium text-white transition-colors hover:bg-primary-600 disabled:cursor-not-allowed disabled:bg-primary-400/70"
          @click="startBatchTest(targetModelsForRun, false)"
        >
          <Icon name="play" size="sm" :stroke-width="2" />
          {{
            selectedModelIds.length > 0
              ? t('admin.accounts.batchTest.testSelected', { count: selectedModelIds.length })
              : t('admin.accounts.batchTest.testAll', { count: selectableModels.length })
          }}
        </button>
      </div>
    </div>

    <!-- Batch Error Banner (if transport/validation failed before stream) -->
    <div
      v-if="batchError"
      class="flex items-center gap-2 rounded-xl border border-red-200 bg-red-50 px-3.5 py-2.5 text-xs text-red-700 dark:border-red-500/30 dark:bg-red-900/20 dark:text-red-300"
    >
      <Icon name="exclamationCircle" size="sm" class="shrink-0" />
      <span>{{ batchError }}</span>
    </div>

    <!-- Real-time Progress & Results Panel -->
    <div
      v-if="results.length > 0"
      class="space-y-3 rounded-xl border border-gray-200 bg-white p-3.5 dark:border-dark-600 dark:bg-dark-800"
    >
      <!-- Progress Bar & Summary Stats -->
      <div class="space-y-2">
        <div class="flex flex-wrap items-center justify-between gap-2 text-xs">
          <div class="flex flex-wrap items-center gap-2">
            <span class="font-semibold text-gray-800 dark:text-gray-200">
              {{ t('admin.accounts.batchTest.progressLabel', { done: completedCount, total: results.length }) }}
            </span>
            <span
              v-if="effectiveConcurrency"
              class="rounded bg-gray-100 px-1.5 py-0.5 text-[11px] text-gray-600 dark:bg-dark-700 dark:text-dark-300"
            >
              {{ t('admin.accounts.batchTest.effectiveConcurrency', { count: effectiveConcurrency }) }}
            </span>
            <span class="rounded-full bg-green-100 px-2 py-0.5 font-medium text-green-700 dark:bg-green-500/20 dark:text-green-400">
              {{ t('admin.accounts.batchTest.statSuccess', { count: counts.success }) }}
            </span>
            <span class="rounded-full bg-red-100 px-2 py-0.5 font-medium text-red-700 dark:bg-red-500/20 dark:text-red-400">
              {{ t('admin.accounts.batchTest.statFailed', { count: counts.error }) }}
            </span>
            <span
              v-if="counts.skipped > 0"
              class="rounded-full bg-amber-100 px-2 py-0.5 font-medium text-amber-700 dark:bg-amber-500/20 dark:text-amber-300"
            >
              {{ t('admin.accounts.batchTest.statSkipped', { count: counts.skipped }) }}
            </span>
            <span
              v-if="counts.canceled > 0"
              class="rounded-full bg-gray-200 px-2 py-0.5 font-medium text-gray-700 dark:bg-dark-600 dark:text-gray-300"
            >
              {{ t('admin.accounts.batchTest.statCanceled', { count: counts.canceled }) }}
            </span>
            <span
              v-if="counts.unverified > 0"
              class="rounded-full bg-slate-200 px-2 py-0.5 font-medium text-slate-700 dark:bg-slate-600/40 dark:text-slate-300"
            >
              {{ t('admin.accounts.batchTest.statUnverified', { count: counts.unverified }) }}
            </span>
          </div>

          <span v-if="batchDurationMs !== null" class="font-mono text-gray-500 dark:text-dark-400">
            {{ t('admin.accounts.batchTest.totalDuration', { duration: formatMs(batchDurationMs) }) }}
          </span>
        </div>

        <div class="h-2 w-full overflow-hidden rounded-full bg-gray-100 dark:bg-dark-700">
          <div
            class="h-full rounded-full bg-primary-500 transition-all duration-300"
            :style="{ width: `${progressPercent}%` }"
          />
        </div>
      </div>

      <!-- Status Filter Tabs + Post-Test Ops Bar -->
      <div class="flex flex-wrap items-center justify-between gap-2 border-b border-gray-100 pb-2.5 dark:border-dark-700">
        <div class="flex flex-wrap items-center gap-1">
          <button
            v-for="tab in statusFilterTabs"
            :key="tab.key"
            type="button"
            :class="[
              'rounded-lg px-2.5 py-1 text-xs font-medium transition-colors',
              statusFilter === tab.key
                ? 'bg-primary-500 text-white'
                : 'bg-gray-100 text-gray-600 hover:bg-gray-200 dark:bg-dark-700 dark:text-gray-300 dark:hover:bg-dark-600'
            ]"
            @click="statusFilter = tab.key"
          >
            {{ tab.label }} ({{ tab.count }})
          </button>
        </div>

        <div class="flex flex-wrap items-center gap-2">
          <button
            type="button"
            class="inline-flex items-center gap-1 rounded-lg border border-orange-200 bg-orange-50 px-2.5 py-1 text-xs font-medium text-orange-700 transition-colors hover:bg-orange-100 disabled:cursor-not-allowed disabled:opacity-50 dark:border-orange-500/30 dark:bg-orange-500/10 dark:text-orange-300 dark:hover:bg-orange-500/20"
            :disabled="isRunning || failedModelIds.length === 0"
            @click="retryFailedModels"
          >
            <Icon name="refresh" size="xs" :stroke-width="2" />
            {{ t('admin.accounts.batchTest.retryFailed', { count: failedModelIds.length }) }}
          </button>

          <button
            type="button"
            class="inline-flex items-center gap-1 rounded-lg border border-emerald-200 bg-emerald-50 px-2.5 py-1 text-xs font-medium text-emerald-700 transition-colors hover:bg-emerald-100 disabled:cursor-not-allowed disabled:opacity-50 dark:border-emerald-500/30 dark:bg-emerald-500/10 dark:text-emerald-300 dark:hover:bg-emerald-500/20"
            :disabled="succeededModelIds.length === 0"
            @click="copyAvailableModels"
          >
            <Icon name="copy" size="xs" :stroke-width="2" />
            {{ t('admin.accounts.batchTest.copyAvailableModels', { count: succeededModelIds.length }) }}
          </button>

          <button
            type="button"
            class="inline-flex items-center gap-1 rounded-lg border border-red-200 bg-red-50 px-2.5 py-1 text-xs font-medium text-red-700 transition-colors hover:bg-red-100 disabled:cursor-not-allowed disabled:opacity-50 dark:border-red-500/30 dark:bg-red-500/10 dark:text-red-300 dark:hover:bg-red-500/20"
            :disabled="isRunning || removableFailedModelIds.length === 0"
            :title="
              explicitAccountInfo.hasMalformedConfig
                ? t('admin.accounts.batchTest.malformedMappingRemoveDisabledHint')
                : removableFailedModelIds.length === 0
                  ? t('admin.accounts.batchTest.noRemovableFailedModelsHint')
                  : ''
            "
            @click="openRemoveConfirm"
          >
            <Icon name="trash" size="xs" :stroke-width="2" />
            {{ t('admin.accounts.batchTest.removeFailedModels', { count: removableFailedModelIds.length }) }}
          </button>
        </div>
      </div>

      <!-- Results Table -->
      <div class="max-h-72 overflow-auto rounded-lg border border-gray-200 dark:border-dark-600">
        <table class="min-w-full divide-y divide-gray-200 text-left text-xs dark:divide-dark-600">
          <thead class="sticky top-0 z-10 bg-gray-50 text-[11px] font-semibold uppercase tracking-wide text-gray-500 dark:bg-dark-700 dark:text-dark-300">
            <tr>
              <th class="px-3 py-2">{{ t('admin.accounts.batchTest.colModel') }}</th>
              <th class="w-24 px-3 py-2">{{ t('admin.accounts.batchTest.colStatus') }}</th>
              <th class="w-20 px-3 py-2 text-right">{{ t('admin.accounts.ttftLabel') }}</th>
              <th class="w-24 px-3 py-2 text-right">{{ t('admin.accounts.latencyLabel') }}</th>
              <th class="px-3 py-2">{{ t('admin.accounts.batchTest.colDetail') }}</th>
              <th class="w-20 px-3 py-2 text-right">{{ t('common.actions') }}</th>
            </tr>
          </thead>
          <tbody class="divide-y divide-gray-100 bg-white dark:divide-dark-700 dark:bg-dark-800">
            <tr
              v-for="row in filteredResults"
              :key="row.modelId"
              :class="[
                'transition-colors',
                row.error ? 'cursor-pointer hover:bg-red-50/40 dark:hover:bg-red-900/10' : 'hover:bg-gray-50/70 dark:hover:bg-dark-700/40'
              ]"
              @click="row.error && openDetailModal(row)"
            >
              <td class="px-3 py-2 align-top">
                <div class="font-mono font-medium text-gray-900 dark:text-gray-100">
                  {{ row.modelId }}
                </div>
                <div
                  v-if="row.resolvedModel && row.resolvedModel !== row.modelId"
                  class="mt-0.5 font-mono text-[11px] text-gray-400 dark:text-dark-400"
                >
                  → {{ row.resolvedModel }}
                </div>
              </td>
              <td class="px-3 py-2 align-top">
                <span :class="['inline-flex items-center gap-1 rounded-full px-2 py-0.5 text-[11px] font-medium', statusBadgeClass(row.status)]">
                  <Icon
                    v-if="row.status === 'running'"
                    name="refresh"
                    size="xs"
                    class="animate-spin"
                  />
                  <Icon v-else-if="row.status === 'success'" name="check" size="xs" :stroke-width="2" />
                  <Icon v-else-if="row.status === 'error'" name="x" size="xs" :stroke-width="2" />
                  {{ statusLabel(row.status) }}
                </span>
              </td>
              <td class="px-3 py-2 text-right align-top font-mono text-gray-600 dark:text-dark-300">
                {{ row.ttftMs !== null ? formatMs(row.ttftMs) : '—' }}
              </td>
              <td class="px-3 py-2 text-right align-top font-mono text-gray-600 dark:text-dark-300">
                {{ row.latencyMs !== null ? formatMs(row.latencyMs) : '—' }}
              </td>
              <td class="max-w-xs px-3 py-2 align-top">
                <div
                  v-if="row.error"
                  :class="[
                    'line-clamp-2 break-words',
                    row.status === 'unverified'
                      ? 'text-slate-600 dark:text-slate-300'
                      : 'text-red-600 dark:text-red-400'
                  ]"
                  :title="row.error"
                >
                  {{ row.error }}
                </div>
                <div
                  v-if="row.accountLevelError"
                  class="mt-0.5 text-[11px] text-amber-600 dark:text-amber-400"
                >
                  {{ t('admin.accounts.batchTest.accountLevelFailureHint') }}
                </div>
                <div
                  v-else-if="!row.error && row.textPreview"
                  class="line-clamp-2 break-words text-gray-600 dark:text-gray-300"
                  :title="row.textPreview"
                >
                  {{ row.textPreview }}
                </div>
                <span v-else-if="!row.error" class="text-gray-400 dark:text-dark-500">—</span>
              </td>
              <td class="px-3 py-2 text-right align-top" @click.stop>
                <div class="inline-flex items-center justify-end gap-1">
                  <button
                    v-if="row.error"
                    type="button"
                    class="rounded p-1 text-gray-400 transition-colors hover:bg-gray-100 hover:text-gray-700 dark:hover:bg-dark-600 dark:hover:text-gray-200"
                    :title="t('admin.accounts.batchTest.viewErrorDetail')"
                    @click="openDetailModal(row)"
                  >
                    <Icon name="eye" size="xs" />
                  </button>
                  <button
                    type="button"
                    class="rounded p-1 text-gray-400 transition-colors hover:bg-primary-50 hover:text-primary-600 disabled:cursor-not-allowed disabled:opacity-40 dark:hover:bg-primary-500/20 dark:hover:text-primary-300"
                    :disabled="isRunning || row.status === 'skipped'"
                    :title="t('admin.accounts.batchTest.retestSingleRow')"
                    @click="retestSingleModel(row.modelId)"
                  >
                    <Icon name="refresh" size="xs" :stroke-width="2" />
                  </button>
                </div>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </div>

    <!-- Error Detail Modal -->
    <BaseDialog
      :show="Boolean(detailRow)"
      :title="t('admin.accounts.batchTest.errorDetailTitle')"
      width="normal"
      :z-index="60"
      @close="detailRow = null"
    >
      <div v-if="detailRow" class="space-y-3 text-sm">
        <div class="flex flex-wrap items-center justify-between gap-2 rounded-lg bg-gray-50 px-3 py-2 dark:bg-dark-700">
          <span class="font-mono font-semibold text-gray-900 dark:text-gray-100">
            {{ detailRow.modelId }}
          </span>
          <span :class="['rounded-full px-2 py-0.5 text-xs font-medium', statusBadgeClass(detailRow.status)]">
            {{ statusLabel(detailRow.status) }}
          </span>
        </div>
        <div class="flex flex-wrap gap-4 text-xs text-gray-500 dark:text-dark-400">
          <span v-if="detailRow.resolvedModel && detailRow.resolvedModel !== detailRow.modelId">
            {{ t('admin.accounts.batchTest.mappedTarget', { model: detailRow.resolvedModel }) }}
          </span>
          <span v-if="detailRow.errorCode">
            {{ t('admin.accounts.batchTest.errorCodeLabel', { code: detailRow.errorCode }) }}
          </span>
          <span v-if="detailRow.latencyMs !== null">
            {{ t('admin.accounts.latencyLabel') }}: {{ formatMs(detailRow.latencyMs) }}
          </span>
        </div>
        <pre
          class="max-h-64 overflow-auto whitespace-pre-wrap break-all rounded-lg border border-red-200 bg-red-50/70 p-3 font-mono text-xs text-red-700 dark:border-red-500/30 dark:bg-red-950/40 dark:text-red-300"
        >{{ detailRow.error }}</pre>
      </div>
      <template #footer>
        <div class="flex justify-end gap-2">
          <button
            type="button"
            class="inline-flex items-center gap-1.5 rounded-lg bg-gray-100 px-3 py-1.5 text-sm font-medium text-gray-700 hover:bg-gray-200 dark:bg-dark-600 dark:text-gray-200 dark:hover:bg-dark-500"
            @click="copyDetailError"
          >
            <Icon name="copy" size="sm" />
            {{ t('admin.accounts.batchTest.copyError') }}
          </button>
          <button
            type="button"
            class="rounded-lg bg-primary-500 px-3 py-1.5 text-sm font-medium text-white hover:bg-primary-600"
            @click="detailRow = null"
          >
            {{ t('common.close') }}
          </button>
        </div>
      </template>
    </BaseDialog>

    <!-- Remove Failed Models Destructive Confirm Dialog -->
    <BaseDialog
      :show="showRemoveConfirm"
      :title="t('admin.accounts.batchTest.removeConfirmTitle')"
      width="normal"
      :z-index="60"
      @close="showRemoveConfirm = false"
    >
      <div class="space-y-3 text-sm">
        <p class="text-gray-700 dark:text-gray-300">
          {{ t('admin.accounts.batchTest.removeConfirmDesc', { count: removableFailedModelIds.length }) }}
        </p>

        <div class="max-h-44 overflow-y-auto rounded-lg border border-gray-200 bg-gray-50 p-2.5 dark:border-dark-600 dark:bg-dark-800">
          <div class="flex flex-wrap gap-1.5">
            <span
              v-for="modelId in removableFailedModelIds"
              :key="modelId"
              class="rounded-md bg-red-100 px-2 py-0.5 font-mono text-xs text-red-700 dark:bg-red-500/20 dark:text-red-300"
            >
              {{ modelId }}
            </span>
          </div>
        </div>

        <div
          v-if="wouldEmptyExplicitMapping"
          class="flex items-start gap-2 rounded-lg border border-red-300 bg-red-50 p-3 text-xs text-red-700 dark:border-red-500/40 dark:bg-red-900/25 dark:text-red-300"
        >
          <Icon name="exclamationTriangle" size="sm" class="mt-0.5 shrink-0" />
          <span>{{ t('admin.accounts.batchTest.removeBlockedEmptyMapping') }}</span>
        </div>
        <template v-else>
          <div class="text-xs text-gray-500 dark:text-dark-400">
            {{
              t('admin.accounts.batchTest.removeRemainingHint', {
                remaining: explicitTotalCount - removableFailedModelIds.length
              })
            }}
          </div>
          <div
            v-if="matchingWildcardsForRemoval.length > 0"
            class="flex items-start gap-2 rounded-lg border border-amber-200 bg-amber-50/80 p-2.5 text-xs text-amber-800 dark:border-amber-500/30 dark:bg-amber-900/20 dark:text-amber-200"
          >
            <Icon name="infoCircle" size="sm" class="mt-0.5 shrink-0 text-amber-600 dark:text-amber-400" />
            <span>
              {{
                t('admin.accounts.batchTest.removeWildcardStillMatchesHint', {
                  wildcards: matchingWildcardsForRemoval.join(', ')
                })
              }}
            </span>
          </div>
        </template>
      </div>

      <template #footer>
        <div class="flex justify-end gap-2">
          <button
            type="button"
            class="rounded-lg bg-gray-100 px-4 py-2 text-sm font-medium text-gray-700 hover:bg-gray-200 dark:bg-dark-600 dark:text-gray-200 dark:hover:bg-dark-500"
            :disabled="removingModels"
            @click="showRemoveConfirm = false"
          >
            {{ t('common.cancel') }}
          </button>
          <button
            type="button"
            class="inline-flex items-center gap-1.5 rounded-lg bg-red-600 px-4 py-2 text-sm font-medium text-white transition-colors hover:bg-red-700 disabled:cursor-not-allowed disabled:opacity-50"
            :disabled="removingModels || wouldEmptyExplicitMapping || removableFailedModelIds.length === 0"
            @click="confirmRemoveFailedModels"
          >
            <Icon v-if="removingModels" name="refresh" size="sm" class="animate-spin" />
            {{ t('admin.accounts.batchTest.confirmRemove') }}
          </button>
        </div>
      </template>
    </BaseDialog>
  </div>
</template>

<script setup lang="ts">
import { computed, ref, watch, onBeforeUnmount } from 'vue'
import { useI18n } from 'vue-i18n'
import BaseDialog from '@/components/common/BaseDialog.vue'
import { Icon } from '@/components/icons'
import { useClipboard } from '@/composables/useClipboard'
import { getActivePinia } from 'pinia'
import { useAppStore } from '@/stores/app'
import {
  streamAccountBatchTest,
  removeAccountModels,
  type BatchTestSSEEvent,
  type RemoveAccountModelsResult
} from '@/api/admin/accounts'
import type { Account, ClaudeModel } from '@/types'

const MAX_BATCH_TEST_MODELS = 50
const VALID_TERMINAL_MODEL_STATUSES = new Set(['success', 'error', 'skipped', 'canceled'])
const ACCOUNT_LEVEL_ERROR_CODES = new Set([
  'account_credential_error',
  'agent_identity_task_missing',
  'agent_identity_task_invalid',
  'internal_panic'
])
const ACCOUNT_LEVEL_ERROR_CATEGORIES = new Set(['auth_error', 'quota_error', 'account_error'])

// Explicit whitelist of backend-recognized model error codes allowed when
// event.error_code is non-empty (R4-3). Any other non-empty code (such as
// invalid_api_key, timeout, project_not_found, endpoint_not_found, etc.) is
// fail-closed and cannot authorize model removal.
const REMOVABLE_MODEL_ERROR_CODES = new Set([
  'model_not_found',
  'invalid_model',
  'unsupported_model',
  'model_not_supported',
  'unknown_model',
  'model_not_available',
  'model_unavailable',
  'model_decommissioned',
  'model_deprecated',
  'model_retired',
  'deployment_not_found',
  'deploymentnotfound',
  'engine_not_found',
  'model_access_denied',
  'model_not_allowed',
  'model_not_permitted',
  'model_error',
  'not_found_error'
])

const isAllowedRemovableModelErrorCode = (errorCode: string): boolean => {
  const normalized = errorCode.trim().toLowerCase()
  return normalized === '' || REMOVABLE_MODEL_ERROR_CODES.has(normalized)
}

interface TerminalModelFingerprint {
  status: BatchRowStatus
  errorCategory: string
  rawAccountLevel: boolean
  errorCode: string
  rawRemovableFailure: boolean
  lockedUnverified: boolean
}

type BatchRowStatus = 'pending' | 'running' | 'success' | 'error' | 'skipped' | 'canceled' | 'unverified'
type StatusFilterKey = 'all' | 'success' | 'error' | 'skipped' | 'canceled' | 'unverified'

interface BatchModelOptionItem {
  id: string
  displayName: string
  isExplicit: boolean
  isWildcard: boolean
  isCustom: boolean
  isUnsupportedGrokMedia: boolean
  disabled: boolean
  disabledReason: string
}

interface BatchResultRow {
  modelId: string
  resolvedModel: string
  status: BatchRowStatus
  ttftMs: number | null
  latencyMs: number | null
  textPreview: string
  error: string
  errorCode: string
  errorCategory: string
  serverConfirmedFailure: boolean
  removableFailure: boolean
  accountLevelError: boolean
}

const props = defineProps<{
  account: Account
  availableModels: ClaudeModel[]
  loadingModels: boolean
  removeModelsHandler?: (accountId: number, modelIds: string[]) => Promise<RemoveAccountModelsResult>
}>()

const emit = defineEmits<{
  (e: 'update:running', value: boolean): void
  (
    e: 'models-updated',
    payload: {
      accountId: number
      availableModels?: ClaudeModel[]
      explicitModels: string[]
      explicitTotalCount: number
      explicitSource: string
    }
  ): void
}>()

const { t } = useI18n()
const { copyToClipboard } = useClipboard()
const showSuccessToast = (message: string) => {
  if (getActivePinia()) {
    useAppStore().showSuccess(message)
  }
}
const showErrorToast = (message: string) => {
  if (getActivePinia()) {
    useAppStore().showError(message)
  }
}

const isOpenAIAccount = computed(() => props.account.platform === 'openai')
const isGrokAccount = computed(() => props.account.platform === 'grok')

const searchQuery = ref('')
const customModelInput = ref('')
const customModels = ref<string[]>([])
const selectedModelIds = ref<string[]>([])
const concurrency = ref<1 | 2 | 3>(2)
const openAITestMode = ref<'default' | 'compact'>('default')
const isRunning = ref(false)
const batchError = ref('')
const effectiveConcurrency = ref<number | null>(null)
const batchDurationMs = ref<number | null>(null)
const results = ref<BatchResultRow[]>([])
const statusFilter = ref<StatusFilterKey>('all')
const detailRow = ref<BatchResultRow | null>(null)
const showRemoveConfirm = ref(false)
const removingModels = ref(false)

// Local overrides refreshed immediately after atomic removal so subsequent
// checks stay accurate even before parent account prop reloads.
const explicitModelsOverride = ref<string[] | null>(null)
const explicitTotalCountOverride = ref<number | null>(null)
const explicitWildcardsOverride = ref<string[] | null>(null)

let activeController: AbortController | null = null
let activeRunSeq = 0
let isUnmounted = false

const concurrencyOptions = computed<Array<{ value: 1 | 2 | 3; label: string }>>(() => [
  { value: 1, label: t('admin.accounts.batchTest.concurrencySerial') },
  { value: 2, label: t('admin.accounts.batchTest.concurrencyRecommended') },
  { value: 3, label: '3' }
])

const isGrokMediaModel = (id: string) => {
  const lower = id.toLowerCase()
  return (
    lower === 'grok-imagine' ||
    lower === 'grok-imagine-edit' ||
    lower.startsWith('grok-imagine-image') ||
    lower.startsWith('grok-imagine-video') ||
    lower.startsWith('grok-video')
  )
}

const explicitAccountInfo = computed(() => {
  if (explicitModelsOverride.value !== null && explicitTotalCountOverride.value !== null) {
    return {
      models: explicitModelsOverride.value,
      totalCount: explicitTotalCountOverride.value,
      wildcards: explicitWildcardsOverride.value ?? [],
      hasMalformedConfig: false
    }
  }
  const creds = props.account.credentials as Record<string, unknown> | undefined
  const rawMapping = creds?.model_mapping
  if (rawMapping !== undefined && rawMapping !== null) {
    if (typeof rawMapping !== 'object' || Array.isArray(rawMapping)) {
      return {
        models: [] as string[],
        totalCount: 0,
        wildcards: [] as string[],
        hasMalformedConfig: true
      }
    }
    const entries = Object.entries(rawMapping as Record<string, unknown>)
    if (entries.length > 0) {
      let malformed = false
      const validKeys: string[] = []
      for (const [k, v] of entries) {
        if (k.trim() === '' || typeof v !== 'string' || v.trim() === '') {
          malformed = true
        } else {
          validKeys.push(k)
        }
      }
      return {
        models: validKeys.filter((k) => !k.includes('*')),
        totalCount: validKeys.length,
        wildcards: validKeys.filter((k) => k.includes('*')),
        hasMalformedConfig: malformed
      }
    }
  }
  if (props.account.platform === 'typesafe' || props.account.platform === 'ollama_cloud') {
    const extra = props.account.extra as Record<string, unknown> | undefined
    const rawAllowed = extra?.allowed_models
    if (rawAllowed !== undefined && rawAllowed !== null) {
      if (!Array.isArray(rawAllowed)) {
        return {
          models: [] as string[],
          totalCount: 0,
          wildcards: [] as string[],
          hasMalformedConfig: true
        }
      }
      let malformed = false
      const cleaned: string[] = []
      for (const item of rawAllowed) {
        if (typeof item !== 'string' || item.trim() === '') {
          malformed = true
        } else {
          cleaned.push(item.trim())
        }
      }
      const deduped = [...new Set(cleaned)]
      if (deduped.length > 0 || malformed) {
        return {
          models: deduped.filter((k) => !k.includes('*')),
          totalCount: deduped.length,
          wildcards: deduped.filter((k) => k.includes('*')),
          hasMalformedConfig: malformed
        }
      }
    }
  }
  return {
    models: [] as string[],
    totalCount: 0,
    wildcards: [] as string[],
    hasMalformedConfig: false
  }
})

const explicitRemovableSet = computed(() => new Set(explicitAccountInfo.value.models))
const explicitTotalCount = computed(() => explicitAccountInfo.value.totalCount)

// Match backend account.go matchAntigravityWildcard / matchWildcard semantics:
// only a trailing '*' acts as a prefix wildcard (including standalone '*').
const matchesWildcardPattern = (pattern: string, target: string): boolean => {
  if (pattern.endsWith('*')) {
    return target.startsWith(pattern.slice(0, -1))
  }
  return pattern === target
}

const allModelItems = computed<BatchModelOptionItem[]>(() => {
  const items: BatchModelOptionItem[] = []
  const seen = new Set<string>()

  for (const model of props.availableModels) {
    const id = (model.id || '').trim()
    if (!id || seen.has(id)) continue
    seen.add(id)
    const isWildcard = id.includes('*')
    const isUnsupportedGrokMedia = isGrokAccount.value && isGrokMediaModel(id)
    const disabled = isWildcard || isUnsupportedGrokMedia
    const disabledReason = isWildcard
      ? t('admin.accounts.batchTest.wildcardDisabledHint')
      : isUnsupportedGrokMedia
        ? t('admin.accounts.batchTest.grokMediaSingleOnlyHint')
        : ''
    items.push({
      id,
      displayName: model.display_name || id,
      isExplicit: explicitRemovableSet.value.has(id),
      isWildcard,
      isCustom: false,
      isUnsupportedGrokMedia,
      disabled,
      disabledReason
    })
  }

  for (const rawId of customModels.value) {
    const id = rawId.trim()
    if (!id || seen.has(id)) continue
    seen.add(id)
    const isWildcard = id.includes('*')
    const isUnsupportedGrokMedia = isGrokAccount.value && isGrokMediaModel(id)
    const disabled = isWildcard || isUnsupportedGrokMedia
    items.push({
      id,
      displayName: id,
      isExplicit: explicitRemovableSet.value.has(id),
      isWildcard,
      isCustom: true,
      isUnsupportedGrokMedia,
      disabled,
      disabledReason: isWildcard
        ? t('admin.accounts.batchTest.wildcardDisabledHint')
        : isUnsupportedGrokMedia
          ? t('admin.accounts.batchTest.grokMediaSingleOnlyHint')
          : ''
    })
  }

  return items
})

const selectableModels = computed(() => allModelItems.value.filter((m) => !m.disabled))

const filteredModelItems = computed(() => {
  const q = searchQuery.value.trim().toLowerCase()
  if (!q) return allModelItems.value
  return allModelItems.value.filter(
    (item) =>
      item.id.toLowerCase().includes(q) ||
      item.displayName.toLowerCase().includes(q)
  )
})

const selectableFilteredModels = computed(() =>
  filteredModelItems.value.filter((item) => !item.disabled)
)

const targetModelsForRun = computed(() => {
  if (selectedModelIds.value.length > 0) {
    return [...selectedModelIds.value]
  }
  return selectableModels.value.map((m) => m.id)
})

const isModelSelected = (id: string) => selectedModelIds.value.includes(id)

const toggleModelSelection = (id: string) => {
  if (isModelSelected(id)) {
    selectedModelIds.value = selectedModelIds.value.filter((item) => item !== id)
  } else {
    selectedModelIds.value = [...selectedModelIds.value, id]
  }
}

const selectAllFiltered = () => {
  const next = new Set(selectedModelIds.value)
  for (const item of selectableFilteredModels.value) {
    next.add(item.id)
  }
  selectedModelIds.value = [...next]
}

const invertSelectionFiltered = () => {
  const next = new Set(selectedModelIds.value)
  for (const item of selectableFilteredModels.value) {
    if (next.has(item.id)) next.delete(item.id)
    else next.add(item.id)
  }
  selectedModelIds.value = [...next]
}

const clearSelection = () => {
  selectedModelIds.value = []
}

const onCustomModelPaste = (event: ClipboardEvent) => {
  const pasted = event.clipboardData?.getData('text')
  if (!pasted || !/[\r\n]/.test(pasted)) return
  event.preventDefault()
  const normalized = pasted
    .split(/[\r\n,;]+/)
    .map((s) => s.trim())
    .filter(Boolean)
    .join(', ')
  if (!normalized) return
  customModelInput.value = customModelInput.value.trim()
    ? `${customModelInput.value.trim()}, ${normalized}`
    : normalized
}

const addCustomModels = () => {
  const raw = customModelInput.value.trim()
  if (!raw) return
  const parts = raw
    .split(/[\n,;]+/)
    .map((s) => s.trim())
    .filter(Boolean)
  if (parts.length === 0) return

  const existingIds = new Set(allModelItems.value.map((item) => item.id))
  const nextCustom = [...customModels.value]
  const nextSelected = new Set(selectedModelIds.value)

  for (const part of parts) {
    if (!existingIds.has(part)) {
      nextCustom.push(part)
      existingIds.add(part)
    }
    if (!part.includes('*') && !(isGrokAccount.value && isGrokMediaModel(part))) {
      nextSelected.add(part)
    }
  }
  customModels.value = nextCustom
  selectedModelIds.value = [...nextSelected]
  customModelInput.value = ''
}

const removeCustomModel = (id: string) => {
  customModels.value = customModels.value.filter((m) => m !== id)
  selectedModelIds.value = selectedModelIds.value.filter((m) => m !== id)
}

const counts = computed(() => {
  let success = 0
  let error = 0
  let skipped = 0
  let canceled = 0
  let unverified = 0
  for (const row of results.value) {
    if (row.status === 'success') success++
    else if (row.status === 'error') error++
    else if (row.status === 'skipped') skipped++
    else if (row.status === 'canceled') canceled++
    else if (row.status === 'unverified') unverified++
  }
  return { success, error, skipped, canceled, unverified }
})

const completedCount = computed(
  () =>
    counts.value.success +
    counts.value.error +
    counts.value.skipped +
    counts.value.canceled +
    counts.value.unverified
)

const progressPercent = computed(() => {
  if (results.value.length === 0) return 0
  return Math.min(100, Math.round((completedCount.value / results.value.length) * 100))
})

const statusFilterTabs = computed(() => {
  const tabs: Array<{ key: StatusFilterKey; label: string; count: number }> = [
    { key: 'all', label: t('admin.accounts.batchTest.filterAll'), count: results.value.length },
    { key: 'success', label: t('admin.accounts.batchTest.filterSuccess'), count: counts.value.success },
    { key: 'error', label: t('admin.accounts.batchTest.filterFailed'), count: counts.value.error },
    { key: 'skipped', label: t('admin.accounts.batchTest.filterSkipped'), count: counts.value.skipped }
  ]
  if (counts.value.canceled > 0) {
    tabs.push({
      key: 'canceled',
      label: t('admin.accounts.batchTest.filterCanceled'),
      count: counts.value.canceled
    })
  }
  if (counts.value.unverified > 0) {
    tabs.push({
      key: 'unverified',
      label: t('admin.accounts.batchTest.filterUnverified'),
      count: counts.value.unverified
    })
  }
  return tabs
})

const filteredResults = computed(() => {
  if (statusFilter.value === 'all') return results.value
  return results.value.filter((row) => row.status === statusFilter.value)
})

const succeededModelIds = computed(() =>
  results.value.filter((row) => row.status === 'success').map((row) => row.modelId)
)

const failedModelIds = computed(() =>
  results.value.filter((row) => row.status === 'error').map((row) => row.modelId)
)

// Strictly allow removing only backend-authorized model-level failures that
// carry error_category === 'model_error', non-account-level flags, an empty or
// explicitly whitelisted model error_code, and belong to the account's valid
// explicit removable model configuration.
const removableFailedModelIds = computed(() => {
  if (explicitAccountInfo.value.hasMalformedConfig) {
    return [] as string[]
  }
  return results.value
    .filter(
      (row) =>
        row.status === 'error' &&
        row.serverConfirmedFailure &&
        row.removableFailure &&
        row.errorCategory === 'model_error' &&
        isAllowedRemovableModelErrorCode(row.errorCode) &&
        !row.accountLevelError &&
        explicitRemovableSet.value.has(row.modelId)
    )
    .map((row) => row.modelId)
})

const matchingWildcardsForRemoval = computed(() => {
  const wildcards = explicitAccountInfo.value.wildcards
  if (!wildcards.length || !removableFailedModelIds.value.length) return [] as string[]
  return wildcards.filter((pattern) =>
    removableFailedModelIds.value.some((modelId) => matchesWildcardPattern(pattern, modelId))
  )
})

const wouldEmptyExplicitMapping = computed(
  () =>
    explicitTotalCount.value > 0 &&
    removableFailedModelIds.value.length >= explicitTotalCount.value
)

const formatMs = (ms: number): string => {
  if (ms >= 1000) {
    return `${(ms / 1000).toFixed(2)}s`
  }
  return `${Math.round(ms)}ms`
}

const statusLabel = (status: BatchRowStatus): string => {
  switch (status) {
    case 'pending':
      return t('admin.accounts.batchTest.statusPending')
    case 'running':
      return t('admin.accounts.batchTest.statusRunning')
    case 'success':
      return t('admin.accounts.batchTest.statusSuccess')
    case 'error':
      return t('admin.accounts.batchTest.statusFailed')
    case 'skipped':
      return t('admin.accounts.batchTest.statusSkipped')
    case 'canceled':
      return t('admin.accounts.batchTest.statusCanceled')
    case 'unverified':
      return t('admin.accounts.batchTest.statusUnverified')
  }
}

const statusBadgeClass = (status: BatchRowStatus): string => {
  switch (status) {
    case 'pending':
      return 'bg-gray-100 text-gray-600 dark:bg-dark-700 dark:text-gray-300'
    case 'running':
      return 'bg-blue-100 text-blue-700 dark:bg-blue-500/20 dark:text-blue-300'
    case 'success':
      return 'bg-green-100 text-green-700 dark:bg-green-500/20 dark:text-green-400'
    case 'error':
      return 'bg-red-100 text-red-700 dark:bg-red-500/20 dark:text-red-400'
    case 'skipped':
      return 'bg-amber-100 text-amber-700 dark:bg-amber-500/20 dark:text-amber-300'
    case 'canceled':
      return 'bg-gray-200 text-gray-700 dark:bg-dark-600 dark:text-gray-300'
    case 'unverified':
      return 'bg-slate-200 text-slate-700 dark:bg-slate-600/40 dark:text-slate-300'
  }
}

const setRunning = (value: boolean) => {
  isRunning.value = value
  emit('update:running', value)
}

const markUnfinishedCanceled = () => {
  for (const row of results.value) {
    if (row.status === 'pending' || row.status === 'running') {
      row.status = 'canceled'
      row.error = t('admin.accounts.batchTest.statusCanceled')
      row.errorCode = 'canceled'
      row.errorCategory = 'canceled'
      row.serverConfirmedFailure = false
      row.removableFailure = false
      row.accountLevelError = false
    }
  }
}

const markTargetUnfinishedUnverified = (
  targetModelIds: string[],
  rowMap: Map<string, BatchResultRow>,
  message: string,
  errorCode: string
) => {
  for (const modelId of targetModelIds) {
    const row = rowMap.get(modelId)
    if (row && (row.status === 'pending' || row.status === 'running')) {
      row.status = 'unverified'
      row.error = message
      row.errorCode = errorCode
      row.errorCategory = ''
      row.serverConfirmedFailure = false
      row.removableFailure = false
      row.accountLevelError = false
    }
  }
}

const stopTest = () => {
  activeRunSeq++
  if (activeController) {
    activeController.abort()
    activeController = null
  }
  if (isRunning.value) {
    markUnfinishedCanceled()
    setRunning(false)
  }
}

const startBatchTest = async (modelIds: string[], mergeIntoExisting: boolean) => {
  const uniqueModels = [...new Set(modelIds.map((m) => m.trim()).filter(Boolean))]
  if (uniqueModels.length === 0) return

  if (uniqueModels.length > MAX_BATCH_TEST_MODELS) {
    const msg = t('admin.accounts.batchTest.maxModelsExceeded', {
      max: MAX_BATCH_TEST_MODELS,
      count: uniqueModels.length
    })
    batchError.value = msg
    showErrorToast(msg)
    return
  }

  stopTest()
  batchError.value = ''
  effectiveConcurrency.value = null
  batchDurationMs.value = null
  statusFilter.value = 'all'

  if (!mergeIntoExisting) {
    results.value = uniqueModels.map((modelId) => ({
      modelId,
      resolvedModel: '',
      status: 'pending',
      ttftMs: null,
      latencyMs: null,
      textPreview: '',
      error: '',
      errorCode: '',
      errorCategory: '',
      serverConfirmedFailure: false,
      removableFailure: false,
      accountLevelError: false
    }))
  } else {
    const byModel = new Map(results.value.map((r) => [r.modelId, r]))
    for (const modelId of uniqueModels) {
      const existing = byModel.get(modelId)
      if (existing) {
        existing.status = 'pending'
        existing.ttftMs = null
        existing.latencyMs = null
        existing.textPreview = ''
        existing.error = ''
        existing.errorCode = ''
        existing.errorCategory = ''
        existing.serverConfirmedFailure = false
        existing.removableFailure = false
        existing.accountLevelError = false
      } else {
        results.value.push({
          modelId,
          resolvedModel: '',
          status: 'pending',
          ttftMs: null,
          latencyMs: null,
          textPreview: '',
          error: '',
          errorCode: '',
          errorCategory: '',
          serverConfirmedFailure: false,
          removableFailure: false,
          accountLevelError: false
        })
      }
    }
  }

  const targetModelSet = new Set(uniqueModels)
  const rowMap = new Map(results.value.map((r) => [r.modelId, r]))
  const terminalStatesByModel = new Map<string, TerminalModelFingerprint>()
  const startedAt = Date.now()
  const runSeq = ++activeRunSeq
  const localController = new AbortController()
  activeController = localController
  let sawBatchComplete = false
  setRunning(true)

  try {
    await streamAccountBatchTest(
      props.account.id,
      {
        model_ids: uniqueModels,
        concurrency: concurrency.value,
        mode: isOpenAIAccount.value ? openAITestMode.value : isGrokAccount.value ? 'text' : 'default',
        mutate_account_state: false
      },
      {
        signal: localController.signal,
        onEvent: (event: BatchTestSSEEvent) => {
          if (runSeq !== activeRunSeq) return
          if (event.type === 'batch_complete') {
            sawBatchComplete = true
          }
          handleBatchEvent(event, rowMap, targetModelSet, terminalStatesByModel)
        }
      }
    )
    if (runSeq !== activeRunSeq) return
    const hasUnfinishedTargets = uniqueModels.some((modelId) => {
      const row = rowMap.get(modelId)
      return row && (row.status === 'pending' || row.status === 'running')
    })
    if (!sawBatchComplete || hasUnfinishedTargets) {
      const msg = !sawBatchComplete
        ? t('admin.accounts.batchTest.streamInterrupted')
        : t('admin.accounts.batchTest.incompleteBatchResults')
      batchError.value = msg
      markTargetUnfinishedUnverified(
        uniqueModels,
        rowMap,
        msg,
        !sawBatchComplete ? 'stream_interrupted' : 'incomplete_results'
      )
    }
    if (batchDurationMs.value === null) {
      batchDurationMs.value = Math.max(0, Date.now() - startedAt)
    }
  } catch (error: unknown) {
    if (runSeq !== activeRunSeq) return
    if (error instanceof DOMException && error.name === 'AbortError') {
      markUnfinishedCanceled()
      batchDurationMs.value = Math.max(0, Date.now() - startedAt)
      return
    }
    const msg = error instanceof Error ? error.message : t('common.unknownError')
    batchError.value = msg
    markTargetUnfinishedUnverified(uniqueModels, rowMap, msg, 'request_failed')
    if (batchDurationMs.value === null) {
      batchDurationMs.value = Math.max(0, Date.now() - startedAt)
    }
  } finally {
    if (activeController === localController) {
      activeController = null
    }
    if (runSeq === activeRunSeq) {
      setRunning(false)
    }
  }
}

const markRowInvalidEvent = (row: BatchResultRow, event?: BatchTestSSEEvent) => {
  row.status = 'unverified'
  row.ttftMs = typeof event?.ttft_ms === 'number' ? event.ttft_ms : row.ttftMs
  row.latencyMs = typeof event?.latency_ms === 'number' ? event.latency_ms : row.latencyMs
  row.textPreview = event?.text_preview || ''
  row.error = event?.error || t('admin.accounts.batchTest.invalidEventWarning')
  row.errorCode = 'invalid_event'
  row.errorCategory = ''
  row.accountLevelError = false
  row.serverConfirmedFailure = false
  row.removableFailure = false
}

const handleBatchEvent = (
  event: BatchTestSSEEvent,
  rowMap: Map<string, BatchResultRow>,
  targetModelSet: Set<string>,
  terminalStatesByModel: Map<string, TerminalModelFingerprint>
) => {
  switch (event.type) {
    case 'batch_start':
      if (typeof event.concurrency === 'number') {
        effectiveConcurrency.value = event.concurrency
      }
      break

    case 'model_start': {
      if (!event.model_id || !targetModelSet.has(event.model_id)) return
      if (terminalStatesByModel.has(event.model_id)) return
      const row = rowMap.get(event.model_id)
      if (row) {
        row.status = 'running'
        if (event.resolved_model) {
          row.resolvedModel = event.resolved_model
        }
      }
      break
    }

    case 'model_complete': {
      if (!event.model_id || !targetModelSet.has(event.model_id)) return
      const row = rowMap.get(event.model_id)
      if (!row) return
      if (event.resolved_model) {
        row.resolvedModel = event.resolved_model
      }

      const rawStatus = typeof event.status === 'string' ? event.status : ''
      const hasValidStatus = VALID_TERMINAL_MODEL_STATUSES.has(rawStatus)
      const hasValidSuccess = typeof event.success === 'boolean'
      const hasValidAccountLevel =
        event.account_level === undefined || typeof event.account_level === 'boolean'
      const hasValidErrorCodeType =
        event.error_code === undefined || typeof event.error_code === 'string'
      const hasValidErrorCategoryType =
        event.error_category === undefined || typeof event.error_category === 'string'
      const hasValidRemovableFailureType =
        event.removable_failure === undefined || typeof event.removable_failure === 'boolean'
      const statusConsistent =
        hasValidStatus &&
        hasValidSuccess &&
        hasValidAccountLevel &&
        hasValidErrorCodeType &&
        hasValidErrorCategoryType &&
        hasValidRemovableFailureType &&
        (rawStatus === 'success' ? event.success === true : event.success === false)

      if (!statusConsistent) {
        markRowInvalidEvent(row, event)
        terminalStatesByModel.set(event.model_id, {
          status: 'unverified',
          errorCategory: '',
          rawAccountLevel: false,
          errorCode: 'invalid_event',
          rawRemovableFailure: false,
          lockedUnverified: true
        })
        return
      }

      const nextStatus = rawStatus as BatchRowStatus
      const rawCategory = event.error_category === undefined ? '' : event.error_category.trim()
      const rawErrorCode = event.error_code === undefined ? '' : event.error_code.trim()
      const rawAccountLevel = event.account_level === true
      const rawRemovableFailure = event.removable_failure === true
      const nextAccountLevel =
        rawAccountLevel ||
        ACCOUNT_LEVEL_ERROR_CODES.has(rawErrorCode) ||
        ACCOUNT_LEVEL_ERROR_CATEGORIES.has(rawCategory)
      const hasStrictModelCategory = rawCategory === 'model_error'
      const nextRemovable =
        nextStatus === 'error' &&
        event.success === false &&
        rawRemovableFailure &&
        hasStrictModelCategory &&
        !rawAccountLevel &&
        !nextAccountLevel &&
        isAllowedRemovableModelErrorCode(rawErrorCode)

      const previousTerminal = terminalStatesByModel.get(event.model_id)
      if (previousTerminal !== undefined) {
        if (previousTerminal.lockedUnverified) {
          markRowInvalidEvent(row)
          return
        }
        // Compare raw wire-protocol fields (R5-4) so derived normalization
        // never masks conflicting flags such as account_level flipping true->false.
        const sameProtocolEvent =
          previousTerminal.status === nextStatus &&
          previousTerminal.errorCategory === rawCategory &&
          previousTerminal.rawAccountLevel === rawAccountLevel &&
          previousTerminal.errorCode === rawErrorCode &&
          previousTerminal.rawRemovableFailure === rawRemovableFailure
        if (sameProtocolEvent) {
          return
        }
        // Any conflicting duplicate terminal event in the same run locks the
        // row as unverified and permanently revokes removable eligibility.
        markRowInvalidEvent(row)
        terminalStatesByModel.set(event.model_id, {
          status: 'unverified',
          errorCategory: '',
          rawAccountLevel: false,
          errorCode: 'invalid_event',
          rawRemovableFailure: false,
          lockedUnverified: true
        })
        return
      }

      row.status = nextStatus
      row.ttftMs = typeof event.ttft_ms === 'number' ? event.ttft_ms : null
      row.latencyMs = typeof event.latency_ms === 'number' ? event.latency_ms : null
      row.textPreview = event.text_preview || ''
      row.error = event.error || ''
      row.errorCode = rawErrorCode
      row.errorCategory = rawCategory
      row.accountLevelError = nextAccountLevel
      row.serverConfirmedFailure = row.status === 'error' && !row.accountLevelError
      row.removableFailure = nextRemovable

      terminalStatesByModel.set(event.model_id, {
        status: nextStatus,
        errorCategory: rawCategory,
        rawAccountLevel,
        errorCode: rawErrorCode,
        rawRemovableFailure,
        lockedUnverified: false
      })
      break
    }

    case 'batch_complete':
      if (typeof event.duration_ms === 'number') {
        batchDurationMs.value = event.duration_ms
      }
      break
  }
}

const retryFailedModels = () => {
  if (failedModelIds.value.length === 0) return
  void startBatchTest([...failedModelIds.value], true)
}

const retestSingleModel = (modelId: string) => {
  void startBatchTest([modelId], true)
}

const copyAvailableModels = () => {
  if (succeededModelIds.value.length === 0) return
  copyToClipboard(
    succeededModelIds.value.join(','),
    t('admin.accounts.batchTest.availableModelsCopied', { count: succeededModelIds.value.length })
  )
}

const openDetailModal = (row: BatchResultRow) => {
  detailRow.value = row
}

const copyDetailError = () => {
  if (!detailRow.value?.error) return
  copyToClipboard(detailRow.value.error, t('admin.accounts.outputCopied'))
}

const openRemoveConfirm = () => {
  if (removableFailedModelIds.value.length === 0) return
  showRemoveConfirm.value = true
}

const confirmRemoveFailedModels = async () => {
  if (removingModels.value || wouldEmptyExplicitMapping.value || removableFailedModelIds.value.length === 0) {
    return
  }
  const targetAccountId = props.account.id
  const targets = [...removableFailedModelIds.value]
  removingModels.value = true
  try {
    const res = props.removeModelsHandler
      ? await props.removeModelsHandler(targetAccountId, targets)
      : await removeAccountModels(targetAccountId, targets)
    const nextExplicitModels = res.explicit_models ?? []
    const nextExplicitTotal = res.explicit_total_count ?? res.remaining_count ?? 0
    const nextWildcards = res.wildcard_models ?? []
    const removedSet = new Set(res.removed_models || [])

    if (!isUnmounted && props.account.id === targetAccountId) {
      explicitModelsOverride.value = nextExplicitModels
      explicitTotalCountOverride.value = nextExplicitTotal
      explicitWildcardsOverride.value = nextWildcards
      selectedModelIds.value = selectedModelIds.value.filter((id) => !removedSet.has(id))
      customModels.value = customModels.value.filter((id) => !removedSet.has(id))
      results.value = results.value.filter((row) => !removedSet.has(row.modelId))
      showRemoveConfirm.value = false
    }

    showSuccessToast(
      t('admin.accounts.batchTest.removeSuccess', { count: removedSet.size })
    )

    if (!props.removeModelsHandler && !isUnmounted) {
      emit('models-updated', {
        accountId: targetAccountId,
        availableModels: res.available_models,
        explicitModels: nextExplicitModels,
        explicitTotalCount: nextExplicitTotal,
        explicitSource: res.explicit_source
      })
    }
  } catch (error: unknown) {
    const errObj = error as { reason?: string; message?: string }
    if (errObj?.reason === 'ACCOUNT_MODEL_MAPPING_CANNOT_BE_EMPTY') {
      showErrorToast(t('admin.accounts.batchTest.removeBlockedEmptyMapping'))
    } else {
      showErrorToast(errObj?.message || t('admin.accounts.batchTest.removeFailed'))
    }
  } finally {
    if (!isUnmounted) {
      removingModels.value = false
    }
  }
}

const resetAll = () => {
  stopTest()
  searchQuery.value = ''
  customModelInput.value = ''
  customModels.value = []
  selectedModelIds.value = []
  batchError.value = ''
  effectiveConcurrency.value = null
  batchDurationMs.value = null
  results.value = []
  statusFilter.value = 'all'
  detailRow.value = null
  showRemoveConfirm.value = false
  explicitModelsOverride.value = null
  explicitTotalCountOverride.value = null
  explicitWildcardsOverride.value = null
}

watch(
  () => props.account.id,
  () => {
    resetAll()
  }
)

onBeforeUnmount(() => {
  isUnmounted = true
  stopTest()
})

defineExpose({
  stopTest,
  resetAll,
  isRunning
})
</script>
