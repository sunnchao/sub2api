import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import ChirouConnectionSettings from '../ChirouConnectionSettings.vue'
import ChirouLogo from '../ChirouLogo.vue'

const api = vi.hoisted(() => ({ read: vi.fn(), save: vi.fn(), test: vi.fn(), logo: vi.fn() }))
vi.mock('@/api/admin/newApiMigration', () => ({ chirouConnection: api }))
vi.mock('@/stores', () => ({ useAppStore: () => ({ showSuccess: vi.fn(), fetchPublicSettings: vi.fn() }) }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key.split('.').pop() }) }))

const defaults = {
  issuer_url: '', client_id: '', client_secret_configured: false, redirect_url: '',
  display_name: 'Chirou API', enabled: false, link_enabled: false, migration_enabled: false,
  source: 'default', version: '', callback: 'https://local.test/api/v1/auth/oauth/newapi/callback'
}
const saved = {
  ...defaults, issuer_url: 'https://issuer.test', client_id: 'app', client_secret_configured: true,
  redirect_url: defaults.callback, source: 'database', version: 'masked-v1'
}

async function setup() {
  const wrapper = mount(ChirouConnectionSettings, {
    props: { stepUp: { run: fn => fn() } },
    global: { stubs: { ConfirmDialog: true } }
  })
  await flushPromises()
  const click = async (label: string) => {
    await wrapper.findAll('button').find(button => button.text() === label)!.trigger('click')
    await flushPromises()
  }
  return { wrapper, click }
}

beforeEach(() => {
  api.read.mockResolvedValue({ ...defaults })
  api.save.mockResolvedValue({ ...saved })
  api.test.mockResolvedValue({ ok: true, checks: { site: true, credentials_valid: true } })
  api.logo.mockResolvedValue('data:image/png;base64,AA==')
})
afterEach(() => { vi.resetAllMocks() })

describe('Chirou settings', () => {
  it('pairs with the displayed callback, clears credentials and shows each diagnostic', async () => {
    const { wrapper, click } = await setup()
    expect(wrapper.find('#chirou-code').exists()).toBe(true)
    expect(wrapper.get<HTMLInputElement>('#chirou-callback').element.value).toBe(defaults.callback)
    await wrapper.get('#chirou-issuer').setValue(saved.issuer_url)
    await wrapper.get('#chirou-code').setValue('temporary-code')
    // Defaults enable sign-in, account linking, and balance migration together.
    await click('pairSave')
    expect(api.save).toHaveBeenCalledWith(expect.objectContaining({
      pairing_code: 'temporary-code', client_secret: '', redirect_url: defaults.callback,
      issuer_url: saved.issuer_url, enabled: true, link_enabled: true, migration_enabled: true
    }))
    expect(api.test).toHaveBeenCalledWith(expect.objectContaining({ client_secret: '', client_id: 'app' }))
    expect(wrapper.text()).toContain('✓ credentials_valid')
    expect(wrapper.get('[role=status]').text()).toBe('disabled')
    expect(wrapper.get<HTMLInputElement>('#chirou-secret').element.value).toBe('')
    await click('pair')
    expect(wrapper.get<HTMLInputElement>('#chirou-code').element.value).toBe('')
  })

  it('allows administrators to opt out of balance migration during default pairing', async () => {
    const { wrapper, click } = await setup()
    await wrapper.get('#chirou-issuer').setValue(saved.issuer_url)
    await wrapper.get('#chirou-code').setValue('temporary-code-2')
    await wrapper.findAll('[role=switch]')[2].trigger('click')
    await click('pairSave')
    expect(api.save).toHaveBeenCalledWith(expect.objectContaining({
      pairing_code: 'temporary-code-2', migration_enabled: false
    }))
  })

  it('diagnoses unsaved manual input and retains a masked secret on a later save', async () => {
    api.read.mockResolvedValue({ ...saved, enabled: true })
    api.test.mockResolvedValue({ ok: false, checks: { credentials_valid: false } })
    const { wrapper, click } = await setup()
    await wrapper.get('#chirou-secret').setValue('temporary')
    await click('test')
    expect(api.test).toHaveBeenCalledWith(expect.objectContaining({ client_secret: 'temporary' }))
    expect(api.save).not.toHaveBeenCalled()
    expect(wrapper.text()).toContain('× credentials_valid')
    await wrapper.get('#chirou-secret').setValue('')
    await wrapper.get('#chirou-name').setValue('Example')
    await click('save')
    expect(api.save).toHaveBeenCalledWith(expect.objectContaining({ client_secret: '', display_name: 'Example' }))
  })

  it('loads the server logo without a referrer and falls back on an image error', async () => {
    const wrapper = mount(ChirouLogo, { props: { name: 'Example' } })
    expect(wrapper.get('img').attributes('src')).toMatch(/newapi[/]logo$/)
    expect(wrapper.get('img').attributes('referrerpolicy')).toBe('no-referrer')
    await wrapper.get('img').trigger('error')
    expect(wrapper.text()).toBe('E')
    await wrapper.setProps({ preview: 'data:image/png;base64,AA==' })
    expect(wrapper.get('img').attributes('src')).toMatch(/^data:image[/]png/)
  })
})
