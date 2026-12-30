<template>
  <section class="card" data-testid="chirou-connection">
    <header class="flex flex-wrap items-center gap-3 border-b border-gray-100 px-6 py-4 dark:border-dark-700">
      <ChirouLogo :preview="logo" :name="form?.display_name || 'Chirou API'" class="h-10 w-10" />
      <h2 class="min-w-0 flex-1 break-words text-lg font-semibold text-gray-900 dark:text-white">Chirou API OAuth</h2>
      <span class="text-sm" :class="status === label('connected') ? 'text-emerald-600' : 'text-gray-500'" role="status">{{ status }}</span>
    </header>
    <fieldset v-if="form" :disabled="busy" class="min-w-0 space-y-5 p-5 sm:p-6">
      <div class="grid gap-4 md:grid-cols-2">
        <div>
          <label class="input-label" for="chirou-issuer">{{ label('issuer') }}</label>
          <div class="flex gap-2">
            <input id="chirou-issuer" v-model.trim="form.issuer_url" type="url" class="input min-w-0 flex-1" placeholder="https://" autocomplete="off" />
            <button type="button" :disabled="!form.issuer_url" class="btn btn-secondary shrink-0" @click="refreshLogo">{{ label('refresh') }}</button>
          </div>
          <p v-if="logoError" class="input-hint">{{ label('logoError') }}</p>
        </div>
        <div>
          <label for="chirou-name" class="input-label">{{ label('name') }}</label>
          <input id="chirou-name" v-model="form.display_name" class="input" maxlength="64" placeholder="Chirou API" />
        </div>
      </div>
      <div>
        <label for="chirou-callback" class="input-label">{{ label('callback') }}</label>
        <div class="flex gap-2">
          <input id="chirou-callback" :value="form.callback" class="input min-w-0 flex-1 font-mono text-sm" readonly @focus="selectCallback" />
          <button type="button" class="btn btn-secondary shrink-0" @click="copyCallback">{{ label('copy') }}</button>
        </div>
        <p v-if="form.redirect_url && form.redirect_url !== form.callback" class="input-hint text-amber-600">{{ label('callbackChanged') }}</p>
      </div>
      <div class="flex gap-1 rounded-lg bg-gray-100 p-1 dark:bg-dark-800">
        <button v-for="method in methods" :key="method" type="button" class="flex-1 rounded-md px-2 py-2 text-sm font-medium" :class="mode === method ? 'bg-white text-primary-700 shadow-sm dark:bg-dark-700 dark:text-primary-300' : 'text-gray-500'" :aria-pressed="mode === method" @click="mode = method">{{ label(method) }}</button>
      </div>
      <div v-if="mode === 'pair'">
        <label for="chirou-code" class="input-label">{{ label('pairCode') }}</label>
        <input id="chirou-code" v-model.trim="pairCode" class="input" type="password" autocomplete="new-password" @keydown.enter.prevent />
        <p class="input-hint">{{ label('pairHint') }}</p>
      </div>
      <div v-else class="grid gap-4 md:grid-cols-2">
        <div>
          <label for="chirou-client" class="input-label">Client ID</label>
          <input id="chirou-client" v-model.trim="form.client_id" class="input" autocomplete="off" />
        </div>
        <div>
          <label for="chirou-secret" class="input-label">Client Secret</label>
          <input id="chirou-secret" v-model.trim="secret" class="input" type="password" autocomplete="new-password" @keydown.enter.prevent :placeholder="form.client_secret_configured ? label('retain') : ''" />
        </div>
      </div>
      <div class="grid gap-4 sm:grid-cols-3">
        <div v-for="flag in flags" :key="flag" class="flex items-center justify-between gap-2 text-sm">
          <span>{{ label(flag) }}</span>
          <Toggle v-model="form[flag]" :aria-label="label(flag)" />
        </div>
      </div>
      <div v-if="checks" class="grid gap-2 text-sm sm:grid-cols-2">
        <div v-for="(passed, key) in checks.checks" :key="key" :class="passed ? 'text-emerald-600' : 'text-red-600'">
          {{ passed ? '✓' : '×' }} {{ label(String(key)) }}
        </div>
      </div>
      <p v-if="error" role="alert" class="text-sm text-red-600">{{ error }}</p>
      <div class="flex flex-wrap items-center justify-end gap-2">
        <button v-if="form.client_secret_configured" type="button" class="btn btn-ghost mr-auto text-red-600" @click="resetDialog = true">{{ label('reset') }}</button>
        <button v-if="mode === 'manual'" type="button" class="btn btn-secondary" @click="test">{{ label('test') }}</button>
        <button type="button" :disabled="!form.issuer_url || (mode === 'pair' && !pairCode)" class="btn btn-primary" @click="save(false)">
          {{ mode === 'pair' ? label('pairSave') : form.source === 'environment' ? label('import') : label('save') }}
        </button>
      </div>
    </fieldset>
    <div v-else-if="error" class="p-5 text-sm text-red-600" role="alert">{{ error }} <button class="btn btn-secondary" type="button" @click="read">{{ label('retry') }}</button></div>
    <ConfirmDialog :show="resetDialog" :title="label('reset')" :message="label('resetHint')" danger @cancel="resetDialog = false" @confirm="save(true)" />
  </section>
</template>

<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { chirouConnection, type ChirouConnection, type ChirouDiagnostics } from '@/api/admin/newApiMigration'
import { useAppStore } from '@/stores'
import { isStepUpCancelled, isStepUpBlocked, stepUpBlockReason, type useStepUp } from '@/composables/useStepUp'
import Toggle from '@/components/common/Toggle.vue'
import ConfirmDialog from '@/components/common/ConfirmDialog.vue'
import ChirouLogo from './ChirouLogo.vue'

const { t } = useI18n()
const app = useAppStore()
const { stepUp } = defineProps<{ stepUp: Pick<ReturnType<typeof useStepUp>, 'run'> }>()
const label = (key: string) => t('newApiMigration.connection.' + key)
const methods = ['pair', 'manual'] as const
const flags = ['enabled', 'link_enabled', 'migration_enabled'] as const
const mode = ref<typeof methods[number]>('pair')
const form = ref<ChirouConnection>()
const secret = ref('')
const pairCode = ref('')
const logo = ref('')
const logoError = ref(false)
const busy = ref(false)
const error = ref('')
const checks = ref<ChirouDiagnostics>()
const resetDialog = ref(false)
const status = computed(() => {
  if (busy.value) return t('common.loading')
  if (form.value?.client_secret_configured && !flags.some(key => form.value?.[key])) return label('disabled')
  if (checks.value) return label(checks.value.ok ? 'connected' : 'failed')
  if (!form.value?.client_secret_configured) return label('unconfigured')
  return label(form.value.source === 'environment' ? 'environment' : 'configured')
})

watch([form, secret, pairCode], () => { checks.value = undefined }, { deep: true })
watch(mode, () => { secret.value = ''; pairCode.value = ''; error.value = '' })
watch(() => form.value?.issuer_url, () => { logo.value = ''; logoError.value = false })

function selectCallback(event: Event) {
  (event.target as HTMLInputElement).select()
}
async function copyCallback() {
  try {
    await navigator.clipboard.writeText(form.value!.callback)
    app.showSuccess(label('copied'))
  } catch {
    document.getElementById('chirou-callback')?.focus()
  }
}
async function refreshLogo() {
  const issuer = form.value?.issuer_url
  if (!issuer) return
  logoError.value = false
  try {
    const image = await chirouConnection.logo(issuer)
    if (form.value?.issuer_url === issuer) logo.value = image
  } catch {
    if (form.value?.issuer_url === issuer) {
      logo.value = ''
      logoError.value = true
    }
  }
}
async function read() {
  try {
    form.value = await chirouConnection.read()
    mode.value = form.value.client_secret_configured ? 'manual' : 'pair'
    if (form.value.source === 'default' || (!form.value.client_secret_configured && !form.value.enabled && !form.value.link_enabled && !form.value.migration_enabled)) {
      form.value.enabled = true
      form.value.link_enabled = true
      form.value.migration_enabled = true
    }
    void refreshLogo()
  } catch {
    error.value = label('failed')
  }
}
function payload() {
  const current = form.value!
  return { ...current, redirect_url: current.callback, client_secret: secret.value }
}
async function test() {
  busy.value = true
  error.value = ''
  checks.value = undefined
  try {
    checks.value = await chirouConnection.test(payload())
  } catch {
    error.value = label('failed')
  } finally {
    busy.value = false
  }
}
async function save(reset: boolean) {
  resetDialog.value = false
  error.value = ''
  busy.value = true
  const input = { ...payload(), pairing_code: pairCode.value, reset }
  try {
    form.value = await stepUp.run(() => chirouConnection.save(input))
    mode.value = form.value.client_secret_configured ? 'manual' : 'pair'
    secret.value = ''
    pairCode.value = ''
    app.showSuccess(label('saved'))
    void app.fetchPublicSettings(true)
    void refreshLogo()
    if (form.value.client_secret_configured) await test()
  } catch (err) {
    if (isStepUpBlocked(err)) {
      error.value = t(stepUpBlockReason(err) === 'STEP_UP_ADMIN_API_KEY_FORBIDDEN' ? 'stepUp.adminApiKeyForbidden' : 'stepUp.notEnabled')
    } else if (!isStepUpCancelled(err)) {
      const reason = (err as { reason?: string }).reason
      error.value = label(reason === 'NEWAPI_PAIRING_INVALID' ? 'pairError' : reason === 'NEWAPI_CONNECTION_CHANGED' ? 'changed' : 'failed')
    }
  } finally {
    busy.value = false
  }
}
onMounted(read)
</script>
