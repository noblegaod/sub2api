<template>
  <div class="space-y-2 text-xs" :class="{ compact }" @click.stop>
    <button v-if="!a.rules.length" class="link" @click="$emit('edit')">{{ m('noRule') }} · {{ m('settings') }}</button>
    <div v-for="rule in visibleRules" :key="rule.id" class="space-y-1.5">
      <div class="flex items-center gap-2 text-xs">
        <button @click="$emit('edit', rule.id)"
          class="min-w-0 flex-1 text-left font-semibold hover:text-primary-600" :class="compact ? 'truncate' : 'break-words'" :title="monitorRuleName(rule, t)">{{ compact ? rule.models?.join(' / ') || rule.model || monitorRuleName(rule, t) : monitorRuleName(rule, t) }}</button>
        <span class="shrink-0 rounded px-1.5 py-0.5" :class="ruleState(rule) === 'degraded' ? 'bg-rose-100 text-rose-800' : ruleState(rule) === 'normal' ? 'bg-emerald-100 text-emerald-800' : 'bg-gray-100 text-gray-700'" :title="m('stateTip')">{{ m(ruleState(rule)) }}</span>
        <button v-if="rule.enabled" class="link ml-auto shrink-0" :disabled="!!running" @click="$emit('run', rule)">{{ m('run') }}</button>
      </div>
      <div v-if="rule.enabled" class="flex flex-wrap items-center gap-x-3 text-xs tabular-nums" :title="m(rule.kind === 'state_probe' ? 'probeHint' : 'rateHelp')">
        <span :class="history[rule.id].bad ? 'font-semibold text-rose-600 dark:text-rose-400' : ''"><span v-if="compact">{{ m('recentRounds') }} · </span>{{ m(ruleRateKey(rule)) }} {{ history[rule.id].label }} · {{ history[rule.id].bad }}/{{ history[rule.id].valid }}</span>
        <span v-if="history[rule.id].excluded" class="muted">{{ m('excluded') }} {{ history[rule.id].excluded }}</span>
        <button v-if="history[rule.id].last && !compact" class="link ml-auto" @click="$emit('round', rule, history[rule.id].last!)">{{ m('lastBad') }} ↗</button>
      </div>
      <div :title="m('newest')" class="rounds">
        <button v-for="r in rule.rounds" :key="r.id" class="rounded-sm hover:ring-2 hover:ring-gray-400"
          :class="roundColors[r.status]" :title="roundLabel(r, m)" :aria-label="roundLabel(r, m)" @click="$emit('round', rule, r)" />
        <i v-for="n in Math.max(0, 30 - rule.rounds.length)" :key="'empty'+n" class="rounded-sm bg-gray-100 dark:bg-dark-600" />
      </div>
      <div class="muted flex flex-wrap gap-x-2">
        <span v-for="s in rule.segments?.slice(compact ? -1 : -3)" :key="s.start" :class="s.state === 'normal' ? 'text-emerald-600' : 'text-rose-500'" :title="date(s.start) + ' → ' + date(s.end || s.last)">{{ m(s.state) }} {{ duration(s.start, s.end || s.last) }}</span>
        <span v-if="rule.pending">{{ m('pending') }} {{ rule.pending.rounds }}/{{ rule.pending.need }}</span>
        <span v-if="rule.enabled && rule.next">{{ m('next') }} {{ date(rule.next) }}</span>
      </div>
    </div>
    <button v-if="compact && a.rules.length > 1" class="link" @click="expanded = !expanded">
      {{ expanded ? m('collapseRules') : m('allRules', { count: a.rules.length }) }}
    </button>
  </div>
</template>
<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import type { MonitorAccount, MonitorRule, MonitorRound } from '@/api/admin/accountMonitor'
import { qualityStats, ruleRateKey, ruleState, monitorRuleName, roundColors, monitorDate as date, roundLabel } from '@/utils/accountMonitor'

const props = defineProps<{ account: MonitorAccount; running?: number; compact?: boolean }>()
defineEmits<{ edit: [id?: number]; run: [rule: MonitorRule]; round: [rule: MonitorRule, round: MonitorRound] }>()
const { t } = useI18n()
const m = (key: string, values: Record<string, number> = {}) => t('admin.accountMonitor.' + key, values)
const a = computed(() => props.account)
const expanded = ref(false)
const visibleRules = computed(() => {
  const rules = props.account.rules
  if (!props.compact || expanded.value || rules.length <= 1) return rules
  // 展示最近有异常的启用规则，避免第一条停用规则遮住异常。
  const active = rules.filter(r => r.enabled)
  return [active.find(r => r.rounds[0]?.status === 'degraded') ?? active[0] ?? rules[0]]
})
const history = computed(() => Object.fromEntries(visibleRules.value.map(r =>
  [r.id, { ...qualityStats([r], ruleRateKey(r)), last: r.rounds.find(v => v.status === 'degraded') }] as const
)))
function duration(start: string, end: string) {
  const mins = Math.floor((Date.parse(end) - Date.parse(start)) / 60000)
  if (mins >= 1440) return Math.floor(mins / 1440) + m('day')
  if (mins >= 60) return Math.floor(mins / 60) + m('hour')
  return (mins > 0 ? mins : '<1') + m('minute')
}

</script>

<style scoped>
.muted { @apply text-xs leading-5 text-gray-500 dark:text-dark-300; }
.link { @apply text-xs font-medium text-primary-700 hover:underline dark:text-primary-400; }
button:disabled { @apply cursor-not-allowed opacity-50; }
.rounds { display: grid; grid-template-columns: repeat(30, minmax(0, 1fr)); gap: 2px; height: 15px; }
.compact { width: 17rem; max-width: 100%; }
.compact .rounds { height: 12px; }
.compact .muted { font-size: 11px; line-height: 1.1rem; }
.rounds button:focus-visible { outline: 2px solid currentColor; outline-offset: 1px; }
</style>
