import type { MonitorRule, MonitorRound } from '@/api/admin/accountMonitor'

export function ruleRateKey(rule: MonitorRule) {
  return rule.kind === 'state_probe' ? 'probeRate' : 'rate'
}

export function qualityStats(rules: MonitorRule[], key: 'rate' | 'probeRate') {
  let bad = 0
  let valid = 0
  let excluded = 0
  for (const rule of rules) {
    if (!rule.enabled || ruleRateKey(rule) !== key) continue
    for (const round of rule.rounds) {
      if (round.status === 'degraded') bad++
      if (round.status === 'normal' || round.status === 'degraded') valid++
      else excluded++
    }
  }
  const rate = valid ? bad / valid : null
  return { bad, valid, excluded, rate, label: rate == null ? '—' : Math.round(rate * 1000) / 10 + '%' }
}

const questionNames: Record<string, string> = {
  candy: 'qualityOps.questionCandy', ciallo: 'qualityOps.ciallo.title',
  random_reasoning: 'qualityOps.questionRandom', state_probe: 'qualityOps.questionStateProbe'
}
export function monitorRuleName(rule: MonitorRule, t: (key: string) => string) {
  const key = questionNames[rule.kind]
  const question = rule.name || (key ? t(key) : rule.kind)
  return [question, rule.channel, rule.models.join(' / ') || rule.model].filter(Boolean).join(' · ') || '#' + rule.id
}
export function ruleState(rule: MonitorRule) {
  if (!rule.enabled) return 'disabled'
  const latest = rule.rounds[0]?.status
  if (latest === 'degraded' && rule.pending) return 'pending'
  return latest ?? 'untested'
}

export const roundColors = { normal: 'bg-emerald-500', degraded: 'bg-rose-500', limited: 'bg-amber-400', error: 'bg-slate-500', unknown: 'bg-violet-400' }
export const monitorDate = (raw: string | null) => raw ? new Date(raw).toLocaleString([], { month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit' }) : '—'
export const roundLabel = (r: MonitorRound, m: (key: string) => string) => monitorDate(r.at) + ' · ' + m(r.status) + ' · ' + r.passed + '/' + r.total
