import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { createPinia } from 'pinia'
import { i18n, loadLocaleMessages } from '@/i18n'
import UserCreateModal from '../UserCreateModal.vue'

const mocks = vi.hoisted(() => ({ getAll: vi.fn(), create: vi.fn(), write: vi.fn() }))
vi.mock('@/api/admin', () => ({
  adminAPI: { groups: { getAll: mocks.getAll }, users: { create: mocks.create } }
}))

const groups = [
  { id: 3, name: 'Team A', subscription_type: 'subscription', status: 'active', platform: 'openai' },
  { id: 4, name: 'Team B', subscription_type: 'subscription', status: 'active', platform: 'openai' },
  { id: 5, name: 'Inactive', subscription_type: 'subscription', status: 'inactive' },
  { id: 6, name: 'Exclusive', subscription_type: 'standard', is_exclusive: true, status: 'active' }
]

enableAutoUnmount(afterEach)
beforeAll(async () => {
  await loadLocaleMessages('zh')
  i18n.global.locale.value = 'zh'
})
beforeEach(() => {
  vi.clearAllMocks()
  mocks.getAll.mockResolvedValue(groups)
  mocks.create.mockResolvedValue({ id: 17, email: 'new@example.test' })
  vi.stubGlobal('isSecureContext', true)
  Object.defineProperty(navigator, 'clipboard', { configurable: true, value: { writeText: mocks.write } })
})
afterEach(() => {
  vi.unstubAllGlobals()
  vi.unstubAllEnvs()
  Reflect.deleteProperty(navigator, 'clipboard')
})

async function open() {
  const wrapper = mount(UserCreateModal, {
    props: { show: false },
    global: {
      plugins: [createPinia(), i18n],
      stubs: {
        BaseDialog: { props: ['show'], template: '<div v-if="show"><slot/><slot name="footer"/></div>' },
        TotpStepUpDialog: true, NewFeatureBadge: true, PlatformIcon: true
      }
    }
  })
  await wrapper.setProps({ show: true })
  await flushPromises()
  const password = crypto.randomUUID() + '$#!'
  await wrapper.get('input[type=email]').setValue('new@example.test')
  await wrapper.get('input[autocomplete=new-password]').setValue(password)
  return { wrapper, password }
}

describe('create user and share login', () => {
  it('sends selected subscription terms and exclusive membership with the user', async () => {
    const { wrapper } = await open()
    expect(wrapper.text()).not.toContain('Inactive')
    await wrapper.get('input[type=checkbox][value="3"]').setValue(true)
    await wrapper.get('input[type=checkbox][value="4"]').setValue(true)
    await wrapper.get('input[type=checkbox][value="6"]').setValue(true)
    await wrapper.get('input[aria-label*="Team B"][type=number]').setValue(90)
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    const data = mocks.create.mock.calls[0][0]
    expect(data.allowed_groups).toEqual([6])
    expect(data.subscriptions).toEqual([{ group_id: 3, validity_days: 30 }, { group_id: 4, validity_days: 90 }])
    expect(data.balance).toBeUndefined()
    expect(wrapper.emitted('success')).toHaveLength(1)
    expect(wrapper.text()).toContain('Team B')
  })

  it('copies only the submitted credentials by default and forgets them on close', async () => {
    const { wrapper, password } = await open()
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(mocks.create.mock.calls[0][0].subscriptions).toBeUndefined()
    expect(wrapper.text().includes(password)).toBe(false)
    expect(mocks.write).not.toHaveBeenCalled()
    await wrapper.get('[data-testid="copy-user-info"]').trigger('click')
    await flushPromises()
    expect(mocks.write.mock.calls[0][0] === '账号:new@example.test\n密码:' + password).toBe(true)
    await wrapper.setProps({ show: false })
    await wrapper.setProps({ show: true })
    expect(wrapper.find('[data-testid="copy-user-info"]').exists()).toBe(false)
    expect((wrapper.get('input[autocomplete=new-password]').element as HTMLInputElement).value).toBe('')
  })

  it('keeps addresses and models optional and preserves the order of the selected values', async () => {
    vi.stubEnv('VITE_USER_INVITE_URLS', 'https://a.example.test https://b.example.test')
    const { wrapper, password } = await open()
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    const press = async (label: string) => {
      const choice = wrapper.findAll('button').find(button => button.text() === label)
      if (!choice) throw new Error('Missing choice ' + label)
      await choice.trigger('click')
    }
    await press('https://b.example.test')
    await press('https://a.example.test')
    await press('gpt-6.2-sol')
    await press('gpt-6.3-astra')
    const copy = wrapper.get('[data-testid="copy-user-info"]')
    await copy.trigger('click')
    await flushPromises()
    const lines = mocks.write.mock.calls[0][0].split('\n')
    expect(lines).toHaveLength(4)
    expect(lines.slice(0, 3)).toEqual([
      '地址:https://b.example.test    https://a.example.test',
      '模型id:gpt-6.2-sol gpt-6.3-astra',
      '账号:new@example.test'
    ])
    expect(lines[3] === '密码:' + password).toBe(true)
    await wrapper.get('#share-url').setValue('')
    await wrapper.get('#share-model').setValue('custom-model, custom-model  second-model')
    await copy.trigger('click')
    await flushPromises()
    expect(mocks.write.mock.calls[1][0].split('\n').slice(0, 2)).toEqual([
      '模型id:custom-model second-model', '账号:new@example.test'
    ])
    await press('继续创建')
    expect((wrapper.get('input[type=email]').element as HTMLInputElement).value).toBe('')
    expect(wrapper.text()).not.toContain('custom-model')
  })

  it('keeps the form after a failed creation and prevents a second submission while waiting', async () => {
    const { wrapper } = await open()
    await wrapper.get('input[type=checkbox][value="3"]').setValue(true)
    let reject!: (error: Error) => void
    mocks.create.mockReturnValueOnce(new Promise((_, fail) => { reject = fail }))
    await wrapper.get('form').trigger('submit')
    await wrapper.get('form').trigger('submit')
    reject(new Error('Subscription unavailable'))
    await flushPromises()
    expect(mocks.create).toHaveBeenCalledTimes(1)
    expect(wrapper.emitted('success')).toBeUndefined()
    expect(wrapper.find('[data-testid="copy-user-info"]').exists()).toBe(false)
    expect(wrapper.find('input[value="3"]:checked').exists()).toBe(true)
    expect(mocks.write).not.toHaveBeenCalled()
  })
})
