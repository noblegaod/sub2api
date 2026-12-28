import { apiClient } from '../client'

export type SessionView = 'users' | 'sessions' | 'access' | 'detail'
export interface SessionQuery {
  view: SessionView
  from: number
  to: number
  user_id?: number
  ref?: string
  account_id?: number
  key_id?: number
  group_id?: number
  search?: string
  model?: string
  result?: string
  sort?: string
  page: number
  page_size: number
}

export interface SessionRow {
  changes?: SessionChange[]
  id: string
  user: number
  key: number
  ref: string
  name: string
  group_name: string
  at: string
  model: string
  ip: string
  client: string
  transport: string
  channel: string
  account: number
  endpoint: string
  outcome: string
  status: number
  reason?: string
  compact: boolean
  billed: boolean
  input: number
  cache: number
  output: number
  cost: number
  first: number | null
  duration: number | null
  queue: number | null
  cpr: boolean
  linked: boolean
  route?: {
    sent: string
    account: string
    count: number
    prior: { index: number; account: string; status: number }[] | null
    outcome: string
    status: number
  }
  dispatches?: { account: number; cpr: boolean; outcome: string; status?: number }[]
}

export type SessionUser = Pick<SessionRow, 'user' | 'name' | 'group_name'>

export interface SessionChange {
  id: string
  at: string
  from: string
  to: string
  from_channel: number
  to_channel: number
  kind: 'between' | 'cprRetry' | 'gatewayRetry'
  status?: number
}

export interface SessionPath {
  channel: number
  cpr: boolean
  account: string
  state?: 'missing' | 'waiting' | 'selected' | 'unknownRoute'
  requests: number
  latest: string
}

export interface SessionGroup {
  change?: SessionChange
  retry_switches: number
  paths?: SessionPath[]
  keys: number[] | null
  ips: string[] | null
  billed: number
  timeouts: number
  latest: SessionRow
  start: string
  requests: number
  historical: number
  unidentified: number
  sessions: number
  errors: number
  switches: number
  compact: number
  retries: number
  cpr: number
  matched: number
  unmatched: number
  input: number
  peak: number
  cache: number
  cost: number
  accounts: string[] | null
  channels: number[] | null
  models: string[] | null
}
export interface SessionPoint {
  id: string
  outcome: string
  at: string
  Input: number
  Cache: number
  Billed: boolean
  Compact: boolean
  Switch: boolean
  Account: string
}
export interface SessionPage {
  changes?: SessionChange[]
  account_labels?: Record<string, string>
  as_of: string
  partial: boolean
  risk_unavailable: boolean
  dropped: number
  summary: SessionGroup
  users: number
  cross: number
  blocked: number
  total: number
  groups: Record<number, string>
  channels: Record<number, string>
  items: SessionGroup[]
  rows: SessionRow[]
  points: SessionPoint[]
}

export async function getUserSessions(params: SessionQuery, signal?: AbortSignal) {
  return (await apiClient.get<SessionPage>('/admin/user-sessions', { params, signal })).data
}
