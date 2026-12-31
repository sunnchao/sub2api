<template>
  <BaseDialog :show="show" :title="dialogTitle" width="extra-wide" @close="emit('close')">
    <div v-if="campaignId" class="space-y-5 text-sm text-gray-800 dark:text-gray-100">
      <!-- Emergency Toggle -->
      <section class="space-y-3 rounded-xl border border-amber-200 bg-amber-50/70 p-4 dark:border-amber-800/60 dark:bg-amber-900/20">
        <div class="flex flex-wrap items-center justify-between gap-2">
          <strong class="text-amber-900 dark:text-amber-200">{{ t('benefit.timedOpen.drawer.emergencyTitle') }}</strong>
          <button type="button" class="btn btn-secondary text-xs" :disabled="loading" @click="load">
            {{ t('benefit.refresh') }}
          </button>
        </div>
        <div class="grid gap-3 sm:grid-cols-4">
          <div class="space-y-1.5 sm:col-span-2">
            <label class="block space-y-1">
              <span class="block text-xs text-gray-600 dark:text-gray-300">{{
                t('benefit.timedOpen.drawer.durationMinutes')
              }}</span>
              <input
                v-model.number="emergencyMinutes"
                type="number"
                min="5"
                max="720"
                class="input"
                data-test="emergency-duration-input"
              />
            </label>
            <div class="flex flex-wrap gap-1.5">
              <button
                v-for="preset in emergencyPresets"
                :key="preset.value"
                type="button"
                :data-test="`emergency-preset-${preset.value}`"
                class="rounded border px-2 py-0.5 text-[11px] transition-colors"
                :class="
                  emergencyMinutes === preset.value
                    ? 'border-amber-500 bg-amber-100 font-medium text-amber-900 dark:border-amber-400 dark:bg-amber-900/50 dark:text-amber-200'
                    : 'border-amber-200 bg-white/80 text-amber-800 hover:bg-amber-100/60 dark:border-amber-800/60 dark:bg-dark-800 dark:text-amber-300'
                "
                @click="emergencyMinutes = preset.value"
              >
                {{ preset.label }}
              </button>
            </div>
          </div>
          <label class="space-y-1 sm:col-span-2">
            <span class="block text-xs text-gray-600 dark:text-gray-300">{{ t('benefit.reason') }}</span>
            <input
              v-model.trim="emergencyReason"
              class="input"
              :placeholder="t('benefit.timedOpen.drawer.emergencyReasonPlaceholder')"
            />
          </label>
        </div>
        <div class="flex flex-wrap gap-2">
          <button
            type="button"
            class="btn btn-primary"
            :disabled="busy || !emergencyReason"
            data-test="emergency-open-btn"
            @click="triggerEmergency('open_now')"
          >
            {{ t('benefit.timedOpen.drawer.openNow') }} ({{ emergencyMinutes }}m)
          </button>
          <button
            type="button"
            class="btn btn-danger"
            :disabled="busy || !emergencyReason"
            data-test="emergency-close-btn"
            @click="triggerEmergency('close_now')"
          >
            {{ t('benefit.timedOpen.drawer.closeNow') }}
          </button>
        </div>
      </section>

      <!-- 14-day schedule table -->
      <div class="overflow-x-auto rounded-xl border border-gray-200 dark:border-dark-600">
        <table class="w-full whitespace-nowrap text-left text-xs tabular-nums">
          <thead class="bg-gray-50 text-gray-500 dark:bg-dark-800 dark:text-gray-300">
            <tr>
              <th class="p-3">{{ t('benefit.timedOpen.drawer.date') }}</th>
              <th class="p-3">{{ t('benefit.timedOpen.drawer.source') }}</th>
              <th class="p-3">{{ t('benefit.timedOpen.drawer.flags') }}</th>
              <th class="p-3">{{ t('benefit.timedOpen.drawer.windows') }}</th>
              <th class="p-3">{{ t('benefit.timedOpen.drawer.seed') }}</th>
              <th class="p-3">{{ t('benefit.action') }}</th>
            </tr>
          </thead>
          <tbody class="divide-y divide-gray-100 dark:divide-dark-700">
            <tr v-for="s in schedules" :key="s.id">
              <td class="p-3 font-medium">{{ s.schedule_date }}</td>
              <td class="p-3">{{ sourceLabel(s.source) }}</td>
              <td class="space-x-1 p-3">
                <span
                  v-if="s.locked"
                  class="rounded bg-amber-100 px-1.5 py-0.5 text-[11px] font-medium text-amber-800 dark:bg-amber-900/40 dark:text-amber-300"
                >
                  {{ t('benefit.timedOpen.drawer.locked') }}
                </span>
                <span
                  v-if="s.is_closed"
                  class="rounded bg-red-100 px-1.5 py-0.5 text-[11px] font-medium text-red-700 dark:bg-red-900/40 dark:text-red-300"
                >
                  {{ t('benefit.timedOpen.drawer.closed') }}
                </span>
                <span v-if="!s.locked && !s.is_closed" class="text-gray-400">—</span>
              </td>
              <td class="p-3">
                <span v-if="s.is_closed || !s.windows.length" class="text-gray-400">
                  {{ t('benefit.timedOpen.drawer.closed') }}
                </span>
                <div v-else class="flex flex-wrap gap-1.5">
                  <span
                    v-for="w in s.windows"
                    :key="w.id"
                    class="rounded px-1.5 py-0.5"
                    :class="
                      w.status === 'cancelled'
                        ? 'bg-gray-100 text-gray-400 line-through dark:bg-dark-700'
                        : 'bg-emerald-50 text-emerald-700 dark:bg-emerald-900/30 dark:text-emerald-300'
                    "
                  >
                    {{ formatClock(w.starts_at, s.timezone) }}–{{ formatClock(w.ends_at, s.timezone) }}
                  </span>
                </div>
              </td>
              <td class="p-3 font-mono text-gray-500">{{ s.seed ?? '—' }}</td>
              <td class="space-x-2 p-3">
                <button
                  type="button"
                  class="font-medium text-primary-600 dark:text-primary-400"
                  @click="openOverride(s)"
                >
                  {{ t('benefit.timedOpen.drawer.override') }}
                </button>
                <button
                  v-if="scheduleMode === 'auto_random'"
                  type="button"
                  class="font-medium text-amber-600 dark:text-amber-400"
                  @click="openRegenerate(s)"
                >
                  {{ t('benefit.timedOpen.drawer.regenerate') }}
                </button>
              </td>
            </tr>
          </tbody>
        </table>
        <div v-if="!schedules.length" class="p-6 text-center text-gray-500">
          {{ loading ? '…' : t('benefit.timedOpen.drawer.empty') }}
        </div>
      </div>

      <!-- Inline override panel -->
      <form
        v-if="overrideDate"
        class="space-y-3 rounded-xl border border-gray-200 bg-gray-50 p-4 dark:border-dark-600 dark:bg-dark-800/60"
        @submit.prevent="submitOverride"
      >
        <div class="flex items-center justify-between">
          <strong>{{ t('benefit.timedOpen.drawer.overrideTitle', { date: overrideDate }) }}</strong>
          <button type="button" class="text-xs text-gray-500" @click="overrideDate = ''">
            {{ t('benefit.cancel') }}
          </button>
        </div>
        <label class="flex items-center gap-2 text-xs">
          <input v-model="overrideClosed" type="checkbox" class="rounded" />
          {{ t('benefit.timedOpen.drawer.closeDay') }}
        </label>
        <div v-if="!overrideClosed" class="space-y-2">
          <div v-for="(seg, idx) in overrideWindows" :key="idx" class="flex flex-wrap items-center gap-2">
            <input v-model="seg.start" type="time" class="input w-32" required />
            <span>–</span>
            <input v-model="seg.end" type="time" class="input w-32" required />
            <button
              v-if="overrideWindows.length > 1"
              type="button"
              class="btn btn-secondary"
              @click="overrideWindows.splice(idx, 1)"
            >
              {{ t('benefit.remove') }}
            </button>
          </div>
          <button
            type="button"
            class="text-xs font-medium text-primary-600"
            @click="overrideWindows.push({ start: '14:00', end: '16:00' })"
          >
            + {{ t('benefit.timedOpen.editor.addWindow') }}
          </button>
        </div>
        <label class="block space-y-1">
          <span class="block text-xs">{{ t('benefit.reason') }}</span>
          <input v-model.trim="overrideReason" class="input" required />
        </label>
        <button type="submit" class="btn btn-primary" :disabled="busy">
          {{ t('benefit.timedOpen.drawer.saveOverride') }}
        </button>
      </form>

      <!-- Inline regenerate panel -->
      <form
        v-if="regenDate"
        class="space-y-3 rounded-xl border border-amber-200 bg-amber-50/40 p-4 dark:border-amber-800/50 dark:bg-amber-900/15"
        @submit.prevent="submitRegenerate"
      >
        <div class="flex items-center justify-between">
          <strong>{{ t('benefit.timedOpen.drawer.confirmRegenerate', { date: regenDate }) }}</strong>
          <button type="button" class="text-xs text-gray-500" @click="regenDate = ''">
            {{ t('benefit.cancel') }}
          </button>
        </div>
        <label class="flex items-center gap-2 text-xs">
          <input v-model="regenForce" type="checkbox" class="rounded" />
          {{ t('benefit.timedOpen.drawer.forceRegenerate') }}
        </label>
        <label class="block space-y-1">
          <span class="block text-xs">{{ t('benefit.reason') }}</span>
          <input v-model.trim="regenReason" class="input" required />
        </label>
        <button type="submit" class="btn btn-primary" :disabled="busy">
          {{ t('benefit.confirm') }}
        </button>
      </form>
    </div>
  </BaseDialog>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import BaseDialog from '@/components/common/BaseDialog.vue'
import { useAppStore } from '@/stores/app'
import {
  emergencyToggleTimedOpen,
  listTimedOpenSchedules,
  overrideTimedOpenSchedule,
  regenerateTimedOpenSchedule,
  type TimedOpenScheduleDTO,
  type TimedOpenTimeRange
} from '@/api/benefits'

const props = defineProps<{
  show: boolean
  campaignId: number
  campaignName: string
  scheduleMode?: string
}>()

const emit = defineEmits<{
  (e: 'close'): void
  (e: 'updated'): void
}>()

const { t } = useI18n()
const app = useAppStore()

const dialogTitle = computed(() =>
  props.campaignName
    ? `${props.campaignName} · ${t('benefit.timedOpen.drawer.title')}`
    : t('benefit.timedOpen.drawer.title')
)

const schedules = ref<TimedOpenScheduleDTO[]>([])
const loading = ref(false)
const busy = ref(false)
const emergencyMinutes = ref(60)
const emergencyPresets = computed(() => [
  { value: 60, label: t('benefit.timedOpen.editor.durationOption60') },
  { value: 120, label: t('benefit.timedOpen.editor.durationOption120') }
])
const emergencyReason = ref('')

const overrideDate = ref('')
const overrideClosed = ref(false)
const overrideWindows = ref<TimedOpenTimeRange[]>([{ start: '10:00', end: '12:00' }])
const overrideReason = ref('')

const regenDate = ref('')
const regenForce = ref(false)
const regenReason = ref('')

function formatClock(isoStr: string, tz: string): string {
  return new Date(isoStr).toLocaleTimeString('en-GB', {
    timeZone: tz || 'Asia/Shanghai',
    hour: '2-digit',
    minute: '2-digit',
    hour12: false
  })
}

function sourceLabel(src: string): string {
  const map: Record<string, string> = {
    manual: t('benefit.timedOpen.drawer.sourceManual'),
    weekday_rule: t('benefit.timedOpen.drawer.sourceWeekday'),
    auto_random: t('benefit.timedOpen.drawer.sourceRandom'),
    override: t('benefit.timedOpen.drawer.sourceOverride')
  }
  return map[src] || src
}

async function load() {
  if (!props.campaignId) return
  loading.value = true
  try {
    const today = new Date()
    const end = new Date(today.getTime() + 13 * 86400000)
    const fmt = (d: Date) =>
      new Date(d.getTime() + 8 * 3600000).toISOString().slice(0, 10)
    schedules.value = await listTimedOpenSchedules(props.campaignId, fmt(today), fmt(end))
  } catch (err) {
    app.showError((err as Error)?.message || t('benefit.error'))
  } finally {
    loading.value = false
  }
}

watch(
  () => [props.show, props.campaignId],
  ([visible]) => {
    if (visible && props.campaignId) {
      overrideDate.value = ''
      regenDate.value = ''
      void load()
    }
  },
  { immediate: true }
)

function openOverride(s: TimedOpenScheduleDTO) {
  regenDate.value = ''
  overrideDate.value = s.schedule_date
  overrideClosed.value = s.is_closed
  overrideWindows.value = s.windows.length
    ? s.windows
        .filter((w) => w.status === 'scheduled')
        .map((w) => ({
          start: formatClock(w.starts_at, s.timezone),
          end: formatClock(w.ends_at, s.timezone)
        }))
    : [{ start: '10:00', end: '12:00' }]
  if (!overrideWindows.value.length) overrideWindows.value = [{ start: '10:00', end: '12:00' }]
  overrideReason.value = ''
}

function openRegenerate(s: TimedOpenScheduleDTO) {
  overrideDate.value = ''
  regenDate.value = s.schedule_date
  regenForce.value = s.locked
  regenReason.value = ''
}

async function submitOverride() {
  busy.value = true
  try {
    await overrideTimedOpenSchedule(props.campaignId, {
      schedule_date: overrideDate.value,
      is_closed: overrideClosed.value,
      windows: overrideClosed.value ? [] : overrideWindows.value,
      reason: overrideReason.value
    })
    overrideDate.value = ''
    app.showSuccess(t('benefit.timedOpen.drawer.actionSuccess'))
    await load()
    emit('updated')
  } catch (err) {
    app.showError((err as Error)?.message || t('benefit.error'))
  } finally {
    busy.value = false
  }
}

async function submitRegenerate() {
  busy.value = true
  try {
    await regenerateTimedOpenSchedule(props.campaignId, {
      schedule_date: regenDate.value,
      force: regenForce.value,
      reason: regenReason.value
    })
    regenDate.value = ''
    app.showSuccess(t('benefit.timedOpen.drawer.actionSuccess'))
    await load()
    emit('updated')
  } catch (err) {
    app.showError((err as Error)?.message || t('benefit.error'))
  } finally {
    busy.value = false
  }
}

async function triggerEmergency(mode: 'open_now' | 'close_now') {
  busy.value = true
  try {
    await emergencyToggleTimedOpen(props.campaignId, {
      mode,
      duration_minutes: mode === 'open_now' ? emergencyMinutes.value : undefined,
      reason: emergencyReason.value
    })
    emergencyReason.value = ''
    app.showSuccess(t('benefit.timedOpen.drawer.actionSuccess'))
    await load()
    emit('updated')
  } catch (err) {
    app.showError((err as Error)?.message || t('benefit.error'))
  } finally {
    busy.value = false
  }
}
</script>
