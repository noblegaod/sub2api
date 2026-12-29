<template>
  <div class="flex flex-wrap gap-2">
    <button v-for="key in tabs" :key="key" class="btn btn-secondary" :disabled="busy" @click="open(key)">{{ m(key) }}</button>
  </div>
  <BaseDialog :show="!!tab" :title="tab ? m(tab) : ''" width="wide" @close="tab = null">
    <div class="monitor-ops space-y-4">
      <p v-if="notice" role="status" class="text-sm font-medium text-primary-600">{{ notice }}</p>
      <p v-if="failure" role="alert" class="text-sm text-rose-600">{{ failure }}</p>
      <p v-if="busy" role="status">{{ m('loading') }}</p>
      <fieldset v-if="tab" class="min-w-0 space-y-4" :disabled="busy">
        <template v-if="tab === 'analysis'">
          <form class="flex flex-wrap gap-2" @submit.prevent="query">
            <select v-model="accountID" class="input" :aria-label="m('account')">
              <option :value="0">{{ m('all') }}</option>
              <option v-for="a in accounts" :key="a.id" :value="a.id">#{{ a.id }} {{ a.name }}</option>
            </select>
            <select v-model="period" class="input" :aria-label="m('window')">
              <option v-for="w in ['5m','1h','24h','7d','30d']" :key="w">{{ w }}</option>
            </select>
            <select v-model="dimension" class="input" :aria-label="m('groups')">
              <option v-for="d in ['account','user','key','model','proxy','size','concurrency','inFlight']" :key="d" :value="d">{{ m(d) }}</option>
            </select>
            <button class="btn btn-primary">{{ m('query') }}</button>
          </form>
          <p class="hint">{{ m('scope') }}</p>
          <template v-if="analysis">
            <p class="hint">{{ m('sync') }} {{ date(analysis.synced_at) }} <strong v-if="analysis.pending" class="text-amber-600">{{ m('pending') }}</strong></p>
            <div class="grid grid-cols-2 gap-2 md:grid-cols-4">
              <div v-for="k in totals" :key="k" class="rounded-xl bg-gray-50 p-3 dark:bg-dark-800">
                <p class="hint">{{ m(k) }}</p>
                <strong class="text-xl tabular-nums">{{ analysis.summary[k] }}</strong>
              </div>
            </div>
            <div class="flex flex-wrap gap-2">
              <button v-for="k in breakdowns" :key="k" class="btn" :class="k === breakdown ? 'btn-primary' : 'btn-secondary'" @click="breakdown = k">{{ m(k) }}</button>
            </div>
            <div v-if="breakdown === 'events'" class="scroll">
              <table>
                <thead><tr><th v-for="k in ['date','outcome','account','model','user','key','proxy','size','concurrency','inFlight','duration','attempts']" :key="k">{{ m(k) }}</th><th>HTTP</th><th>Request ID</th></tr></thead>
                <tbody>
                  <tr v-for="e in analysis.events" :key="e.error_id">
                    <td>{{ date(e.occurred_at) }}</td><td>{{ m(e.outcome) }} {{ e.overloaded ? '· '+m('overloaded') : '' }}</td>
                    <td>#{{ e.account_id }}</td><td>{{ e.model || '—' }}</td><td>{{ e.user_id ?? '—' }}</td><td>{{ e.api_key_id ?? '—' }}</td>
                    <td>{{ e.proxy_id ?? '—' }}</td><td>{{ e.body_bytes != null ? e.body_bytes+' B' : '—' }}</td><td>{{ e.key_limit ?? '—' }}</td><td>{{ e.gateway_in_flight ?? '—' }}</td>
                    <td>{{ e.duration_ms ?? '—' }}</td><td>{{ e.attempts ?? '—' }}</td><td>{{ e.status ?? '—' }}</td><td class="select-all font-mono">{{ e.request_id || '—' }}</td>
                  </tr>
                </tbody>
              </table>
            </div>
            <div v-else class="scroll">
              <table>
                <thead><tr><th>{{ breakdown === 'groups' ? m(appliedDimension) : m('date') }}</th><th>{{ m('total') }}</th><th>{{ m('recovered') }}</th><th>{{ m('failed') }}</th><th>{{ m('unknown') }}</th><th>{{ m('rate') }}</th><th v-if="breakdown === 'groups'">{{ m('duration') }}</th></tr></thead>
                <tbody>
                  <tr v-for="(g, i) in analysis[breakdown]" :key="i">
                    <td>{{ g.day || g.label || date(g.at) }}</td>
                    <td>{{ g.total }} <meter :value="g.total" :max="peak" /></td>
                    <td class="text-emerald-600">{{ g.recovered }}</td><td class="text-rose-600">{{ g.failed }}</td><td>{{ g.total-g.failed-g.recovered }}</td>
                    <td>{{ (100*g.recovered/g.total).toFixed(1) }}%</td><td v-if="breakdown === 'groups'">{{ g.duration ?? '—' }}</td>
                  </tr>
                </tbody>
              </table>
            </div>
            <p v-if="!analysis[breakdown].length" class="hint">{{ m('noData') }}</p>
          </template>
        </template>
        <template v-if="tab === 'control' && settings && policy">
          <form class="space-y-4" @submit.prevent="save">
            <label class="flex items-center gap-2 font-semibold"><input v-model="policy.enabled" type="checkbox" />{{ m('enable') }}</label>
            <p class="hint">{{ m('limits') }}</p>
            <label class="flex items-center gap-2"><input v-model="policy.health_guard" :disabled="!policy.enabled" type="checkbox" />{{ m('healthGuard') }}</label>
            <p class="hint">{{ m('healthGuardHint') }}</p>
            <div class="grid grid-cols-2 gap-3 md:grid-cols-3">
              <label v-for="[key, min, max] in fields" :key="key" class="text-sm">
                {{ m(key) }} <input v-model.number="policy[key]" type="number" required :min="min" :max="max" class="input mt-1" />
              </label>
            </div>
            <p class="hint">{{ m('rules') }}</p>
            <div class="scroll max-h-52">
              <label v-for="r in eligible" :key="r.id" class="flex items-center gap-2 py-1.5">
                <input v-model="policy.plans" type="checkbox" :value="r.id" :disabled="!policy.plans.includes(r.id) && selectedAccounts.has(r.account)" />{{ r.name }}
              </label>
              <p v-if="!eligible.length">{{ m('noData') }}</p>
              <label v-for="id in invalidPlans" :key="id"><input v-model="policy.plans" type="checkbox" :value="id" /> #{{ id }} · {{ m('unknown') }}</label>
            </div>
            <strong>{{ m('budgets') }}</strong>
            <div class="grid grid-cols-2 gap-2 md:grid-cols-3">
              <label v-for="tier in tiers" :key="tier">{{ tier }}<input v-model.number="policy.budgets[tier]" class="input mt-1" type="number" step="any" min="0" max="1000000000" /></label>
            </div>
            <div class="grid gap-3 sm:grid-cols-2">
              <label>{{ m('webhook') }}
                <select v-model="policy.webhook" class="input mt-1">
                  <option value="">{{ m('off') }}</option>
                  <option v-for="bot in settings.robots" :key="bot.id" :value="bot.id">{{ bot.name }}</option>
                </select>
              </label>
              <label>{{ m('hour') }}<input v-model.number="policy.hour" class="input mt-1" type="number" min="0" max="23" required /></label>
            </div>
            <p class="hint">{{ m('robotHint') }}</p>
            <button class="btn btn-primary">{{ m('save') }}</button>
          </form>
          <div v-if="settings.activity.guards.length" class="scroll">
            <table>
              <thead><tr><th>{{ m('account') }}</th><th>{{ m('phase') }}</th><th>{{ m('cap') }}</th></tr></thead>
              <tbody><tr v-for="g in settings.activity.guards" :key="g.account_id"><td>#{{ g.account_id }}</td><td>{{ phase(g.phase) }}</td><td>{{ g.cap ?? '—' }}</td></tr></tbody>
            </table>
          </div>
          <details>
            <summary>{{ m('actions') }}</summary>
            <div class="scroll"><table><tbody>
              <tr v-for="a in settings.activity.actions" :key="a.id"><td>{{ date(a.created_at) }}</td><td>{{ a.account_id ?? '—' }}</td><td>{{ phase(a.phase) }}</td><td>{{ a.reason === 'health' ? m('healthGuard') : a.reason }}</td></tr>
            </tbody></table></div>
          </details>
          <details>
            <summary>{{ m('delivery') }}</summary>
            <p v-for="d in settings.activity.reports" :key="d.day">{{ d.day }} · {{ m(d.status) }}</p>
          </details>
        </template>
        <template v-if="tab === 'jobs' && settings">
          <p class="hint">{{ m('jobHint') }}</p>
          <div class="flex flex-wrap gap-2">
            <button class="btn btn-secondary" @click="selected = eligible.slice(0,200).map(r => r.id)">{{ m('selectAll') }}</button>
            <button class="btn btn-secondary" @click="selected = []">{{ m('reset') }}</button>
            <button class="btn btn-primary" :disabled="!selected.length || selected.length > 200" @click="jobs(false)">{{ m('enqueue') }} · {{ selected.length }}</button>
            <button class="btn btn-secondary" @click="reload">{{ m('query') }}</button>
          </div>
          <div class="scroll">
            <label v-for="r in eligible" :key="r.id" class="flex items-center gap-2 py-2"><input v-model="selected" type="checkbox" :value="r.id" />{{ r.name }}</label>
            <p v-if="!eligible.length">{{ m('noData') }}</p>
          </div>
          <div class="scroll">
            <table><tbody>
              <tr v-for="j in settings.activity.jobs" :key="j.plan_id"><td>#{{ j.plan_id }}</td><td>{{ j.source }}</td><td>{{ date(j.queued_at) }}</td>
                <td>{{ j.dispatched_at ? m('dispatched') : m('waiting') }}</td><td><button v-if="!j.dispatched_at" class="btn btn-secondary" @click="jobs(true,j.plan_id)">{{ m('cancel') }}</button></td>
              </tr>
            </tbody></table>
          </div>
        </template>
        <template v-if="tab === 'history'">
          <select v-model="planID" class="input" :aria-label="m('history')" @change="history">
            <option v-for="r in rules" :key="r.id" :value="r.id">{{ r.name }}</option>
          </select>
          <p class="hint">{{ m('segments') }}</p>
          <template v-if="timeline">
            <strong>{{ m(timeline.advice === 'upgrade' ? 'recommend' : timeline.advice) }} · {{ m('rounds') }} {{ timeline.count }}</strong>
            <div class="scroll"><table>
              <thead><tr><th>{{ m('phase') }}</th><th>{{ m('begin') }}</th><th>{{ m('end') }}</th><th>{{ m('rounds') }}</th></tr></thead>
              <tbody>
                <tr v-for="v in timeline.rule.segments" :key="v.start"><td :class="v.state === 'normal' ? 'text-emerald-600' : 'text-rose-600'">{{ m(v.state) }}</td><td>{{ date(v.start) }}</td><td>{{ v.end ? date(v.end) : m('current') }}</td><td>{{ v.rounds }}</td></tr>
              </tbody>
            </table></div>
            <div class="scroll"><table><tbody>
              <tr v-for="r in timeline.rule.rounds" :key="r.id"><td>{{ date(r.at) }}</td><td>{{ t('admin.accountMonitor.' + r.status) }}</td><td>{{ r.passed }}/{{ r.total }}</td></tr>
            </tbody></table></div>
          </template>
          <p v-if="!busy && !timeline?.count" class="hint">{{ m('noData') }}</p>
        </template>
        <template v-if="tab === 'report'">
          <select v-model="offset" class="input" :aria-label="m('date')" @change="readReport">
            <option v-for="n in 31" :key="n" :value="n-1">{{ n === 1 ? m('today') : n === 2 ? m('yesterday') : (n-1)+' '+m('daysAgo') }}</option>
          </select>
          <p class="hint">{{ m('reportHint') }}</p>
          <template v-if="report">
            <div class="whitespace-pre-wrap rounded-xl bg-gray-50 p-4 leading-7 dark:bg-dark-800">{{ report.text }}</div>
            <div class="scroll"><table>
              <thead><tr><th v-for="k in ['provider','health','balance','sync','active','duration','total','recovered','failed']" :key="k">{{ m(k) }}</th></tr></thead>
              <tbody>
                <tr v-for="c in report.channels" :key="c.id">
                  <td>#{{ c.id }} {{ c.provider }} · {{ c.name }}</td><td>{{ c.status || '—' }}</td>
                  <td>{{ c.balance ?? '—' }} {{ c.currency }}</td><td>{{ date(c.observed) }}</td><td>{{ c.active }}/{{ c.accounts }}</td>
                  <td>{{ c.latency?.toFixed(0) ?? '—' }}</td><td>{{ c.errors }}</td><td>{{ c.recovered }}</td><td>{{ c.failed }}</td>
                </tr>
              </tbody>
            </table></div>
            <div class="scroll"><table>
              <thead><tr><th v-for="k in ['provider','requests','income','cost','profit','unpriced']" :key="k">{{ m(k) }}</th></tr></thead>
              <tbody>
                <tr v-for="(r,i) in report.rows" :key="i">
                  <td>{{ r.name }}</td><td>{{ r.requests }}</td><td>{{ r.request_income.toFixed(2) }}</td>
                  <td>{{ r.upstream_cost?.toFixed(2) ?? '—' }}</td><td>{{ r.gross_profit?.toFixed(2) ?? '—' }}</td><td>{{ r.unknown_cost_requests }}</td>
                </tr>
              </tbody>
            </table></div>
          </template>
        </template>
        <template v-if="tab === 'rename'">
          <p class="hint">{{ m('renameHint') }}</p>
          <div class="scroll">
            <label v-for="a in accounts" :key="a.id" class="flex items-center gap-3 py-1.5">
              <input v-model="renameIDs" type="checkbox" :value="a.id" />
              <span class="w-2/5 truncate">#{{ a.id }} {{ a.name }}</span>
              <input v-model.trim="names[a.id]" class="input flex-1" maxlength="100" :disabled="!renameIDs.includes(a.id)" />
            </label>
          </div>
          <button class="btn btn-primary" :disabled="!changes.length" @click="rename">{{ m('rename') }} · {{ changes.length }}</button>
        </template>
      </fieldset>
    </div>
  </BaseDialog>
</template>

<script setup lang="ts">
import { computed, ref, shallowRef } from 'vue'
import { useI18n } from 'vue-i18n'
import BaseDialog from '@/components/common/BaseDialog.vue'
import {
  getMonitorAnalysis, getMonitorHistory, getMonitorReport, getMonitorSettings, monitorJobs, saveMonitorSettings,
  type MonitorAccount, type MonitorAnalysis, type MonitorHistory, type MonitorReport, type MonitorSettings
} from '@/api/admin/accountMonitor'

const props = defineProps<{ accounts: MonitorAccount[] }>()
const emit = defineEmits<{ refresh: [] }>()
const { t } = useI18n()
const m = (k: string) => t('admin.accountMonitor.ops.' + k)
const date = (v?: string) => v ? new Date(v).toLocaleString(undefined, { timeZone: 'Asia/Shanghai', hour12: false }) : '—'
const phase = (v: string) => v === 'policy' ? m('control') : m(v === 'cooldown' ? 'cooldownPhase' : v)
const tabs = ['analysis', 'control', 'history', 'jobs', 'rename', 'report'] as const
type Tab = typeof tabs[number]
const tab = ref<Tab | null>(null)
const busy = ref(false)
const failure = ref('')
const notice = ref('')
const accountID = ref(0)
const period = ref('24h')
const dimension = ref('account')
const appliedDimension = ref('account')
const breakdowns = ['groups', 'trend', 'daily', 'events'] as const
const breakdown = ref<typeof breakdowns[number]>('groups')
const totals = ['total','overloaded','recovered','failed'] as const
const analysis = shallowRef<MonitorAnalysis>()
const peak = computed(() => {
  if (!analysis.value || breakdown.value === 'events') return 1
  return Math.max(1, ...analysis.value[breakdown.value].map(g => g.total))
})
const settings = ref<MonitorSettings>()
const policy = computed(() => settings.value?.policy)
const fields = [
  ['window',1,60],['plus',1,10000],['pro',1,10000],['other',1,10000],['reduce',10,90],['breaker',10,100],
  ['reserve',1,100],['cooldown',2,1440],['retest',5,1440],['fail',1,10],['pass',1,10],
  ['upgrade',1,90],['expiry',1,90],['parallel',1,5]
] as const
const tiers = computed(() => Array.from(new Set([...props.accounts.map(a => a.plan).filter(Boolean), ...Object.keys(policy.value?.budgets ?? {})])))
const rules = computed(() => props.accounts.flatMap(a => a.rules.map(r => ({
  id: r.id, account: a.id, name: '#' + a.id + ' ' + a.name + ' · ' + (r.name || r.model) + ' (#' + r.id + ')'
}))))
const eligible = computed(() => rules.value.filter(r => settings.value?.activity.eligible.includes(r.id)))
const selectedAccounts = computed(() => new Set(eligible.value.filter(r => policy.value?.plans.includes(r.id)).map(r => r.account)))
const invalidPlans = computed(() => policy.value?.plans.filter(id => !eligible.value.some(r => r.id === id)) ?? [])
const planID = ref(0)
const selected = ref<number[]>([])
const timeline = shallowRef<MonitorHistory>()
const offset = ref(1)
const report = shallowRef<MonitorReport>()
const renameIDs = ref<number[]>([])
const names = ref<Record<number,string>>({})
const changes = computed(() => props.accounts.filter(a => renameIDs.value.includes(a.id) && names.value[a.id] && names.value[a.id] !== a.name))

async function perform(action: () => Promise<void>) {
  if (busy.value) return
  failure.value = notice.value = ''
  busy.value = true
  try {
    await action()
  } catch (e) {
    failure.value = e instanceof Error ? m('error') + ' ' + e.message : m('error')
  } finally {
    busy.value = false
  }
}
function open(key: Tab) {
  tab.value = key
  failure.value = notice.value = ''
  switch (key) {
    case 'analysis': return query()
    case 'jobs':
    case 'control':
      selected.value = []
      settings.value = undefined
      return reload()
    case 'history':
      planID.value = rules.value[0]?.id ?? 0
      return history()
    case 'report': return readReport()
    case 'rename':
      renameIDs.value = []
      names.value = Object.fromEntries(props.accounts.map(a => [a.id, a.name]))
  }
}
function query() {
  return perform(async () => {
    analysis.value = undefined
    appliedDimension.value = dimension.value
    analysis.value = await getMonitorAnalysis(period.value, dimension.value, accountID.value)
  })
}
function reload() {
  return perform(async () => { settings.value = await getMonitorSettings() })
}
function save() {
  return perform(async () => {
    const p = policy.value!
    const budgets = Object.fromEntries(Object.entries(p.budgets).filter(([,v]) => v > 0))
    await saveMonitorSettings({ ...p, budgets })
    p.revision++
    notice.value = m('saved')
    emit('refresh')
  })
}
function jobs(cancel: boolean, id?: number) {
  if (!cancel && !window.confirm(m('confirm'))) return
  return perform(async () => {
    const result = await monitorJobs(id ? [id] : selected.value, cancel)
    notice.value = m('changed') + ': ' + result.count
    selected.value = []
    settings.value = await getMonitorSettings()
  })
}
function history() {
  return perform(async () => {
    timeline.value = undefined
    if (planID.value) timeline.value = await getMonitorHistory(planID.value)
  })
}
function readReport() {
  return perform(async () => {
    report.value = undefined
    report.value = await getMonitorReport(offset.value)
  })
}
function rename() {
  if (!window.confirm(m('renameConfirm'))) return
  return perform(async () => {
    const { update } = await import('@/api/admin/accounts')
    let done = 0
    try {
      for (const a of changes.value) {
        await update(a.id, { name: names.value[a.id] })
        renameIDs.value = renameIDs.value.filter(id => id !== a.id)
        done++
      }
    } finally {
      notice.value = m('rename') + ': ' + done
      if (done) emit('refresh')
    }
  })
}
</script>

<style scoped>
.monitor-ops .scroll { max-height: 42vh; overflow: auto; }
.monitor-ops .hint { font-size: .875rem; line-height: 1.6; opacity: .8; }
.monitor-ops table { width: 100%; font-size: .875rem; white-space: nowrap; font-variant-numeric: tabular-nums; }
.monitor-ops th, .monitor-ops td { padding: .625rem .75rem; border-bottom: 1px solid #94a3b833; text-align: left; }
.monitor-ops select { width: auto; max-width: 100%; }
.monitor-ops summary { cursor: pointer; font-weight: 600; }
.monitor-ops meter { margin-inline-start: .5rem; }
</style>
