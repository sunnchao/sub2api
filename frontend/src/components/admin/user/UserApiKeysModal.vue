<template>
  <BaseDialog :show="show" :title="t('admin.users.userApiKeys')" width="wide" @close="handleClose">
    <div v-if="user" class="space-y-4">
      <!-- User Header + Create Button -->
      <div class="flex flex-wrap items-center justify-between gap-3 rounded-xl bg-gray-50 p-4 dark:bg-dark-700">
        <div class="flex min-w-0 items-center gap-3">
          <div class="flex h-10 w-10 shrink-0 items-center justify-center rounded-full bg-primary-100 dark:bg-primary-900/30">
            <span class="text-lg font-medium text-primary-700 dark:text-primary-300">{{ user.email.charAt(0).toUpperCase() }}</span>
          </div>
          <div class="min-w-0">
            <p class="truncate font-medium text-gray-900 dark:text-white">{{ user.email }}</p>
            <p class="truncate text-sm text-gray-500 dark:text-dark-400">{{ user.username }}</p>
          </div>
        </div>
        <button
          type="button"
          data-test="open-create-api-key"
          class="btn btn-primary btn-sm shrink-0"
          @click="showCreateModal = true"
        >
          <Icon name="plus" size="sm" class="mr-1" />
          {{ t('keys.createKey') }}
        </button>
      </div>

      <!-- Newly Created Key Highlight Banner -->
      <div
        v-if="newlyCreatedKey"
        data-test="created-key-banner"
        class="rounded-xl border border-emerald-200 bg-emerald-50 p-4 dark:border-emerald-800/60 dark:bg-emerald-900/20"
      >
        <div class="flex items-start justify-between gap-3">
          <div class="min-w-0 flex-1 space-y-2">
            <div class="flex items-center gap-2 text-sm font-semibold text-emerald-800 dark:text-emerald-200">
              <Icon name="checkCircle" size="sm" class="shrink-0" />
              <span>{{ t('admin.users.createdKeyBannerTitle') }}</span>
            </div>
            <p class="text-xs text-emerald-700 dark:text-emerald-300">{{ newlyCreatedKey.name }}</p>
            <div class="flex flex-wrap items-center gap-2 rounded-lg border border-emerald-200 bg-white px-3 py-2 dark:border-emerald-800/50 dark:bg-dark-800">
              <code
                data-test="created-key-value"
                class="min-w-0 flex-1 break-all font-mono text-xs text-gray-900 select-all dark:text-gray-100"
              >
                {{ showFullCreatedKey ? newlyCreatedKey.key : maskApiKey(newlyCreatedKey.key) }}
              </code>
              <button
                type="button"
                data-test="toggle-created-key-visibility"
                class="rounded-lg p-1 text-gray-400 transition-colors hover:bg-gray-100 hover:text-gray-600 dark:hover:bg-dark-700 dark:hover:text-gray-200"
                :title="showFullCreatedKey ? t('admin.users.hideFullKey') : t('admin.users.showFullKey')"
                @click="showFullCreatedKey = !showFullCreatedKey"
              >
                <Icon :name="showFullCreatedKey ? 'eyeOff' : 'eye'" size="sm" />
              </button>
              <button
                type="button"
                data-test="copy-created-key"
                class="btn btn-primary btn-sm"
                @click="copyKey(newlyCreatedKey.key, newlyCreatedKey.id)"
              >
                <Icon :name="copiedKeyId === newlyCreatedKey.id ? 'check' : 'clipboard'" size="xs" class="mr-1" />
                {{ copiedKeyId === newlyCreatedKey.id ? t('keys.copied') : t('common.copy') }}
              </button>
            </div>
          </div>
          <button
            type="button"
            class="rounded-lg p-1 text-emerald-600/70 transition-colors hover:bg-emerald-100 hover:text-emerald-800 dark:text-emerald-300/70 dark:hover:bg-emerald-900/40"
            :title="t('common.close')"
            @click="newlyCreatedKey = null"
          >
            <Icon name="x" size="sm" />
          </button>
        </div>
      </div>

      <!-- Loading -->
      <div v-if="loading" class="flex justify-center py-8">
        <svg class="h-8 w-8 animate-spin text-primary-500" fill="none" viewBox="0 0 24 24">
          <circle class="opacity-25" cx="12" cy="12" r="10" stroke="currentColor" stroke-width="4" />
          <path class="opacity-75" fill="currentColor" d="M4 12a8 8 0 018-8V0C5.373 0 0 5.373 0 12h4zm2 5.291A7.962 7.962 0 014 12H0c0 3.042 1.135 5.824 3 7.938l3-2.647z" />
        </svg>
      </div>

      <!-- Empty -->
      <div v-else-if="apiKeys.length === 0" class="space-y-3 py-8 text-center">
        <p class="text-sm text-gray-500">{{ t('admin.users.noApiKeys') }}</p>
        <button
          type="button"
          class="btn btn-secondary btn-sm"
          @click="showCreateModal = true"
        >
          <Icon name="plus" size="sm" class="mr-1" />
          {{ t('keys.createKey') }}
        </button>
      </div>

      <!-- Keys List -->
      <div v-else ref="scrollContainerRef" class="max-h-96 space-y-3 overflow-y-auto" @scroll="closeGroupSelector">
        <div
          v-for="key in apiKeys"
          :key="key.id"
          :data-test="`api-key-row-${key.id}`"
          class="rounded-xl border border-gray-200 bg-white p-4 dark:border-dark-600 dark:bg-dark-800"
        >
          <div class="flex items-start justify-between gap-3">
            <div class="min-w-0 flex-1">
              <div class="mb-1 flex flex-wrap items-center gap-2">
                <span class="font-medium text-gray-900 dark:text-white">{{ key.name }}</span>
                <span v-if="key.benefit_mode === 'benefit_only'" class="text-xs text-primary-600 dark:text-primary-400">{{ t('benefit.dedicated') }}</span>
                <span :class="['badge text-xs', keyStatusBadgeClass(key.status)]">
                  {{ t('keys.status.' + key.status) }}
                </span>
              </div>
              <div class="flex items-center gap-1.5">
                <code class="truncate font-mono text-sm text-gray-500 dark:text-gray-400">
                  {{ maskApiKey(key.key) }}
                </code>
                <button
                  type="button"
                  data-test="copy-api-key"
                  class="rounded-lg p-1 transition-colors hover:bg-gray-100 dark:hover:bg-dark-700"
                  :class="
                    copiedKeyId === key.id
                      ? 'text-green-500'
                      : 'text-gray-400 hover:text-gray-600 dark:hover:text-gray-300'
                  "
                  :title="copiedKeyId === key.id ? t('keys.copied') : t('keys.copyToClipboard')"
                  @click="copyKey(key.key, key.id)"
                >
                  <Icon v-if="copiedKeyId === key.id" name="check" size="sm" :stroke-width="2" />
                  <Icon v-else name="clipboard" size="sm" />
                </button>
              </div>
            </div>

            <!-- Row Actions -->
            <div class="flex shrink-0 items-center gap-1">
              <button
                type="button"
                data-test="toggle-api-key-status"
                :disabled="togglingKeyIds.has(key.id)"
                :class="[
                  'inline-flex items-center gap-1 rounded-lg px-2 py-1 text-xs font-medium transition-colors disabled:opacity-50',
                  key.status === 'active'
                    ? 'text-amber-600 hover:bg-amber-50 dark:text-amber-400 dark:hover:bg-amber-900/20'
                    : 'text-emerald-600 hover:bg-emerald-50 dark:text-emerald-400 dark:hover:bg-emerald-900/20'
                ]"
                @click="toggleStatus(key)"
              >
                <Icon :name="key.status === 'active' ? 'ban' : 'checkCircle'" size="xs" />
                <span>{{ key.status === 'active' ? t('keys.disable') : t('keys.enable') }}</span>
              </button>
              <button
                type="button"
                data-test="delete-api-key"
                :disabled="deletingKeyId === key.id"
                class="inline-flex items-center gap-1 rounded-lg px-2 py-1 text-xs font-medium text-red-600 transition-colors hover:bg-red-50 disabled:opacity-50 dark:text-red-400 dark:hover:bg-red-900/20"
                @click="requestDelete(key)"
              >
                <Icon name="trash" size="xs" />
                <span>{{ t('common.delete') }}</span>
              </button>
            </div>
          </div>

          <div class="mt-3 flex flex-wrap items-center gap-x-4 gap-y-2 text-xs text-gray-500">
            <div class="flex items-center gap-1">
              <span>{{ t('admin.users.group') }}:</span>
              <button
                :ref="(el) => setGroupButtonRef(key.id, el)"
                class="-mx-1 -my-0.5 flex cursor-pointer flex-wrap items-center gap-1 rounded-md px-1 py-0.5 transition-colors hover:bg-gray-100 dark:hover:bg-dark-700"
                :disabled="updatingKeyIds.has(key.id)"
                @click="openGroupSelector(key)"
              >
                <template v-if="getKeyGroups(key).length === 1">
                  <GroupBadge
                    :name="getKeyGroups(key)[0].name"
                    :platform="getKeyGroups(key)[0].platform"
                    :subscription-type="getKeyGroups(key)[0].subscription_type"
                    :rate-multiplier="getKeyGroups(key)[0].rate_multiplier"
                    :peak-rate-enabled="getKeyGroups(key)[0].peak_rate_enabled"
                    :peak-start="getKeyGroups(key)[0].peak_start"
                    :peak-end="getKeyGroups(key)[0].peak_end"
                    :peak-rate-multiplier="getKeyGroups(key)[0].peak_rate_multiplier"
                  />
                </template>
                <template v-else-if="getKeyGroups(key).length > 1">
                  <span
                    v-for="(g, idx) in getKeyGroups(key).slice(0, 2)"
                    :key="g.id"
                    class="inline-flex items-center gap-1"
                  >
                    <span class="inline-flex h-4 min-w-4 items-center justify-center rounded bg-primary-100 px-1 text-[10px] font-bold tabular-nums text-primary-700 dark:bg-primary-900/40 dark:text-primary-300">
                      {{ idx + 1 }}
                    </span>
                    <GroupBadge
                      :name="g.name"
                      :platform="g.platform"
                      :subscription-type="g.subscription_type"
                      :rate-multiplier="g.rate_multiplier"
                      :peak-rate-enabled="g.peak_rate_enabled"
                      :peak-start="g.peak_start"
                      :peak-end="g.peak_end"
                      :peak-rate-multiplier="g.peak_rate_multiplier"
                    />
                  </span>
                  <span
                    v-if="getKeyGroups(key).length > 2"
                    class="inline-flex items-center rounded-md bg-gray-100 px-1.5 py-0.5 text-[10px] font-medium text-gray-600 dark:bg-dark-700 dark:text-gray-300"
                  >
                    +{{ getKeyGroups(key).length - 2 }}
                  </span>
                </template>
                <span v-else class="italic text-gray-400">{{ t('admin.users.none') }}</span>
                <svg v-if="updatingKeyIds.has(key.id)" class="h-3 w-3 animate-spin text-primary-500" fill="none" viewBox="0 0 24 24">
                  <circle class="opacity-25" cx="12" cy="12" r="10" stroke="currentColor" stroke-width="4" />
                  <path class="opacity-75" fill="currentColor" d="M4 12a8 8 0 018-8V0C5.373 0 0 5.373 0 12h4zm2 5.291A7.962 7.962 0 014 12H0c0 3.042 1.135 5.824 3 7.938l3-2.647z" />
                </svg>
                <svg v-else class="h-3 w-3 text-gray-400" fill="none" stroke="currentColor" viewBox="0 0 24 24" stroke-width="2">
                  <path stroke-linecap="round" stroke-linejoin="round" d="M8.25 15L12 18.75 15.75 15m-7.5-6L12 5.25 15.75 9" />
                </svg>
              </button>
            </div>

            <div v-if="key.quota > 0" class="flex items-center gap-1 tabular-nums">
              <span>{{ t('keys.quota') }}:</span>
              <span :class="key.quota_used >= key.quota ? 'font-medium text-red-500' : 'text-gray-700 dark:text-gray-300'">
                ${{ (key.quota_used ?? 0).toFixed(2) }} / ${{ key.quota.toFixed(2) }}
              </span>
            </div>

            <div v-if="key.expires_at" class="flex items-center gap-1">
              <span>{{ t('keys.expiresAt') }}:</span>
              <span :class="isExpired(key.expires_at) ? 'font-medium text-red-500' : 'text-gray-700 dark:text-gray-300'">
                {{ formatDateTime(key.expires_at) }}
              </span>
            </div>

            <div class="flex items-center gap-1">
              <span>{{ t('admin.users.columns.created') }}: {{ formatDateTime(key.created_at) }}</span>
            </div>
          </div>
        </div>
      </div>
    </div>
  </BaseDialog>

  <!-- Create User API Key Modal -->
  <UserApiKeyCreateModal
    :show="showCreateModal"
    :user="user"
    :groups="allGroups"
    @close="showCreateModal = false"
    @created="handleKeyCreated"
  />

  <!-- Delete Confirmation Dialog -->
  <ConfirmDialog
    :show="keyPendingDelete !== null"
    :title="t('keys.deleteKey')"
    :message="t('keys.deleteConfirmMessage', { name: keyPendingDelete?.name || '' })"
    :confirm-text="t('common.delete')"
    :cancel-text="t('common.cancel')"
    :danger="true"
    @confirm="confirmDelete"
    @cancel="keyPendingDelete = null"
  />

  <!-- Group Selector Dropdown -->
  <Teleport to="body">
    <div
      v-if="groupSelectorKeyId !== null && dropdownPosition"
      ref="dropdownRef"
      class="animate-in fade-in slide-in-from-top-2 fixed z-[100000020] w-64 overflow-hidden rounded-xl bg-white shadow-lg ring-1 ring-black/5 duration-200 dark:bg-dark-800 dark:ring-white/10"
      :style="{ top: dropdownPosition.top + 'px', left: dropdownPosition.left + 'px' }"
    >
      <div class="max-h-64 overflow-y-auto p-1.5">
        <!-- Unbind option -->
        <button
          :class="[
            'flex w-full items-center rounded-lg px-3 py-2 text-sm transition-colors',
            !selectedKeyForGroup?.group_id
              ? 'bg-primary-50 dark:bg-primary-900/20'
              : 'hover:bg-gray-100 dark:hover:bg-dark-700'
          ]"
          @click="changeGroup(selectedKeyForGroup!, null)"
        >
          <span class="italic text-gray-500">{{ t('admin.users.none') }}</span>
          <svg
            v-if="!selectedKeyForGroup?.group_id"
            class="ml-auto h-4 w-4 shrink-0 text-primary-600 dark:text-primary-400"
            fill="none"
            stroke="currentColor"
            viewBox="0 0 24 24"
            stroke-width="2"
          >
            <path stroke-linecap="round" stroke-linejoin="round" d="M5 13l4 4L19 7" />
          </svg>
        </button>
        <!-- Group options -->
        <button
          v-for="group in allGroups"
          :key="group.id"
          :class="[
            'flex w-full items-center justify-between rounded-lg px-3 py-2 text-sm transition-colors',
            selectedKeyForGroup?.group_id === group.id
              ? 'bg-primary-50 dark:bg-primary-900/20'
              : 'hover:bg-gray-100 dark:hover:bg-dark-700'
          ]"
          @click="changeGroup(selectedKeyForGroup!, group.id)"
        >
          <GroupOptionItem
            :name="group.name"
            :platform="group.platform"
            :subscription-type="group.subscription_type"
            :rate-multiplier="group.rate_multiplier"
            :peak-rate-enabled="group.peak_rate_enabled"
            :peak-start="group.peak_start"
            :peak-end="group.peak_end"
            :peak-rate-multiplier="group.peak_rate_multiplier"
            :description="group.description"
            :selected="selectedKeyForGroup?.group_id === group.id"
          />
        </button>
      </div>
    </div>
  </Teleport>
</template>

<script setup lang="ts">
import { ref, computed, watch, onMounted, onUnmounted, type ComponentPublicInstance } from 'vue'
import { useI18n } from 'vue-i18n'
import { useAppStore } from '@/stores/app'
import { useClipboard } from '@/composables/useClipboard'
import { adminAPI } from '@/api/admin'
import { formatDateTime } from '@/utils/format'
import { maskApiKey } from '@/utils/maskApiKey'
import type { AdminUser, AdminGroup, ApiKey, Group } from '@/types'
import BaseDialog from '@/components/common/BaseDialog.vue'
import ConfirmDialog from '@/components/common/ConfirmDialog.vue'
import GroupBadge from '@/components/common/GroupBadge.vue'
import GroupOptionItem from '@/components/common/GroupOptionItem.vue'
import Icon from '@/components/icons/Icon.vue'
import UserApiKeyCreateModal from './UserApiKeyCreateModal.vue'

const props = defineProps<{ show: boolean; user: AdminUser | null }>()
const emit = defineEmits<{
  (e: 'close'): void
  (e: 'updated'): void
}>()
const { t } = useI18n()
const appStore = useAppStore()
const { copyToClipboard } = useClipboard()

const apiKeys = ref<ApiKey[]>([])
const allGroups = ref<AdminGroup[]>([])
const loading = ref(false)
let requestVersion = 0
const updatingKeyIds = ref(new Set<number>())
const togglingKeyIds = ref(new Set<number>())
const deletingKeyId = ref<number | null>(null)
const keyPendingDelete = ref<ApiKey | null>(null)
const showCreateModal = ref(false)
const newlyCreatedKey = ref<ApiKey | null>(null)
const showFullCreatedKey = ref(true)
const copiedKeyId = ref<number | null>(null)
let copiedTimer: ReturnType<typeof setTimeout> | null = null
const groupSelectorKeyId = ref<number | null>(null)
const dropdownPosition = ref<{ top: number; left: number } | null>(null)
const dropdownRef = ref<HTMLElement | null>(null)
const scrollContainerRef = ref<HTMLElement | null>(null)
const groupButtonRefs = ref<Map<number, HTMLElement>>(new Map())

const selectedKeyForGroup = computed(() => {
  if (groupSelectorKeyId.value === null) return null
  return apiKeys.value.find((k) => k.id === groupSelectorKeyId.value) || null
})

const keyStatusBadgeClass = (status: ApiKey['status']) => {
  if (status === 'active') return 'badge-success'
  if (status === 'quota_exhausted') return 'badge-warning'
  if (status === 'expired') return 'badge-danger'
  return 'badge-gray'
}

const isExpired = (expiresAt: string) => {
  const time = new Date(expiresAt).getTime()
  return !Number.isNaN(time) && time < Date.now()
}

const getKeyGroups = (key: ApiKey): Group[] => {
  if (key.groups && key.groups.length > 0) return key.groups
  if (key.group) return [key.group]
  return []
}

const setGroupButtonRef = (keyId: number, el: Element | ComponentPublicInstance | null) => {
  if (el instanceof HTMLElement) {
    groupButtonRefs.value.set(keyId, el)
  } else {
    groupButtonRefs.value.delete(keyId)
  }
}

watch(
  () => [props.show, props.user?.id] as const,
  ([show], _, onCleanup) => {
    onCleanup(() => {
      requestVersion++
    })
    closeGroupSelector()
    newlyCreatedKey.value = null
    showFullCreatedKey.value = true
    showCreateModal.value = false
    keyPendingDelete.value = null
    if (show && props.user) {
      load()
      loadGroups()
    }
  }
)

const load = async () => {
  if (!props.user) return
  const version = ++requestVersion
  apiKeys.value = []
  loading.value = true
  groupButtonRefs.value.clear()
  try {
    const res = await adminAPI.users.getUserApiKeys(props.user.id)
    if (version === requestVersion) apiKeys.value = res.items || []
  } catch (error) {
    if (version !== requestVersion) return
    console.error('Failed to load API keys:', error)
  } finally {
    if (version === requestVersion) loading.value = false
  }
}

const loadGroups = async () => {
  try {
    const groups = await adminAPI.groups.getAll()
    allGroups.value = groups
  } catch (error) {
    console.error('Failed to load groups:', error)
  }
}

const handleKeyCreated = (created: ApiKey) => {
  newlyCreatedKey.value = created
  showFullCreatedKey.value = true
  apiKeys.value = [created, ...apiKeys.value.filter((k) => k.id !== created.id)]
}

const copyKey = async (text: string, keyId: number) => {
  const success = await copyToClipboard(text, t('keys.copied'))
  if (success) {
    copiedKeyId.value = keyId
    if (copiedTimer) clearTimeout(copiedTimer)
    copiedTimer = setTimeout(() => {
      copiedKeyId.value = null
      copiedTimer = null
    }, 800)
  }
}

const toggleStatus = async (key: ApiKey) => {
  if (togglingKeyIds.value.has(key.id)) return
  const nextStatus = key.status === 'active' ? 'inactive' : 'active'
  togglingKeyIds.value.add(key.id)
  try {
    const result = await adminAPI.apiKeys.toggleApiKeyStatus(key.id, nextStatus)
    const idx = apiKeys.value.findIndex((k) => k.id === key.id)
    if (idx !== -1) {
      apiKeys.value[idx] = result.api_key
    }
    if (newlyCreatedKey.value?.id === key.id) {
      newlyCreatedKey.value = result.api_key
    }
    appStore.showSuccess(
      nextStatus === 'active' ? t('keys.keyEnabledSuccess') : t('keys.keyDisabledSuccess')
    )
  } catch (error: any) {
    appStore.showError(error?.message || t('admin.users.failedToUpdateApiKeyStatus'))
  } finally {
    togglingKeyIds.value.delete(key.id)
  }
}

const requestDelete = (key: ApiKey) => {
  keyPendingDelete.value = key
}

const confirmDelete = async () => {
  const target = keyPendingDelete.value
  if (!target) return
  keyPendingDelete.value = null
  deletingKeyId.value = target.id
  try {
    await adminAPI.apiKeys.deleteApiKey(target.id)
    apiKeys.value = apiKeys.value.filter((k) => k.id !== target.id)
    if (newlyCreatedKey.value?.id === target.id) {
      newlyCreatedKey.value = null
    }
    appStore.showSuccess(t('keys.keyDeletedSuccess'))
  } catch (error: any) {
    appStore.showError(error?.message || t('admin.users.failedToDeleteApiKey'))
  } finally {
    deletingKeyId.value = null
  }
}

const DROPDOWN_HEIGHT = 272 // max-h-64 = 16rem = 256px + padding
const DROPDOWN_GAP = 4

const openGroupSelector = (key: ApiKey) => {
  if (groupSelectorKeyId.value === key.id) {
    closeGroupSelector()
  } else {
    const buttonEl = groupButtonRefs.value.get(key.id)
    if (buttonEl) {
      const rect = buttonEl.getBoundingClientRect()
      const spaceBelow = window.innerHeight - rect.bottom
      const openUpward = spaceBelow < DROPDOWN_HEIGHT && rect.top > spaceBelow
      dropdownPosition.value = {
        top: openUpward ? rect.top - DROPDOWN_HEIGHT - DROPDOWN_GAP : rect.bottom + DROPDOWN_GAP,
        left: rect.left
      }
    }
    groupSelectorKeyId.value = key.id
  }
}

const closeGroupSelector = () => {
  groupSelectorKeyId.value = null
  dropdownPosition.value = null
}

const changeGroup = async (key: ApiKey, newGroupId: number | null) => {
  closeGroupSelector()
  if (key.group_id === newGroupId || (!key.group_id && newGroupId === null)) return

  updatingKeyIds.value.add(key.id)
  try {
    const result = await adminAPI.apiKeys.updateApiKeyGroup(key.id, newGroupId)
    const idx = apiKeys.value.findIndex((k) => k.id === key.id)
    if (idx !== -1) {
      apiKeys.value[idx] = result.api_key
    }
    if (result.auto_granted_group_access && result.granted_group_name) {
      appStore.showSuccess(t('admin.users.groupChangedWithGrant', { group: result.granted_group_name }))
      emit('updated')
    } else {
      appStore.showSuccess(t('admin.users.groupChangedSuccess'))
    }
  } catch (error: any) {
    appStore.showError(error?.message || t('admin.users.groupChangeFailed'))
  } finally {
    updatingKeyIds.value.delete(key.id)
  }
}

const handleKeyDown = (event: KeyboardEvent) => {
  if (event.key === 'Escape' && groupSelectorKeyId.value !== null) {
    event.stopPropagation()
    closeGroupSelector()
  }
}

const handleClickOutside = (event: MouseEvent) => {
  const target = event.target as HTMLElement
  if (dropdownRef.value && !dropdownRef.value.contains(target)) {
    for (const el of groupButtonRefs.value.values()) {
      if (el.contains(target)) return
    }
    closeGroupSelector()
  }
}

const handleClose = () => {
  closeGroupSelector()
  newlyCreatedKey.value = null
  showCreateModal.value = false
  keyPendingDelete.value = null
  emit('close')
}

onMounted(() => {
  document.addEventListener('click', handleClickOutside)
  document.addEventListener('keydown', handleKeyDown, true)
})

onUnmounted(() => {
  if (copiedTimer) clearTimeout(copiedTimer)
  document.removeEventListener('click', handleClickOutside)
  document.removeEventListener('keydown', handleKeyDown, true)
})
</script>
