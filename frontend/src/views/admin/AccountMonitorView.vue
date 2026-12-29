<template>
  <AppLayout>
    <div class="min-w-0 space-y-3 text-gray-800 dark:text-gray-100">
      <SmartOpsPageHeader :title="m('title')" :description="m('description')">
        <template #actions>
          <CPRLinkDialog :auto-open="route?.query?.connect === 'cpr'" @linked="showLinked" />
          <button class="btn btn-secondary" @click="dialogs?.edit()">{{ m('settings') }}</button>
          <button class="btn btn-secondary" :disabled="busy" @click="refresh(true)">{{ m('refresh') }}</button>
          <button class="btn" :class="automatic ? 'btn-primary' : 'btn-secondary'" :aria-pressed="automatic" @click="automatic = !automatic">{{ m('auto') }}</button>
        </template>
      </SmartOpsPageHeader>
      <AccountMonitorOps :accounts="accounts" @refresh="refresh(true)" />

      <p v-if="failure" role="alert" class="text-sm text-rose-600">{{ m(failure) }}</p>
      <section class="grid grid-cols-2 gap-2 md:grid-cols-3 xl:grid-cols-5">
        <div class="card p-4">
          <div class="muted">{{ m('available') }} / {{ m('total') }}</div>
          <strong class="metric">{{ available.length }} / {{ filtered.length }}</strong>
          <div class="muted">{{ m('paid') }} {{ paid.length }} · Plus {{ plus }} · Pro {{ pro }}</div>
        </div>
        <div class="card flex flex-wrap items-start gap-2 p-4">
          <button v-for="stat in rates" :key="stat.key" class="flex-1 rounded text-left hover:text-primary-600"
            :title="m(stat.key === 'probeRate' ? 'probeHint' : 'rateHelp')" @click="sortKey = stat.key; desc = true">
            <span class="muted">{{ m(stat.key) }} ↓</span>
            <strong class="metric" :class="stat.bad ? 'text-rose-600' : ''">{{ stat.label }}</strong>
            <span class="muted flex flex-wrap gap-x-2 tabular-nums">
              <span>{{ stat.bad }}/{{ stat.valid }}</span>
              <span v-if="stat.excluded" class="whitespace-nowrap">{{ m('excluded') }} {{ stat.excluded }}</span>
            </span>
          </button>
        </div>
        <div class="card p-4" :title="m('capacityHelp')">
          <select v-model="allCapacity" class="bg-transparent text-xs" :aria-label="m('load')">
            <option :value="false">{{ m('capacity') }}</option>
            <option :value="true">{{ m('allCapacity') }}</option>
          </select>
          <strong class="metric">{{ occupancy.active }} / {{ occupancy.limit }}</strong>
          <div class="muted">{{ m('queue') }} {{ occupancy.waiting }} · {{ m('covered') }} {{ covered }}</div>
        </div>
        <button class="card p-4 text-left hover:ring-1 hover:ring-primary-500" @click="budgetOpen = true">
          <span class="muted">{{ m('estimate') }} · {{ m('cappedLeft') }} ↗</span>
          <strong class="metric text-primary-600">{{ money(estimate.cappedLeft) }}</strong>
          <span class="muted">{{ m('left') }} {{ money(estimate.left) }} · {{ estimate.n }}/{{ available.length }}</span>
        </button>
        <button class="card p-4 text-left hover:ring-1 hover:ring-primary-500" @click="openErrors()">
          <span class="muted">{{ m('errors') }} ↗</span>
          <strong class="metric" :class="{ 'text-amber-600': summary.total > summary.recovered }">{{ summary.total }}</strong>
          <span class="muted">{{ m('overload') }} {{ summary.overloaded }} · {{ m('recovered') }} {{ summary.recovered }}</span>
        </button>
      </section>

      <section class="card min-w-0 overflow-hidden">
        <div class="monitor-tools flex flex-wrap items-center gap-2 p-3">
          <input v-model.trim="query" type="search" class="input min-w-44 flex-1" :placeholder="m('search')" :aria-label="m('search')" />
          <select v-model="group" class="input w-auto max-w-48" :aria-label="m('groups')">
            <option :value="0">{{ m('groups') }}</option>
            <option v-for="[id, name] of groups" :key="id" :value="id">{{ name }}</option>
          </select>
          <select v-model="plan" class="input w-auto" :aria-label="m('plans')">
            <option value="">{{ m('plans') }}</option>
            <option value=":paid">{{ m('paid') }}</option>
            <option v-for="p in plans" :key="p" :value="p">{{ planLabel(p) }}</option>
          </select>
          <select v-model="status" class="input w-auto" :aria-label="m('statuses')">
            <option value="">{{ m('statuses') }}</option>
            <option v-for="s in ['available','unavailable','expiring','expired','quota','paused','limited','overload']" :key="s" :value="s">{{ m(s) }}</option>
          </select>
          <select v-model="grade" class="input w-auto" :aria-label="m('results')">
            <option value="">{{ m('results') }}</option>
            <option v-for="s in ['normal','degraded','anyBad','probeBad','pending','limited','error','unknown','untested','noRule']" :key="s" :value="s">{{ m(s) }}</option>
          </select>
          <select v-model="sortKey" :aria-label="m('sort')" class="input w-auto">
            <option v-for="key in sortKeys" :key="key" :value="key">{{ key === 'id' ? 'ID' : key === 'used_5h' ? '5h · ' + m('used') : key === 'used_7d' ? '7d · ' + m('used') : key.startsWith('ttft') ? m('ttft') + ' · ' + key.slice(4) : m(key) }}</option>
          </select>
          <button class="link" :aria-label="m(desc ? 'descending' : 'ascending')" @click="desc = !desc">{{ desc ? '↓' : '↑' }} {{ m(desc ? 'descending' : 'ascending') }}</button>
          <button class="link" @click="reset">{{ m('reset') }}</button>
        </div>
        <div class="muted flex flex-wrap items-center gap-x-4 gap-y-2 border-y border-gray-100 bg-gray-50 px-4 py-3 dark:border-dark-700 dark:bg-dark-800">
          <span v-for="s in roundStates" :key="s" class="inline-flex items-center gap-1"><i :class="colors[s]" class="h-3 w-1.5 rounded-sm" />{{ m(s) }}</span>
          <span>{{ m('newest') }}</span>
          <button class="link" :aria-pressed="grade === 'anyBad'" @click="grade = grade === 'anyBad' ? '' : 'anyBad'">{{ m('anyBad') }} · {{ withBad }}</button>
          <button class="link" :aria-pressed="cprOnly" @click="cprOnly = !cprOnly">CPR · {{ cprCount }}</button>
          <button class="link" data-testid="health-risk" :title="m('healthHint')" :aria-pressed="riskOnly" @click="riskOnly = !riskOnly">{{ m('healthRisk') }} · {{ accounts.filter(healthRisk).length }}</button>
          <NewFeatureBadge :notice-id="NEW_FEATURE_NOTICES.monitorHealth" :user-id="auth.user?.id" />
          <span v-if="snapshot" class="ml-auto" :title="m('snapshotTip')">{{ m('snapshot') }} · {{ date(snapshot.as_of) }}</span>
        </div>
        <div class="monitor-table max-h-[72vh] overflow-auto">
          <table class="w-full text-left text-sm">
            <thead><tr>
              <th>{{ m('account') }}</th>
              <th>{{ m('load') }}</th>
              <th>{{ m('used') }}</th>
              <th :title="m('stateTip')">{{ m('history') }} · {{ m('recentRounds') }}
                <button v-for="stat in rates" :key="stat.key" class="link ml-2" :title="m(stat.key === 'probeRate' ? 'probeHint' : 'rateHelp')"
                  @click="desc = sortKey !== stat.key || !desc; sortKey = stat.key">{{ m(stat.key) }} {{ sortKey === stat.key ? (desc ? '↓' : '↑') : '↕' }}</button>
              </th>
              <th>{{ m('ttft') }}</th>
              <th>{{ m('actions') }}</th>
            </tr></thead>
            <tbody>
              <tr v-for="a in rows" :key="a.id" class="border-t border-gray-100 dark:border-dark-700">
                <td class="min-w-48 max-w-64">
                  <button class="break-all text-left font-semibold hover:text-primary-600" @click="detail = a.id">{{ a.name }}</button>
                  <p class="muted mt-1">#{{ a.id }} · {{ a.cpr_quota ? 'CPR' : a.type }} · {{ planLabel(a.plan) || '—' }}</p>
                  <p v-if="a.expires" class="muted">{{ m('expires') }} {{ date(a.expires) }} <strong v-if="Date.parse(a.expires) > Date.now() && Date.parse(a.expires) - Date.now() <= (snapshot?.expiry ?? 7) * 86400000" class="text-orange-600">{{ m('ops.endSoon') }}</strong></p>
                  <div class="mt-2 flex flex-wrap gap-1">
                    <span v-for="g in a.groups" :key="g.id" class="rounded bg-primary-50 px-1.5 text-xs text-primary-700 dark:bg-primary-950 dark:text-primary-300">{{ g.name }}</span>
                  </div>
                </td>
                <td class="whitespace-nowrap">
                  <span :class="a.unavailable ? 'text-amber-600' : 'text-emerald-600'">{{ m(a.unavailable || 'available') }}</span>
                  <p v-if="a.guard" class="text-xs text-amber-600">{{ m('ops.' + (a.guard === 'cooldown' ? 'cooldownPhase' : a.guard)) }}</p>
                  <p class="mt-1 tabular-nums">{{ load[a.id]?.active ?? '—' }} / {{ a.limit }}</p>
                  <AccountMonitorActivity :account="a" />
                  <p v-if="load[a.id]?.waiting" class="text-xs text-violet-600">{{ m('queue') }} {{ load[a.id].waiting }}</p>
                </td>
                <td class="min-w-44">
                  <AccountMonitorQuota :account="a" />
                </td>
                <td class="min-w-80">
                  <AccountQualityHistory :account="a" :running="dialogs?.running"
                    @edit="dialogs?.edit(a, $event)" @run="dialogs?.run(a, $event)"
                    @round="(rule, round) => dialogs?.showRound(a, rule, round)" />
                </td>
                <td class="whitespace-nowrap">
                  <div class="flex gap-3">
                    <div v-for="(n, i) in [3,15,150]" :key="n" class="text-xs tabular-nums" :title="m('samples') + ': ' + a.samples[i]">
                      <span class="muted">{{ n }}</span>
                      <p>{{ seconds(a.first_token[i]) }}</p>
                    </div>
                  </div>
                  <p class="muted mt-2">{{ m('recent') }} {{ date(a.last_used) }}</p>
                </td>
                <td class="whitespace-nowrap">
                  <a v-if="a.cpr_source" class="link mb-2 block" :href="'https://codex.qidiandev.cn/accounts?cpr_account_id=' + encodeURIComponent(a.cpr_source)" target="_blank" rel="noopener">{{ m('linkOpen') }} ↗</a>
                  <RouterLink class="link block" :to="{ path: '/admin/accounts', query: { monitor_edit: a.id } }">{{ m('editAccount') }}</RouterLink>
                  <RouterLink class="link my-2 block" :to="{ path: '/admin/accounts', query: { monitor_test: a.id } }">{{ m('testAccount') }}</RouterLink>
                  <RouterLink class="link mb-2 block" :to="{ path: '/admin/user-sessions', query: { account_id: a.id } }">{{ t('admin.userSessions.title') }}</RouterLink>
                  <button class="link block" @click="detail = a.id">{{ m('lifecycle') }}</button>
                  <button class="link mt-2" @click="openErrors(a.id)">503 · {{ eventCounts.get(a.id) || 0 }}</button>
                </td>
              </tr>
              <tr v-if="!rows.length"><td colspan="6" class="py-12 text-center">{{ m(!snapshot && busy ? 'loading' : 'empty') }}</td></tr>
            </tbody>
          </table>
        </div>
        <div class="muted flex items-center justify-end gap-4 border-t border-gray-100 p-4 dark:border-dark-700">
          <span class="mr-auto">{{ filtered.length }} / {{ accounts.length }}</span>
          <button :disabled="page <= 1" @click="page--">{{ m('previous') }}</button>
          {{ page }} / {{ pages }}
          <button :disabled="page >= pages" @click="page++">{{ m('nextPage') }}</button>
        </div>
      </section>
      <AccountMonitorDialogs ref="dialogs" @changed="refresh(true)" />
      <AccountLifecycleDetailModal v-if="detail !== null" :show="true" :account-id="detail" @close="detail = null" />
      <BaseDialog :show="errorAccount !== null" :title="m('errors')" :description="m('errorHelp')" width="wide" @close="errorAccount = null">
        <div class="overflow-auto">
          <table class="w-full text-left text-sm">
            <thead><tr><th v-for="k in ['account','caller','model','overload','other','recovered','remaining']" :key="k">{{ m(k) }}</th></tr></thead>
            <tbody>
              <tr v-for="e in dialogErrors" :key="e.account_id + ':' + e.user_id + ':' + e.model">
                <td>{{ names.get(e.account_id) }}</td><td>{{ e.user_id ? '#' + e.user_id : '—' }}</td><td>{{ e.model || '—' }}</td>
                <td>{{ e.overloaded }}</td><td>{{ e.other }}</td><td>{{ e.recovered }}</td>
                <td>{{ e.overloaded + e.other - e.recovered }}</td>
              </tr>
              <tr v-if="!dialogErrors.length"><td colspan="7">{{ m('noEvents') }}</td></tr>
            </tbody>
          </table>
        </div>
      </BaseDialog>
      <BaseDialog :show="budgetOpen" :title="m('estimate')" :description="m('budgetTip')" @close="budgetOpen = false">
        <p class="mb-3 text-sm">{{ m('budget') }}</p>
        <label v-for="p in plans" :key="p" class="mb-2 flex items-center justify-between gap-3">
          {{ planLabel(p) }}<span v-if="p !== planLabel(p).toLowerCase()" class="muted ml-1 mr-auto">{{ p }}</span>
          <input class="input max-w-44" type="number" min="0" step="any" :value="budgets.get(p) ?? snapshot?.budgets?.[p]" @change="saveBudget(p, $event)" />
        </label>
        <div class="mt-4 grid grid-cols-2 gap-3">
          <span v-for="k in budgetFields" :key="k">{{ m(k) }} · {{ money(estimate[k]) }}</span>
        </div>
      </BaseDialog>
    </div>
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, shallowRef, watch } from 'vue'
import { useRoute } from 'vue-router'
import { useAuthStore } from '@/stores/auth'
import NewFeatureBadge from '@/components/common/NewFeatureBadge.vue'
import { NEW_FEATURE_NOTICES } from '@/constants/newFeatureNotices'
import { openAIPlanTypeLabel } from '@/utils/planType'
import { monitorRuleName, qualityStats, ruleRateKey, ruleState, roundColors as colors, monitorDate as date } from '@/utils/accountMonitor'
import { useI18n } from 'vue-i18n'
import AppLayout from '@/components/layout/AppLayout.vue'
import AccountMonitorOps from './AccountMonitorOps.vue'
import SmartOpsPageHeader from '@/components/admin/operations/SmartOpsPageHeader.vue'
import AccountLifecycleDetailModal from '@/components/account/AccountLifecycleDetailModal.vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import AccountQualityHistory from '@/components/account/AccountQualityHistory.vue'
import CPRLinkDialog from '@/components/account/CPRLinkDialog.vue'
import AccountMonitorDialogs from '@/components/account/AccountMonitorDialogs.vue'
import AccountMonitorActivity from '@/components/account/AccountMonitorActivity.vue'
import AccountMonitorQuota from '@/components/account/AccountMonitorQuota.vue'
import { getMonitorLoad, getMonitorSnapshot, type MonitorLoad, type MonitorSnapshot, type MonitorAccount, type RoundState } from '@/api/admin/accountMonitor'

const { t } = useI18n()
const auth = useAuthStore()
const m = (key: string) => t('admin.accountMonitor.' + key)
const dialogs = ref<InstanceType<typeof AccountMonitorDialogs>>()
const roundStates: RoundState[] = ['normal', 'degraded', 'limited', 'error', 'unknown']
const snapshot = shallowRef<MonitorSnapshot>()
const load = shallowRef<MonitorLoad>({})
const automatic = ref(true)
const busy = ref(false)
const failure = ref('')
let nextHistory = 0
let timer: ReturnType<typeof setInterval>

async function refresh(force = false) {
  if (busy.value || (!force && (!automatic.value || document.hidden))) return
  busy.value = true
  let history = force || Date.now() >= nextHistory
  try {
    if (history) {
      snapshot.value = await getMonitorSnapshot()
      nextHistory = Date.now() + 60000
      history = false
    }
    load.value = await getMonitorLoad()
    failure.value = ''
  } catch {
    load.value = {}
    failure.value = history ? 'loadError' : 'liveError'
    if (history) {
      nextHistory = 0
      automatic.value = false
    }
  } finally {
    busy.value = false
  }
}
onMounted(() => {
  void refresh(true)
  timer = setInterval(() => void refresh(), 5000)
})
onUnmounted(() => clearInterval(timer))

const accounts = computed(() => snapshot.value?.accounts ?? [])
const groups = computed(() => new Map(accounts.value.flatMap(a => a.groups.map(g => [g.id, g.name] as const))))
const plans = computed(() => [...new Set(accounts.value.map(a => a.plan).filter(Boolean))].sort())
const route = useRoute()
const query = ref(route?.query?.account_id ? '#' + route.query.account_id : '')
const cprOnly = ref(false)
const riskOnly = ref(false)
const healthRisk = (a: MonitorAccount) => !!a.health && a.health.samples >= 10 && a.health.failures * 2 >= a.health.samples
const cprCount = computed(() => accounts.value.filter(a => a.cpr_quota).length)
const withBad = computed(() => accounts.value.filter(a => qualityStats(a.rules, 'rate').bad).length)
const rates = computed(() => {
  const rules = filtered.value.flatMap(a => a.rules).filter(r => r.enabled)
  const keys = new Set(rules.map(ruleRateKey))
  if (!keys.size) keys.add('rate')
  return (['rate', 'probeRate'] as const).filter(key => keys.has(key)).map(key => ({ key, ...qualityStats(rules, key) }))
})
const group = ref(0)
const plan = ref('')
const status = ref('')
const grade = ref('')
const allCapacity = ref(false)
const detail = ref<number | null>(null)
const page = ref(1)
const pageSize = 20
const planLabel = (plan: string) => openAIPlanTypeLabel(plan) || plan
const isPaid = (a: MonitorAccount) => /^(plus|pro|team|business|enterprise|edu|go)(?:$|[ _\d-])/i.test(planLabel(a.plan))
function matchesGrade(a: MonitorAccount) {
  if (!grade.value) return true
  const enabled = a.rules.filter(r => r.enabled)
  if (grade.value === 'anyBad') return qualityStats(enabled, 'rate').bad > 0
  if (grade.value === 'probeBad') return qualityStats(enabled, 'probeRate').bad > 0
  if (grade.value === 'noRule') return !enabled.length
  if (grade.value === 'normal') return enabled.length && enabled.every(r => ruleState(r) === 'normal')
  return enabled.some(r => ruleState(r) === grade.value)
}
function matchesStatus(a: MonitorAccount) {
  const remaining = a.expires ? Date.parse(a.expires) - Date.now() : Infinity
  switch (status.value) {
    case '': return true
    case 'available': return !a.unavailable
    case 'unavailable': return !!a.unavailable
    case 'expired': return remaining <= 0
    case 'expiring': return remaining > 0 && remaining <= (snapshot.value?.expiry ?? 7) * 86400000
    default: return a.unavailable === status.value
  }
}
const filtered = computed(() => accounts.value.filter(a =>
  (!riskOnly.value || healthRisk(a)) &&
  (!cprOnly.value || a.cpr_quota) &&
  (/^#\d+$/.test(query.value) ? query.value === '#' + a.id : !query.value || [a.name, '#' + a.id, ...a.rules.map(r => monitorRuleName(r, t))].some(text => text.toLowerCase().includes(query.value.toLowerCase()))) &&
  (!group.value || a.groups.some(g => g.id === group.value)) &&
  (!plan.value || (plan.value === ':paid' ? isPaid(a) : plan.value === a.plan)) &&
  matchesStatus(a) && matchesGrade(a)
))
const sortKeys = ['id', 'account', 'plan', 'health', 'available', 'load', 'queue', 'used_5h', 'used_7d', 'rate', 'probeRate', 'results', 'ttft3', 'ttft15', 'ttft150', 'recent', 'expires', 'errors'] as const
const sortKey = ref<typeof sortKeys[number]>('id')
const desc = ref(false)
const collator = new Intl.Collator(undefined, { numeric: true, sensitivity: 'base' })
function sortValue(a: MonitorAccount) {
  switch (sortKey.value) {
    case 'id': return a.id
    case 'account': return a.name
    case 'health': return a.health && a.health.samples >= 10 ? a.health.score : null
    case 'plan': return planLabel(a.plan) || null
    case 'available': return Number(!!a.unavailable)
    case 'load': return load.value[a.id]?.active
    case 'queue': return load.value[a.id]?.waiting
    case 'used_5h': return a.used_5h
    case 'used_7d': return a.used_7d
    case 'rate':
    case 'probeRate': return qualityStats(a.rules, sortKey.value).rate
    case 'results': {
      const ranks = a.rules.filter(r => r.enabled).map(r => ['degraded','error','limited','pending','unknown','untested','normal'].indexOf(ruleState(r)))
      return ranks.length ? Math.min(...ranks) : null
    }
    case 'ttft3': return a.first_token[0]
    case 'ttft15': return a.first_token[1]
    case 'ttft150': return a.first_token[2]
    case 'recent': return a.last_used ? Date.parse(a.last_used) : null
    case 'expires': return a.expires ? Date.parse(a.expires) : null
    case 'errors': return eventCounts.value.get(a.id) || 0
  }
}
const sorted = computed(() => filtered.value.map(account => ({ account, value: sortValue(account) })).sort((a, b) => {
  if (a.value == null || b.value == null) return Number(a.value == null) - Number(b.value == null) || a.account.id - b.account.id
  const diff = typeof a.value === 'string' ? collator.compare(a.value, String(b.value)) : a.value - Number(b.value)
  return (desc.value ? -diff : diff) || a.account.id - b.account.id
}).map(item => item.account))
function reset() {
  riskOnly.value = false
  cprOnly.value = false
  sortKey.value = 'id'
  desc.value = false
  query.value = plan.value = status.value = grade.value = ''
  group.value = 0
}
function showLinked(id: number) {
  reset()
  query.value = '#' + id
  void refresh(true)
}
const pages = computed(() => Math.max(1, Math.ceil(filtered.value.length / pageSize)))
const rows = computed(() => sorted.value.slice((page.value - 1) * pageSize, page.value * pageSize))
watch([query, cprOnly, riskOnly, group, plan, status, grade, sortKey, desc], () => { page.value = 1 })
watch(pages, n => { page.value = Math.min(page.value, n) })
const available = computed(() => filtered.value.filter(a => !a.unavailable))
const covered = computed(() => filtered.value.filter(a => a.rules.some(r => r.enabled)).length)
const paid = computed(() => filtered.value.filter(isPaid))
const plus = computed(() => paid.value.filter(a => /^plus/i.test(planLabel(a.plan))).length)
const pro = computed(() => paid.value.filter(a => /^pro/i.test(planLabel(a.plan))).length)
const occupancy = computed(() => {
  const pool = allCapacity.value ? filtered.value : available.value
  const complete = pool.every(a => load.value[a.id])
  return {
    active: complete ? pool.reduce((n, a) => n + load.value[a.id].active, 0) : '—',
    waiting: complete ? pool.reduce((n, a) => n + load.value[a.id].waiting, 0) : '—',
    limit: pool.reduce((n, a) => n + a.limit, 0)
  }
})

const errorAccount = ref<number | null>(null)
const names = computed(() => new Map(filtered.value.map(a => [a.id, a.name])))
const events = computed(() => (snapshot.value?.errors ?? []).filter(e => names.value.has(e.account_id)))
const eventCounts = computed(() => {
  const values = new Map<number, number>()
  for (const e of events.value) values.set(e.account_id, (values.get(e.account_id) ?? 0) + e.overloaded + e.other)
  return values
})
const summary = computed(() => events.value.reduce((v, e) => ({
  total: v.total + e.overloaded + e.other, overloaded: v.overloaded + e.overloaded, recovered: v.recovered + e.recovered
}), { total: 0, overloaded: 0, recovered: 0 }))
function openErrors(id = 0) {
  errorAccount.value = id
}
const dialogErrors = computed(() => events.value.filter(e => !errorAccount.value || e.account_id === errorAccount.value)
  .sort((a, b) => (b.overloaded + b.other) - (a.overloaded + a.other)))

const budgetOpen = ref(false)
const budgetFields = ['full', 'capped', 'left', 'cappedLeft'] as const
const budgets = ref(new Map<string, number>())
const budgetKey = (p: string) => 'account-monitor:week:' + p
watch(plans, list => {
  for (const p of list) {
    const value = Number(localStorage.getItem(budgetKey(p)))
    if (value > 0 && Number.isFinite(value)) budgets.value.set(p, value)
  }
})
function saveBudget(p: string, e: Event) {
  const amount = (e.target as HTMLInputElement).valueAsNumber
  if (amount > 0 && Number.isFinite(amount)) {
    budgets.value.set(p, amount)
    localStorage.setItem(budgetKey(p), String(amount))
  } else {
    budgets.value.delete(p)
    localStorage.removeItem(budgetKey(p))
  }
}
const estimate = computed(() => {
  const value = { full: 0, capped: 0, left: 0, cappedLeft: 0, n: 0 }
  for (const a of available.value) {
    if (a.cpr_quota) continue
    const budget = budgets.value.get(a.plan) ?? snapshot.value?.budgets?.[a.plan]
    if (!budget || a.used_7d == null) continue
    value.n++
    value.full += budget
    value.capped += budget * a.limit_7d
    value.left += budget * Math.max(0, 1 - a.used_7d)
    value.cappedLeft += budget * Math.max(0, a.limit_7d - a.used_7d)
  }
  return value
})
const money = (n: number) => estimate.value.n ? '$' + n.toFixed(2) : '—'
const seconds = (ms: number | null) => ms == null ? '—' : (ms / 1000).toFixed(2) + 's'
</script>

<style scoped>
.metric { @apply my-1 block text-2xl font-semibold tabular-nums; }
.muted { @apply text-xs leading-5 text-gray-500 dark:text-dark-300; }
.link { @apply text-xs font-medium text-primary-700 hover:underline dark:text-primary-400; }
button:disabled { @apply cursor-not-allowed opacity-50; }
th, td { @apply px-3 py-3; }
.monitor-tools select { width: auto; max-width: 12rem; }
.monitor-tools input { width: auto; }
.monitor-table th { @apply sticky top-0 z-10 bg-white dark:bg-dark-900; }
.monitor-table td { @apply bg-white dark:bg-dark-900; }
.monitor-table tbody tr:hover td { @apply bg-gray-50 dark:bg-dark-800; }
.monitor-table td:nth-child(4) { overflow-wrap: anywhere; }
.link[aria-pressed=true] { @apply rounded bg-primary-100 px-2 text-primary-800; }
@media (min-width: 1024px) {
  .monitor-table tr > :first-child { position: sticky; left: 0; }
  .monitor-table tr > :last-child { position: sticky; right: 0; }
  .monitor-table td:first-child, .monitor-table td:last-child { z-index: 1; }
  .monitor-table th:first-child, .monitor-table th:last-child { z-index: 11; }
}
th { @apply whitespace-nowrap text-xs font-semibold text-gray-500 dark:text-dark-300; }
</style>
