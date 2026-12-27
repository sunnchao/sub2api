<template>
  <div v-if="items.length > 0" class="relative inline-flex max-w-full flex-wrap items-center gap-1" data-testid="subscription-groups-badges">
    <template v-for="item in displayItems" :key="`${item.id}-${item.name}`">
      <span
        v-if="item.missing"
        class="inline-flex max-w-full items-center gap-1 rounded-md border border-red-200 bg-red-50 px-2 py-0.5 text-xs font-medium text-red-700 dark:border-red-800/60 dark:bg-red-900/20 dark:text-red-300"
        data-testid="subscription-group-missing"
      >
        <span class="truncate">{{ t('payment.groupFallback', { id: item.id }) }}</span>
        <span class="rounded bg-red-200/70 px-1 text-[10px] font-semibold dark:bg-red-800/60">
          {{ t('payment.groupUnavailable') }}
        </span>
      </span>
      <span v-else class="inline-flex max-w-full flex-wrap items-center gap-1">
        <GroupBadge
          :name="item.name"
          :platform="item.platform || undefined"
          :subscription-type="item.subscription_type"
          :rate-multiplier="item.rate_multiplier"
          :peak-rate-enabled="item.peak_rate_enabled"
          :peak-start="item.peak_start"
          :peak-end="item.peak_end"
          :peak-rate-multiplier="item.peak_rate_multiplier"
          :show-rate="showRate"
          :always-show-rate="showRate"
          :truncate="!showAll"
          :class="['min-w-0 max-w-full', item.inactive ? 'opacity-65' : '']"
        />
        <span
          v-if="item.inactive"
          class="rounded bg-amber-100 px-1 py-0.5 text-[10px] font-medium text-amber-800 dark:bg-amber-900/30 dark:text-amber-300"
          data-testid="subscription-group-disabled"
        >
          {{ t('payment.groupDisabled') }}
        </span>
      </span>
    </template>

    <button
      v-if="hiddenCount > 0"
      ref="moreButtonRef"
      type="button"
      data-testid="subscription-groups-more-btn"
      class="inline-flex shrink-0 cursor-pointer items-center rounded-md bg-gray-100 px-1.5 py-0.5 text-xs font-medium text-gray-600 transition-colors hover:bg-gray-200 dark:bg-dark-600 dark:text-gray-300 dark:hover:bg-dark-500"
      @click.stop="togglePopover"
    >
      +{{ hiddenCount }}
    </button>

    <Teleport to="body">
      <Transition
        enter-active-class="transition duration-150 ease-out"
        enter-from-class="opacity-0 scale-95"
        enter-to-class="opacity-100 scale-100"
        leave-active-class="transition duration-100 ease-in"
        leave-from-class="opacity-100 scale-100"
        leave-to-class="opacity-0 scale-95"
      >
        <div
          v-if="showPopover"
          ref="popoverRef"
          data-testid="subscription-groups-popover"
          class="fixed z-50 w-72 max-w-[calc(100vw-2rem)] rounded-xl border border-gray-200 bg-white p-3 shadow-xl dark:border-dark-600 dark:bg-dark-800"
          :style="popoverStyle"
          @click.stop
        >
          <div class="mb-2 flex items-center justify-between">
            <span class="text-xs font-semibold text-gray-700 dark:text-gray-200">
              {{ t('payment.boundGroupsCount', { count: items.length }) }}
            </span>
            <button
              type="button"
              class="rounded p-0.5 text-gray-400 hover:bg-gray-100 hover:text-gray-600 dark:hover:bg-dark-700 dark:hover:text-gray-300"
              :aria-label="t('common.close')"
              @click="showPopover = false"
            >
              <svg class="h-3.5 w-3.5" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2">
                <path stroke-linecap="round" stroke-linejoin="round" d="M6 18L18 6M6 6l12 12" />
              </svg>
            </button>
          </div>
          <div class="max-h-64 space-y-1.5 overflow-y-auto pr-0.5">
            <div
              v-for="item in items"
              :key="`pop-${item.id}-${item.name}`"
              class="flex flex-col gap-1 rounded-lg bg-gray-50 px-2 py-1.5 dark:bg-dark-700/60"
            >
              <div class="flex flex-wrap items-center justify-between gap-1.5">
                <span
                  v-if="item.missing"
                  class="inline-flex items-center gap-1 text-xs font-medium text-red-600 dark:text-red-400"
                >
                  <span>{{ t('payment.groupFallback', { id: item.id }) }}</span>
                  <span class="rounded bg-red-100 px-1 text-[10px] font-semibold dark:bg-red-900/40">
                    {{ t('payment.groupUnavailable') }}
                  </span>
                </span>
                <GroupBadge
                  v-else
                  :name="item.name"
                  :platform="item.platform || undefined"
                  :subscription-type="item.subscription_type"
                  :rate-multiplier="item.rate_multiplier"
                  :peak-rate-enabled="item.peak_rate_enabled"
                  :peak-start="item.peak_start"
                  :peak-end="item.peak_end"
                  :peak-rate-multiplier="item.peak_rate_multiplier"
                  :show-rate="showDetailsInPopover"
                  :always-show-rate="showDetailsInPopover"
                  :truncate="false"
                  class="min-w-0 max-w-full"
                />
                <span
                  v-if="!item.missing && item.inactive"
                  class="rounded bg-amber-100 px-1.5 py-0.5 text-[10px] font-medium text-amber-800 dark:bg-amber-900/30 dark:text-amber-300"
                >
                  {{ t('payment.groupDisabled') }}
                </span>
              </div>
              <div
                v-if="!item.missing && groupModelScopeLabels(item).length > 0"
                class="flex flex-wrap gap-1"
              >
                <span
                  v-for="scope in groupModelScopeLabels(item)"
                  :key="scope"
                  class="rounded bg-gray-200/80 px-1.5 py-0.5 text-[10px] font-medium text-gray-600 dark:bg-dark-600 dark:text-gray-300"
                >
                  {{ scope }}
                </span>
              </div>
            </div>
          </div>
        </div>
      </Transition>
    </Teleport>

    <div v-if="showPopover" class="fixed inset-0 z-40" @click="showPopover = false" />
  </div>
  <span v-else class="text-xs text-gray-400 dark:text-dark-500">{{ emptyText }}</span>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import GroupBadge from './GroupBadge.vue'
import {
  groupModelScopeLabels,
  type SubscriptionGroupDisplayItem
} from '@/utils/subscriptionGroups'

const props = withDefaults(defineProps<{
  items: SubscriptionGroupDisplayItem[]
  maxVisible?: number
  showAll?: boolean
  showRate?: boolean
  showDetailsInPopover?: boolean
  emptyText?: string
}>(), {
  maxVisible: 2,
  showAll: false,
  showRate: false,
  showDetailsInPopover: true,
  emptyText: '-'
})

const { t } = useI18n()

const showPopover = ref(false)
const moreButtonRef = ref<HTMLButtonElement | null>(null)
const popoverRef = ref<HTMLDivElement | null>(null)
const popoverStyle = ref<Record<string, string>>({})

const displayItems = computed(() => {
  if (props.showAll || props.items.length <= props.maxVisible) return props.items
  return props.items.slice(0, props.maxVisible)
})

const hiddenCount = computed(() => {
  if (props.showAll) return 0
  return Math.max(0, props.items.length - props.maxVisible)
})

function updatePopoverPosition() {
  const el = moreButtonRef.value
  if (!el || typeof window === 'undefined') return
  const rect = el.getBoundingClientRect()
  const top = Math.min(rect.bottom + 6, Math.max(8, window.innerHeight - 280))
  const left = Math.min(rect.left, Math.max(8, window.innerWidth - 304))
  popoverStyle.value = { top: `${top}px`, left: `${left}px` }
}

function togglePopover() {
  if (!showPopover.value) {
    updatePopoverPosition()
  }
  showPopover.value = !showPopover.value
}

function handleKeydown(e: KeyboardEvent) {
  if (e.key === 'Escape' && showPopover.value) {
    showPopover.value = false
  }
}

onMounted(() => {
  window.addEventListener('keydown', handleKeydown)
})

onBeforeUnmount(() => {
  window.removeEventListener('keydown', handleKeydown)
})
</script>
