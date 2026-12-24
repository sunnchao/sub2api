import { defineComponent } from 'vue'
import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import type { Channel, MigrateChannelPlatformRequest, MigrateChannelPlatformResponse } from '@/api/admin/channels'
import ChannelsView from '@/views/admin/ChannelsView.vue'

const { listChannels, updateChannel, migratePlatform, getGroups, showSuccess, showError } = vi.hoisted(() => ({
  listChannels: vi.fn(),
  updateChannel: vi.fn(),
  migratePlatform: vi.fn(),
  getGroups: vi.fn(),
  showSuccess: vi.fn(),
  showError: vi.fn()
}))

vi.mock('@/api/admin', () => ({
  adminAPI: {
    channels: { list: listChannels, create: vi.fn(), update: updateChannel, migratePlatform },
    groups: { getAll: getGroups },
    settings: { getWebSearchEmulationConfig: vi.fn().mockResolvedValue({ enabled: false }) }
  }
}))

vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showSuccess, showError }) }))

vi.mock('vue-i18n', async () => ({
  ...await vi.importActual<typeof import('vue-i18n')>('vue-i18n'),
  useI18n: () => ({ t: (key: string) => key })
}))

const SelectStub = defineComponent({
  props: ['modelValue', 'options', 'disabled'],
  emits: ['update:modelValue'],
  template: `<select :value="modelValue" :disabled="disabled" @change="$emit('update:modelValue', $event.target.value)">
    <option value=""></option>
    <option v-for="opt in options || []" :key="opt.value" :value="opt.value" :disabled="opt.disabled">{{ opt.label }}</option>
  </select>`
})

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
          template: '<div v-for="row in data" :key="row.id" :data-channel-id="row.id"><slot name="cell-actions" :row="row" /></div>'
        }),
        Pagination: true,
        ConfirmDialog: true,
        EmptyState: true,
        Select: SelectStub,
        Icon: true,
        PlatformIcon: true,
        PricingEntryCard: true
      }
    }
  })
}

function makeChannel(overrides: Partial<Channel> & { id: number; name: string }): Channel {
  return {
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

async function openEditForChannel(wrapper: ReturnType<typeof mountView>, channelId: number) {
  const row = wrapper.get(`[data-channel-id="${channelId}"]`)
  const editButton = row.findAll('button').find(btn => btn.text().trim() === 'common.edit')
  expect(editButton).toBeDefined()
  await editButton!.trigger('click')
  await flushPromises()
}

async function clickPlatformTab(wrapper: ReturnType<typeof mountView>, platform: string) {
  const tab = wrapper.findAll('button').find(btn => btn.text().trim() === `admin.groups.platforms.${platform}`)
  expect(tab, `platform tab "${platform}" not found`).toBeDefined()
  await tab!.trigger('click')
  await flushPromises()
}

function platformCheckbox(wrapper: ReturnType<typeof mountView>, platform: string) {
  const label = wrapper.findAll('label').find(item => item.text().trim() === `admin.groups.platforms.${platform}`)
  expect(label).toBeDefined()
  return label!.get('input[type="checkbox"]')
}

function checkedPlatforms(wrapper: ReturnType<typeof mountView>): string[] {
  return wrapper
    .findAll('label')
    .filter(label => label.text().trim().startsWith('admin.groups.platforms.'))
    .filter(label => (label.get('input[type="checkbox"]').element as HTMLInputElement).checked)
    .map(label => label.text().trim().replace('admin.groups.platforms.', ''))
}

describe('ChannelsView platform migration', () => {
  let stored: Channel[]

  beforeEach(() => {
    vi.clearAllMocks()
    localStorage.clear()
    stored = [
      makeChannel({ id: 1, name: 'Source Channel', group_ids: [11, 22] }),
      makeChannel({ id: 2, name: 'Target Channel', group_ids: [33] }),
      makeChannel({ id: 3, name: 'Conflict Channel', group_ids: [12] })
    ]
    listChannels.mockImplementation(async () => ({ items: stored, total: stored.length }))
    getGroups.mockResolvedValue([
      { id: 10, name: 'All-in-one Composite', platform: 'composite', rate_multiplier: 1 },
      { id: 11, name: 'Anthropic A', platform: 'anthropic', rate_multiplier: 1 },
      { id: 12, name: 'Anthropic B', platform: 'anthropic', rate_multiplier: 1 },
      { id: 22, name: 'OpenAI A', platform: 'openai', rate_multiplier: 1 },
      { id: 33, name: 'Gemini A', platform: 'gemini', rate_multiplier: 1 }
    ])
  })

  it('migrates a persisted platform to a non-conflicting target channel and updates the open dialog', async () => {
    migratePlatform.mockImplementation(async (_id: number, req: MigrateChannelPlatformRequest): Promise<MigrateChannelPlatformResponse> => {
      expect(req).toEqual({ platform: 'anthropic', target_channel_id: 2 })
      const updatedSource = makeChannel({ id: 1, name: 'Source Channel', group_ids: [22] })
      const updatedTarget = makeChannel({ id: 2, name: 'Target Channel', group_ids: [33, 11] })
      stored = [updatedSource, updatedTarget, stored[2]]
      return {
        source_channel: updatedSource,
        target_channel: updatedTarget,
        moved_group_ids: [11],
        retained_composite_group_ids: []
      }
    })

    const wrapper = mountView()
    await flushPromises()

    await openEditForChannel(wrapper, 1)
    expect(checkedPlatforms(wrapper)).toEqual(['anthropic', 'openai'])

    await clickPlatformTab(wrapper, 'anthropic')
    const migrateButtons = wrapper.findAll('[data-testid="channel-migrate-platform-btn"]')
    expect(migrateButtons.length).toBeGreaterThan(0)
    await migrateButtons[0].trigger('click')
    await flushPromises()

    // Target select marks the conflicting channel disabled and preselects the valid target channel.
    const select = wrapper.get('[data-testid="channel-migrate-target-select"]')
    const options = select.findAll('option').filter(opt => opt.attributes('value') !== '')
    expect(options).toHaveLength(2)
    expect(options[0].attributes('value')).toBe('2')
    expect(options[0].attributes('disabled')).toBeUndefined()
    expect(options[1].attributes('value')).toBe('3')
    expect(options[1].attributes('disabled')).toBeDefined()
    expect(options[1].text()).toContain('admin.channels.form.migratePlatformConflictTag')
    expect((select.element as HTMLSelectElement).value).toBe('2')

    await wrapper.get('[data-testid="channel-migrate-platform-confirm"]').trigger('click')
    await flushPromises()

    expect(showError).not.toHaveBeenCalled()
    expect(migratePlatform).toHaveBeenCalledOnce()
    expect(showSuccess).toHaveBeenCalledWith('admin.channels.form.migratePlatformSuccess')
    // Anthropic is removed from the open dialog while OpenAI stays checked.
    expect(checkedPlatforms(wrapper)).toEqual(['openai'])
    wrapper.unmount()
  })

  it('disables confirmation when all other channels already have the same platform', async () => {
    stored = [
      makeChannel({ id: 1, name: 'Source Channel', group_ids: [11] }),
      makeChannel({ id: 3, name: 'Conflict Channel', group_ids: [12] })
    ]

    const wrapper = mountView()
    await flushPromises()
    await openEditForChannel(wrapper, 1)
    await clickPlatformTab(wrapper, 'anthropic')

    await wrapper.get('[data-testid="channel-migrate-platform-btn"]').trigger('click')
    await flushPromises()

    expect(wrapper.text()).toContain('admin.channels.form.migratePlatformAllTargetConflict')
    const confirmButton = wrapper.get('[data-testid="channel-migrate-platform-confirm"]')
    expect(confirmButton.attributes('disabled')).toBeDefined()
    expect(migratePlatform).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it('does not show the migrate button for a newly checked unsaved platform', async () => {
    stored = [
      makeChannel({ id: 1, name: 'Source Channel', group_ids: [11] }),
      makeChannel({ id: 2, name: 'Target Channel', group_ids: [33] })
    ]

    const wrapper = mountView()
    await flushPromises()
    await openEditForChannel(wrapper, 1)

    // Enable gemini locally without saving.
    await platformCheckbox(wrapper, 'gemini').setValue(true)
    await flushPromises()

    // Only the persisted anthropic tab renders a migrate button (not the unsaved gemini tab).
    expect(wrapper.findAll('[data-testid="channel-migrate-platform-btn"]')).toHaveLength(1)
    wrapper.unmount()
  })

  it('shows composite retention guidance and toast when shared composite groups remain on source', async () => {
    stored = [
      makeChannel({
        id: 1,
        name: 'Composite Source',
        group_ids: [10],
        features_config: { composite_platforms: ['anthropic', 'openai'] },
        model_pricing: [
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
        ]
      }),
      makeChannel({ id: 2, name: 'Target Channel', group_ids: [33] })
    ]

    migratePlatform.mockResolvedValue({
      source_channel: makeChannel({
        id: 1,
        name: 'Composite Source',
        group_ids: [10],
        features_config: { composite_platforms: ['anthropic'] }
      }),
      target_channel: makeChannel({
        id: 2,
        name: 'Target Channel',
        group_ids: [33],
        model_pricing: stored[0].model_pricing
      }),
      moved_group_ids: [],
      retained_composite_group_ids: [10]
    })

    const wrapper = mountView()
    await flushPromises()
    await openEditForChannel(wrapper, 1)
    await clickPlatformTab(wrapper, 'openai')

    // Click the second migrate button (openai tab).
    const migrateButtons = wrapper.findAll('[data-testid="channel-migrate-platform-btn"]')
    await migrateButtons[1].trigger('click')
    await flushPromises()

    expect(wrapper.text()).toContain('admin.channels.form.migratePlatformCompositeHint')

    await wrapper.get('[data-testid="channel-migrate-platform-confirm"]').trigger('click')
    await flushPromises()

    expect(migratePlatform).toHaveBeenCalledWith(1, { platform: 'openai', target_channel_id: 2 })
    expect(showSuccess).toHaveBeenCalledWith('admin.channels.form.migratePlatformSuccessRetainedComposite')
    expect(checkedPlatforms(wrapper)).toEqual(['anthropic'])
    wrapper.unmount()
  })

  it('surfaces backend error without removing the platform if migration fails', async () => {
    migratePlatform.mockRejectedValue(new Error('target channel already has this platform configured'))

    const wrapper = mountView()
    await flushPromises()
    await openEditForChannel(wrapper, 1)
    await clickPlatformTab(wrapper, 'anthropic')

    await wrapper.findAll('[data-testid="channel-migrate-platform-btn"]')[0].trigger('click')
    await flushPromises()
    await wrapper.get('[data-testid="channel-migrate-platform-confirm"]').trigger('click')
    await flushPromises()

    expect(showError).toHaveBeenCalled()
    expect(checkedPlatforms(wrapper)).toEqual(['anthropic', 'openai'])
    wrapper.unmount()
  })
})
