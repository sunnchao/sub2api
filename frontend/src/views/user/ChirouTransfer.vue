<template>
  <section class="card space-y-5 p-5 sm:p-6">
    <div class="flex items-center gap-3">
      <ChirouLogo :name="info.site_name" class="h-10 w-10" />
      <div class="min-w-0 flex-1">
        <h2 class="break-words font-semibold text-gray-900 dark:text-white">{{ info.site_name }}</h2>
        <p class="break-all text-sm text-gray-500">{{ info.site_url }}</p>
      </div>
      <button type="button" class="btn btn-ghost btn-sm" :disabled="busy" :aria-label="label('refresh')" @click="emit('refresh')">
        <Icon name="refresh" size="sm" />
      </button>
    </div>
    <dl v-if="info.account" class="grid gap-4 rounded-xl bg-gray-50 p-4 dark:bg-dark-800 sm:grid-cols-2">
      <div>
        <dt class="text-sm text-gray-500">{{ label('source') }}</dt>
        <dd class="break-all font-medium">{{ [info.balance?.preferred_username || info.account.username, `#${info.account.subject}`].filter(Boolean).join(' ') }}</dd>
      </div>
      <div v-if="info.balance">
        <dt class="text-sm text-gray-500">{{ label('available') }}</dt>
        <dd class="text-lg font-semibold tabular-nums">${{ info.balance.available_usd }}</dd>
        <dd class="text-xs text-gray-500">{{ info.balance.available_quota.toLocaleString() }} quota</dd>
      </div>
    </dl>
    <p v-if="message" :role="messageIsError ? 'alert' : 'status'" class="text-sm" :class="messageIsError ? 'text-red-600 dark:text-red-400' : 'text-emerald-600 dark:text-emerald-400'">{{ message }}</p>
    <p v-if="error" role="alert" class="text-sm text-red-600 dark:text-red-400">{{ error }}</p>
    <div v-if="info.pending_transaction || info.state === 'review'" class="space-y-3 rounded-xl bg-amber-50 p-4 text-sm text-amber-900 dark:bg-amber-900/20 dark:text-amber-200">
      <p v-if="info.state === 'review'">{{ label('pendingReview') }}</p>
      <p v-else>{{ label(info.state === 'authorize' ? 'pendingGrant' : 'pending') }}</p>
      <code v-if="info.pending_transaction" class="block break-all text-xs">{{ info.pending_transaction }}</code>
      <button v-if="info.state === 'ready' || info.state === 'unavailable'" class="btn btn-secondary" type="button" :disabled="busy" @click="transfer('reconcile')">{{ label('reconcile') }}</button>
    </div>
    <template v-if="info.state === 'unlinked' && info.link_enabled">
      <p class="text-sm text-gray-600 dark:text-dark-300">{{ label(info.migrate_from_enabled ? 'linkAndGrantHint' : 'linkHint') }}</p>
      <button class="btn btn-primary w-full" :disabled="busy" type="button" @click="authorize(info.migrate_from_enabled ? 'balance_migrate' : 'link')">{{ label('link') }}</button>
    </template>
    <template v-else-if="info.state === 'authorize'">
      <p v-if="!info.pending_transaction" class="text-sm text-gray-600 dark:text-dark-300">{{ label('grantHint') }}</p>
      <button class="btn btn-primary w-full" :disabled="busy" type="button" @click="authorize('balance_migrate')">{{ label('grant') }}</button>
    </template>
    <div v-else-if="info.state === 'ready' && info.balance && !info.pending_transaction" class="space-y-4">
      <div>
        <label class="input-label" for="transfer-amount">{{ label('amount') }}</label>
        <div class="flex gap-2">
          <input id="transfer-amount" v-model="amount" class="input min-w-0 flex-1" inputmode="numeric" type="text" autocomplete="off" placeholder="0" :disabled="busy" />
          <button class="btn btn-secondary" :disabled="busy" type="button" @click="amount = String(info.balance.max_migrate_quota)">{{ label('all') }}</button>
        </div>
        <p class="input-hint">{{ t('newApiMigration.transfer.rate', { unit: info.balance.quota_per_unit_decimal, rate: info.exchange_rate, min: info.balance.min_migrate_quota }) }}</p>
      </div>
      <p v-if="!info.balance.can_migrate || info.balance.available_quota < info.balance.min_migrate_quota" class="text-sm text-amber-600">{{ label('empty') }}</p>
      <button class="btn btn-primary w-full" type="button" :disabled="busy || !valid" @click="preview">{{ label('preview') }}</button>
    </div>
    <p v-else-if="info.state === 'unavailable'" class="text-sm text-amber-600">{{ label('unavailable') }}</p>
    <p v-else-if="!info.pending_transaction && info.state !== 'review'" class="text-sm text-amber-600">{{ label(info.state === 'unlinked' ? 'linkDisabled' : 'disabled') }}</p>
    <ConfirmDialog :show="!!quote" :title="label('confirm')" :message="confirmation" :confirm-text="label('confirm')" danger @confirm="transfer('confirm')" @cancel="quote = undefined" />
  </section>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { newApiMigrationAPI as api, type ChirouQuote, type NewApiMigrationUserInfo } from '@/api/newApiMigration'
import ChirouLogo from '@/components/auth/ChirouLogo.vue'
import ConfirmDialog from '@/components/common/ConfirmDialog.vue'
import Icon from '@/components/icons/Icon.vue'
import { useAppStore } from '@/stores/app'

const props = defineProps<{ info: NewApiMigrationUserInfo; message: string; messageIsError?: boolean }>()
const emit = defineEmits<{ refresh: [checkedKey?: string] }>()
const { t } = useI18n()
const label = (key: string) => t('newApiMigration.transfer.' + key, { name: props.info.site_name })
const app = useAppStore()
const busy = ref(false)
const amount = ref('')
const quote = ref<ChirouQuote>()
const error = ref('')
const valid = computed(() => {
  const balance = props.info.balance
  const value = Number(amount.value)
  return balance?.can_migrate && /^[1-9][0-9]*$/.test(amount.value) && Number.isSafeInteger(value) &&
    value >= balance.min_migrate_quota && value <= Math.min(balance.available_quota, balance.max_migrate_quota)
})
const confirmation = computed(() => quote.value ? t('newApiMigration.transfer.confirmHint', { ...quote.value }) : '')

function showError(err: unknown) {
  const reason = (err as { reason?: string }).reason || ''
  const messages: Record<string, string> = {
    NEWAPI_IDENTITY_CONFLICT: 'conflict', NEWAPI_REAUTHORIZE: 'grantHint',
    NEWAPI_AMOUNT_INVALID: 'invalid', NEW_API_QUOTA_EMPTY: 'empty',
    NEWAPI_CONNECTION_CHANGED: 'changed', NEWAPI_TRANSFER_PENDING: 'pending',
    NEW_API_MIGRATION_NEEDS_REVIEW: 'review'
  }
  error.value = label(messages[reason] || 'failed')
  app.showError(error.value)
}

async function authorize(intent: 'link' | 'balance_migrate') {
  if (busy.value) return
  busy.value = true
  error.value = ''
  try {
    const result = await api.authorize(intent)
    const url = new URL(result.authorize_url)
    if (url.origin !== new URL(props.info.site_url).origin || url.pathname !== '/sso/sub2api/authorize') throw new Error()
    window.location.assign(url.href)
  } catch (err) {
    showError(err)
    busy.value = false
  }
}
async function preview() {
  if (!valid.value || busy.value) return
  busy.value = true
  error.value = ''
  try {
    quote.value = await api.quote(Number(amount.value))
  } catch (err) {
    showError(err)
    emit('refresh')
  } finally {
    busy.value = false
  }
}
async function transfer(action: 'confirm' | 'reconcile') {
  const key = action === 'confirm' ? quote.value?.transaction_id : props.info.pending_transaction
  if (busy.value || !key) return
  busy.value = true
  quote.value = undefined
  try {
    const result = await api[action](key)
    app.showSuccess(t('newApiMigration.transfer.credited', { credit: result.record.sub2api_balance_delta }))
  } catch (err) {
    // A pending confirmation is followed by a lookup of the reserved order.
    if (action !== 'confirm' || (err as { reason?: string }).reason !== 'NEWAPI_TRANSFER_PENDING') showError(err)
  } finally {
    busy.value = false
    emit('refresh', action === 'reconcile' ? key : undefined)
  }
}
</script>
