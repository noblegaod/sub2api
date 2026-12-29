import { apiClient } from '../client'

export type RoundState = 'normal' | 'degraded' | 'limited' | 'error' | 'unknown'
export interface MonitorRound {
  id: number
  at: string
  status: RoundState
  passed: number
  total: number
  results: number[]
}

export interface MonitorRule {
  name: string
  channel: string
  models: string[]
  id: number
  model: string
  kind: string
  enabled: boolean
  next: string | null
  rounds: MonitorRound[]
  segments: Array<{ state: 'normal' | 'degraded'; start: string; end?: string; last: string; rounds: number }> | null
  pending?: { state: string; rounds: number; need: number; since: string }
}

export interface MonitorAccount {
  health?: { samples: number; failures: number; score: number }
  activity?: { sessions: number | null; rpm: number }
  cpr_source?: string
  cpr_quota?: 'ok' | 'pool' | 'empty' | 'missing' | 'unavailable' | 'stale' | 'unsupported'
  quota_at?: string
  reset_5h?: string
  reset_7d?: string
  guard?: string
  id: number
  name: string
  plan: string
  type: string
  groups: Array<{ id: number; name: string }>
  limit: number
  unavailable: string
  last_used: string | null
  expires: string | null
  used_5h: number | null
  used_7d: number | null
  limit_5h: number
  limit_7d: number
  first_token: Array<number | null>
  samples: number[]
  rules: MonitorRule[]
}

export interface Monitor503 {
  account_id: number
  user_id: number
  model: string
  overloaded: number
  other: number
  recovered: number
}

export interface MonitorSnapshot {
  budgets?: Record<string, number>
  expiry?: number
  as_of: string
  accounts: MonitorAccount[]
  errors: Monitor503[]
}

export type MonitorLoad = Record<number, { active: number; waiting: number }>

export async function getMonitorSnapshot(signal?: AbortSignal) {
  const { data } = await apiClient.get<MonitorSnapshot>('/admin/account-monitor/dashboard', { signal })
  return data
}

export async function getMonitorLoad() {
  const { data } = await apiClient.get<MonitorLoad>('/admin/account-monitor/live')
  return data
}

export interface MonitorTotals {
  total: number
  failed: number
  recovered: number
  overloaded: number
  duration?: number
  day?: string
  at?: string
  label?: string
}
export interface MonitorAnalysis {
  summary: MonitorTotals
  groups: MonitorTotals[]
  trend: MonitorTotals[]
  daily: MonitorTotals[]
  synced_at?: string
  pending: boolean
  events: Array<{ error_id: number; occurred_at: string; outcome: string; account_id: number; user_id?: number; api_key_id?: number; model?: string; proxy_id?: number; duration_ms?: number; key_limit?: number; gateway_in_flight?: number; body_bytes?: number; request_id?: string; status?: number; attempts?: number; overloaded: boolean }>
}
export interface MonitorPolicy {
  health_guard?: boolean
  revision: number
  plans: number[]
  enabled: boolean
  window: number
  plus: number
  pro: number
  other: number
  reduce: number
  breaker: number
  reserve: number
  cooldown: number
  retest: number
  fail: number
  pass: number
  upgrade: number
  expiry: number
  parallel: number
  budgets: Record<string, number>
  webhook: string
  hour: number
}
export interface MonitorSettings {
  policy: MonitorPolicy
  robots: { id: string; name: string }[]
  activity: {
    eligible: number[]
    guards: Array<{ account_id: number; phase: string; cap?: number; until_at: string }>
    jobs: Array<{ plan_id: number; source: string; queued_at: string; dispatched_at?: string }>
    actions: Array<{ id: number; account_id?: number; phase: string; reason: string; created_at: string }>
    reports: Array<{ day: string; status: string }>
    history_at?: string
  }
}
export interface MonitorHistory {
  rule: MonitorRule
  advice: string
  count: number
}
export interface MonitorReport {
  text: string
  day: string
  total: number
  channels: Array<{ id: number; name: string; provider?: string; balance?: number; currency?: string; observed?: string; status?: string; accounts: number; active: number; latency?: number; errors: number; failed: number; recovered: number }>
  rows: Array<{ name: string; channel_id: number; requests: number; request_income: number; upstream_cost?: number; gross_profit?: number; unknown_cost_requests: number }>
}
const monitorBase = '/admin/account-monitor'
export async function getMonitorAnalysis(window: string, dimension: string, account_id: number) {
  return (await apiClient.get<MonitorAnalysis>(monitorBase + '/analysis', { params: { window, dimension, account_id } })).data
}
export async function getMonitorSettings() {
  return (await apiClient.get<MonitorSettings>(monitorBase + '/settings')).data
}
export async function saveMonitorSettings(policy: MonitorPolicy) {
  await apiClient.put(monitorBase + '/settings', policy)
}
export async function monitorJobs(plans: number[], cancel: boolean) {
  return (await apiClient.post<{ count: number }>(monitorBase + '/jobs', { plans, cancel })).data
}
export async function getMonitorHistory(id: number) {
  return (await apiClient.get<MonitorHistory>(monitorBase + '/history/' + id)).data
}
export async function getMonitorReport(days_ago: number) {
  return (await apiClient.get<MonitorReport>(monitorBase + '/report', { params: { days_ago } })).data
}

export interface CPRLink {
  account_id: string
  name: string
  group: string
  key_id: string
  concurrency: number
  channel_id: number
  channel_name: string
  current_concurrency: number
  group_ids: number[]
  mappings: number
  needs_sync: boolean
  status: string
  schedulable: boolean
}

export async function connectCPR(input: { code: string; apply: boolean; existing_id: number; group_ids: number[]; sync_concurrency: boolean }): Promise<CPRLink> {
  const { data } = await apiClient.post<CPRLink>('/admin/accounts/cpr-link',input)
  return data
}
