import { afterEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import type { NewApiMigrationUserInfo } from '@/api/newApiMigration'
import ChirouTransfer from '../ChirouTransfer.vue'

const api = vi.hoisted(() => ({ quote: vi.fn(), confirm: vi.fn(), authorize: vi.fn(), reconcile: vi.fn() }))
vi.mock('@/api/newApiMigration', () => ({ newApiMigrationAPI: api }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showSuccess: vi.fn(), showError: vi.fn() }) }))
vi.mock('vue-i18n', () => ({
  useI18n: () => ({ t: (key: string, values: object) => key.endsWith('.confirmHint') ? JSON.stringify(values) : key.split('.').pop() })
}))

const info: NewApiMigrationUserInfo = {
  oauth: true, enabled: true, state: 'ready', link_enabled: true,
  account: { subject: '31', username: 'source' },
  balance: {
    preferred_username: 'source', available_quota: 2500000, available_usd: '5.000000', quota_per_unit_decimal: '500000',
    min_migrate_quota: 2, max_migrate_quota: 2500000, can_migrate: true
  },
  migrate_from_enabled: true, migrate_to_enabled: false, site_name: 'Example', site_url: 'https://issuer.test',
  quota_per_unit: 500000, exchange_rate: 1.25
}

function setup(overrides: Partial<NewApiMigrationUserInfo> = {}) {
  const wrapper = mount(ChirouTransfer, {
    props: { info: { ...info, ...overrides }, message: '' },
    global: { stubs: {
      Icon: true,
      ConfirmDialog: {
        props: ['show', 'message'],
        template: '<button v-if="show" class="finalize" @click="$emit(\'confirm\')">{{ message }}</button>'
      }
    } }
  })
  const button = (label: string) => wrapper.findAll('button').find(b => b.text() === label)!
  return { wrapper, button }
}

afterEach(() => { vi.resetAllMocks() })

describe('Chirou transfer', () => {
  it('previews whole quota amounts and submits only a confirmed server transaction', async () => {
    api.quote.mockResolvedValue({ transaction_id: 'stable-id', amount_usd: '5.000000', credit: '6.250000', subject: '31', target: '10' })
    api.confirm.mockResolvedValue({ record: { sub2api_balance_delta: 6.25 } })
    const { wrapper, button } = setup()
    const amount = wrapper.get<HTMLInputElement>('#transfer-amount')
    for (const invalid of ['-1', '1', '1.5', '1e5', '2500001', '9007199254740992']) {
      await amount.setValue(invalid)
      expect(button('preview').attributes('disabled')).toBeDefined()
    }
    await amount.setValue('1250000')
    expect(button('preview').attributes('disabled')).toBeUndefined()
    await button('all').trigger('click')
    expect(amount.element.value).toBe('2500000')
    await button('preview').trigger('click')
    await flushPromises()
    expect(api.quote).toHaveBeenCalledWith(2500000)
    expect(api.confirm).not.toHaveBeenCalled()
    expect(wrapper.get('.finalize').text()).toContain('6.250000')
    await wrapper.get('.finalize').trigger('click')
    await flushPromises()
    expect(api.confirm).toHaveBeenCalledWith('stable-id')
    expect(wrapper.emitted('refresh')).toHaveLength(1)
  })

  it('suspends new transfers while a previous debit is pending, even with an empty balance', async () => {
    api.reconcile.mockResolvedValue({ record: { sub2api_balance_delta: 6.25 } })
    const { wrapper, button } = setup({
      pending_transaction: 'pending-id', balance: { ...info.balance!, available_quota: 0, max_migrate_quota: 0 }
    })
    expect(wrapper.find('input').exists()).toBe(false)
    expect(api.reconcile).not.toHaveBeenCalled()
    await button('reconcile').trigger('click')
    expect(api.reconcile).toHaveBeenCalledWith('pending-id')
    expect(api.confirm).not.toHaveBeenCalled()
  })

  it('offers one-click balance link for unlinked users and separate authorize for SSO users without a token input', async () => {
    const { wrapper, button } = setup({ state: 'unlinked', account: undefined, balance: undefined })
    expect(button('link')).toBeDefined()
    expect(wrapper.find('input').exists()).toBe(false)
    await button('link').trigger('click')
    expect(api.authorize).toHaveBeenCalledWith('balance_migrate')

    await wrapper.setProps({ info: { ...info, state: 'unlinked', account: undefined, balance: undefined, migrate_from_enabled: false } })
    await button('link').trigger('click')
    expect(api.authorize).toHaveBeenCalledWith('link')

    await wrapper.setProps({ info: { ...info, state: 'authorize', balance: undefined, pending_transaction: 'pending-id' }, message: 'conflict', messageIsError: true })
    expect(wrapper.get('[role=alert]').text()).toBe('conflict')
    expect(button('grant')).toBeDefined()
    expect(button('reconcile')).toBeUndefined()
    await button('grant').trigger('click')
    expect(api.authorize).toHaveBeenCalledTimes(3)
    expect(api.authorize).toHaveBeenLastCalledWith('balance_migrate')
    expect(api.confirm).not.toHaveBeenCalled()
  })

  it('renders oauth status message when messageIsError is false', () => {
    const okWrapper = mount(ChirouTransfer, {
      props: { info: { ...info, state: 'ready' }, message: 'linkedAndAuthorized', messageIsError: false },
      global: { stubs: { Icon: true, ConfirmDialog: true } }
    })
    expect(okWrapper.get('[role=status]').text()).toBe('linkedAndAuthorized')
    expect(okWrapper.find('#new-api-access-token').exists()).toBe(false)
  })
})
