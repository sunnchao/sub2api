import { defineComponent } from 'vue'
import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import type { Channel, CreateChannelRequest } from '@/api/admin/channels'
import ChannelsView from '@/views/admin/ChannelsView.vue'

const { list, create, update, getGroups, showError, getModelDefaultPricing } = vi.hoisted(() => ({
  list: vi.fn(), create: vi.fn(), update: vi.fn(), getGroups: vi.fn(), showError: vi.fn(),
  getModelDefaultPricing: vi.fn(),
}))

vi.mock('@/api/admin', () => ({
  adminAPI: {
    channels: { list, create, update },
    groups: { getAll: getGroups },
    settings: { getWebSearchEmulationConfig: vi.fn().mockResolvedValue({ enabled: false }) }
  }
}))
vi.mock('@/api/admin/channels', () => ({
  default: { getModelDefaultPricing }
}))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showSuccess: vi.fn(), showError }) }))
vi.mock('vue-i18n', async () => ({
  ...await vi.importActual<typeof import('vue-i18n')>('vue-i18n'),
  useI18n: () => ({ t: (key: string) => key })
}))

// 真实 <select> 替身：默认的 Select 桩不转发 update:modelValue，无法切换计费模式。
const SelectStub = defineComponent({
  props: ['modelValue', 'options'],
  emits: ['update:modelValue'],
  template: `<select :value="modelValue" @change="$emit('update:modelValue', $event.target.value)">
    <option v-for="opt in options || []" :key="opt.value" :value="opt.value">{{ opt.label }}</option>
  </select>`,
})

function mountView(extraStubs: Record<string, unknown> = {}) {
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
        Select: true, Icon: true, PlatformIcon: true,
        ...extraStubs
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
    getModelDefaultPricing.mockResolvedValue({ found: false })
    create.mockImplementation(async (request: CreateChannelRequest) => makeChannel(request))
    update.mockImplementation(async (_id: number, request: CreateChannelRequest) => makeChannel(request))
  })

  async function openGroupSellingRule(wrapper: ReturnType<typeof mountView>) {
    const groupRuleButton = wrapper.findAll('button').find(item => item.text().includes('admin.channels.form.addGroupSellingRule'))
    expect(groupRuleButton).toBeDefined()
    await groupRuleButton!.trigger('click')
    await flushPromises()

    const groupLabels = wrapper.findAll('label').filter(label => label.text().includes('OpenAI group'))
    expect(groupLabels.length).toBeGreaterThan(1)
    await groupLabels.at(-1)!.get('input[type="checkbox"]').setValue(true)
  }

  it('saves a selected group with a per-model price multiplier on the pricing card', async () => {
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

    await openGroupSellingRule(wrapper)

    const addPricing = wrapper.findAll('button').filter(item => item.text() === '+ common.add').at(-1)!
    await addPricing.trigger('click')
    await flushPromises()

    const modelInput = wrapper.get('input[placeholder="admin.channels.form.modelsPlaceholder"]')
    await modelInput.setValue('gpt-5.1')
    await modelInput.trigger('keydown', { key: 'Enter' })
    await flushPromises()

    const multiplier = wrapper.get('[data-testid="model-rate-multiplier"]')
    await multiplier.setValue('2.5')
    await wrapper.get('#channel-form').trigger('submit')
    await flushPromises()

    expect(showError).not.toHaveBeenCalled()
    expect(create).toHaveBeenCalledOnce()
    expect(create.mock.calls[0][0].group_selling_pricing_rules).toEqual([{
      name: '', group_ids: [22], rate_multiplier: null,
      pricing: [expect.objectContaining({ models: ['gpt-5.1'], rate_multiplier: 2.5 })],
    }])
    wrapper.unmount()
  })

  it('saves a rule-level multiplier without requiring per-model prices', async () => {
    const wrapper = mountView()
    await flushPromises()
    await wrapper.findAll('button').find(item => item.text() === 'admin.channels.createChannel')!.trigger('click')
    await flushPromises()
    await wrapper.get('input[required]').setValue('Rule multiplier channel')
    await wrapper.findAll('label').find(label => label.text() === 'admin.groups.platforms.openai')!
      .get('input[type="checkbox"]').setValue(true)
    await wrapper.findAll('button').filter(item => item.text() === 'admin.groups.platforms.openai').at(-1)!.trigger('click')
    await flushPromises()
    await wrapper.findAll('label').find(label => label.text().includes('OpenAI group'))!
      .get('input[type="checkbox"]').setValue(true)

    await openGroupSellingRule(wrapper)
    const multiplierMode = wrapper.findAll('label')
      .find(label => label.text().includes('admin.channels.form.groupSellingRuleModeMultiplier'))!
    await multiplierMode.get('input[type="radio"]').setValue(true)
    await flushPromises()
    await wrapper.get('[data-testid="group-selling-rate-multiplier"]').setValue('1.8')
    await wrapper.get('#channel-form').trigger('submit')
    await flushPromises()

    expect(showError).not.toHaveBeenCalled()
    expect(create).toHaveBeenCalledOnce()
    expect(create.mock.calls[0][0].group_selling_pricing_rules).toEqual([{
      name: '', group_ids: [22], rate_multiplier: 1.8, pricing: [],
    }])
    wrapper.unmount()
  })

  it('saves a per-request group selling card with only a multiplier', async () => {
    const wrapper = mountView({ Select: SelectStub })
    await flushPromises()
    await wrapper.findAll('button').find(item => item.text() === 'admin.channels.createChannel')!.trigger('click')
    await flushPromises()
    await wrapper.get('input[required]').setValue('Per-request pricing channel')
    await wrapper.findAll('label').find(label => label.text() === 'admin.groups.platforms.openai')!
      .get('input[type="checkbox"]').setValue(true)
    await wrapper.findAll('button').filter(item => item.text() === 'admin.groups.platforms.openai').at(-1)!.trigger('click')
    await flushPromises()
    await wrapper.findAll('label').find(label => label.text().includes('OpenAI group'))!
      .get('input[type="checkbox"]').setValue(true)

    await openGroupSellingRule(wrapper)
    await wrapper.findAll('button').filter(item => item.text() === '+ common.add').at(-1)!.trigger('click')
    await flushPromises()

    const modelInput = wrapper.get('input[placeholder="admin.channels.form.modelsPlaceholder"]')
    await modelInput.setValue('gemini-3.8-flash-c')
    await modelInput.trigger('keydown', { key: 'Enter' })
    await flushPromises()

    const billingMode = wrapper.findAll('select')
      .find(select => select.findAll('option').some(option => option.attributes('value') === 'per_request'))!
    expect(billingMode).toBeDefined()
    await billingMode.setValue('per_request')
    await flushPromises()
    await wrapper.get('[data-testid="model-rate-multiplier"]').setValue('1.5')
    await wrapper.get('#channel-form').trigger('submit')
    await flushPromises()

    expect(showError).not.toHaveBeenCalled()
    expect(create).toHaveBeenCalledOnce()
    expect(create.mock.calls[0][0].group_selling_pricing_rules).toEqual([{
      name: '', group_ids: [22], rate_multiplier: null,
      pricing: [expect.objectContaining({
        models: ['gemini-3.8-flash-c'], billing_mode: 'per_request', rate_multiplier: 1.5, per_request_price: null,
      })],
    }])
    wrapper.unmount()
  })

  it('strips auto-filled token prices after switching a group selling card to per_request multiplier mode', async () => {
    getModelDefaultPricing.mockResolvedValue({
      found: true,
      input_price: 7.5e-7,
      output_price: 3.75e-6,
      cache_write_price: 0,
      cache_read_price: 7.5e-8,
      image_input_price: 0,
      image_output_price: 0,
    })
    const wrapper = mountView({ Select: SelectStub })
    await flushPromises()
    await wrapper.findAll('button').find(item => item.text() === 'admin.channels.createChannel')!.trigger('click')
    await flushPromises()
    await wrapper.get('input[required]').setValue('Per-request clean channel')
    await wrapper.findAll('label').find(label => label.text() === 'admin.groups.platforms.openai')!
      .get('input[type="checkbox"]').setValue(true)
    await wrapper.findAll('button').filter(item => item.text() === 'admin.groups.platforms.openai').at(-1)!.trigger('click')
    await flushPromises()
    await wrapper.findAll('label').find(label => label.text().includes('OpenAI group'))!
      .get('input[type="checkbox"]').setValue(true)

    await openGroupSellingRule(wrapper)
    await wrapper.findAll('button').filter(item => item.text() === '+ common.add').at(-1)!.trigger('click')
    await flushPromises()

    const modelInput = wrapper.get('input[placeholder="admin.channels.form.modelsPlaceholder"]')
    await modelInput.setValue('gemini-3.8-flash-c')
    await modelInput.trigger('keydown', { key: 'Enter' })
    await flushPromises()

    const billingMode = wrapper.findAll('select')
      .find(select => select.findAll('option').some(option => option.attributes('value') === 'per_request'))!
    await billingMode.setValue('per_request')
    await flushPromises()
    await wrapper.get('[data-testid="model-rate-multiplier"]').setValue('4')
    await wrapper.get('#channel-form').trigger('submit')
    await flushPromises()

    expect(showError).not.toHaveBeenCalled()
    expect(create).toHaveBeenCalledOnce()
    expect(create.mock.calls[0][0].group_selling_pricing_rules).toEqual([{
      name: '', group_ids: [22], rate_multiplier: null,
      pricing: [expect.objectContaining({
        models: ['gemini-3.8-flash-c'],
        billing_mode: 'per_request',
        rate_multiplier: 4,
        input_price: null,
        output_price: null,
        cache_write_price: null,
        cache_read_price: null,
        image_input_price: null,
        image_output_price: null,
        per_request_price: null,
      })],
    }])
    wrapper.unmount()
  })

  it('rejects a non-positive per-model price multiplier before submitting', async () => {
    const wrapper = mountView()
    await flushPromises()
    await wrapper.findAll('button').find(item => item.text() === 'admin.channels.createChannel')!.trigger('click')
    await flushPromises()
    await wrapper.get('input[required]').setValue('Group pricing channel')
    await wrapper.findAll('label').find(label => label.text() === 'admin.groups.platforms.openai')!
      .get('input[type="checkbox"]').setValue(true)
    await wrapper.findAll('button').filter(item => item.text() === 'admin.groups.platforms.openai').at(-1)!.trigger('click')
    await flushPromises()
    await wrapper.findAll('label').find(label => label.text().includes('OpenAI group'))!
      .get('input[type="checkbox"]').setValue(true)

    await openGroupSellingRule(wrapper)
    await wrapper.findAll('button').filter(item => item.text() === '+ common.add').at(-1)!.trigger('click')
    await flushPromises()
    const modelInput = wrapper.get('input[placeholder="admin.channels.form.modelsPlaceholder"]')
    await modelInput.setValue('gpt-5.1')
    await modelInput.trigger('keydown', { key: 'Enter' })
    await flushPromises()
    await wrapper.get('[data-testid="model-rate-multiplier"]').setValue('0')
    await wrapper.get('#channel-form').trigger('submit')

    expect(create).not.toHaveBeenCalled()
    expect(showError).toHaveBeenCalledWith(expect.stringContaining('modelRateMultiplierPositive'))
    wrapper.unmount()
  })
})
