import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'
import { createPinia } from 'pinia'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { i18n, loadLocaleMessages } from '@/i18n'
import type { LifecycleErrorScope, OpsErrorLog } from '@/api/admin/ops'
import OpsErrorDetailsModal from '../OpsErrorDetailsModal.vue'
import OpsErrorLogTable from '../OpsErrorLogTable.vue'
import OpsUpstreamReason from '../OpsUpstreamReason.vue'

const api = vi.hoisted(() => ({ listUpstreamErrors: vi.fn(), listRequestErrors: vi.fn() }))
vi.mock('@/api/admin/ops', () => ({ opsAPI: api }))
const scope: LifecycleErrorScope = {
  accountId: 81, accountName: 'Relay A', bucket: '5xx', label: '5xx', count: 27,
  start: '2026-12-28', end: '2026-12-30', lifetime: false
}
const row = {
  id: 29, account_id: 81, status_code: 502, created_at: '2026-12-30T01:02:03Z', message: 'Upstream request failed',
  error_owner: 'provider', phase: 'upstream', model: 'fixture', platform: 'openai',
  upstream_trace: { cpr: true, repeat_count: 25, attempts: 1, code: 'upstream_unavailable', diagnosis: 'connection' }
} as OpsErrorLog
const global = () => ({
  plugins: [createPinia(), i18n],
  stubs: {
    BaseDialog: { props: ['show'], template: '<div v-if="show"><slot /></div>' },
    Pagination: true, IpGeoBatchToolbar: true, IpGeoCell: true, Select: true
  }
})
enableAutoUnmount(afterEach)
beforeAll(async () => {
  await loadLocaleMessages('zh')
  i18n.global.locale.value = 'zh'
})
beforeEach(() => {
  vi.clearAllMocks()
  api.listUpstreamErrors.mockResolvedValue({ items: [row], total: 21 })
  api.listRequestErrors.mockResolvedValue({ items: [], total: 0 })
})

describe('upstream error trace', () => {
  it('keeps account, bucket and calendar dates through expansion and returns to the same page', async () => {
    const w = mount(OpsErrorDetailsModal, { props: { show: true, lifecycle: scope, timeRange: 'custom', errorType: 'upstream' }, global: global() })
    await flushPromises()
    expect(api.listUpstreamErrors).toHaveBeenCalledWith({
      trace_mode: 'grouped', lifecycle_bucket: '5xx', account_id: 81, start_date: '2026-12-28', end_date: '2026-12-30',
      page: 1, page_size: 10, sort_by: 'created_at', sort_order: 'desc'
    })
    w.getComponent(OpsErrorLogTable).vm.$emit('update:page', 2)
    await flushPromises()
    const findButton = (label: string) => w.findAll('button').find(b => b.text().includes(label))!
    await findButton('展开 25 条').trigger('click')
    await flushPromises()
    expect(w.emitted('openErrorDetail')).toBeUndefined()
    expect(api.listUpstreamErrors).toHaveBeenLastCalledWith(expect.objectContaining({
      trace_mode: 'events', repeat_of: 29, page: 1, account_id: 81, lifecycle_bucket: '5xx'
    }))
    await findButton('返回合并列表').trigger('click')
    await flushPromises()
    expect(api.listUpstreamErrors).toHaveBeenLastCalledWith(expect.objectContaining({ trace_mode: 'grouped', page: 2 }))
    await findButton('CPR 与上游通信失败').trigger('click')
    expect(w.emitted('openErrorDetail')).toEqual([[29]])
  })

  it('exposes ungrouped logs for the same account without a default 1h cutoff', async () => {
    const lifetime = { ...scope, lifetime: true, start: '', end: '', bucket: '503' as const }
    const w = mount(OpsErrorDetailsModal, { props: { show: true, timeRange: 'custom', lifecycle: lifetime, errorType: 'upstream' }, global: global() })
    await flushPromises()
    await w.get('input[type=checkbox]').setValue(false)
    await flushPromises()
    const request = api.listUpstreamErrors.mock.lastCall![0]
    expect(request).toMatchObject({ account_id: 81, lifecycle_bucket: '503', lifecycle_all: '1', trace_mode: 'raw' })
    expect(request.time_range).toBeUndefined()
    expect(request.start_date).toBeUndefined()
  })

  it('shows the upstream request ID and diagnostic guidance without copying the event body into the summary', () => {
    const detail = { ...row, upstream_errors: JSON.stringify([{ upstream_request_id: 'req_example', detail: 'private-diagnostic' }]) }
    const w = mount(OpsUpstreamReason, { props: { row, detail }, global: global() })
    expect(w.text()).toContain('req_example')
    expect(w.text()).toContain('出口代理')
    expect(w.text()).not.toContain('private-diagnostic')
  })
})
