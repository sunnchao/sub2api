import { mount } from '@vue/test-utils'
import { afterEach, expect, it, vi } from 'vitest'
import { BUILTIN_PLATFORM_CATALOG, resetPlatformCatalog, setPlatformCatalog } from '@/constants/platformCatalog'
import AccountPlatformSelect from '../AccountPlatformSelect.vue'

vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))

afterEach(resetPlatformCatalog)

it('displays a disabled current platform and searches enabled platforms by ID', async () => {
  setPlatformCatalog({
    ...BUILTIN_PLATFORM_CATALOG,
    platforms: [
      ...BUILTIN_PLATFORM_CATALOG.platforms,
      { id: 'old_relay', display_name: 'Old Relay', gateway: 'openai', custom: true, disabled: true, cn_provider: false },
      { id: 'new_relay', display_name: 'New Relay', gateway: 'openai', custom: true, cn_provider: false }
    ]
  })
  const wrapper = mount(AccountPlatformSelect, {
    props: { id: 'edit-account-platform', modelValue: 'old_relay', apiKeyOnly: true },
    global: { stubs: { Teleport: true } }
  })
  expect(wrapper.get('button').text()).toContain('Old Relay')
  await wrapper.get('button').trigger('click')
  const options = () => wrapper.findAll('[role="option"]')
  const labels = () => options().map(option => option.get('.select-option-label').text())
  expect(labels()).not.toContain('Antigravity')
  expect(options()[labels().indexOf('Old Relay')].attributes('aria-disabled')).toBe('true')
  await wrapper.get('input[type="text"]').setValue('new_relay')
  expect(labels()).toEqual(['New Relay'])
  await options()[0].trigger('click')
  expect(wrapper.emitted('update:modelValue')).toEqual([['new_relay']])
  wrapper.unmount()
})
