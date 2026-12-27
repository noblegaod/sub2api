import type { MonitorRule } from '@/api/admin/accountMonitor'

export function qualityStats(rules: MonitorRule[]) {
  let bad = 0
  let valid = 0
  let excluded = 0
  for (const rule of rules) {
    if (!rule.enabled) continue
    for (const round of rule.rounds) {
      if (round.status === 'degraded') bad++
      if (round.status === 'normal' || round.status === 'degraded') valid++
      else excluded++
    }
  }
  const rate = valid ? bad / valid : null
  return { bad, valid, excluded, rate, label: rate == null ? '—' : Math.round(rate * 1000) / 10 + '%' }
}
