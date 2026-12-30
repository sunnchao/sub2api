<template>
  <AppLayout>
    <div class="min-w-0 space-y-5 text-sm text-gray-800 dark:text-gray-100">
      <div class="flex flex-wrap items-center gap-3">
        <router-link class="btn btn-primary" to="/keys?benefit=1">{{ t('benefit.createKey') }}</router-link>
        <router-link class="btn btn-secondary" to="/keys">{{ t('benefit.reorder') }}</router-link>
        <button class="btn btn-secondary" @click="load" :disabled="busy">{{ t('benefit.refresh') }}</button>
      </div>
      <div class="space-y-1 text-gray-600 dark:text-gray-300">
        <p>{{ t('benefit.autoHint') }}</p>
        <p>{{ t('benefit.onlyHint') }}</p>
      </div>
      <BenefitPanel kind="summary" :key="'summary' + version" :show-link="false" />
      <section v-for="g in choices" :key="g.id" class="card space-y-4 border-l-4 border-l-amber-400 p-5">
        <h2 class="font-semibold">#{{ g.order_id }} · {{ t('benefit.' + orderBenefitState(g)) }}</h2>
        <p>{{ t('benefit.chooseBy', { date: benefitDate(g.choose_by) }) }}</p>
        <div
          v-for="(item, i) in g.tier.rewards"
          :key="i"
          class="flex flex-wrap items-center justify-between gap-2"
        >
          <span
            >{{ item.name }} · {{ item.tokens.toLocaleString() }} Token ·
            {{ item.routes.map(routeName).join(' / ') }} · {{ t('benefit.valid', { days: item.days }) }}</span
          >
          <button
            class="btn btn-primary"
            :disabled="busy || g.frozen || Date.parse(g.choose_by) <= Date.now()"
            @click="choose(g.id, i, item)"
          >
            {{ t('benefit.choose') }}
          </button>
        </div>
      </section>
      <section v-for="pack in packs" :key="pack.id" class="card min-w-0 space-y-4 p-5">
        <div class="flex flex-wrap items-start justify-between gap-2">
          <div>
            <h2 class="text-base font-semibold">{{ pack.scope.name }} · #{{ pack.order_id }}</h2>
            <div
              v-for="route in pack.scope.routes"
              :key="route.group + route.model"
              class="mt-1 text-gray-500 dark:text-gray-400"
            >
              {{ routeName(route) }} · max_tokens ≤ {{ route.output_limit }} · {{ t('benefit.input_limit') }}
              {{ route.input_limit }}
            </div>
          </div>
          <div>
            <span class="text-amber-600" v-if="pack.blocked">{{ t('benefit.blocked') }} · </span
            >{{ t('benefit.expires_at') }} {{ benefitDate(pack.expires_at) }}
          </div>
        </div>
        <div class="flex h-2 overflow-hidden rounded-full bg-gray-100 dark:bg-dark-700">
          <div
            v-for="field in fields"
            :key="field"
            :class="colors[field]"
            :style="{ width: (100 * pack[field]) / pack.total + '%' }"
          ></div>
        </div>
        <div class="flex flex-wrap gap-6 tabular-nums">
          <div v-for="field in fields" :key="field">
            <span class="inline-block h-2 w-2 rounded-full" :class="colors[field]"></span>
            {{ t('benefit.' + field) }} <strong>{{ pack[field].toLocaleString() }}</strong>
          </div>
        </div>
        <div>{{ t('benefit.keys') }} · {{ matching(pack) || '—' }}</div>
        <details @toggle="ledgerToggle(pack.id, $event)">
          <summary class="cursor-pointer text-primary-600 dark:text-primary-400">
            {{ t('benefit.ledger') }}
          </summary>
          <div class="overflow-x-auto">
            <table class="w-full whitespace-nowrap text-left">
              <tbody>
                <tr
                  v-for="entry in ledgers[pack.id]"
                  :key="entry.id"
                  class="border-b border-gray-100 dark:border-dark-700"
                >
                  <td class="px-3 py-2">{{ benefitDate(entry.created_at) }}</td>
                  <td class="px-3 py-2">{{ t('benefit.' + entry.action) }}</td>
                  <td class="px-3 py-2">{{ entry.category ? t('benefit.' + entry.category) : '—' }}</td>
                  <td class="px-3 py-2">{{ entry.amount.toLocaleString() }}</td>
                  <td class="select-all px-3 py-2 font-mono text-xs">{{ entry.event }}</td>
                </tr>
              </tbody>
            </table>
          </div>
          <button v-if="more[pack.id]" class="btn btn-secondary" @click="ledger(pack.id)">
            {{ t('benefit.next') }}
          </button>
        </details>
      </section>
      <p v-if="!busy && !packs.length && !choices.length" class="card p-8 text-center">
        {{ t('benefit.empty') }}
      </p>
      <BenefitPanel kind="usage" :key="'usage' + version" expanded :show-link="false" />
    </div>
  </AppLayout>
</template>
<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import AppLayout from '@/components/layout/AppLayout.vue'
import BenefitPanel from '@/components/user/BenefitPanel.vue'
import { useAppStore } from '@/stores/app'
import { keysAPI, userGroupsAPI } from '@/api'
import type { ApiKey, Group } from '@/types'
import {
  benefits,
  chooseBenefit,
  benefitDate,
  orderBenefitState,
  type BenefitRoute,
  type TokenPack,
  type Grant,
  type Reward
} from '@/api/benefits'
interface Entry {
  id: number
  created_at: string
  action: string
  category: string
  amount: number
  event: string
}
const { t } = useI18n(),
  app = useAppStore()
const colors = {
  available: 'bg-emerald-500',
  held: 'bg-amber-400',
  used: 'bg-primary-500',
  expired: 'bg-gray-400',
  revoked: 'bg-red-400'
}
const fields = Object.keys(colors) as (keyof typeof colors)[]
const busy = ref(false),
  version = ref(0),
  packs = ref<TokenPack[]>([]),
  choices = ref<Grant[]>([])
const groups = ref<Group[]>([]),
  keys = ref<ApiKey[]>([]),
  ledgers = ref<Record<number, Entry[]>>({}),
  more = ref<Record<number, boolean>>({})
const routeName = (r: BenefitRoute) =>
  [
    groups.value.find((g) => g.id === r.group)?.name || '#' + r.group,
    r.platform,
    r.model,
    ...(r.aliases || [])
  ].join(' · ')
function matching(pack: TokenPack) {
  const ids = pack.scope.routes.map((r) => r.group).filter((id) => groups.value.some((g) => g.id === id))
  return keys.value
    .filter(
      (k) => k.status === 'active' && (k.group_ids || [k.group_id]).some((id) => id && ids.includes(id))
    )
    .map((k) => k.name + ' · ' + t(k.benefit_mode === 'benefit_only' ? 'benefit.dedicated' : 'benefit.auto'))
    .join(' / ')
}
async function all<T>(kind: string) {
  const rows: T[] = []
  do {
    const page = await benefits<T>(kind, undefined, rows.length)
    rows.push(...page)
    if (page.length < 100) return rows
  } while (true)
}
async function load() {
  busy.value = true
  try {
    const [list, grants, available, page] = await Promise.all([
      all<TokenPack>(''),
      all<Grant>('grants'),
      userGroupsAPI.getAvailable(),
      keysAPI.list(1, 100)
    ])
    packs.value = list
    choices.value = grants.filter((g) => g.status === 'choice')
    groups.value = available
    keys.value = page.items
    for (let i = 2; i <= page.pages; i++) keys.value.push(...(await keysAPI.list(i, 100)).items)
    ledgers.value = {}
    more.value = {}
    version.value++
  } catch {
    app.showError(t('benefit.error'))
  } finally {
    busy.value = false
  }
}
async function choose(id: number, index: number, item: Reward) {
  if (
    !window.confirm(t('benefit.choose') + ' · ' + item.name + ' · ' + item.tokens.toLocaleString() + ' Token')
  )
    return
  busy.value = true
  try {
    await chooseBenefit(id, index)
  } catch {
    app.showError(t('benefit.error'))
  } finally {
    await load()
  }
}
function ledgerToggle(id: number, event: Event) {
  if ((event.target as HTMLDetailsElement).open && !ledgers.value[id]) void ledger(id)
}
async function ledger(id: number) {
  try {
    const entries = ledgers.value[id] || []
    const page = await benefits<Entry>('ledger', id, entries.length)
    ledgers.value[id] = entries.concat(page)
    more.value[id] = page.length === 100
  } catch {
    app.showError(t('benefit.error'))
  }
}
onMounted(load)
</script>
