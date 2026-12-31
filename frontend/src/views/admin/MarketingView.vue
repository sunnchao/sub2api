<template>
  <AppLayout>
    <section class="space-y-5 text-sm text-gray-800 dark:text-gray-100">
      <nav class="flex flex-wrap gap-2" :aria-label="t('benefit.admin')">
        <button
          v-for="kind in sections"
          :key="kind"
          class="btn"
          :class="kind === tab ? 'btn-primary' : 'btn-secondary'"
          @click="switchTab(kind)"
        >
          {{ label(kind) }}
        </button>
      </nav>
      <div class="flex flex-wrap items-center gap-3">
        <template v-if="tab === 'campaigns'">
          <div class="flex flex-wrap gap-1.5">
            <button
              v-for="ft in campaignTypeFilters"
              :key="ft.value"
              type="button"
              class="btn text-xs"
              :class="campaignTypeFilter === ft.value ? 'btn-primary' : 'btn-secondary'"
              @click="setCampaignTypeFilter(ft.value)"
            >
              {{ ft.label }}
            </button>
          </div>
          <button class="btn btn-primary" @click="openEditor()">
            + {{ t('benefit.createRechargeBenefit') }}
          </button>
          <button
            class="btn btn-primary"
            data-test="create-timed-open-btn"
            @click="openTimedOpenEditor()"
          >
            + {{ t('benefit.createTimedOpen') }}
          </button>
        </template>
        <button v-else-if="isDefinition" class="btn btn-primary" @click="openEditor()">
          + {{ label('create') }}
        </button>
        <input
          v-if="canFilter"
          v-model.number="orderId"
          class="input max-w-xs"
          type="number"
          min="1"
          :placeholder="label('filter')"
          @keyup.enter="load(0)"
        />
        <button v-if="tab !== 'timed_open_stats'" class="btn btn-secondary" :disabled="busy" @click="load(0)">
          {{ label('refresh') }}
        </button>
      </div>
      <TimedOpenStatsTab v-if="tab === 'timed_open_stats'" :initial-campaign-id="statsCampaignId" />
      <TimedOpenCampaignEditor
        v-if="editingTimedOpen"
        :groups="groups"
        :initial-row="target"
        @saved="onTimedOpenSaved"
        @cancel="editingTimedOpen = false"
      />
      <form v-if="editing" class="card space-y-5 p-5" @submit.prevent="save">
        <template v-if="tab === 'templates'">
          <div class="grid gap-4 sm:grid-cols-3">
            <label>{{ label('name') }}<input v-model.trim="reward.name" class="input" required /></label>
            <label
              >{{ label('tokens')
              }}<input v-model.number="reward.tokens" class="input" type="number" min="1" required
            /></label>
            <label
              >{{ label('days')
              }}<input v-model.number="reward.days" class="input" type="number" min="1" required
            /></label>
          </div>
          <p class="text-sm text-amber-700 dark:text-amber-300">{{ label('contract') }}</p>
          <fieldset
            v-for="(route, index) in reward.routes"
            :key="index"
            class="grid gap-3 rounded-xl border border-gray-200 p-4 dark:border-dark-600 md:grid-cols-3"
          >
            <label
              >{{ label('group')
              }}<select v-model="route.group" class="input" required @change="models(route)">
                <option disabled :value="0">—</option>
                <option v-for="g in groups" :key="g.id" :value="g.id">{{ g.name }} · {{ g.platform }}</option>
              </select></label
            >
            <label
              >{{ label('platform')
              }}<select v-model="route.platform" class="input" required @change="models(route)">
                <option value="deepseek">DeepSeek</option>
                <option value="kimi">Kimi</option>
              </select></label
            >
            <label
              >{{ label('model')
              }}<input v-model.trim="route.model" class="input" required :list="'benefit-models-' + index" />
              <datalist :id="'benefit-models-' + index">
                <option v-for="model in candidates[route.group + route.platform]" :key="model">
                  {{ model }}
                </option>
              </datalist>
            </label>
            <label
              >{{ label('aliases')
              }}<input
                :value="route.aliases?.join(', ')"
                class="input"
                @change="
                  route.aliases = ($event.target as HTMLInputElement).value
                    .split(',')
                    .map((s) => s.trim())
                    .filter(Boolean)
                "
            /></label>
            <label
              >{{ label('input_limit')
              }}<input v-model.number="route.input_limit" class="input" type="number" min="1" required
            /></label>
            <label
              >{{ label('output_limit')
              }}<input v-model.number="route.output_limit" class="input" type="number" min="1" required
            /></label>
            <button
              v-if="reward.routes.length > 1"
              type="button"
              class="btn btn-secondary"
              @click="reward.routes.splice(index, 1)"
            >
              {{ label('remove') }}
            </button>
          </fieldset>
          <button type="button" class="btn btn-secondary" @click="reward.routes.push(emptyRoute())">
            + {{ label('addRoute') }}
          </button>
        </template>
        <template v-else>
          <div class="grid items-end gap-4 sm:grid-cols-2 lg:grid-cols-3">
            <label>{{ label('name') }}<input v-model.trim="campaign.name" class="input" required /></label>
            <label
              >{{ label('mode')
              }}<select v-model="campaign.mode" class="input">
                <option v-for="mode in ['shared', 'independent', 'choice']" :key="mode" :value="mode">
                  {{ label(mode === 'choice' ? 'choiceMode' : mode) }}
                </option>
              </select></label
            >
            <label class="flex items-center gap-2 pb-3"
              ><input v-model="campaign.first" type="checkbox" />{{ label('first') }}</label
            >
            <label v-for="field in dateFields" :key="field"
              >{{ label(field)
              }}<input v-model="campaign[field]" type="datetime-local" class="input" required
            /></label>
            <label v-for="field in limits" :key="field"
              >{{ label(field)
              }}<input v-model.number="campaign[field]" class="input" type="number" min="0" required
            /></label>
            <label v-if="campaign.mode === 'choice'"
              >{{ label('choose_days')
              }}<input v-model.number="campaign.choose_days" class="input" type="number" min="1" required
            /></label>
          </div>
          <p class="text-gray-500 dark:text-gray-400">{{ label('unlimited') }}</p>
          <fieldset
            v-for="(tier, i) in campaign.tiers"
            :key="i"
            class="space-y-3 rounded-xl border border-gray-200 p-4 dark:border-dark-600"
          >
            <div class="flex flex-wrap items-center justify-between gap-2">
              <label
                >{{ label('threshold')
                }}<input v-model.number="tier.cents" class="input" type="number" required min="1"
              /></label>
              <strong class="tabular-nums text-primary-600 dark:text-primary-400"
                >{{ label('cost') }} {{ rewardBudget(campaign.mode, tier).toLocaleString() }} Token</strong
              >
              <button
                v-if="campaign.tiers.length > 1"
                type="button"
                class="btn btn-secondary"
                @click="campaign.tiers.splice(i, 1)"
              >
                {{ label('remove') }}
              </button>
            </div>
            <div v-for="(item, j) in tier.rewards" :key="j" class="flex flex-wrap items-center gap-2">
              <span
                >{{ item.name }} · {{ item.tokens.toLocaleString() }} Token ·
                {{ item.routes.map((r) => r.model).join(' / ') }} ·
                {{ t('benefit.valid', { days: item.days }) }}</span
              >
              <button type="button" class="text-red-600" @click="tier.rewards.splice(j, 1)">
                {{ label('remove') }}
              </button>
            </div>
            <select
              v-if="campaign.mode !== 'shared' || !tier.rewards.length"
              class="input"
              :aria-label="label('addPack')"
              @change="addReward(tier, $event)"
            >
              <option value="">+ {{ label('addPack') }}</option>
              <option v-for="item in templates" :key="item.id" :value="item.id">
                {{ item.spec.name }} · {{ item.spec.tokens.toLocaleString() }} Token
              </option>
            </select>
            <button
              v-if="!templates.length"
              type="button"
              class="text-primary-600"
              @click="switchTab('templates')"
            >
              {{ label('create') }} · {{ label('templates') }}
            </button>
          </fieldset>
          <button
            type="button"
            class="btn btn-secondary"
            @click="campaign.tiers.push({ cents: 0, rewards: [] })"
          >
            + {{ label('addTier') }}
          </button>
          <div class="flex flex-wrap items-center gap-2">
            <input
              v-model.number="cents"
              type="number"
              min="0"
              class="input max-w-xs"
              :placeholder="label('paid_cents')"
            />
            <button type="button" class="btn btn-secondary" @click="simulate">{{ label('simulate') }}</button>
            <span v-if="trial"
              >{{ label('threshold') }} {{ trial.tier.cents }} · {{ label('cost') }}
              {{ trial.budget.toLocaleString() }} Token</span
            >
          </div>
        </template>
        <label class="block"
          >{{ label('reason') }}<input v-model.trim="reason" class="input" required
        /></label>
        <div class="flex gap-2">
          <button class="btn btn-primary" :disabled="busy">
            {{ label(tab === 'templates' ? 'saveTemplate' : 'save') }}</button
          ><button type="button" class="btn btn-secondary" @click="editing = false">
            {{ label('cancel') }}
          </button>
        </div>
      </form>
      <div v-if="tab !== 'timed_open_stats'" class="card overflow-x-auto">
        <table class="w-full whitespace-nowrap text-left tabular-nums">
          <thead class="bg-gray-50 text-xs text-gray-500 dark:bg-dark-800 dark:text-gray-300">
            <tr>
              <th v-for="col in columns[tab]" :key="col" class="p-3">{{ label(col) }}</th>
              <th class="p-3">{{ label('action') }}</th>
            </tr>
          </thead>
          <tbody class="divide-y divide-gray-100 dark:divide-dark-700">
            <tr v-for="row in rows" :key="row.request_id || row.id || row.order_id">
              <td v-for="col in columns[tab]" :key="col" class="p-3">
                <details v-if="col.endsWith('_value')">
                  <summary>{{ label('detail') }}</summary>
                  <pre class="max-h-80 max-w-md overflow-auto">{{ JSON.stringify(row[col], null, 2) }}</pre>
                </details>
                <span v-else>{{ display(row, col) }}</span>
              </td>
              <td class="space-x-3 p-3">
                <button
                  v-for="action in actions(row)"
                  :key="action"
                  class="font-medium text-primary-600 dark:text-primary-400"
                  @click="begin(action, row)"
                >
                  {{ label(action) }}
                </button>
              </td>
            </tr>
          </tbody>
        </table>
        <div v-if="!rows.length" class="p-8 text-center text-gray-500">{{ busy ? '…' : label('empty') }}</div>
      </div>

      <div class="flex gap-2" v-if="tab !== 'timed_open_stats' && (offset || rows.length === 100)">
        <button class="btn btn-secondary" :disabled="!offset" @click="load(offset - 100)">
          {{ label('previous') }}</button
        ><button class="btn btn-secondary" :disabled="rows.length < 100" @click="load(offset + 100)">
          {{ label('next') }}
        </button>
      </div>
    </section>
    <TimedOpenScheduleDrawer
      :show="scheduleDrawer.show"
      :campaign-id="scheduleDrawer.id"
      :campaign-name="scheduleDrawer.name"
      :schedule-mode="scheduleDrawer.mode"
      @close="scheduleDrawer.show = false"
      @updated="load(offset)"
    />
    <BaseDialog :show="!!operation" :title="operation ? label(operation) : ''" @close="operation = ''">
      <form class="space-y-4" @submit.prevent="execute">
        <p class="break-all">{{ target.spec?.name || target.request_id || target.id || target.order_id }}</p>
        <p v-if="operation === 'resolve'">{{ label('reviewNote') }}</p>
        <div v-if="operation === 'publish'" class="space-y-2">
          <template v-if="target.campaign_type === 'group_timed_open'">
            <p class="text-amber-700 dark:text-amber-300">
              {{ t('benefit.timedOpen.originalPriceNote') }}
            </p>
            <p>
              #{{ target.spec?.group_id }} ·
              {{
                target.spec?.schedule_mode === 'auto_random'
                  ? t('benefit.timedOpen.editor.autoRandomMode')
                  : t('benefit.timedOpen.editor.manualMode')
              }}
              ·
              {{
                target.spec?.visibility_mode === 'blind_box'
                  ? t('benefit.timedOpen.editor.blindBox')
                  : t('benefit.timedOpen.editor.advancePreview')
              }}
            </p>
          </template>
          <template v-else>
            <p>{{ label('contract') }}</p>
            <p v-for="tier in target.spec?.tiers || []" :key="tier.cents">
              ¥{{ (tier.cents / 100).toFixed(2) }} · {{ label('cost') }}
              {{ rewardBudget(target.spec.mode, tier).toLocaleString() }} Token
            </p>
          </template>
        </div>
        <label v-if="['release', 'meter', 'verify', 'resume'].includes(operation)" class="block"
          >{{ label('receipt') }}<input v-model.trim="receipt" class="input" required
        /></label>
        <label v-if="operation === 'verify'" class="block"
          >{{ label('confirmed')
          }}<input v-model="confirmed" class="input" type="datetime-local" step="1" required
        /></label>
        <label v-if="operation === 'meter'" class="block"
          >{{ label('usageJSON') }}<textarea v-model.trim="usage" class="input" required />
        </label>
        <template v-if="operation === 'adjust'">
          <label
            >{{ label('delta') }}<input class="input" v-model.number="delta" type="number" required
          /></label>
          <label
            >{{ label('expires_at') }}<input class="input" v-model="expires" type="datetime-local" required
          /></label>
        </template>
        <label class="block"
          >{{ label('reason') }}<input class="input" v-model.trim="reason" required
        /></label>
        <button class="btn btn-primary" :disabled="busy">{{ label('confirm') }}</button>
      </form>
    </BaseDialog>
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import AppLayout from '@/components/layout/AppLayout.vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import TimedOpenCampaignEditor from '@/components/admin/marketing/TimedOpenCampaignEditor.vue'
import TimedOpenScheduleDrawer from '@/components/admin/marketing/TimedOpenScheduleDrawer.vue'
import TimedOpenStatsTab from '@/components/admin/marketing/TimedOpenStatsTab.vue'
import { useAppStore } from '@/stores/app'
import { getAll, getModelAllowlistCandidates } from '@/api/admin/groups'
import type { GroupPlatform } from '@/types'
import {
  benefitDate,
  editMarketing,
  marketing,
  rewardBudget,
  type BenefitRoute,
  type Campaign,
  type Definition,
  type Reward,
  type Tier
} from '@/api/benefits'

const { t, te } = useI18n()
const app = useAppStore()
const label = (key: string) => (te('benefit.' + key) ? t('benefit.' + key) : key)
const columns = {
  campaigns: ['id', 'name', 'campaign_type', 'status', 'mode', 'version', 'published_version', 'budget'],
  templates: ['id', 'name', 'version', 'tokens', 'days', 'model'],
  grants: [
    'order_id',
    'user_id',
    'campaign_id',
    'version',
    'paid_cents',
    'refund_cents',
    'is_first',
    'state',
    'status',
    'frozen',
    'budget',
    'loss',
    'attempts',
    'detail'
  ],
  packs: [
    'id',
    'order_id',
    'user_id',
    'name',
    'available',
    'used',
    'held',
    'revoked',
    'expired',
    'blocked',
    'expires_at'
  ],
  stats: [
    'name',
    'orders',
    'paid',
    'refunded',
    'committed',
    'pending',
    'issued',
    'used',
    'held',
    'available',
    'expired',
    'revoked',
    'saved',
    'estimated',
    'loss'
  ],
  exceptions: ['request_id', 'user_id', 'group_id', 'model', 'state', 'reserved', 'loss', 'created_at'],
  audit: ['created_at', 'actor', 'action', 'target', 'reason', 'before_value', 'after_value'],
  timed_open_stats: []
}
type Tab = keyof typeof columns
type Row = Record<string, any>
const sections = Object.keys(columns) as Tab[]
const tab = ref<Tab>('campaigns')
const campaignTypeFilter = ref<'all' | 'recharge_token_benefit' | 'group_timed_open'>('all')
const campaignTypeFilters = computed(() => [
  { value: 'all' as const, label: t('benefit.allTypes') },
  { value: 'recharge_token_benefit' as const, label: t('benefit.recharge_token_benefit') },
  { value: 'group_timed_open' as const, label: t('benefit.group_timed_open') }
])
const editingTimedOpen = ref(false)
const statsCampaignId = ref<number>(0)
const scheduleDrawer = ref({ show: false, id: 0, name: '', mode: 'manual' })
const isDefinition = computed(() => tab.value === 'campaigns' || tab.value === 'templates')
const canFilter = computed(() => tab.value === 'grants' || tab.value === 'packs')
const offset = ref(0),
  orderId = ref<number>(),
  rows = ref<Row[]>([])
const templates = ref<Definition<Reward>[]>([])
const groups = ref<Awaited<ReturnType<typeof getAll>>>([])
const candidates = ref<Record<string, string[]>>({})
const limits = ['priority', 'budget', 'count', 'per_user', 'daily'] as const
const dateFields = ['starts', 'ends'] as const
const editing = ref(false),
  busy = ref(false),
  target = ref<Row>({}),
  operation = ref(''),
  reason = ref('')
const receipt = ref(''),
  usage = ref(''),
  confirmed = ref('')
const delta = ref(0),
  expires = ref(''),
  cents = ref<number>()
const reward = ref<Reward>({} as Reward),
  campaign = ref<Campaign>({} as Campaign)
const trial = ref<{ budget: number; tier: Tier }>()
const localDate = (date: string) =>
  new Date(new Date(date).getTime() + 8 * 3600000).toISOString().slice(0, 16)
const iso = (date: string) => new Date(date + '+08:00').toISOString()
const emptyRoute = (): BenefitRoute => ({
  group: 0,
  platform: 'deepseek',
  model: '',
  input_limit: 0,
  output_limit: 0
})
const fail = (err: unknown) => app.showError((err as Error)?.message || label('error'))
watch(
  [campaign, cents],
  () => {
    trial.value = undefined
  },
  { deep: true }
)
function display(row: Row, key: string) {
  if (key === 'campaign_type') {
    const ctype = row.campaign_type || 'recharge_token_benefit'
    return label(ctype)
  }
  if (key === 'model' && row.spec) return row.spec.routes.map((r: BenefitRoute) => r.model).join(' / ')
  if (row.campaign_type === 'group_timed_open') {
    if (key === 'mode') {
      const m = row.spec?.schedule_mode
      const vis = row.spec?.visibility_mode
      const modeText =
        m === 'auto_random'
          ? t('benefit.timedOpen.editor.autoRandomMode')
          : t('benefit.timedOpen.editor.manualMode')
      const visText = vis === 'blind_box' ? ' · ' + t('benefit.timedOpen.badgeBlindBox') : ''
      return modeText + visText
    }
    if (key === 'budget') {
      return row.spec?.group_id ? `#${row.spec.group_id}` : '—'
    }
  }
  const value = row[key] ?? row.spec?.[key] ?? row.scope?.[key]
  if (key === 'mode' && value === 'choice') return label('choiceMode')
  if (key === 'estimated' && value == null) return label('unknown')
  if (value == null) return '—'
  if (key.endsWith('_at')) return benefitDate(value)
  if (['status', 'state', 'mode', 'action'].includes(key)) return label(value)
  if (typeof value === 'boolean') return value ? '✓' : '—'
  return typeof value === 'number' ? value.toLocaleString(undefined, { maximumFractionDigits: 10 }) : value
}
function actions(row: Row) {
  if (tab.value === 'templates') return ['edit']
  if (tab.value === 'campaigns') {
    const isTimed = row.campaign_type === 'group_timed_open'
    if (row.status === 'ended') {
      return isTimed ? ['manageSchedules', 'viewStats'] : []
    }
    return [
      ...(isTimed ? ['manageSchedules', 'viewStats'] : []),
      'edit',
      'publish',
      ...(row.status === 'published' ? ['pause'] : []),
      'end'
    ]
  }
  if (tab.value === 'grants')
    return [
      row.state === 'failed' ? 'retry' : row.state === 'review' ? 'resolve' : '',
      row.state === 'review' &&
      !row.id &&
      ['payment confirmation outside order window', 'confirmation outside campaign window'].includes(
        row.detail
      )
        ? 'verify'
        : '',
      row.id ? 'packs' : ''
    ].filter(Boolean)
  if (tab.value === 'packs') return [row.frozen ? 'unfreeze' : 'freeze', 'adjust', 'revoke']
  if (tab.value === 'exceptions' && row.disabled) return ['resume']
  return tab.value === 'exceptions' && row.state === 'review' ? ['meter', 'release'] : []
}
let revision = 0
async function load(start = 0) {
  if (tab.value === 'timed_open_stats') return
  const active = ++revision
  busy.value = true
  try {
    const extra =
      tab.value === 'campaigns' && campaignTypeFilter.value !== 'all'
        ? { type: campaignTypeFilter.value }
        : undefined
    const data = await marketing<Row>(
      tab.value,
      canFilter.value ? orderId.value : undefined,
      start,
      extra
    )
    if (active === revision) {
      rows.value = data
      offset.value = start
    }
  } catch (err) {
    fail(err)
  } finally {
    if (active === revision) busy.value = false
  }
}
function setCampaignTypeFilter(val: 'all' | 'recharge_token_benefit' | 'group_timed_open') {
  campaignTypeFilter.value = val
  void load(0)
}
function switchTab(kind: Tab, id?: number) {
  tab.value = kind
  rows.value = []
  editing.value = false
  editingTimedOpen.value = false
  orderId.value = id
  void load()
}
async function openTimedOpenEditor(row: Row = {}) {
  editing.value = false
  target.value = row
  try {
    if (!groups.value.length) groups.value = await getAll()
  } catch (err) {
    fail(err)
  }
  editingTimedOpen.value = true
}
function onTimedOpenSaved() {
  editingTimedOpen.value = false
  void load(offset.value)
}
async function models(route: BenefitRoute) {
  if (!route.group) return
  try {
    candidates.value[route.group + route.platform] = await getModelAllowlistCandidates(
      route.group,
      route.platform as GroupPlatform
    )
  } catch {
    candidates.value[route.group + route.platform] = []
  }
}
async function openEditor(row: Row = {}) {
  target.value = row
  reason.value = ''
  trial.value = undefined
  const spec = row.spec && JSON.parse(JSON.stringify(row.spec))
  if (tab.value === 'templates') {
    reward.value = spec || { name: '', tokens: 0, days: 30, routes: [emptyRoute()] }
    try {
      groups.value = await getAll()
      reward.value.routes.forEach(models)
    } catch (err) {
      fail(err)
    }
  } else {
    campaign.value = spec
      ? { ...spec, starts: localDate(spec.starts), ends: localDate(spec.ends) }
      : {
          name: '',
          mode: 'shared',
          starts: '',
          ends: '',
          first: false,
          priority: 0,
          budget: 0,
          daily: 0,
          count: 0,
          per_user: 0,
          choose_days: 7,
          tiers: [{ cents: 0, rewards: [] }]
        }
    try {
      const items: Definition<Reward>[] = []
      for (;;) {
        const page = await marketing<Definition<Reward>>('templates', undefined, items.length)
        items.push(...page)
        if (page.length < 100) break
      }
      templates.value = items
    } catch (err) {
      fail(err)
    }
  }
  editing.value = true
}
function addReward(tier: Tier, event: Event) {
  const input = event.target as HTMLSelectElement
  const item = templates.value.find((t) => t.id === Number(input.value))
  if (item) tier.rewards.push(item.spec)
  input.value = ''
}
function rules() {
  return { ...campaign.value, starts: iso(campaign.value.starts), ends: iso(campaign.value.ends) }
}
async function simulate() {
  try {
    trial.value = await editMarketing('simulate', { campaign: rules(), cents: cents.value })
  } catch (err) {
    fail(err)
  }
}
function begin(action: string, row: Row) {
  if (action === 'edit') {
    if (row.campaign_type === 'group_timed_open') return openTimedOpenEditor(row)
    return openEditor(row)
  }
  if (action === 'manageSchedules') {
    scheduleDrawer.value = {
      show: true,
      id: row.id,
      name: row.spec?.name || '',
      mode: row.spec?.schedule_mode || 'manual'
    }
    return
  }
  if (action === 'viewStats') {
    statsCampaignId.value = row.id
    tab.value = 'timed_open_stats'
    editing.value = false
    editingTimedOpen.value = false
    return
  }
  if (action === 'packs') return switchTab('packs', row.order_id)
  confirmed.value = ''
  receipt.value = ''
  usage.value = ''
  operation.value = action
  target.value = row
  reason.value = ''
  delta.value = 0
  expires.value = row.expires_at ? localDate(row.expires_at) : ''
}
async function submit(action: string, data: object) {
  if (busy.value) return
  busy.value = true
  try {
    await editMarketing(action, { ...data, reason: reason.value })
    operation.value = ''
    editing.value = false
    await load(offset.value)
  } catch (err) {
    fail(err)
  } finally {
    busy.value = false
  }
}
function save() {
  const data = tab.value === 'campaigns' ? { campaign: rules() } : { template: reward.value }
  return submit(tab.value, { ...data, id: target.value.id, version: target.value.version })
}
function execute() {
  const row = target.value
  return submit(operation.value, {
    id: tab.value === 'grants' ? row.order_id : row.id,
    version: row.version,
    request: row.request_id,
    confirmed_at: confirmed.value ? iso(confirmed.value) : undefined,
    receipt: receipt.value,
    usage: usage.value,
    delta: delta.value,
    expires: expires.value ? iso(expires.value) : undefined
  })
}
onMounted(() => load())
</script>
