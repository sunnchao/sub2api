import { defineComponent } from 'vue'
import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import type { Channel, CreateChannelRequest } from '@/api/admin/channels'
import ChannelsView from '@/views/admin/ChannelsView.vue'

const { list, create, getGroups, showError } = vi.hoisted(() => ({
  list: vi.fn(), create: vi.fn(), getGroups: vi.fn(), showError: vi.fn()
}))

vi.mock('@/api/admin', () => ({
  adminAPI: {
    channels: { list, create, update: vi.fn() },
    groups: { getAll: getGroups },
    settings: { getWebSearchEmulationConfig: vi.fn().mockResolvedValue({ enabled: false }) }
  }
}))
vi.mock('@/api/admin/channels', () => ({
  default: { getModelDefaultPricing: vi.fn().mockResolvedValue({ found: false }) }
}))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showSuccess: vi.fn(), showError }) }))
vi.mock('vue-i18n', async () => ({
  ...await vi.importActual<typeof import('vue-i18n')>('vue-i18n'),
  useI18n: () => ({ t: (key: string) => key })
}))

function mountView() {
  return mount(ChannelsView, {
    global: {
      stubs: {
        AppLayout: defineComponent({ template: '<main><slot /></main>' }),
        TablePageLayout: defineComponent({
          template: '<section><slot name="filters" /><slot name="table" /><slot name="pagination" /></section>'
        }),
        BaseDialog: defineComponent({
          props: ['show'], template: '<section v-if="show"><slot /><slot name="footer" /></section>'
        }),
        DataTable: defineComponent({
          props: ['data'], template: '<div v-for="row in data" :key="row.id"><slot name="cell-actions" :row="row" /></div>'
        }),
        Pagination: true, ConfirmDialog: true, EmptyState: true,
        Select: true, Icon: true, PlatformIcon: true
      }
    }
  })
}

function makeChannel(request: CreateChannelRequest): Channel {
  return {
    id: 1, name: request.name!, description: '', status: 'active',
    billing_model_source: 'channel_mapped', restrict_models: false, features_config: {},
    group_ids: request.group_ids || [], model_pricing: request.model_pricing || [], model_mapping: {},
    apply_pricing_to_account_stats: false, account_stats_pricing_rules: [],
    group_selling_pricing_rules: request.group_selling_pricing_rules || [],
    created_at: '2026-01-01T00:00:00Z', updated_at: '2026-01-01T00:00:00Z'
  }
}

describe('ChannelsView group selling pricing', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    localStorage.clear()
    list.mockResolvedValue({ items: [], total: 0 })
    getGroups.mockResolvedValue([{ id: 22, name: 'OpenAI group', platform: 'openai', rate_multiplier: 1 }])
    create.mockImplementation(async (request: CreateChannelRequest) => makeChannel(request))
  })

  it('saves a selected group with the one-click price multiplier', async () => {
    const wrapper = mountView()
    await flushPromises()
    const button = wrapper.findAll('button').find(item => item.text() === 'admin.channels.createChannel')
    expect(button).toBeDefined()
    await button!.trigger('click')
    await flushPromises()

    await wrapper.get('input[required]').setValue('Group pricing channel')
    const openAIPlatform = wrapper.findAll('label').find(label => label.text() === 'admin.groups.platforms.openai')!
    await openAIPlatform.get('input[type="checkbox"]').setValue(true)
    await wrapper.findAll('button').filter(item => item.text() === 'admin.groups.platforms.openai').at(-1)!.trigger('click')
    await flushPromises()
    const channelGroup = wrapper.findAll('label').find(label => label.text().includes('OpenAI group'))
    expect(channelGroup).toBeDefined()
    await channelGroup!.get('input[type="checkbox"]').setValue(true)

    const groupRuleButton = wrapper.findAll('button').find(item => item.text().includes('admin.channels.form.addGroupSellingRule'))
    expect(groupRuleButton).toBeDefined()
    await groupRuleButton!.trigger('click')
    await flushPromises()

    const groupLabels = wrapper.findAll('label').filter(label => label.text().includes('OpenAI group'))
    expect(groupLabels.length).toBeGreaterThan(1)
    await groupLabels.at(-1)!.get('input[type="checkbox"]').setValue(true)
    const multiplierMode = wrapper.findAll('input[type="radio"]').find(input => (input.element as HTMLInputElement).value === '1')
    expect(multiplierMode).toBeDefined()
    await multiplierMode!.trigger('click')
    await flushPromises()

    const multiplier = wrapper.get('input[placeholder="1.0"]')
    await multiplier.setValue('2.5')
    await wrapper.get('#channel-form').trigger('submit')
    await flushPromises()

    expect(showError).not.toHaveBeenCalled()
    expect(create).toHaveBeenCalledOnce()
    expect(create.mock.calls[0][0].group_selling_pricing_rules).toEqual([{
      name: '', group_ids: [22], rate_multiplier: 2.5, pricing: []
    }])
    wrapper.unmount()
  })
})
