import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { createPinia } from 'pinia'
import AccountMonitorView from '../AccountMonitorView.vue'
import AccountQualityHistory from '@/components/account/AccountQualityHistory.vue'
import zh from '@/i18n/locales/zh/admin/accountMonitor'
import { getMonitorAnalysis, getMonitorSettings, monitorJobs, getMonitorLoad, getMonitorSnapshot, type MonitorAccount, type MonitorSettings } from '@/api/admin/accountMonitor'
import { getResult } from '@/api/admin/scheduledTests'
import { runQualityPlan } from '@/api/admin/accountQuality'
import type { ScheduledTestResult } from '@/types'

vi.mock('@/api/admin/accountMonitor', () => ({ getMonitorSnapshot: vi.fn(), getMonitorLoad: vi.fn(), getMonitorAnalysis: vi.fn(), getMonitorSettings: vi.fn(), monitorJobs: vi.fn() }))
vi.mock('@/api/admin/accountQuality', () => ({ runQualityPlan: vi.fn() }))
vi.mock('@/api/admin/scheduledTests', () => ({ getResult: vi.fn() }))
vi.mock('@/stores', () => ({ useAppStore: () => ({ showSuccess: vi.fn(), showError: vi.fn() }) }))
vi.mock('@/stores/auth', () => ({ useAuthStore: () => ({ user: { id: 1 } }) }))
vi.mock('@/components/account/AccountLifecycleDetailModal.vue', () => ({ default: { template: '<div />' } }))
vi.mock('@/components/layout/AppLayout.vue', () => ({ default: { template: '<main><slot /></main>' } }))
vi.mock('@/components/admin/operations/SmartOpsPageHeader.vue', () => ({ default: { template: '<header><slot name="actions"/></header>' } }))
vi.mock('@/components/common/BaseDialog.vue', () => ({ default: { props: ['show'], template: '<aside v-if="show"><slot /></aside>' } }))

const now = new Date().toISOString()
const example: MonitorAccount = {
  id: 8, name: 'alpha', groups: [{ id: 5, name: 'A' }], plan: 'plus', type: 'oauth', limit: 5, unavailable: '',
  last_used: null, expires: null, used_5h: 0, used_7d: 0.4, limit_5h: 1, limit_7d: 0.8,
  first_token: [null, null, null], samples: [0, 0, 0],
  rules: [{ id: 3, name: 'rule', channel: 'openai', models: ['demo'], model: 'demo', kind: '', enabled: true, next: null, segments: null,
    rounds: [{ id: 9, results: [9], status: 'error', at: now, passed: 0, total: 1 }] }]
}
function open() {
  const i18n = createI18n({ legacy: false, locale: 'zh', messages: { zh: { admin: zh } } })
  return mount(AccountMonitorView, { global: { plugins: [i18n, createPinia()], stubs: { RouterLink: { template: '<a><slot /></a>' } } } })
}

describe('Account monitor', () => {
  beforeEach(() => {
    vi.useFakeTimers()
    vi.mocked(getMonitorSnapshot).mockResolvedValue({ as_of: now,
      accounts: [example, { ...example, id: 11, name: 'beta', plan: 'pro', unavailable: 'limited', rules: [] }],
      errors: [{ account_id: 8, user_id: 13, model: 'demo', overloaded: 2, other: 1, recovered: 1 }]
    })
    vi.mocked(getMonitorLoad).mockResolvedValue({ 8: { active: 2, waiting: 1 }, 11: { active: 1, waiting: 0 } })
  })
  afterEach(() => {
    vi.useRealTimers()
    vi.restoreAllMocks()
    vi.clearAllMocks()
  })

  it('ranks measured health before missing data and filters out small samples', async () => {
    vi.mocked(getMonitorSnapshot).mockResolvedValueOnce({ as_of: now, errors: [], accounts: [
      example,
      { ...example, id: 11, name: 'beta', health: { samples: 10, failures: 5, score: 50 } },
      { ...example, id: 12, name: 'small', health: { samples: 2, failures: 2, score: 0 } }
    ] })
    const wrapper = open()
    await flushPromises()
    await wrapper.get('select[aria-label="排序字段"]').setValue('health')
    expect(wrapper.findAll('tbody tr')[0].text()).toContain('beta')
    expect(wrapper.get('tbody').text()).toContain('50 / 100')
    expect(wrapper.get('tbody').text()).toContain('样本不足')
    await wrapper.get('[data-testid="health-risk"]').trigger('click')
    expect(wrapper.findAll('tbody tr')).toHaveLength(1)
    expect(wrapper.get('tbody').text()).toContain('beta')
    wrapper.unmount()
  })

  it('counts only conclusive rounds and distinguishes a missing CPR window from zero', async () => {
    const rule = example.rules[0]
    const rounds = (['degraded', 'normal', 'error', 'limited', 'unknown'] as const).map((status, i) =>
      ({ ...rule.rounds[0], id: i, status }))
    vi.mocked(getMonitorSnapshot).mockResolvedValueOnce({ as_of: now, errors: [], accounts: [
      { ...example, cpr_quota: 'ok', quota_at: now, used_5h: null, used_7d: 0, rules: [{ ...rule, rounds }] },
      { ...example, name: 'other', id: 86, rules: [] }
    ] })
    const wrapper = open()
    await flushPromises()
    await wrapper.get('input[type=search]').setValue('#8')
    expect(wrapper.findAll('tbody tr')).toHaveLength(1)
    expect(wrapper.get('tbody').text()).toContain('降智率 50% · 1/2')
    expect(wrapper.get('tbody').text()).toContain('未计入 3')
    expect(wrapper.get('tbody').text()).toContain('未提供')
    expect(wrapper.get('tbody').text()).toMatch(/7d\s*0%/)
    wrapper.unmount()
  })

  it('keeps state probes separate from graded answers in the summary, sort and filters', async () => {
    const rule = example.rules[0]
    const probe = { ...rule, kind: 'state_probe', rounds: [{ ...rule.rounds[0], status: 'degraded' as const }] }
    const answer = { ...rule, kind: 'candy', rounds: [{ ...rule.rounds[0], status: 'normal' as const }] }
    vi.mocked(getMonitorSnapshot).mockResolvedValueOnce({ as_of: now, errors: [], accounts: [
      { ...example, rules: [probe] }, { ...example, id: 11, name: 'beta', rules: [answer] }
    ] })
    const wrapper = open()
    await flushPromises()
    const summary = wrapper.get('section')
    expect(summary.findAll('button').find(b => b.text().includes('降智率'))!.get('strong').text()).toBe('0%')
    expect(summary.findAll('button').find(b => b.text().includes('探针异常率'))!.get('strong').text()).toBe('100%')
    await wrapper.get('select[aria-label="排序字段"]').setValue('rate')
    expect(wrapper.get('tbody tr').text()).toContain('beta')
    await wrapper.get('select[aria-label="全部结果"]').setValue('anyBad')
    expect(wrapper.text()).not.toContain('alpha')
    wrapper.unmount()
  })

  it('shows the active problem first in compact mode and passes the chosen rule and round to the account page', async () => {
    const rule = example.rules[0]
    const rounds = (['degraded', 'normal', 'error', 'unknown', 'limited'] as const).map((status, id) =>
      ({ ...rule.rounds[0], id, status }))
    const probe = { ...rule, kind: 'state_probe', rounds }
    const i18n = createI18n({ legacy: false, locale: 'zh', messages: { zh: { admin: zh } } })
    const wrapper = mount(AccountQualityHistory, {
      global: { plugins: [i18n] },
      props: { compact: true, account: { ...example, rules: [{ ...rule, id: 2, enabled: false, models: ['disabled'] }, probe] } }
    })
    expect(wrapper.text()).not.toContain('disabled')
    expect(wrapper.text()).toContain('探针异常率 50% · 1/2')
    expect(wrapper.text()).toContain('未计入 3')
    expect(wrapper.findAll('.rounds button')).toHaveLength(5)
    await wrapper.findAll('.rounds button')[1].trigger('click')
    expect(wrapper.emitted('round')).toEqual([[probe, rounds[1]]])
    await wrapper.findAll('button').find(b => b.text() === '立即检测')!.trigger('click')
    expect(wrapper.emitted('run')).toEqual([[probe]])
    await wrapper.findAll('button').find(b => b.text() === 'demo')!.trigger('click')
    expect(wrapper.emitted('edit')).toEqual([[probe.id]])
    await wrapper.findAll('button').find(b => b.text().includes('展开全部'))!.trigger('click')
    expect(wrapper.text()).toContain('disabled')
    wrapper.unmount()
  })

  it('includes the Pro 100 and Pro 500 SKUs in the paid filter without treating API channels as subscriptions', async () => {
    vi.mocked(getMonitorSnapshot).mockResolvedValueOnce({ as_of: now, errors: [],
      accounts: ['prolite', 'promax', 'api'].map((plan, id) => ({ ...example, id: id + 1, plan }))
    })
    const wrapper = open()
    await flushPromises()
    await wrapper.get('select[aria-label="全部套餐"]').setValue(':paid')
    expect(wrapper.findAll('tbody tr')).toHaveLength(2)
    expect(wrapper.get('tbody').text()).toContain('Pro 100')
    expect(wrapper.get('tbody').text()).toContain('Pro 500')
    expect(wrapper.get('section').text()).toContain('Pro 2')
    wrapper.unmount()
  })

  it('sorts the entire selection before pagination and leaves missing samples last', async () => {
    const accounts = Array.from({ length: 21 }, (_, i) => ({ ...example, id: i + 1, name: 'row-' + (i + 1), used_7d: i === 0 ? null : i / 21 }))
    vi.mocked(getMonitorSnapshot).mockResolvedValueOnce({ as_of: now, accounts, errors: [] })
    const wrapper = open()
    await flushPromises()
    await wrapper.get('select[aria-label="排序字段"]').setValue('used_7d')
    expect(wrapper.get('tbody tr').text()).toContain('row-2#2')
    await wrapper.get('button[aria-label="升序"]').trigger('click')
    expect(wrapper.get('tbody tr').text()).toContain('row-21')
    await wrapper.findAll('button').find(b => b.text() === '下一页')!.trigger('click')
    expect(wrapper.get('tbody tr').text()).toContain('row-1')
    wrapper.unmount()
  })

  it('refreshes only live load, separates capacity and never runs checks in the background', async () => {
    const wrapper = open()
    await flushPromises()
    expect(wrapper.text()).toContain('2 / 5')
    await wrapper.get('select[aria-label="调度 / 并发"]').setValue('true')
    expect(wrapper.text()).toContain('3 / 10')
    await wrapper.get('select[aria-label="全部结果"]').setValue('noRule')
    expect(wrapper.get('tbody').text()).toContain('beta')
    expect(wrapper.get('tbody').text()).not.toContain('alpha')
    await vi.advanceTimersByTimeAsync(10000)
    expect(getMonitorSnapshot).toHaveBeenCalledTimes(1)
    expect(getMonitorLoad).toHaveBeenCalledTimes(3)
    expect(runQualityPlan).not.toHaveBeenCalled()
    expect(getResult).not.toHaveBeenCalled()
    wrapper.unmount()
    await vi.advanceTimersByTimeAsync(5000)
    expect(getMonitorLoad).toHaveBeenCalledTimes(3)
  })

  it('counts recoveries once and only estimates budget for available accounts', async () => {
    const wrapper = open()
    await flushPromises()
    const buttons = wrapper.findAll('section button')
    const errors = buttons.find(b => b.text().includes('503 统计'))!
    expect(errors.get('strong').text()).toBe('3')
    await errors.trigger('click')
    expect(wrapper.findAll('aside tbody td').map(td => td.text())).toEqual(['alpha', '#13', 'demo', '2', '1', '1', '2'])
    const budget = buttons.find(b => b.text().includes('7 天额度估算'))!
    await budget.trigger('click')
    const values = wrapper.findAll('aside input')
    await values[0].setValue('100')
    await values[1].setValue('200')
    expect(budget.get('strong').text()).toBe('$40.00')
    expect(budget.text()).toContain('$60.00')
    wrapper.unmount()
    localStorage.removeItem('account-monitor:week:plus')
    localStorage.removeItem('account-monitor:week:pro')
  })

  it('loads a single result on click and keeps manual actions separate', async () => {
    vi.mocked(getResult).mockResolvedValue({ id: 9, response_text: '<b>plain text</b>' } as ScheduledTestResult)
    const wrapper = open()
    await flushPromises()
    await wrapper.get('.rounds button').trigger('click')
    await flushPromises()
    expect(getResult).toHaveBeenCalledWith(3, 9)
    expect(wrapper.get('pre').text()).toContain('<b>plain text</b>')
    expect(wrapper.find('pre b').exists()).toBe(false)
    const run = wrapper.findAll('button').find(b => b.text() === '立即检测')!
    vi.spyOn(window, 'confirm').mockReturnValueOnce(false).mockReturnValueOnce(true)
    await run.trigger('click')
    expect(runQualityPlan).not.toHaveBeenCalled()
    await run.trigger('click')
    expect(runQualityPlan).toHaveBeenCalledWith(3)
    wrapper.unmount()
  })

  it('loads diagnostics only on demand and separates failed traces from recovered entries', async () => {
    const wrapper = open()
    await flushPromises()
    expect(getMonitorAnalysis).not.toHaveBeenCalled()
    expect(getMonitorSettings).not.toHaveBeenCalled()
    vi.mocked(getMonitorAnalysis).mockResolvedValue({
      summary: { total: 7, overloaded: 5, recovered: 3, failed: 2 },
      groups: [{ label: 'sample', total: 7, overloaded: 5, recovered: 3, failed: 2 }],
      daily: [], trend: [], events: [], pending: true
    })
    await wrapper.findAll('button').find(b => b.text() === '503 溯源')!.trigger('click')
    await flushPromises()
    expect(getMonitorAnalysis).toHaveBeenCalledWith('24h', 'account', 0)
    expect(wrapper.findAll('aside tbody td').map(td => td.text())).toEqual(['sample', '7', '3', '2', '2', '42.9%', '—'])
    expect(wrapper.text()).toContain('还有日志待同步')
    expect(monitorJobs).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it('requires confirmation to queue eligible plans and cannot cancel dispatched work', async () => {
    const wrapper = open()
    await flushPromises()
    vi.mocked(getMonitorSettings).mockResolvedValue({
      activity: { eligible: [3], jobs: [{ plan_id: 3, dispatched_at: now, queued_at: now, source: 'manual' }] }
    } as MonitorSettings)
    vi.mocked(monitorJobs).mockResolvedValue({ count: 1 })
    const confirm = vi.spyOn(window, 'confirm').mockReturnValueOnce(false).mockReturnValueOnce(true)
    await wrapper.findAll('button').find(b => b.text() === '批量检测')!.trigger('click')
    await flushPromises()
    expect(wrapper.get('aside').text()).not.toContain('撤销等待项')
    await wrapper.get('aside input[type=checkbox]').setValue(true)
    const run = wrapper.findAll('aside button').find(b => b.text().includes('加入队列'))!
    await run.trigger('click')
    expect(confirm).toHaveBeenCalledOnce()
    expect(monitorJobs).not.toHaveBeenCalled()
    await run.trigger('click')
    await flushPromises()
    expect(monitorJobs).toHaveBeenCalledWith([3], false)
    wrapper.unmount()
  })
})
