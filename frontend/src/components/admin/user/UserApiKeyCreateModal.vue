<template>
  <BaseDialog
    :show="show"
    :title="t('admin.users.createApiKeyTitle')"
    width="normal"
    :z-index="60"
    @close="handleClose"
  >
    <form id="admin-user-key-form" class="space-y-5" @submit.prevent="handleSubmit">
      <!-- Disabled user notice -->
      <div
        v-if="effectiveUser?.status === 'disabled'"
        data-test="disabled-user-hint"
        class="flex items-start gap-2 rounded-xl border border-amber-200 bg-amber-50 p-3 text-xs text-amber-800 dark:border-amber-800/60 dark:bg-amber-900/20 dark:text-amber-200"
      >
        <Icon name="exclamationTriangle" size="sm" class="mt-0.5 shrink-0" />
        <span>{{ t('admin.users.createApiKeyDisabledUserHint') }}</span>
      </div>

      <!-- Name -->
      <div>
        <label class="input-label" for="admin-key-name-input">{{ t('keys.nameLabel') }}</label>
        <input
          id="admin-key-name-input"
          v-model="formData.name"
          type="text"
          required
          class="input"
          :placeholder="t('keys.namePlaceholder')"
          data-test="admin-key-name-input"
        />
        <label class="mt-3 flex items-center gap-2 text-sm">
          <input v-model="formData.dedicated" type="checkbox" class="rounded" />{{ t('benefit.dedicated') }}
        </label>
        <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">{{ t(formData.dedicated ? 'benefit.onlyHint' : 'benefit.autoHint') }}</p>
      </div>

      <!-- Provider filter -->
      <div>
        <label class="input-label" for="admin-key-provider-select">{{ t('keys.providerLabel') }}</label>
        <Select
          id="admin-key-provider-select"
          :aria-label="t('keys.providerLabel')"
          :model-value="selectedProviderFilter"
          :options="providerFilterOptions"
          :placeholder="activeGroups.length === 0 ? t('common.noGroupsAvailable') : t('keys.selectProvider')"
          :empty-text="t('common.noGroupsAvailable')"
          :disabled="providerFilterOptions.length === 0"
          searchable="auto"
          @update:model-value="selectProviderFilter"
        >
          <template #selected="{ option }">
            <span v-if="option" class="inline-flex min-w-0 items-center gap-2">
              <span
                v-if="(option as unknown as ProviderOption).value === 'all'"
                class="flex h-6 w-6 flex-shrink-0 items-center justify-center rounded-md bg-gray-100 text-gray-600 dark:bg-dark-700 dark:text-gray-300"
              >
                <Icon name="grid" size="sm" />
              </span>
              <span
                v-else
                class="flex h-6 w-6 flex-shrink-0 items-center justify-center rounded-md"
                :class="platformBadgeLightClass((option as unknown as ProviderOption).value as GroupPlatform)"
              >
                <PlatformIcon :platform="(option as unknown as ProviderOption).value as GroupPlatform" size="sm" />
              </span>
              <span class="truncate font-medium text-gray-900 dark:text-gray-100">
                {{ (option as unknown as ProviderOption).label }}
              </span>
            </span>
            <span v-else class="text-gray-400">
              {{ activeGroups.length === 0 ? t('common.noGroupsAvailable') : t('keys.selectProvider') }}
            </span>
          </template>
          <template #option="{ option, selected }">
            <div class="flex min-w-0 flex-1 items-center justify-between gap-2">
              <div class="flex min-w-0 items-center gap-2.5">
                <span
                  v-if="(option as unknown as ProviderOption).value === 'all'"
                  class="flex h-6 w-6 flex-shrink-0 items-center justify-center rounded-md bg-gray-100 text-gray-600 dark:bg-dark-700 dark:text-gray-300"
                >
                  <Icon name="grid" size="sm" />
                </span>
                <span
                  v-else
                  class="flex h-6 w-6 flex-shrink-0 items-center justify-center rounded-md"
                  :class="platformBadgeLightClass((option as unknown as ProviderOption).value as GroupPlatform)"
                >
                  <PlatformIcon :platform="(option as unknown as ProviderOption).value as GroupPlatform" size="sm" />
                </span>
                <span class="truncate font-medium text-gray-800 dark:text-gray-100">
                  {{ (option as unknown as ProviderOption).label }}
                </span>
              </div>
              <div class="flex flex-shrink-0 items-center gap-2">
                <span class="text-xs text-gray-400 dark:text-dark-400">
                  {{ (option as unknown as ProviderOption).count }}
                </span>
                <Icon
                  v-if="selected"
                  name="check"
                  size="sm"
                  class="text-primary-500"
                  :stroke-width="2"
                />
              </div>
            </div>
          </template>
        </Select>
      </div>

      <!-- Group multi-select (strict authorization enforcement) -->
      <div class="space-y-3">
        <div class="flex items-center justify-between">
          <label class="input-label mb-0">{{ t('keys.groupLabel') }}</label>
          <span v-if="formData.group_ids.length > 0" class="text-xs font-medium text-primary-600 dark:text-primary-400">
            {{ t('keys.selectedGroupsCount', { count: formData.group_ids.length }) }}
          </span>
        </div>

        <div class="overflow-hidden rounded-xl border border-gray-200 bg-white dark:border-dark-600 dark:bg-dark-800">
          <div class="border-b border-gray-100 p-2 dark:border-dark-700">
            <div class="relative">
              <Icon name="search" size="sm" class="absolute left-2.5 top-1/2 -translate-y-1/2 text-gray-400" />
              <input
                v-model="formGroupSearchQuery"
                type="text"
                data-test="admin-form-group-search"
                class="w-full rounded-lg border border-gray-200 bg-gray-50 py-1.5 pl-8 pr-3 text-sm text-gray-900 placeholder-gray-400 outline-none focus:border-primary-300 focus:ring-1 focus:ring-primary-300 dark:border-dark-600 dark:bg-dark-700 dark:text-white dark:placeholder-gray-500"
                :placeholder="t('keys.searchGroup')"
              />
            </div>
          </div>

          <div v-if="contextLoading" class="flex items-center justify-center py-4 text-xs text-gray-400">
            <svg class="mr-2 h-4 w-4 animate-spin text-primary-500" fill="none" viewBox="0 0 24 24">
              <circle class="opacity-25" cx="12" cy="12" r="10" stroke="currentColor" stroke-width="4" />
              <path class="opacity-75" fill="currentColor" d="M4 12a8 8 0 018-8V0C5.373 0 0 5.373 0 12h4zm2 5.291A7.962 7.962 0 014 12H0c0 3.042 1.135 5.824 3 7.938l3-2.647z" />
            </svg>
            {{ t('common.loading') }}
          </div>

          <div v-else class="max-h-56 divide-y divide-gray-100 overflow-y-auto p-1.5 dark:divide-dark-700">
            <button
              v-for="option in filteredFormGroupOptions"
              :key="option.value"
              type="button"
              data-test="admin-form-group-option"
              :data-group-id="option.value"
              :disabled="!option.allowed"
              @click="toggleFormGroup(option)"
              :class="[
                'flex w-full items-center gap-3 rounded-lg px-2.5 py-2 text-left text-sm transition-colors',
                !option.allowed
                  ? 'cursor-not-allowed bg-gray-50/70 opacity-60 dark:bg-dark-700/40'
                  : getFormGroupOrder(option.value) > 0
                    ? 'bg-primary-50/80 dark:bg-primary-900/20'
                    : 'hover:bg-gray-50 dark:hover:bg-dark-700/70'
              ]"
            >
              <span
                :class="[
                  'flex h-5 w-5 shrink-0 items-center justify-center rounded border text-[11px] font-bold tabular-nums transition-colors',
                  getFormGroupOrder(option.value) > 0
                    ? 'border-primary-600 bg-primary-600 text-white'
                    : 'border-gray-300 bg-white text-transparent dark:border-dark-500 dark:bg-dark-700'
                ]"
              >
                {{ getFormGroupOrder(option.value) > 0 ? getFormGroupOrder(option.value) : '' }}
              </span>
              <div class="min-w-0 flex-1">
                <GroupOptionItem
                  :name="option.label"
                  :platform="option.platform"
                  :subscription-type="option.subscriptionType"
                  :rate-multiplier="option.rate"
                  :user-rate-multiplier="option.userRate"
                  :peak-rate-enabled="option.peakRateEnabled"
                  :peak-start="option.peakStart"
                  :peak-end="option.peakEnd"
                  :peak-rate-multiplier="option.peakRateMultiplier"
                  :description="option.description"
                  :selected="getFormGroupOrder(option.value) > 0"
                  :show-checkmark="false"
                />
                <div v-if="!option.allowed && option.disabledReason" class="mt-1">
                  <span
                    data-test="group-disabled-reason"
                    class="inline-flex items-center rounded-md bg-red-50 px-2 py-0.5 text-[11px] font-medium text-red-700 dark:bg-red-900/30 dark:text-red-300"
                  >
                    {{ option.disabledReason }}
                  </span>
                </div>
              </div>
            </button>
            <div
              v-if="filteredFormGroupOptions.length === 0"
              class="py-4 text-center text-sm text-gray-400 dark:text-gray-500"
            >
              {{ t('common.noGroupsAvailable') }}
            </div>
          </div>
        </div>

        <!-- Ordered selected groups -->
        <div
          v-if="orderedSelectedGroupOptions.length > 0"
          data-test="admin-selected-groups-order"
          class="rounded-xl border border-gray-200 bg-gray-50/70 p-3 dark:border-dark-600 dark:bg-dark-800/60"
        >
          <div class="mb-1 flex items-center justify-between gap-2">
            <span class="text-xs font-semibold text-gray-700 dark:text-gray-200">
              {{ t('keys.selectedGroupsOrderTitle') }}
            </span>
            <button
              type="button"
              data-test="admin-clear-selected-groups"
              class="text-xs text-gray-500 hover:text-red-600 dark:text-gray-400 dark:hover:text-red-400"
              @click="formData.group_ids = []"
            >
              {{ t('keys.clearGroups') }}
            </button>
          </div>
          <p class="mb-2.5 text-xs text-gray-500 dark:text-gray-400">
            {{ t('keys.selectedGroupsOrderHint') }}
          </p>
          <VueDraggable
            v-model="orderedSelectedGroupOptions"
            :animation="150"
            handle="[data-drag-handle]"
            class="space-y-1.5"
          >
            <div
              v-for="(item, idx) in orderedSelectedGroupOptions"
              :key="item.id"
              data-test="admin-selected-group-item"
              :data-group-id="item.id"
              class="flex items-center justify-between gap-2 rounded-lg border border-gray-200 bg-white px-2.5 py-1.5 dark:border-dark-600 dark:bg-dark-700"
            >
              <div class="flex min-w-0 items-center gap-2">
                <button
                  type="button"
                  data-drag-handle
                  class="cursor-grab text-gray-400 hover:text-gray-600 active:cursor-grabbing dark:hover:text-gray-200"
                  tabindex="-1"
                >
                  <Icon name="arrowsUpDown" size="xs" />
                </button>
                <span class="inline-flex h-5 min-w-5 shrink-0 items-center justify-center rounded-full bg-primary-100 px-1.5 text-xs font-bold tabular-nums text-primary-700 dark:bg-primary-900/40 dark:text-primary-300">
                  {{ idx + 1 }}
                </span>
                <GroupBadge
                  v-if="item.option"
                  :name="item.option.label"
                  :platform="item.option.platform"
                  :subscription-type="item.option.subscriptionType"
                  :rate-multiplier="item.option.rate"
                  :user-rate-multiplier="item.option.userRate"
                  :peak-rate-enabled="item.option.peakRateEnabled"
                  :peak-start="item.option.peakStart"
                  :peak-end="item.option.peakEnd"
                  :peak-rate-multiplier="item.option.peakRateMultiplier"
                />
                <span v-else class="text-xs text-gray-500 dark:text-gray-400">
                  {{ t('keys.unavailableGroup', { id: item.id }) }}
                </span>
              </div>
              <div class="flex shrink-0 items-center gap-0.5">
                <button
                  type="button"
                  :disabled="idx === 0"
                  :title="t('keys.moveUp')"
                  class="rounded p-1 text-gray-400 transition-colors hover:bg-gray-100 hover:text-gray-700 disabled:cursor-not-allowed disabled:opacity-30 dark:hover:bg-dark-600 dark:hover:text-gray-200"
                  @click="moveFormGroup(idx, -1)"
                >
                  <Icon name="chevronUp" size="xs" />
                </button>
                <button
                  type="button"
                  :disabled="idx === orderedSelectedGroupOptions.length - 1"
                  :title="t('keys.moveDown')"
                  class="rounded p-1 text-gray-400 transition-colors hover:bg-gray-100 hover:text-gray-700 disabled:cursor-not-allowed disabled:opacity-30 dark:hover:bg-dark-600 dark:hover:text-gray-200"
                  @click="moveFormGroup(idx, 1)"
                >
                  <Icon name="chevronDown" size="xs" />
                </button>
                <button
                  type="button"
                  :title="t('keys.removeGroup')"
                  class="rounded p-1 text-gray-400 transition-colors hover:bg-red-50 hover:text-red-600 dark:hover:bg-red-900/20 dark:hover:text-red-400"
                  @click="removeFormGroup(item.id)"
                >
                  <Icon name="x" size="xs" />
                </button>
              </div>
            </div>
          </VueDraggable>
        </div>
      </div>

      <!-- Collapsible Advanced Settings -->
      <div class="rounded-xl border border-gray-200 dark:border-dark-600">
        <button
          type="button"
          data-test="toggle-advanced-settings"
          class="flex w-full items-center justify-between px-4 py-3 text-left transition-colors hover:bg-gray-50 dark:hover:bg-dark-700/50"
          @click="showAdvanced = !showAdvanced"
        >
          <div>
            <span class="text-sm font-medium text-gray-900 dark:text-white">{{ t('admin.users.advancedSettings') }}</span>
            <p class="text-xs text-gray-500 dark:text-gray-400">{{ t('admin.users.advancedSettingsHint') }}</p>
          </div>
          <Icon
            name="chevronDown"
            size="sm"
            class="text-gray-400 transition-transform"
            :class="showAdvanced ? 'rotate-180' : ''"
          />
        </button>

        <div v-if="showAdvanced" data-test="advanced-settings-panel" class="space-y-5 border-t border-gray-200 p-4 dark:border-dark-600">
          <!-- Custom Key -->
          <div class="space-y-3">
            <div class="flex items-center justify-between">
              <label class="input-label mb-0">{{ t('keys.customKeyLabel') }}</label>
              <button
                type="button"
                data-test="toggle-custom-key"
                :class="[
                  'relative inline-flex h-5 w-9 flex-shrink-0 cursor-pointer rounded-full border-2 border-transparent transition-colors duration-200 ease-in-out focus:outline-none',
                  formData.use_custom_key ? 'bg-primary-600' : 'bg-gray-200 dark:bg-dark-600'
                ]"
                @click="formData.use_custom_key = !formData.use_custom_key"
              >
                <span
                  :class="[
                    'pointer-events-none inline-block h-4 w-4 transform rounded-full bg-white shadow ring-0 transition duration-200 ease-in-out',
                    formData.use_custom_key ? 'translate-x-4' : 'translate-x-0'
                  ]"
                />
              </button>
            </div>
            <div v-if="formData.use_custom_key">
              <input
                v-model="formData.custom_key"
                type="text"
                data-test="admin-custom-key-input"
                class="input font-mono"
                :placeholder="t('keys.customKeyPlaceholder')"
                :class="{ 'border-red-500 dark:border-red-500': customKeyError }"
              />
              <p v-if="customKeyError" data-test="custom-key-error" class="mt-1 text-sm text-red-500">{{ customKeyError }}</p>
              <p v-else class="input-hint">{{ t('keys.customKeyHint') }}</p>
            </div>
          </div>

          <!-- Quota Limit -->
          <div class="space-y-2">
            <label class="input-label" for="admin-key-quota-input">{{ t('keys.quotaLimit') }}</label>
            <div class="relative">
              <span class="absolute left-3 top-1/2 -translate-y-1/2 text-gray-500">$</span>
              <input
                id="admin-key-quota-input"
                v-model.number="formData.quota"
                data-test="admin-quota-input"
                type="number"
                step="0.01"
                min="0"
                class="input pl-7"
                :placeholder="t('keys.quotaAmountPlaceholder')"
              />
            </div>
            <p class="input-hint">{{ t('keys.quotaAmountHint') }}</p>
          </div>

          <!-- Rate Limits -->
          <div class="space-y-3">
            <div class="flex items-center justify-between">
              <label class="input-label mb-0">{{ t('keys.rateLimitSection') }}</label>
              <button
                type="button"
                data-test="toggle-rate-limit"
                :class="[
                  'relative inline-flex h-5 w-9 flex-shrink-0 cursor-pointer rounded-full border-2 border-transparent transition-colors duration-200 ease-in-out focus:outline-none',
                  formData.enable_rate_limit ? 'bg-primary-600' : 'bg-gray-200 dark:bg-dark-600'
                ]"
                @click="formData.enable_rate_limit = !formData.enable_rate_limit"
              >
                <span
                  :class="[
                    'pointer-events-none inline-block h-4 w-4 transform rounded-full bg-white shadow ring-0 transition duration-200 ease-in-out',
                    formData.enable_rate_limit ? 'translate-x-4' : 'translate-x-0'
                  ]"
                />
              </button>
            </div>
            <div v-if="formData.enable_rate_limit" class="space-y-3 pt-1">
              <p class="input-hint -mt-1">{{ t('keys.rateLimitHint') }}</p>
              <div>
                <label class="input-label">{{ t('keys.rateLimit5h') }}</label>
                <div class="relative">
                  <span class="absolute left-3 top-1/2 -translate-y-1/2 text-gray-500">$</span>
                  <input v-model.number="formData.rate_limit_5h" data-test="admin-rate-5h-input" type="number" step="0.01" min="0" class="input pl-7" placeholder="0" />
                </div>
              </div>
              <div>
                <label class="input-label">{{ t('keys.rateLimit1d') }}</label>
                <div class="relative">
                  <span class="absolute left-3 top-1/2 -translate-y-1/2 text-gray-500">$</span>
                  <input v-model.number="formData.rate_limit_1d" data-test="admin-rate-1d-input" type="number" step="0.01" min="0" class="input pl-7" placeholder="0" />
                </div>
              </div>
              <div>
                <label class="input-label">{{ t('keys.rateLimit7d') }}</label>
                <div class="relative">
                  <span class="absolute left-3 top-1/2 -translate-y-1/2 text-gray-500">$</span>
                  <input v-model.number="formData.rate_limit_7d" data-test="admin-rate-7d-input" type="number" step="0.01" min="0" class="input pl-7" placeholder="0" />
                </div>
              </div>
            </div>
          </div>

          <!-- Expiration -->
          <div class="space-y-3">
            <div class="flex items-center justify-between">
              <label class="input-label mb-0">{{ t('keys.expiration') }}</label>
              <button
                type="button"
                data-test="toggle-expiration"
                :class="[
                  'relative inline-flex h-5 w-9 flex-shrink-0 cursor-pointer rounded-full border-2 border-transparent transition-colors duration-200 ease-in-out focus:outline-none',
                  formData.enable_expiration ? 'bg-primary-600' : 'bg-gray-200 dark:bg-dark-600'
                ]"
                @click="formData.enable_expiration = !formData.enable_expiration"
              >
                <span
                  :class="[
                    'pointer-events-none inline-block h-4 w-4 transform rounded-full bg-white shadow ring-0 transition duration-200 ease-in-out',
                    formData.enable_expiration ? 'translate-x-4' : 'translate-x-0'
                  ]"
                />
              </button>
            </div>
            <div v-if="formData.enable_expiration" class="space-y-3 pt-1">
              <div class="flex flex-wrap gap-2">
                <button
                  v-for="days in ['7', '30', '90']"
                  :key="days"
                  type="button"
                  :class="[
                    'rounded-lg px-3 py-1.5 text-sm transition-colors',
                    formData.expiration_preset === days
                      ? 'bg-primary-100 text-primary-700 dark:bg-primary-900/30 dark:text-primary-400'
                      : 'bg-gray-100 text-gray-600 hover:bg-gray-200 dark:bg-dark-700 dark:text-gray-400 dark:hover:bg-dark-600'
                  ]"
                  @click="setExpirationDays(parseInt(days, 10))"
                >
                  {{ t('keys.expiresInDays', { days }) }}
                </button>
                <button
                  type="button"
                  :class="[
                    'rounded-lg px-3 py-1.5 text-sm transition-colors',
                    formData.expiration_preset === 'custom'
                      ? 'bg-primary-100 text-primary-700 dark:bg-primary-900/30 dark:text-primary-400'
                      : 'bg-gray-100 text-gray-600 hover:bg-gray-200 dark:bg-dark-700 dark:text-gray-400 dark:hover:bg-dark-600'
                  ]"
                  @click="formData.expiration_preset = 'custom'"
                >
                  {{ t('keys.customDate') }}
                </button>
              </div>
              <div>
                <label class="input-label">{{ t('keys.expirationDate') }}</label>
                <input
                  v-model="formData.expiration_date"
                  data-test="admin-expiration-date-input"
                  type="datetime-local"
                  class="input"
                />
                <p class="input-hint">{{ t('keys.expirationDateHint') }}</p>
              </div>
            </div>
          </div>

          <!-- IP Restriction -->
          <div class="space-y-3">
            <div class="flex items-center justify-between">
              <label class="input-label mb-0">{{ t('keys.ipRestriction') }}</label>
              <button
                type="button"
                data-test="toggle-ip-restriction"
                :class="[
                  'relative inline-flex h-5 w-9 flex-shrink-0 cursor-pointer rounded-full border-2 border-transparent transition-colors duration-200 ease-in-out focus:outline-none',
                  formData.enable_ip_restriction ? 'bg-primary-600' : 'bg-gray-200 dark:bg-dark-600'
                ]"
                @click="formData.enable_ip_restriction = !formData.enable_ip_restriction"
              >
                <span
                  :class="[
                    'pointer-events-none inline-block h-4 w-4 transform rounded-full bg-white shadow ring-0 transition duration-200 ease-in-out',
                    formData.enable_ip_restriction ? 'translate-x-4' : 'translate-x-0'
                  ]"
                />
              </button>
            </div>
            <div v-if="formData.enable_ip_restriction" class="space-y-3 pt-1">
              <div>
                <label class="input-label">{{ t('keys.ipWhitelist') }}</label>
                <textarea
                  v-model="formData.ip_whitelist"
                  data-test="admin-ip-whitelist-input"
                  rows="3"
                  class="input font-mono text-sm"
                  :placeholder="t('keys.ipWhitelistPlaceholder')"
                />
                <p class="input-hint">{{ t('keys.ipWhitelistHint') }}</p>
              </div>
              <div>
                <label class="input-label">{{ t('keys.ipBlacklist') }}</label>
                <textarea
                  v-model="formData.ip_blacklist"
                  data-test="admin-ip-blacklist-input"
                  rows="3"
                  class="input font-mono text-sm"
                  :placeholder="t('keys.ipBlacklistPlaceholder')"
                />
                <p class="input-hint">{{ t('keys.ipBlacklistHint') }}</p>
              </div>
            </div>
          </div>
        </div>
      </div>
    </form>

    <template #footer>
      <div class="flex justify-end gap-3">
        <button type="button" class="btn btn-secondary" @click="handleClose">
          {{ t('common.cancel') }}
        </button>
        <button
          form="admin-user-key-form"
          type="submit"
          data-test="admin-key-submit"
          :disabled="submitting"
          class="btn btn-primary"
        >
          <svg
            v-if="submitting"
            class="-ml-1 mr-2 h-4 w-4 animate-spin"
            fill="none"
            viewBox="0 0 24 24"
          >
            <circle class="opacity-25" cx="12" cy="12" r="10" stroke="currentColor" stroke-width="4" />
            <path class="opacity-75" fill="currentColor" d="M4 12a8 8 0 018-8V0C5.373 0 0 5.373 0 12h4zm2 5.291A7.962 7.962 0 014 12H0c0 3.042 1.135 5.824 3 7.938l3-2.647z" />
          </svg>
          {{ submitting ? t('keys.saving') : t('common.create') }}
        </button>
      </div>
    </template>
  </BaseDialog>
</template>

<script setup lang="ts">
import { ref, computed, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { VueDraggable } from 'vue-draggable-plus'
import { useAppStore } from '@/stores/app'
import { adminAPI } from '@/api/admin'
import type { AdminCreateUserApiKeyRequest } from '@/api/admin/users'
import type { AdminUser, AdminGroup, ApiKey, GroupPlatform, SubscriptionType, UserSubscription } from '@/types'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Select from '@/components/common/Select.vue'
import Icon from '@/components/icons/Icon.vue'
import GroupBadge from '@/components/common/GroupBadge.vue'
import GroupOptionItem from '@/components/common/GroupOptionItem.vue'
import PlatformIcon from '@/components/common/PlatformIcon.vue'
import { platformBadgeLightClass, platformLabel } from '@/utils/platformColors'
import { GROUP_PLATFORM_OPTIONS } from '@/constants/platforms'
import { listEnabledPlatforms } from '@/constants/platformCatalog'

type ProviderOption = {
  value: GroupPlatform | 'all'
  label: string
  count: number
}

interface AdminGroupOption {
  value: number
  label: string
  description: string | null
  rate: number
  userRate: number | null
  peakRateEnabled: boolean
  peakStart: string
  peakEnd: string
  peakRateMultiplier: number
  subscriptionType: SubscriptionType
  platform: GroupPlatform
  supportedPlatforms: GroupPlatform[]
  allowed: boolean
  disabledReason: string
}

const props = defineProps<{
  show: boolean
  user: AdminUser | null
  groups: AdminGroup[]
}>()

const emit = defineEmits<{
  (e: 'close'): void
  (e: 'created', key: ApiKey): void
}>()

const { t } = useI18n()
const appStore = useAppStore()

const effectiveUser = ref<AdminUser | null>(null)
const activeSubscriptions = ref<UserSubscription[]>([])
const contextLoading = ref(false)
const submitting = ref(false)
const showAdvanced = ref(false)
const selectedProviderFilter = ref<GroupPlatform | 'all'>('all')
const formGroupSearchQuery = ref('')
let contextVersion = 0
let idempotencyKey = ''

const generateIdempotencyKey = (): string => {
  if (typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function') {
    return `admin-user-apikey-${crypto.randomUUID()}`
  }
  return `admin-user-apikey-${Date.now()}-${Math.random().toString(36).slice(2)}`
}

const formatDateTimeLocal = (isoDate: string): string => {
  const date = new Date(isoDate)
  const pad = (n: number) => n.toString().padStart(2, '0')
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}T${pad(date.getHours())}:${pad(date.getMinutes())}`
}

const defaultFormData = () => ({
  name: '',
  dedicated: false,
  group_ids: [] as number[],
  use_custom_key: false,
  custom_key: '',
  enable_ip_restriction: false,
  ip_whitelist: '',
  ip_blacklist: '',
  quota: null as number | null,
  enable_rate_limit: false,
  rate_limit_5h: null as number | null,
  rate_limit_1d: null as number | null,
  rate_limit_7d: null as number | null,
  enable_expiration: false,
  expiration_preset: '30' as '7' | '30' | '90' | 'custom',
  expiration_date: ''
})

const formData = ref(defaultFormData())

const resetForm = () => {
  formData.value = defaultFormData()
  showAdvanced.value = false
  selectedProviderFilter.value = 'all'
  formGroupSearchQuery.value = ''
  idempotencyKey = generateIdempotencyKey()
}

const extractActiveSubscriptions = (subs?: UserSubscription[]): UserSubscription[] => {
  if (!subs || subs.length === 0) return []
  const nowMs = Date.now()
  return subs.filter((sub) => {
    if (sub.status !== 'active') return false
    if (!sub.expires_at) return true
    const expiresMs = new Date(sub.expires_at).getTime()
    return Number.isNaN(expiresMs) ? true : expiresMs > nowMs
  })
}

const loadUserContext = async (user: AdminUser) => {
  const version = ++contextVersion
  effectiveUser.value = user
  activeSubscriptions.value = extractActiveSubscriptions(user.subscriptions)
  contextLoading.value = true
  try {
    const [userResult, subsResult] = await Promise.allSettled([
      adminAPI.users.getById(user.id),
      adminAPI.subscriptions.list(1, 100, { user_id: user.id, status: 'active' })
    ])
    if (version !== contextVersion) return
    if (userResult.status === 'fulfilled' && userResult.value) {
      effectiveUser.value = {
        ...user,
        ...userResult.value
      }
    }
    if (subsResult.status === 'fulfilled' && subsResult.value?.items) {
      activeSubscriptions.value = extractActiveSubscriptions(subsResult.value.items)
    }
  } finally {
    if (version === contextVersion) {
      contextLoading.value = false
    }
  }
}

watch(
  () => [props.show, props.user?.id] as const,
  ([show], _, onCleanup) => {
    onCleanup(() => {
      contextVersion++
    })
    if (show && props.user) {
      resetForm()
      void loadUserContext(props.user)
    }
  },
  { immediate: true }
)

const activeSubscribedGroupIds = computed(() => {
  const set = new Set<number>()
  for (const sub of activeSubscriptions.value) {
    if (sub.group_ids && sub.group_ids.length > 0) {
      for (const gid of sub.group_ids) {
        if (gid > 0) set.add(gid)
      }
    } else if (sub.group_id > 0) {
      set.add(sub.group_id)
    }
  }
  return set
})

const allowedGroupIds = computed(() => new Set<number>(effectiveUser.value?.allowed_groups || []))

const activeGroups = computed(() => props.groups.filter((g) => g.status === 'active'))

const getGroupPlatforms = (
  platform: GroupPlatform,
  supportedPlatforms?: GroupPlatform[]
): GroupPlatform[] => {
  if (platform !== 'composite') {
    return platform ? [platform] : []
  }
  const set = new Set<GroupPlatform>(['composite'])
  for (const p of supportedPlatforms ?? []) {
    if (p && p !== 'composite') set.add(p)
  }
  return [...set]
}

const resolveGroupAccess = (group: AdminGroup): { allowed: boolean; disabledReason: string } => {
  if (group.subscription_type === 'subscription') {
    if (activeSubscribedGroupIds.value.has(group.id)) {
      return { allowed: true, disabledReason: '' }
    }
    return { allowed: false, disabledReason: t('admin.users.groupDisabledNoSubscription') }
  }
  const restrictPublic = Boolean(effectiveUser.value?.restrict_public_groups)
  const allowedByList = allowedGroupIds.value.has(group.id)
  const allowedBySub = activeSubscribedGroupIds.value.has(group.id)
  if ((!group.is_exclusive && !restrictPublic) || allowedByList || allowedBySub) {
    return { allowed: true, disabledReason: '' }
  }
  return { allowed: false, disabledReason: t('admin.users.groupDisabledUnauthorized') }
}

const groupOptions = computed<AdminGroupOption[]>(() =>
  activeGroups.value.map((group) => {
    const access = resolveGroupAccess(group)
    return {
      value: group.id,
      label: group.name,
      description: group.description,
      rate: group.rate_multiplier,
      userRate: effectiveUser.value?.group_rates?.[group.id] ?? null,
      peakRateEnabled: group.peak_rate_enabled,
      peakStart: group.peak_start,
      peakEnd: group.peak_end,
      peakRateMultiplier: group.peak_rate_multiplier,
      subscriptionType: group.subscription_type,
      platform: group.platform,
      supportedPlatforms: group.supported_platforms ?? [],
      allowed: access.allowed,
      disabledReason: access.disabledReason
    }
  })
)

const selectableCustomPlatforms = computed(
  () => new Set(listEnabledPlatforms().filter((spec) => spec.custom === true).map((spec) => spec.id))
)

const providerFilterOptions = computed<ProviderOption[]>(() => {
  if (activeGroups.value.length === 0) return []
  const counts = new Map<GroupPlatform, number>()
  for (const group of activeGroups.value) {
    for (const platform of getGroupPlatforms(group.platform, group.supported_platforms)) {
      counts.set(platform, (counts.get(platform) ?? 0) + 1)
    }
  }
  const options: ProviderOption[] = [
    { value: 'all', label: t('keys.allProviders'), count: activeGroups.value.length }
  ]
  const seen = new Set<GroupPlatform>()
  for (const opt of GROUP_PLATFORM_OPTIONS) {
    const count = counts.get(opt.value) ?? 0
    if (count > 0 || selectableCustomPlatforms.value.has(opt.value)) {
      options.push({ value: opt.value, label: opt.label, count })
      seen.add(opt.value)
    }
  }
  for (const [platform, count] of counts) {
    if (count > 0 && !seen.has(platform)) {
      options.push({ value: platform, label: platformLabel(platform), count })
    }
  }
  return options
})

const selectProviderFilter = (value: string | number | boolean | null) => {
  if (typeof value === 'string' && value) {
    selectedProviderFilter.value = value as GroupPlatform | 'all'
  } else {
    selectedProviderFilter.value = 'all'
  }
}

const filteredFormGroupOptions = computed(() => {
  const query = formGroupSearchQuery.value.trim().toLowerCase()
  return groupOptions.value.filter((group) => {
    if (
      selectedProviderFilter.value !== 'all' &&
      !getGroupPlatforms(group.platform, group.supportedPlatforms).includes(selectedProviderFilter.value)
    ) {
      return false
    }
    if (!query) return true
    return (
      group.label.toLowerCase().includes(query) ||
      Boolean(group.description && group.description.toLowerCase().includes(query))
    )
  })
})

const groupOptionsById = computed(() => {
  const map = new Map<number, AdminGroupOption>()
  for (const opt of groupOptions.value) {
    map.set(opt.value, opt)
  }
  return map
})

watch(groupOptions, (options) => {
  if (formData.value.group_ids.length === 0) return
  const allowedSet = new Set(options.filter((o) => o.allowed).map((o) => o.value))
  const next = formData.value.group_ids.filter((id) => allowedSet.has(id))
  if (next.length !== formData.value.group_ids.length) {
    formData.value.group_ids = next
  }
})

const getFormGroupOrder = (groupId: number): number => {
  const idx = formData.value.group_ids.indexOf(groupId)
  return idx >= 0 ? idx + 1 : 0
}

const toggleFormGroup = (option: AdminGroupOption) => {
  if (!option.allowed) return
  const idx = formData.value.group_ids.indexOf(option.value)
  if (idx >= 0) {
    formData.value.group_ids = formData.value.group_ids.filter((id) => id !== option.value)
  } else {
    formData.value.group_ids = [...formData.value.group_ids, option.value]
  }
}

const removeFormGroup = (groupId: number) => {
  formData.value.group_ids = formData.value.group_ids.filter((id) => id !== groupId)
}

const moveFormGroup = (index: number, delta: -1 | 1) => {
  const target = index + delta
  const list = [...formData.value.group_ids]
  if (target < 0 || target >= list.length) return
  ;[list[index], list[target]] = [list[target], list[index]]
  formData.value.group_ids = list
}

const orderedSelectedGroupOptions = computed({
  get: () => formData.value.group_ids.map((id) => ({ id, option: groupOptionsById.value.get(id) })),
  set: (items) => {
    formData.value.group_ids = items.map((item) => item.id)
  }
})

const customKeyError = computed(() => {
  if (!formData.value.use_custom_key || !formData.value.custom_key) {
    return ''
  }
  const key = formData.value.custom_key
  if (key.length < 16) {
    return t('keys.customKeyTooShort')
  }
  if (key.length > 128) {
    return t('admin.users.customKeyTooLong')
  }
  if (!/^[a-zA-Z0-9_-]+$/.test(key)) {
    return t('keys.customKeyInvalidChars')
  }
  return ''
})

const setExpirationDays = (days: number) => {
  formData.value.expiration_preset = days.toString() as '7' | '30' | '90'
  const expDate = new Date()
  expDate.setDate(expDate.getDate() + days)
  formData.value.expiration_date = formatDateTimeLocal(expDate.toISOString())
}

const parseIPList = (text: string): string[] =>
  text
    .split('\n')
    .map((line) => line.trim())
    .filter((line) => line.length > 0)

const handleSubmit = async () => {
  if (!props.user || submitting.value) return

  const trimmedName = formData.value.name.trim()
  if (!trimmedName) return

  if (formData.value.use_custom_key) {
    if (!formData.value.custom_key) {
      appStore.showError(t('keys.customKeyRequired'))
      return
    }
    if (customKeyError.value) {
      appStore.showError(customKeyError.value)
      return
    }
  }

  let expiresAt: string | undefined
  if (formData.value.enable_expiration && formData.value.expiration_date) {
    const expDate = new Date(formData.value.expiration_date)
    if (Number.isNaN(expDate.getTime()) || expDate.getTime() <= Date.now()) {
      appStore.showError(t('admin.users.expirationInPast'))
      return
    }
    expiresAt = expDate.toISOString()
  }

  const payload: AdminCreateUserApiKeyRequest = {
    name: trimmedName,
    ...(formData.value.dedicated ? { benefit_mode: 'benefit_only' } : {})
  }

  if (formData.value.group_ids.length > 0) {
    payload.group_ids = [...formData.value.group_ids]
    payload.group_id = formData.value.group_ids[0]
  }
  if (formData.value.use_custom_key && formData.value.custom_key) {
    payload.custom_key = formData.value.custom_key
  }
  if (formData.value.enable_ip_restriction) {
    const whitelist = parseIPList(formData.value.ip_whitelist)
    const blacklist = parseIPList(formData.value.ip_blacklist)
    if (whitelist.length > 0) payload.ip_whitelist = whitelist
    if (blacklist.length > 0) payload.ip_blacklist = blacklist
  }
  if (formData.value.quota !== null && formData.value.quota > 0) {
    payload.quota = formData.value.quota
  }
  if (expiresAt) {
    payload.expires_at = expiresAt
  }
  if (formData.value.enable_rate_limit) {
    if (formData.value.rate_limit_5h && formData.value.rate_limit_5h > 0) {
      payload.rate_limit_5h = formData.value.rate_limit_5h
    }
    if (formData.value.rate_limit_1d && formData.value.rate_limit_1d > 0) {
      payload.rate_limit_1d = formData.value.rate_limit_1d
    }
    if (formData.value.rate_limit_7d && formData.value.rate_limit_7d > 0) {
      payload.rate_limit_7d = formData.value.rate_limit_7d
    }
  }

  submitting.value = true
  try {
    const created = await adminAPI.users.createUserApiKey(props.user.id, payload, idempotencyKey)
    appStore.showSuccess(t('keys.keyCreatedSuccess'))
    emit('created', created)
    emit('close')
  } catch (error: any) {
    appStore.showError(error?.message || error?.response?.data?.detail || t('keys.failedToSave'))
  } finally {
    submitting.value = false
  }
}

const handleClose = () => {
  emit('close')
}
</script>
