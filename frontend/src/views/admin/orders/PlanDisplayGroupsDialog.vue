<template>
  <BaseDialog
    :show="show"
    :title="t('payment.admin.manageDisplayGroups')"
    width="normal"
    @close="emit('close')"
  >
    <div class="space-y-4">
      <p class="text-xs text-gray-500 dark:text-gray-400">
        {{ t('payment.admin.manageDisplayGroupsDesc') }}
      </p>

      <!-- Create bar -->
      <div class="flex items-center gap-2">
        <input
          v-model="newGroupName"
          type="text"
          maxlength="64"
          class="input flex-1"
          data-testid="new-display-group-input"
          :placeholder="t('payment.admin.newDisplayGroupPlaceholder')"
          @keydown.enter.prevent="handleCreate"
        />
        <button
          type="button"
          class="btn btn-primary inline-flex shrink-0 items-center gap-1.5"
          data-testid="create-display-group-btn"
          :disabled="creating || !newGroupName.trim()"
          @click="handleCreate"
        >
          <Icon name="plus" size="sm" />
          <span>{{ t('payment.admin.addDisplayGroup') }}</span>
        </button>
      </div>

      <!-- List -->
      <div
        v-if="localGroups.length === 0"
        class="rounded-xl border border-dashed border-gray-200 py-8 text-center text-sm text-gray-500 dark:border-dark-600 dark:text-gray-400"
      >
        {{ t('payment.admin.displayGroupsEmpty') }}
      </div>
      <div v-else class="max-h-96 space-y-2 overflow-y-auto pr-1">
        <div
          v-for="(group, idx) in localGroups"
          :key="group.id"
          data-testid="display-group-manage-row"
          class="flex items-center justify-between gap-2 rounded-xl border border-gray-200 bg-gray-50/80 px-3 py-2.5 dark:border-dark-600 dark:bg-dark-800/80"
        >
          <template v-if="editingId === group.id">
            <div class="flex flex-1 flex-wrap items-center gap-2">
              <input
                v-model="editingName"
                type="text"
                maxlength="64"
                class="input min-w-[140px] flex-1 py-1.5 text-sm"
                data-testid="edit-display-group-name-input"
                @keydown.enter.prevent="handleSaveEdit(group.id)"
                @keydown.esc.prevent="cancelEdit"
              />
              <label class="flex items-center gap-1 text-xs text-gray-500 dark:text-gray-400">
                <span>{{ t('payment.admin.displayGroupSortOrder') }}</span>
                <input
                  v-model.number="editingSortOrder"
                  type="number"
                  class="input w-20 py-1.5 text-sm"
                  data-testid="edit-display-group-sort-input"
                  @keydown.enter.prevent="handleSaveEdit(group.id)"
                />
              </label>
            </div>
            <div class="flex shrink-0 items-center gap-1">
              <button
                type="button"
                class="rounded-lg p-1.5 text-emerald-600 transition-colors hover:bg-emerald-50 dark:text-emerald-400 dark:hover:bg-emerald-900/20"
                data-testid="save-display-group-btn"
                :disabled="busyId === group.id"
                :title="t('common.save')"
                @click="handleSaveEdit(group.id)"
              >
                <Icon name="check" size="sm" />
              </button>
              <button
                type="button"
                class="rounded-lg p-1.5 text-gray-500 transition-colors hover:bg-gray-200 dark:text-gray-400 dark:hover:bg-dark-700"
                :title="t('common.cancel')"
                @click="cancelEdit"
              >
                <Icon name="x" size="sm" />
              </button>
            </div>
          </template>
          <template v-else>
            <div class="flex min-w-0 flex-1 items-center gap-2">
              <div class="flex shrink-0 flex-col">
                <button
                  type="button"
                  class="rounded p-0.5 text-gray-400 transition-colors hover:bg-gray-200 hover:text-gray-700 disabled:cursor-not-allowed disabled:opacity-30 dark:hover:bg-dark-700 dark:hover:text-gray-200"
                  data-testid="move-display-group-up"
                  :disabled="idx === 0 || reordering"
                  :title="t('payment.admin.displayGroupMoveUp')"
                  @click="moveGroup(idx, -1)"
                >
                  <Icon name="chevronUp" size="xs" />
                </button>
                <button
                  type="button"
                  class="rounded p-0.5 text-gray-400 transition-colors hover:bg-gray-200 hover:text-gray-700 disabled:cursor-not-allowed disabled:opacity-30 dark:hover:bg-dark-700 dark:hover:text-gray-200"
                  data-testid="move-display-group-down"
                  :disabled="idx === localGroups.length - 1 || reordering"
                  :title="t('payment.admin.displayGroupMoveDown')"
                  @click="moveGroup(idx, 1)"
                >
                  <Icon name="chevronDown" size="xs" />
                </button>
              </div>
              <div class="min-w-0 flex-1">
                <div class="flex flex-wrap items-center gap-2">
                  <span class="truncate text-sm font-medium text-gray-900 dark:text-white">{{ group.name }}</span>
                  <span class="rounded bg-gray-200/80 px-1.5 py-0.5 text-[11px] font-medium text-gray-600 dark:bg-dark-600 dark:text-gray-300">
                    #{{ group.sort_order }}
                  </span>
                  <span class="rounded-full bg-primary-50 px-2 py-0.5 text-[11px] font-medium text-primary-700 dark:bg-primary-900/30 dark:text-primary-300">
                    {{ t('payment.admin.displayGroupPlanCount', { count: group.plan_count ?? 0 }) }}
                  </span>
                </div>
              </div>
            </div>
            <div class="flex shrink-0 items-center gap-1">
              <button
                type="button"
                class="rounded-lg p-1.5 text-gray-500 transition-colors hover:bg-blue-50 hover:text-blue-600 dark:text-gray-400 dark:hover:bg-blue-900/20 dark:hover:text-blue-400"
                data-testid="edit-display-group-btn"
                :title="t('common.edit')"
                @click="startEdit(group)"
              >
                <Icon name="edit" size="sm" />
              </button>
              <button
                type="button"
                class="rounded-lg p-1.5 text-gray-500 transition-colors hover:bg-red-50 hover:text-red-600 dark:text-gray-400 dark:hover:bg-red-900/20 dark:hover:text-red-400"
                data-testid="delete-display-group-btn"
                :title="t('common.delete')"
                @click="deletingGroup = group"
              >
                <Icon name="trash" size="sm" />
              </button>
            </div>
          </template>
        </div>
      </div>
    </div>

    <template #footer>
      <div class="flex justify-end">
        <button type="button" class="btn btn-secondary" @click="emit('close')">
          {{ t('common.close') }}
        </button>
      </div>
    </template>
  </BaseDialog>

  <ConfirmDialog
    :show="deletingGroup !== null"
    :title="t('payment.admin.deleteDisplayGroup')"
    :message="t('payment.admin.deleteDisplayGroupConfirm', { name: deletingGroup?.name || '' })"
    :confirm-text="t('common.delete')"
    danger
    @confirm="handleConfirmDelete"
    @cancel="deletingGroup = null"
  />
</template>

<script setup lang="ts">
import { ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useAppStore } from '@/stores/app'
import { adminPaymentAPI } from '@/api/admin/payment'
import { extractApiErrorMessage, extractI18nErrorMessage } from '@/utils/apiError'
import type { PlanDisplayGroup } from '@/types/payment'
import BaseDialog from '@/components/common/BaseDialog.vue'
import ConfirmDialog from '@/components/common/ConfirmDialog.vue'
import Icon from '@/components/icons/Icon.vue'

const props = defineProps<{
  show: boolean
  groups: PlanDisplayGroup[]
}>()

const emit = defineEmits<{
  close: []
  changed: []
}>()

const { t } = useI18n()
const appStore = useAppStore()

const localGroups = ref<PlanDisplayGroup[]>([])
const newGroupName = ref('')
const creating = ref(false)
const reordering = ref(false)
const busyId = ref<number | null>(null)
const editingId = ref<number | null>(null)
const editingName = ref('')
const editingSortOrder = ref(0)
const deletingGroup = ref<PlanDisplayGroup | null>(null)

function sortGroups(items: PlanDisplayGroup[]): PlanDisplayGroup[] {
  return [...items].sort((a, b) => {
    if (a.sort_order !== b.sort_order) return a.sort_order - b.sort_order
    return a.id - b.id
  })
}

watch(
  () => [props.show, props.groups] as const,
  ([visible, groups]) => {
    if (!visible) return
    localGroups.value = sortGroups(groups || [])
    if (editingId.value !== null && !localGroups.value.some(g => g.id === editingId.value)) {
      cancelEdit()
    }
  },
  { immediate: true, deep: true }
)

async function handleCreate() {
  const name = newGroupName.value.trim()
  if (!name) {
    appStore.showError(t('payment.admin.displayGroupNameRequired'))
    return
  }
  if (name.length > 64) {
    appStore.showError(t('payment.admin.displayGroupNameTooLong'))
    return
  }
  creating.value = true
  try {
    const res = await adminPaymentAPI.createPlanDisplayGroup({ name })
    if (res?.data) {
      const next = localGroups.value.filter(g => g.id !== res.data.id)
      next.push(res.data)
      localGroups.value = sortGroups(next)
    }
    newGroupName.value = ''
    appStore.showSuccess(t('payment.admin.displayGroupCreated'))
    emit('changed')
  } catch (err: unknown) {
    appStore.showError(extractI18nErrorMessage(err, t, 'payment.errors', extractApiErrorMessage(err, t('common.error'))))
  } finally {
    creating.value = false
  }
}

function startEdit(group: PlanDisplayGroup) {
  editingId.value = group.id
  editingName.value = group.name
  editingSortOrder.value = group.sort_order
}

function cancelEdit() {
  editingId.value = null
  editingName.value = ''
  editingSortOrder.value = 0
}

async function handleSaveEdit(id: number) {
  const name = editingName.value.trim()
  if (!name) {
    appStore.showError(t('payment.admin.displayGroupNameRequired'))
    return
  }
  if (name.length > 64) {
    appStore.showError(t('payment.admin.displayGroupNameTooLong'))
    return
  }
  busyId.value = id
  try {
    const sortOrder = Number.isFinite(editingSortOrder.value) ? editingSortOrder.value : 0
    const res = await adminPaymentAPI.updatePlanDisplayGroup(id, {
      name,
      sort_order: sortOrder
    })
    if (res?.data) {
      localGroups.value = sortGroups(
        localGroups.value.map(g => (g.id === id ? res.data : g))
      )
    }
    cancelEdit()
    appStore.showSuccess(t('payment.admin.displayGroupUpdated'))
    emit('changed')
  } catch (err: unknown) {
    appStore.showError(extractI18nErrorMessage(err, t, 'payment.errors', extractApiErrorMessage(err, t('common.error'))))
  } finally {
    busyId.value = null
  }
}

async function moveGroup(index: number, delta: number) {
  const target = index + delta
  if (target < 0 || target >= localGroups.value.length || reordering.value) return
  const next = [...localGroups.value]
  const [moved] = next.splice(index, 1)
  next.splice(target, 0, moved)
  const orderedIds = next.map(g => g.id)
  reordering.value = true
  try {
    const res = await adminPaymentAPI.reorderPlanDisplayGroups(orderedIds)
    if (Array.isArray(res?.data)) {
      localGroups.value = sortGroups(res.data)
    } else {
      localGroups.value = next.map((g, idx) => ({ ...g, sort_order: idx }))
    }
    appStore.showSuccess(t('payment.admin.displayGroupReordered'))
    emit('changed')
  } catch (err: unknown) {
    appStore.showError(extractI18nErrorMessage(err, t, 'payment.errors', extractApiErrorMessage(err, t('common.error'))))
  } finally {
    reordering.value = false
  }
}

async function handleConfirmDelete() {
  if (!deletingGroup.value) return
  const id = deletingGroup.value.id
  try {
    await adminPaymentAPI.deletePlanDisplayGroup(id)
    localGroups.value = localGroups.value.filter(g => g.id !== id)
    if (editingId.value === id) cancelEdit()
    deletingGroup.value = null
    appStore.showSuccess(t('payment.admin.displayGroupDeleted'))
    emit('changed')
  } catch (err: unknown) {
    appStore.showError(extractI18nErrorMessage(err, t, 'payment.errors', extractApiErrorMessage(err, t('common.error'))))
  }
}
</script>
