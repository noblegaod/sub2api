import type { SessionPage, SessionRow } from '@/api/admin/userSessions'

export type SessionDirectory = Pick<SessionPage, 'channels' | 'account_labels'>

export function accountID(ref: string) {
  return ref.replace(/^CPR:/, '')
}

export function cprLink(ref: string) {
  if (ref.startsWith('CPR:acct_')) {
    return 'https://codex.qidiandev.cn/accounts?cpr_account_id=' + encodeURIComponent(accountID(ref))
  }
}

export function accountName(ref: string, directory: SessionDirectory) {
  if (!ref) return '—'
  if (ref.startsWith('#')) return directory.channels[Number(ref.slice(1))] || ref
  const id = accountID(ref)
  const compact = id.length > 17 ? id.slice(0, 9) + '…' + id.slice(-6) : id
  return directory.account_labels?.[ref] || compact
}

export function actualAccount(row: SessionRow) {
  if (row.cpr) {
    return row.route?.sent === 'sent' && row.route.account ? 'CPR:' + row.route.account : ''
  }
  return row.account && (row.billed || row.outcome === 'success' || row.outcome === 'usage') ? '#' + row.account : ''
}
