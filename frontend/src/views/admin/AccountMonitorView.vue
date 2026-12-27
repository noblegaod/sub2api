<template>
  <AppLayout>
    <div class="min-w-0 space-y-3 text-gray-800 dark:text-gray-100">
      <SmartOpsPageHeader :title="m('title')" :description="m('description')">
        <template #actions>
          <button class="btn btn-secondary" @click="editor = {}">{{ m('settings') }}</button>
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
        <button class="card p-4 text-left hover:ring-1 hover:ring-primary-500" :title="m('rateHelp')" @click="sortKey = 'rate'; desc = true">
          <span class="muted">{{ m('rate') }} · {{ m('history') }} ↓</span>
          <strong class="metric" :class="overall.bad ? 'text-rose-600' : ''">{{ overall.label }}</strong>
          <span class="muted">{{ m('degraded') }} {{ overall.bad }}/{{ overall.valid }} · {{ m('excluded') }} {{ overall.excluded }}</span>
        </button>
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
            <option v-for="p in plans" :key="p" :value="p">{{ p }}</option>
          </select>
          <select v-model="status" class="input w-auto" :aria-label="m('statuses')">
            <option value="">{{ m('statuses') }}</option>
            <option v-for="s in ['available','unavailable','expiring','expired','quota','paused','limited','overload']" :key="s" :value="s">{{ m(s) }}</option>
          </select>
          <select v-model="grade" class="input w-auto" :aria-label="m('results')">
            <option value="">{{ m('results') }}</option>
            <option v-for="s in ['normal','degraded','anyBad','pending','limited','error','unknown','untested','noRule']" :key="s" :value="s">{{ m(s) }}</option>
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
          <span v-if="snapshot" class="ml-auto" :title="m('snapshotTip')">{{ m('snapshot') }} · {{ date(snapshot.as_of) }}</span>
        </div>
        <div class="monitor-table max-h-[72vh] overflow-auto">
          <table class="w-full text-left text-sm">
            <thead><tr>
              <th>{{ m('account') }}</th>
              <th>{{ m('load') }}</th>
              <th>{{ m('used') }}</th>
              <th :title="m('stateTip')">{{ m('history') }} · <button class="link" :title="m('rateHelp')" @click="desc = sortKey !== 'rate' || !desc; sortKey = 'rate'">{{ m('rate') }} {{ sortKey === 'rate' ? (desc ? '↓' : '↑') : '↕' }}</button></th>
              <th>{{ m('ttft') }}</th>
              <th>{{ m('actions') }}</th>
            </tr></thead>
            <tbody>
              <tr v-for="a in rows" :key="a.id" class="border-t border-gray-100 dark:border-dark-700">
                <td class="min-w-48 max-w-64">
                  <button class="break-all text-left font-semibold hover:text-primary-600" @click="detail = a.id">{{ a.name }}</button>
                  <p class="muted mt-1">#{{ a.id }} · {{ a.cpr_quota ? 'CPR' : a.type }} · {{ a.plan || '—' }}</p>
                  <p v-if="a.expires" class="muted">{{ m('expires') }} {{ date(a.expires) }} <strong v-if="Date.parse(a.expires) > Date.now() && Date.parse(a.expires) - Date.now() <= (snapshot?.expiry ?? 7) * 86400000" class="text-orange-600">{{ m('ops.endSoon') }}</strong></p>
                  <div class="mt-2 flex flex-wrap gap-1">
                    <span v-for="g in a.groups" :key="g.id" class="rounded bg-primary-50 px-1.5 text-xs text-primary-700 dark:bg-primary-950 dark:text-primary-300">{{ g.name }}</span>
                  </div>
                </td>
                <td class="whitespace-nowrap">
                  <span :class="a.unavailable ? 'text-amber-600' : 'text-emerald-600'">{{ m(a.unavailable || 'available') }}</span>
                  <p v-if="a.guard" class="text-xs text-amber-600">{{ m('ops.' + (a.guard === 'cooldown' ? 'cooldownPhase' : a.guard)) }}</p>
                  <p class="mt-1 tabular-nums">{{ load[a.id]?.active ?? '—' }} / {{ a.limit }}</p>
                  <p v-if="load[a.id]?.waiting" class="text-xs text-violet-600">{{ m('queue') }} {{ load[a.id].waiting }}</p>
                </td>
                <td class="min-w-44">
                  <div v-for="w in windows" :key="w" :title="a[`reset_${w}`] ? m('resets') + ' · ' + date(a[`reset_${w}`]!) : ''" class="my-2 flex items-center gap-2 text-xs tabular-nums">
                    <span>{{ w }}</span>
                    <template v-if="a[`used_${w}`] != null">
                      <div class="relative h-1.5 flex-1 rounded bg-gray-100 dark:bg-dark-600" :title="m('threshold') + ' ' + percent(a[`limit_${w}`])">
                        <div class="h-full rounded" :class="(a[`used_${w}`] ?? 0) >= a[`limit_${w}`] ? 'bg-rose-500' : 'bg-teal-500'" :style="{ width: percent(Math.min(1, a[`used_${w}`] ?? 0)) }" />
                        <i class="absolute -top-1 h-3.5 w-0.5 bg-gray-500" :style="{ left: percent(a[`limit_${w}`]) }" />
                      </div>
                      {{ percent(a[`used_${w}`] ?? 0) }}
                    </template>
                    <span v-else class="muted">{{ m(a.cpr_quota === 'ok' ? 'notProvided' : 'unmeasured') }}</span>
                  </div>
                  <p v-if="a.cpr_quota" class="muted" :title="m('syncTime')">CPR · {{ a.cpr_quota === 'ok' ? date(a.quota_at!) : m('cpr_' + a.cpr_quota) }}</p>
                </td>
                <td class="min-w-80">
                  <button v-if="!a.rules.length" class="link" @click="editor = { account: a }">{{ m('noRule') }} · {{ m('settings') }}</button>
                  <div v-for="rule in a.rules" :key="rule.id" class="my-2 space-y-1.5">
                    <div class="flex items-center gap-2 text-xs">
                      <button @click="editor = { account: a, planId: rule.id }"
                        class="min-w-0 flex-1 break-words text-left font-semibold hover:text-primary-600" :title="ruleName(rule)">{{ ruleName(rule) }}</button>
                      <span class="shrink-0 rounded px-1.5 py-0.5" :class="ruleState(rule) === 'degraded' ? 'bg-rose-100 text-rose-800' : ruleState(rule) === 'normal' ? 'bg-emerald-100 text-emerald-800' : 'bg-gray-100 text-gray-700'" :title="m('stateTip')">{{ m(ruleState(rule)) }}</span>
                      <button v-if="rule.enabled" class="link ml-auto" :disabled="!!running" @click="run(rule)">{{ m('run') }}</button>
                    </div>
                    <div v-if="rule.enabled" class="flex flex-wrap items-center gap-x-3 text-xs tabular-nums" :title="m('rateHelp')">
                      <span :class="history[rule.id].bad ? 'font-semibold text-rose-600 dark:text-rose-400' : ''">{{ m('rate') }} {{ history[rule.id].label }} · {{ history[rule.id].bad }}/{{ history[rule.id].valid }}</span>
                      <span v-if="history[rule.id].excluded" class="muted">{{ m('excluded') }} {{ history[rule.id].excluded }}</span>
                      <button v-if="history[rule.id].last" class="link ml-auto" @click="showRound(rule, history[rule.id].last!)">{{ m('lastBad') }} ↗</button>
                    </div>
                    <div class="rounds">
                      <button v-for="r in rule.rounds" :key="r.id" class="rounded-sm hover:ring-2 hover:ring-gray-400"
                        :class="colors[r.status]" :title="roundLabel(r)" :aria-label="roundLabel(r)" @click="showRound(rule, r)" />
                      <i v-for="n in 30 - rule.rounds.length" :key="'empty'+n" class="rounded-sm bg-gray-100 dark:bg-dark-600" />
                    </div>
                    <div class="muted flex flex-wrap gap-x-2">
                      <span v-for="s in rule.segments?.slice(-3)" :key="s.start" :class="s.state === 'normal' ? 'text-emerald-600' : 'text-rose-500'" :title="date(s.start) + ' → ' + date(s.end || s.last)">{{ m(s.state) }} {{ duration(s.start, s.end || s.last) }}</span>
                      <span v-if="rule.pending">{{ m('pending') }} {{ rule.pending.rounds }}/{{ rule.pending.need }}</span>
                      <span v-if="rule.enabled && rule.next">{{ m('next') }} {{ date(rule.next) }}</span>
                    </div>
                  </div>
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
                  <RouterLink class="link block" :to="{ path: '/admin/accounts', query: { monitor_edit: a.id } }">{{ m('editAccount') }}</RouterLink>
                  <RouterLink class="link my-2 block" :to="{ path: '/admin/accounts', query: { monitor_test: a.id } }">{{ m('testAccount') }}</RouterLink>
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
      <AccountQualityView v-if="editor" :inline-editor="editor" @editor-close="closeEditor" />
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
          {{ p }}
          <input class="input max-w-44" type="number" min="0" step="any" :value="budgets.get(p) ?? snapshot?.budgets?.[p]" @change="saveBudget(p, $event)" />
        </label>
        <div class="mt-4 grid grid-cols-2 gap-3">
          <span v-for="k in budgetFields" :key="k">{{ m(k) }} · {{ money(estimate[k]) }}</span>
        </div>
      </BaseDialog>
      <BaseDialog :show="!!selected" :title="m('detail')" @close="closeRound">
        <template v-if="selected">
          <p class="mb-3 text-sm">{{ roundLabel(selected.round) }} · {{ ruleName(selected.rule) }}</p>
          <select v-if="selected.round.results.length > 1" v-model="resultID" class="input mb-3" :aria-label="m('detail')" @change="readResult">
            <option v-for="id in selected.round.results" :key="id" :value="id">#{{ id }}</option>
          </select>
          <template v-if="result">
            <p class="muted">{{ result.pelican_config?.model_id || selected.rule.model }} · {{ result.status }} · {{ result.latency_ms }} ms · {{ result.quality_action }}</p>
            <p v-if="selected.rule.kind === 'state_probe'" class="muted">{{ m('probeHint') }}</p>
            <p class="my-2 break-words text-sm"><strong>{{ m('judge') }} · </strong>{{ result.quality_judgment?.reason || result.error_message || m(selected.round.status) }}</p>
            <strong class="text-sm">{{ m('answer') }}</strong>
            <pre class="mt-3 whitespace-pre-wrap break-words rounded-lg bg-gray-50 p-3 text-sm dark:bg-dark-800">{{ result.response_text || '—' }}</pre>
          </template>
          <p v-else>{{ m(resultFailed ? 'resultError' : 'loading') }}</p>
        </template>
      </BaseDialog>
    </div>
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, defineAsyncComponent, onMounted, onUnmounted, ref, shallowRef, watch } from 'vue'
import { useRoute } from 'vue-router'
import { qualityStats } from '@/utils/accountMonitor'
import { useI18n } from 'vue-i18n'
import AppLayout from '@/components/layout/AppLayout.vue'
import AccountMonitorOps from './AccountMonitorOps.vue'
import SmartOpsPageHeader from '@/components/admin/operations/SmartOpsPageHeader.vue'
import AccountLifecycleDetailModal from '@/components/account/AccountLifecycleDetailModal.vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import { useAppStore } from '@/stores'
import { getMonitorLoad, getMonitorSnapshot, type MonitorLoad, type MonitorSnapshot, type MonitorAccount, type MonitorRule, type MonitorRound, type RoundState } from '@/api/admin/accountMonitor'
import { getResult } from '@/api/admin/scheduledTests'
import { runQualityPlan } from '@/api/admin/accountQuality'
import type { ScheduledTestResult } from '@/types'

const { t } = useI18n()
const m = (key: string) => t('admin.accountMonitor.' + key)
const app = useAppStore()
const windows = ['5h', '7d'] as const
const roundStates: RoundState[] = ['normal', 'degraded', 'limited', 'error', 'unknown']
const colors = { normal: 'bg-emerald-500', degraded: 'bg-rose-500', limited: 'bg-amber-400', error: 'bg-slate-500', unknown: 'bg-violet-400' }
const AccountQualityView = defineAsyncComponent(() => import('./AccountQualityView.vue'))
const editor = shallowRef<{ account?: MonitorAccount; planId?: number }>()
function closeEditor(message: string) {
  editor.value = undefined
  if (message) app.showError(message)
  nextHistory = 0
  void refresh(true)
}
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
const cprCount = computed(() => accounts.value.filter(a => a.cpr_quota).length)
const history = computed(() => Object.fromEntries(accounts.value.flatMap(a => a.rules.map(r =>
  [r.id, { ...qualityStats([r]), last: r.rounds.find(v => v.status === 'degraded') }] as const
))))
const withBad = computed(() => accounts.value.filter(a => qualityStats(a.rules).bad).length)
const overall = computed(() => qualityStats(filtered.value.flatMap(a => a.rules)))
const group = ref(0)
const plan = ref('')
const status = ref('')
const grade = ref('')
const allCapacity = ref(false)
const detail = ref<number | null>(null)
const page = ref(1)
const pageSize = 20
const isPaid = (a: MonitorAccount) => /^(plus|pro|team|business|enterprise|edu|go)(?:$|[ _\d-])/i.test(a.plan)
const questionNames: Record<string, string> = {
  candy: 'qualityOps.questionCandy', ciallo: 'qualityOps.ciallo.title',
  random_reasoning: 'qualityOps.questionRandom', state_probe: 'qualityOps.questionStateProbe'
}
function ruleName(rule: MonitorRule) {
  const key = questionNames[rule.kind]
  const question = rule.name || (key ? t(key) : rule.kind)
  return [question, rule.channel, rule.models.join(' / ') || rule.model].filter(Boolean).join(' · ') || '#' + rule.id
}
function ruleState(rule: MonitorRule) {
  if (!rule.enabled) return 'disabled'
  const latest = rule.rounds[0]?.status
  if (latest === 'degraded' && rule.pending) return 'pending'
  return latest ?? 'untested'
}
function matchesGrade(a: MonitorAccount) {
  if (!grade.value) return true
  const enabled = a.rules.filter(r => r.enabled)
  if (grade.value === 'anyBad') return qualityStats(enabled).bad > 0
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
  (!cprOnly.value || a.cpr_quota) &&
  (/^#\d+$/.test(query.value) ? query.value === '#' + a.id : !query.value || [a.name, '#' + a.id, ...a.rules.map(ruleName)].some(text => text.toLowerCase().includes(query.value.toLowerCase()))) &&
  (!group.value || a.groups.some(g => g.id === group.value)) &&
  (!plan.value || (plan.value === ':paid' ? isPaid(a) : plan.value === a.plan)) &&
  matchesStatus(a) && matchesGrade(a)
))
const sortKeys = ['id', 'account', 'plan', 'available', 'load', 'queue', 'used_5h', 'used_7d', 'rate', 'results', 'ttft3', 'ttft15', 'ttft150', 'recent', 'expires', 'errors'] as const
const sortKey = ref<typeof sortKeys[number]>('id')
const desc = ref(false)
const collator = new Intl.Collator(undefined, { numeric: true, sensitivity: 'base' })
function sortValue(a: MonitorAccount) {
  switch (sortKey.value) {
    case 'id': return a.id
    case 'account': return a.name
    case 'plan': return a.plan || null
    case 'available': return Number(!!a.unavailable)
    case 'load': return load.value[a.id]?.active
    case 'queue': return load.value[a.id]?.waiting
    case 'used_5h': return a.used_5h
    case 'used_7d': return a.used_7d
    case 'rate': return qualityStats(a.rules).rate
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
  cprOnly.value = false
  sortKey.value = 'id'
  desc.value = false
  query.value = plan.value = status.value = grade.value = ''
  group.value = 0
}
const pages = computed(() => Math.max(1, Math.ceil(filtered.value.length / pageSize)))
const rows = computed(() => sorted.value.slice((page.value - 1) * pageSize, page.value * pageSize))
watch([query, cprOnly, group, plan, status, grade, sortKey, desc], () => { page.value = 1 })
watch(pages, n => { page.value = Math.min(page.value, n) })
const available = computed(() => filtered.value.filter(a => !a.unavailable))
const covered = computed(() => filtered.value.filter(a => a.rules.some(r => r.enabled)).length)
const paid = computed(() => filtered.value.filter(isPaid))
const plus = computed(() => paid.value.filter(a => /^plus/i.test(a.plan)).length)
const pro = computed(() => paid.value.filter(a => /^pro/i.test(a.plan)).length)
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
const percent = (n: number) => Math.round(n * 1000) / 10 + '%'
const seconds = (ms: number | null) => ms == null ? '—' : (ms / 1000).toFixed(2) + 's'
const date = (raw: string | null) => raw ? new Date(raw).toLocaleString([], { month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit' }) : '—'
function duration(start: string, end: string) {
  const mins = Math.floor((Date.parse(end) - Date.parse(start)) / 60000)
  if (mins >= 1440) return Math.floor(mins / 1440) + m('day')
  if (mins >= 60) return Math.floor(mins / 60) + m('hour')
  return (mins > 0 ? mins : '<1') + m('minute')
}

const running = ref(0)
async function run(rule: MonitorRule) {
  if (running.value || !rule.enabled || !window.confirm(m('confirm'))) return
  running.value = rule.id
  try {
    await runQualityPlan(rule.id)
    app.showSuccess(m('submitted'))
  } catch {
    app.showError(m('runError'))
  } finally {
    running.value = 0
  }
}
const roundLabel = (r: MonitorRound) => date(r.at) + ' · ' + m(r.status) + ' · ' + r.passed + '/' + r.total
const selected = shallowRef<{ rule: MonitorRule; round: MonitorRound }>()
const resultID = ref(0)
const result = shallowRef<ScheduledTestResult>()
const resultFailed = ref(false)
function showRound(rule: MonitorRule, round: MonitorRound) {
  selected.value = { rule, round }
  if (!round.results.length) {
    result.value = undefined
    resultID.value = 0
    resultFailed.value = true
    return
  }
  resultID.value = round.results[0]
  void readResult()
}
function closeRound() {
  selected.value = undefined
  result.value = undefined
  resultID.value = 0
}
async function readResult() {
  if (!selected.value) return
  const id = resultID.value
  resultFailed.value = false
  result.value = undefined
  try {
    const data = await getResult(selected.value.rule.id, id)
    if (resultID.value === id) result.value = data
  } catch {
    if (resultID.value === id) resultFailed.value = true
  }
}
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
.rounds { display: grid; grid-template-columns: repeat(30, minmax(6px, 1fr)); gap: 2px; height: 15px; }
</style>
