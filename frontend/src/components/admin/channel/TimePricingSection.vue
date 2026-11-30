<template>
  <section class="mt-3 border-t border-gray-200 pt-3 dark:border-dark-600">
    <h3 class="text-xs font-medium text-gray-500 dark:text-gray-400">
      {{ t('admin.channels.form.timePricing') }}
    </h3>
    <div class="mt-2 sm:max-w-sm">
      <label class="block text-xs text-gray-400">
        {{ t('admin.channels.form.timezone') }}
      </label>
      <Select
        :model-value="modelValue.timezone"
        :options="timezoneOptions"
        :aria-label="t('admin.channels.form.timezone')"
        data-testid="time-pricing-timezone"
        searchable
        creatable
        class="mt-1 w-full"
        @update:model-value="updateTimezone"
      />
      <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
        {{ t('admin.channels.form.timePricingTimezoneHint') }}
      </p>
    </div>

    <div class="mt-4 border-t border-gray-200 pt-3 dark:border-dark-600">
      <div class="flex flex-wrap items-start justify-between gap-2">
        <div>
          <h4 class="text-xs font-medium text-gray-700 dark:text-gray-300">
            {{ t('admin.channels.form.datePricing') }}
          </h4>
          <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
            {{ t('admin.channels.form.datePricingHint') }}
          </p>
        </div>
        <div class="flex flex-wrap gap-x-3 gap-y-1">
          <button
            type="button"
            class="text-xs text-primary-600 hover:text-primary-700 disabled:cursor-not-allowed disabled:text-gray-400"
            :disabled="Boolean(splitDisabledHint)"
            :title="splitDisabledHint || undefined"
            data-testid="split-date-periods"
            @click="splitDatePeriods"
          >
            + {{ t('admin.channels.form.splitDatePeriods') }}
          </button>
          <button
            type="button"
            class="text-xs text-primary-600 hover:text-primary-700"
            data-testid="add-date-period"
            @click="addDatePeriod"
          >
            + {{ t('admin.channels.form.addDatePeriod') }}
          </button>
        </div>
      </div>
      <div v-if="dateRows.length" class="mt-3 space-y-3">
        <div
          v-for="({ period, expired }, index) in dateRows"
          :key="index"
          class="grid grid-cols-1 gap-2 border-t border-gray-200 pt-3 sm:grid-cols-[minmax(0,1fr)_minmax(0,1fr)_5rem_2rem] sm:items-end dark:border-dark-600"
          :class="{ 'opacity-75': expired }"
        >
          <span
            v-if="expired"
            class="w-fit rounded bg-gray-100 px-1.5 py-0.5 text-[10px] text-gray-600 sm:col-span-full dark:bg-dark-700 dark:text-gray-300"
            data-testid="expired-date-period"
          >
            {{ t('admin.channels.form.datePeriodExpired') }}
          </span>
          <div v-for="bound in datePeriodBounds" :key="bound.field" class="min-w-0">
            <label :for="`${inputIdPrefix}-${bound.field}-${index}`" class="block text-xs text-gray-400">
              {{ t(bound.label) }}
            </label>
            <div class="mt-1 flex items-center gap-1">
              <input
                :id="`${inputIdPrefix}-${bound.field}-${index}`"
                :value="toDatetimeLocalValue(period[bound.field])"
                type="datetime-local"
                step="1"
                class="input min-w-0 flex-1 px-2 text-sm"
                @input="updateDatePeriod(index, bound.field, fromDatetimeLocalValue(($event.target as HTMLInputElement).value))"
              />
              <button
                type="button"
                class="h-7 w-5 shrink-0 rounded text-gray-500 hover:text-primary-600 disabled:opacity-40 dark:text-gray-400"
                :disabled="!period[bound.field]"
                :title="t(bound.clearLabel)"
                :aria-label="t(bound.clearLabel)"
                @click="updateDatePeriod(index, bound.field, '')"
              >
                ×
              </button>
            </div>
          </div>
          <div class="min-w-0">
            <label :for="`${inputIdPrefix}-date-multiplier-${index}`" class="block text-xs text-gray-400">
              {{ t('admin.channels.form.multiplier') }}
            </label>
            <input
              :id="`${inputIdPrefix}-date-multiplier-${index}`"
              :value="period.multiplier"
              type="text"
              inputmode="decimal"
              class="input mt-1 w-full px-2 text-sm"
              @input="updateDatePeriod(index, 'multiplier', ($event.target as HTMLInputElement).value)"
              @blur="formatDateMultiplier(index, ($event.target as HTMLInputElement).value)"
            />
          </div>
          <button
            type="button"
            class="flex h-8 w-8 items-center justify-center rounded text-gray-400 hover:text-red-500"
            :title="t('admin.channels.form.removeDatePeriod')"
            :aria-label="t('admin.channels.form.removeDatePeriod')"
            :data-testid="`remove-date-period-${index}`"
            @click="removeDatePeriod(index)"
          >
            <Icon name="trash" size="sm" />
          </button>
        </div>
      </div>
    </div>

    <h4 class="mt-4 border-t border-gray-200 pt-3 text-xs font-medium text-gray-700 dark:border-dark-600 dark:text-gray-300">
      {{ t('admin.channels.form.dailyTimePricing') }}
    </h4>
    <div class="mt-2 flex flex-col gap-2 sm:flex-row sm:items-end sm:justify-between">
      <div class="min-w-0 flex-1 sm:max-w-sm">
        <label class="block text-xs text-gray-400">
          {{ t('admin.channels.form.timePricingDayScope') }}
        </label>
        <Select
          :model-value="modelValue.weekdays_only"
          :options="dayScopeOptions"
          :aria-label="t('admin.channels.form.timePricingDayScope')"
          data-testid="time-pricing-day-scope"
          class="mt-1 w-full"
          @update:model-value="updateDayScope"
        />
      </div>
      <button
        type="button"
        class="self-start text-xs text-primary-600 hover:text-primary-700 sm:self-end sm:pb-2"
        data-testid="add-time-period"
        @click="addPeriod"
      >
        + {{ t('admin.channels.form.addTimePeriod') }}
      </button>
    </div>

    <div v-if="modelValue.periods.length > 0" class="mt-3 space-y-3">
      <div
        v-for="(period, index) in modelValue.periods"
        :key="index"
        class="grid grid-cols-1 gap-2 border-t border-gray-200 pt-3 sm:grid-cols-[minmax(0,1fr)_minmax(0,1fr)_minmax(0,1fr)_2rem] sm:items-end dark:border-dark-600"
      >
        <div class="min-w-0">
          <label :for="`${inputIdPrefix}-start-${index}`" class="block text-xs text-gray-400">
            {{ t('admin.channels.form.startTime') }}
          </label>
          <input
            :id="`${inputIdPrefix}-start-${index}`"
            :value="period.start_time"
            type="text"
            inputmode="numeric"
            maxlength="8"
            placeholder="HH:mm:ss"
            pattern="[0-9]{2}:[0-9]{2}:[0-9]{2}"
            autocomplete="off"
            class="input mt-1 w-full text-sm"
            @input="updatePeriod(index, 'start_time', normalizeClockTime(($event.target as HTMLInputElement).value))"
          />
        </div>
        <div class="min-w-0">
          <label :for="`${inputIdPrefix}-end-${index}`" class="block text-xs text-gray-400">
            {{ t('admin.channels.form.endTime') }}
          </label>
          <input
            :id="`${inputIdPrefix}-end-${index}`"
            :value="period.end_time"
            type="text"
            inputmode="numeric"
            maxlength="8"
            placeholder="HH:mm:ss"
            pattern="[0-9]{2}:[0-9]{2}:[0-9]{2}"
            autocomplete="off"
            class="input mt-1 w-full text-sm"
            @input="updatePeriod(index, 'end_time', normalizeClockTime(($event.target as HTMLInputElement).value))"
          />
        </div>
        <div class="min-w-0">
          <label :for="`${inputIdPrefix}-multiplier-${index}`" class="block text-xs text-gray-400">
            {{ t('admin.channels.form.multiplier') }}
          </label>
          <input
            :id="`${inputIdPrefix}-multiplier-${index}`"
            :value="period.multiplier"
            type="number"
            min="0.01"
            step="0.01"
            class="input mt-1 w-full text-sm"
            @input="updatePeriod(index, 'multiplier', ($event.target as HTMLInputElement).value)"
            @blur="formatMultiplier(index, ($event.target as HTMLInputElement).value)"
          />
        </div>
        <button
          type="button"
          class="flex h-8 w-8 items-center justify-center rounded text-gray-400 hover:text-red-500"
          :title="t('admin.channels.form.removeTimePeriod')"
          :aria-label="t('admin.channels.form.removeTimePeriod')"
          :data-testid="`remove-time-period-${index}`"
          @click="removePeriod(index)"
        >
          <Icon name="trash" size="sm" />
        </button>
      </div>
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed, getCurrentInstance } from 'vue'
import { useI18n } from 'vue-i18n'
import Select from '@/components/common/Select.vue'
import Icon from '@/components/icons/Icon.vue'
import {
  COMMON_TIMEZONES,
  formatTimePricingMultiplier,
  formatTimezoneOffset,
  fromDatetimeLocalValue,
  isDatePeriodExpired,
  isValidTimePricingMultiplier,
  nextMonthDatePricingCutoff,
  toDatetimeLocalValue,
  type TimePricingDatePeriodFormEntry,
  type TimePricingFormEntry,
  type TimePricingPeriodFormEntry,
} from './types'

const { t } = useI18n()

const props = defineProps<{ modelValue: TimePricingFormEntry }>()
const emit = defineEmits<{ 'update:modelValue': [value: TimePricingFormEntry] }>()
const inputIdPrefix = `time-pricing-${getCurrentInstance()?.uid}`

const datePeriodBounds = [
  { field: 'start_at', label: 'admin.channels.form.datePeriodStart', clearLabel: 'admin.channels.form.clearDatePeriodStart' },
  { field: 'end_at', label: 'admin.channels.form.datePeriodEnd', clearLabel: 'admin.channels.form.clearDatePeriodEnd' },
] as const

const dateRows = computed(() => {
  const now = new Date()
  return props.modelValue.date_periods.map(period => ({
    period,
    expired: isDatePeriodExpired(period, props.modelValue.timezone, now),
  }))
})

const splitDisabledHint = computed(() => {
  if (props.modelValue.date_periods.length) return t('admin.channels.form.splitDatePeriodsDisabled')
  return nextMonthDatePricingCutoff(props.modelValue.timezone) ? '' : t('admin.channels.timePricingValidation.timezone')
})

const timezoneOptions = COMMON_TIMEZONES.map(value => {
  const offset = formatTimezoneOffset(value)
  return { value, label: offset ? `${value} (${offset})` : value }
})

const dayScopeOptions = computed(() => [
  { value: false, label: t('admin.channels.form.timePricingEveryDay') },
  { value: true, label: t('admin.channels.form.timePricingWeekdaysOnly') },
])

function updateTimezone(value: string | number | boolean | null) {
  emit('update:modelValue', { ...props.modelValue, timezone: String(value ?? '') })
}

function updateDayScope(value: string | number | boolean | null) {
  emit('update:modelValue', { ...props.modelValue, weekdays_only: value === true })
}

function normalizeClockTime(value: string): string {
  const normalized = value.replace(/：/g, ':')
  return normalized === '24:00:00' ? '00:00:00' : normalized
}

function addPeriod() {
  emit('update:modelValue', {
    ...props.modelValue,
    periods: [
      ...props.modelValue.periods,
      { start_time: '', end_time: '', multiplier: '1.00' },
    ],
  })
}

function updatePeriod(index: number, field: keyof TimePricingPeriodFormEntry, value: string) {
  const periods = props.modelValue.periods.map((period, current) =>
    current === index ? { ...period, [field]: value } : period)
  emit('update:modelValue', { ...props.modelValue, periods })
}

function formatMultiplier(index: number, value: string) {
  if (!isValidTimePricingMultiplier(value)) return
  updatePeriod(index, 'multiplier', formatTimePricingMultiplier(value))
}

function removePeriod(index: number) {
  emit('update:modelValue', {
    ...props.modelValue,
    periods: props.modelValue.periods.filter((_period, current) => current !== index),
  })
}

function setDatePeriods(datePeriods: TimePricingDatePeriodFormEntry[]) {
  emit('update:modelValue', { ...props.modelValue, date_periods: datePeriods })
}

function addDatePeriod() {
  setDatePeriods([...props.modelValue.date_periods, { start_at: '', end_at: '', multiplier: '1.00' }])
}

function splitDatePeriods() {
  if (props.modelValue.date_periods.length) return
  const cutoff = nextMonthDatePricingCutoff(props.modelValue.timezone)
  if (!cutoff) return
  setDatePeriods([
    { start_at: '', end_at: cutoff, multiplier: '1.00' },
    { start_at: cutoff, end_at: '', multiplier: '1.00' },
  ])
}

function updateDatePeriod(index: number, field: keyof TimePricingDatePeriodFormEntry, value: string) {
  setDatePeriods(props.modelValue.date_periods.map((period, current) =>
    current === index ? { ...period, [field]: value } : period))
}

function formatDateMultiplier(index: number, value: string) {
  if (!isValidTimePricingMultiplier(value)) return
  updateDatePeriod(index, 'multiplier', formatTimePricingMultiplier(value))
}

function removeDatePeriod(index: number) {
  setDatePeriods(props.modelValue.date_periods.filter((_period, current) => current !== index))
}
</script>
