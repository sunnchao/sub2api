<template>
  <BaseDialog
    :show="show"
    :title="t('payment.terms.title', { siteName: resolvedSiteName })"
    width="normal"
    :close-on-escape="!submitting"
    :close-on-click-outside="!submitting"
    :show-close-button="!submitting"
    @close="handleClose"
  >
    <div class="space-y-4" data-testid="recharge-terms-modal">
      <p class="text-sm leading-relaxed text-gray-600 dark:text-dark-300">
        {{ t('payment.terms.subtitle') }}
      </p>

      <!-- 3 Mandatory Checklist Items -->
      <div class="space-y-2.5">
        <button
          v-for="(itemKey, index) in TERM_ITEM_KEYS"
          :key="itemKey"
          type="button"
          role="checkbox"
          :aria-checked="isItemChecked(index)"
          :disabled="isConfirmed || submitting"
          :data-testid="`recharge-terms-item-${index + 1}`"
          :class="[
            'terms-no-focus-ring flex w-full items-start gap-3 rounded-lg border px-3.5 py-3 text-left transition-colors',
            isItemChecked(index)
              ? 'border-primary-300 bg-primary-50/50 text-gray-900 dark:border-primary-500/40 dark:bg-primary-500/10 dark:text-white'
              : 'border-gray-200 bg-white text-gray-700 hover:border-gray-300 hover:bg-gray-50 dark:border-dark-700 dark:bg-dark-800/60 dark:text-gray-200 dark:hover:border-dark-600 dark:hover:bg-dark-800',
            isConfirmed || submitting ? 'cursor-default' : 'cursor-pointer',
          ]"
          @click="toggleItem(index)"
        >
          <span
            :class="[
              'mt-0.5 flex h-4 w-4 shrink-0 items-center justify-center rounded border transition-colors',
              isItemChecked(index)
                ? 'border-primary-600 bg-primary-600 text-white dark:border-primary-500 dark:bg-primary-500'
                : 'border-gray-300 bg-white dark:border-dark-600 dark:bg-dark-950',
            ]"
          >
            <svg
              v-if="isItemChecked(index)"
              class="h-3 w-3"
              fill="none"
              viewBox="0 0 24 24"
              stroke="currentColor"
              stroke-width="3"
            >
              <path stroke-linecap="round" stroke-linejoin="round" d="M5 13l4 4L19 7" />
            </svg>
          </span>
          <span class="text-sm leading-6">
            {{ t(itemKey) }}
          </span>
        </button>
      </div>

      <!-- Confirm Action Button -->
      <button
        type="button"
        class="btn btn-primary terms-no-focus-ring w-full py-2.5"
        :disabled="!canConfirm"
        data-testid="recharge-terms-confirm-btn"
        @click="handleConfirm"
      >
        <span
          v-if="submitting"
          class="h-4 w-4 animate-spin rounded-full border-2 border-current border-t-transparent"
        />
        <span>{{ t('payment.terms.confirmButton') }}</span>
      </button>

      <!-- Disclaimer & Confirmed Timestamp -->
      <div class="space-y-1.5 text-xs leading-5 text-gray-500 dark:text-dark-400">
        <p>{{ t('payment.terms.disclaimer') }}</p>
        <p v-if="formattedConfirmedAt" data-testid="recharge-terms-confirmed-at">
          {{ t('payment.terms.confirmedAt', { time: formattedConfirmedAt }) }}
        </p>
      </div>
    </div>

    <template #footer>
      <button
        type="button"
        class="btn btn-secondary terms-no-focus-ring"
        :disabled="submitting"
        data-testid="recharge-terms-close-btn"
        @click="handleClose"
      >
        {{ t('payment.terms.close') }}
      </button>
    </template>
  </BaseDialog>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import BaseDialog from '@/components/common/BaseDialog.vue'

const TERM_ITEM_KEYS = [
  'payment.terms.item1',
  'payment.terms.item2',
  'payment.terms.item3',
] as const

const props = withDefaults(defineProps<{
  show: boolean
  siteName?: string
  confirmedAt?: string
  submitting?: boolean
}>(), {
  siteName: '',
  confirmedAt: '',
  submitting: false,
})

const emit = defineEmits<{
  close: []
  confirm: []
}>()

const { t } = useI18n()

const checkedItems = ref<boolean[]>([false, false, false])

const resolvedSiteName = computed(() => (props.siteName || '').trim() || 'sub2api')
const isConfirmed = computed(() => (props.confirmedAt || '').trim().length > 0)

function isItemChecked(index: number): boolean {
  if (isConfirmed.value) return true
  return checkedItems.value[index] === true
}

const allChecked = computed(() =>
  isConfirmed.value || checkedItems.value.every(Boolean),
)

const canConfirm = computed(() =>
  !isConfirmed.value && !props.submitting && allChecked.value,
)

function formatConfirmedAt(raw?: string): string {
  const trimmed = (raw || '').trim()
  if (!trimmed) return ''
  const parsed = new Date(trimmed)
  if (Number.isNaN(parsed.getTime())) return trimmed
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${parsed.getFullYear()}-${pad(parsed.getMonth() + 1)}-${pad(parsed.getDate())} ${pad(parsed.getHours())}:${pad(parsed.getMinutes())}:${pad(parsed.getSeconds())}`
}

const formattedConfirmedAt = computed(() => formatConfirmedAt(props.confirmedAt))

function toggleItem(index: number) {
  if (isConfirmed.value || props.submitting) return
  checkedItems.value[index] = !checkedItems.value[index]
}

function handleConfirm() {
  if (!canConfirm.value) return
  emit('confirm')
}

function handleClose() {
  if (props.submitting) return
  emit('close')
}

watch(
  () => props.show,
  (visible) => {
    if (!visible && !isConfirmed.value) {
      checkedItems.value = [false, false, false]
    }
  },
)
</script>

<style scoped>
.terms-no-focus-ring,
.terms-no-focus-ring:focus,
.terms-no-focus-ring:focus-visible,
.terms-no-focus-ring:active {
  outline: none !important;
  box-shadow: none !important;
  -webkit-tap-highlight-color: transparent;
}
</style>
