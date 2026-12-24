import { defineComponent } from 'vue'
import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import type { Channel, CreateChannelRequest, UpdateChannelRequest } from '@/api/admin/channels'
import ChannelsView from '@/views/admin/ChannelsView.vue'

const { listChannels, createChannel, updateChannel, getGroups, showError } = vi.hoisted(() => ({
  listChannels: vi.fn(),
  createChannel: vi.fn(),
  updateChannel: vi.fn(),
  getGroups: vi.fn(),
  showError: vi.fn()
}))

vi.mock('@/api/admin', () => ({
  adminAPI: {
    channels: { list: listChannels, create: createChannel, update: updateChannel },
    groups: { getAll: getGroups },
    settings: { getWebSearchEmulationConfig: vi.fn().mockResolvedValue({ enabled: false }) }
  }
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
          props: ['show'],
          template: '<section v-if="show"><slot /><slot name="footer" /></section>'
        }),
        DataTable: defineComponent({
          props: ['data'],
          template: '<div v-for="row in data" :key="row.id"><slot name="cell-actions" :row="row" /></div>'
        }),
        Pagination: true,
        ConfirmDialog: true,
        EmptyState: true,
        Select: true,
        Icon: true,
        PlatformIcon: true,
        PricingEntryCard: true
      }
    }
  })
}

async function clickButton(wrapper: ReturnType<typeof mountView>, text: string) {
  const button = wrapper.findAll('button').find(item => item.text().trim() === text)
  expect(button, `button "${text}" not found`).toBeDefined()
  await button!.trigger('click')
  await flushPromises()
}

function platformCheckbox(wrapper: ReturnType<typeof mountView>, platform: string) {
  const label = wrapper.findAll('label').find(item => item.text().trim() === `admin.groups.platforms.${platform}`)
  expect(label, `platform checkbox "${platform}" not found`).toBeDefined()
  return label!.get('input[type="checkbox"]')
}

function checkedPlatforms(wrapper: ReturnType<typeof mountView>): string[] {
  return wrapper
    .findAll('label')
    .filter(label => label.text().trim().startsWith('admin.groups.platforms.'))
    .filter(label => (label.get('input[type="checkbox"]').element as HTMLInputElement).checked)
    .map(label => label.text().trim().replace('admin.groups.platforms.', ''))
}

function makeChannel(overrides: Partial<Channel> = {}): Channel {
  return {
    id: 1,
    name: 'Composite Channel',
    description: '',
    status: 'active',
    billing_model_source: 'channel_mapped',
    restrict_models: false,
    features_config: {},
    group_ids: [],
    model_pricing: [],
    model_mapping: {},
    apply_pricing_to_account_stats: false,
    account_stats_pricing_rules: [],
    group_selling_pricing_rules: [],
    created_at: '2026-01-01T00:00:00Z',
    updated_at: '2026-01-01T00:00:00Z',
    ...overrides
  }
}

describe('ChannelsView platform removal', () => {
  let stored: Channel[]

  beforeEach(() => {
    vi.clearAllMocks()
    localStorage.clear()
    stored = []
    listChannels.mockImplementation(async () => ({ items: stored, total: stored.length }))
    getGroups.mockResolvedValue([
      { id: 10, name: 'All-in-one Composite', platform: 'composite', rate_multiplier: 1 },
      { id: 11, name: 'Anthropic Group', platform: 'anthropic', rate_multiplier: 1 },
      { id: 22, name: 'OpenAI Group', platform: 'openai', rate_multiplier: 1 }
    ])
    createChannel.mockImplementation(async (request: CreateChannelRequest) => {
      const channel = makeChannel({
        name: request.name,
        group_ids: request.group_ids || [],
        model_pricing: request.model_pricing || [],
        model_mapping: request.model_mapping || {},
        features_config: request.features_config || {},
        account_stats_pricing_rules: request.account_stats_pricing_rules || [],
        group_selling_pricing_rules: request.group_selling_pricing_rules || []
      })
      stored = [channel]
      return channel
    })
    updateChannel.mockImplementation(async (_id: number, request: UpdateChannelRequest) => {
      stored = [{ ...stored[0], ...request } as Channel]
      return stored[0]
    })
  })

  it('keeps an unchecked platform removed on reopen when the channel uses a composite group', async () => {
    stored = [
      makeChannel({
        group_ids: [10],
        model_pricing: [
          {
            platform: 'anthropic',
            models: ['claude-sonnet-4'],
            billing_mode: 'token',
            input_price: 0.000003,
            output_price: 0.000015,
            cache_write_price: null,
            cache_read_price: null,
            image_input_price: null,
            image_output_price: null,
            per_request_price: null,
            intervals: [],
            time_pricing: null
          },
          {
            platform: 'openai',
            models: ['gpt-5'],
            billing_mode: 'token',
            input_price: 0.000002,
            output_price: 0.000008,
            cache_write_price: null,
            cache_read_price: null,
            image_input_price: null,
            image_output_price: null,
            per_request_price: null,
            intervals: [],
            time_pricing: null
          }
        ],
        model_mapping: {
          anthropic: { 'claude-alias': 'claude-sonnet-4' },
          openai: { 'gpt-alias': 'gpt-5' }
        }
      })
    ]

    const wrapper = mountView()
    await flushPromises()
    await clickButton(wrapper, 'common.edit')

    // Only configured platforms should be checked rather than all composite-capable platforms.
    expect(checkedPlatforms(wrapper)).toEqual(['anthropic', 'openai'])

    // Uncheck anthropic and submit.
    await platformCheckbox(wrapper, 'anthropic').setValue(false)
    await wrapper.get('#channel-form').trigger('submit')
    await flushPromises()

    expect(showError).not.toHaveBeenCalled()
    expect(updateChannel).toHaveBeenCalledOnce()
    const payload = updateChannel.mock.calls[0][1] as UpdateChannelRequest
    expect(payload.group_ids).toEqual([10])
    expect(payload.model_pricing?.map(p => p.platform)).toEqual(['openai'])
    expect(payload.model_mapping).toEqual({ openai: { 'gpt-alias': 'gpt-5' } })
    expect(payload.features_config?.composite_platforms).toEqual(['openai'])

    // Reopen edit dialog and verify anthropic stays unchecked.
    await clickButton(wrapper, 'common.edit')
    expect(checkedPlatforms(wrapper)).toEqual(['openai'])
    wrapper.unmount()
  })

  it('persists platform removal on a legacy composite-only channel with no pricing or mapping', async () => {
    stored = [makeChannel({ group_ids: [10], model_pricing: [], model_mapping: {}, features_config: {} })]

    const wrapper = mountView()
    await flushPromises()
    await clickButton(wrapper, 'common.edit')

    const initialChecked = checkedPlatforms(wrapper)
    expect(initialChecked).toContain('gemini')
    expect(initialChecked).toContain('openai')

    // Uncheck gemini and submit.
    await platformCheckbox(wrapper, 'gemini').setValue(false)
    await wrapper.get('#channel-form').trigger('submit')
    await flushPromises()

    expect(showError).not.toHaveBeenCalled()
    expect(updateChannel).toHaveBeenCalledOnce()
    const payload = updateChannel.mock.calls[0][1] as UpdateChannelRequest
    expect(payload.group_ids).toEqual([10])
    expect(payload.features_config?.composite_platforms).not.toContain('gemini')
    expect(payload.features_config?.composite_platforms).toContain('openai')

    // Reopen edit dialog: gemini must remain unchecked.
    await clickButton(wrapper, 'common.edit')
    expect(checkedPlatforms(wrapper)).not.toContain('gemini')
    expect(checkedPlatforms(wrapper)).toContain('openai')
    wrapper.unmount()
  })

  it('preserves only the selected platforms when creating a composite-group channel and removing one later', async () => {
    const wrapper = mountView()
    await flushPromises()

    await clickButton(wrapper, 'admin.channels.createChannel')
    await wrapper.get('input[required]').setValue('Selected Composite Channel')

    await platformCheckbox(wrapper, 'openai').setValue(true)
    await platformCheckbox(wrapper, 'anthropic').setValue(true)

    await clickButton(wrapper, 'admin.groups.platforms.openai')
    const openaiCompositeCheckbox = wrapper
      .findAll('label')
      .filter(label => label.text().includes('All-in-one Composite'))[0]
      .get('input[type="checkbox"]')
    await openaiCompositeCheckbox.setValue(true)

    await clickButton(wrapper, 'admin.groups.platforms.anthropic')
    const anthropicCompositeCheckbox = wrapper
      .findAll('label')
      .filter(label => label.text().includes('All-in-one Composite'))[1]
      .get('input[type="checkbox"]')
    await anthropicCompositeCheckbox.setValue(true)

    await wrapper.get('#channel-form').trigger('submit')
    await flushPromises()

    expect(showError).not.toHaveBeenCalled()
    expect(createChannel).toHaveBeenCalledOnce()
    expect(createChannel.mock.calls[0][0].features_config?.composite_platforms).toEqual(['anthropic', 'openai'])

    // Reopen edit dialog: only anthropic and openai should be checked.
    await clickButton(wrapper, 'common.edit')
    expect(checkedPlatforms(wrapper)).toEqual(['anthropic', 'openai'])

    // Remove anthropic and verify it stays removed on second reopen.
    await platformCheckbox(wrapper, 'anthropic').setValue(false)
    await wrapper.get('#channel-form').trigger('submit')
    await flushPromises()

    expect(showError).not.toHaveBeenCalled()
    expect(updateChannel).toHaveBeenCalledOnce()
    expect(updateChannel.mock.calls[0][1].features_config?.composite_platforms).toEqual(['openai'])

    await clickButton(wrapper, 'common.edit')
    expect(checkedPlatforms(wrapper)).toEqual(['openai'])
    wrapper.unmount()
  })

  it('clears composite_platforms when the last platform referencing the composite group is unchecked', async () => {
    stored = [
      makeChannel({
        group_ids: [10, 11],
        features_config: { composite_platforms: ['openai'] }
      })
    ]

    const wrapper = mountView()
    await flushPromises()
    await clickButton(wrapper, 'common.edit')
    expect(checkedPlatforms(wrapper)).toEqual(['anthropic', 'openai'])

    // Uncheck openai (the only platform holding composite group 10).
    await platformCheckbox(wrapper, 'openai').setValue(false)
    await wrapper.get('#channel-form').trigger('submit')
    await flushPromises()

    expect(showError).not.toHaveBeenCalled()
    expect(updateChannel).toHaveBeenCalledOnce()
    const payload = updateChannel.mock.calls[0][1] as UpdateChannelRequest
    expect(payload.group_ids).toEqual([11])
    expect(payload.features_config).not.toHaveProperty('composite_platforms')

    await clickButton(wrapper, 'common.edit')
    expect(checkedPlatforms(wrapper)).toEqual(['anthropic'])
    wrapper.unmount()
  })

  it('updates local row data immediately so reopening before list refresh resolves does not restore a removed platform', async () => {
    stored = [makeChannel({ group_ids: [11, 22] })]
    let resolveDelayedList: ((value: { items: Channel[]; total: number }) => void) | null = null
    let listCallCount = 0
    listChannels.mockImplementation(() => {
      listCallCount++
      // Initial load + loadAllChannelsForConflict resolve immediately;
      // the reload triggered right after update stays pending to simulate a slow network.
      if (listCallCount === 3) {
        return new Promise(resolve => {
          resolveDelayedList = resolve
        })
      }
      return Promise.resolve({ items: stored, total: stored.length })
    })

    const wrapper = mountView()
    await flushPromises()
    await clickButton(wrapper, 'common.edit')
    expect(checkedPlatforms(wrapper)).toEqual(['anthropic', 'openai'])

    await platformCheckbox(wrapper, 'anthropic').setValue(false)
    await wrapper.get('#channel-form').trigger('submit')
    await flushPromises()

    expect(updateChannel).toHaveBeenCalledOnce()
    // Reopen Edit while the post-save loadChannels() request is still in flight.
    await clickButton(wrapper, 'common.edit')
    expect(checkedPlatforms(wrapper)).toEqual(['openai'])

    resolveDelayedList?.({ items: stored, total: stored.length })
    await flushPromises()
    wrapper.unmount()
  })
})
