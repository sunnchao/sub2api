import { defineComponent, ref } from 'vue'
import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import channelsAPI, { type ModelPricingStatusItem } from '@/api/admin/channels'
import { useModelPricingStatus } from '../useModelPricingStatus'
import ModelPricingBadge from '@/components/account/ModelPricingBadge.vue'
import ModelPricingStatusBanner from '@/components/account/ModelPricingStatusBanner.vue'

vi.mock('@/api/admin/channels', () => ({
  default: {
    checkModelsPricingStatus: vi.fn()
  }
}))

vi.mock('vue-i18n', async importOriginal => ({
  ...await importOriginal<typeof import('vue-i18n')>(),
  useI18n: () => ({
    t: (key: string, params?: Record<string, unknown>) =>
      params && 'count' in params ? `${key}:${params.count}` :
        params && 'price' in params ? `${key}:${params.price}` : key
  })
}))

const checkModelsPricingStatus = vi.mocked(channelsAPI.checkModelsPricingStatus)

describe('useModelPricingStatus and pricing status components', () => {
  beforeEach(() => {
    vi.useFakeTimers()
    checkModelsPricingStatus.mockReset()
  })

  afterEach(() => {
    vi.useRealTimers()
  })

  it('batches, deduplicates, skips wildcards, and reports missing models', async () => {
    checkModelsPricingStatus.mockResolvedValueOnce([
      {
        model: 'acme-pro',
        configured: true,
        source: 'group',
        billing_mode: 'token',
        input_price: 2e-6,
        output_price: 8e-6
      },
      {
        model: 'acme-unpriced',
        configured: false,
        source: 'missing'
      }
    ])

    const groupIds = ref([20, 10, 20])
    const items = ref([
      { model: ' acme-pro ', target_model: 'upstream-pro' },
      { model: 'ACME-PRO' },
      { model: 'acme-*' },
      { model: 'acme-unpriced' }
    ])

    let state!: ReturnType<typeof useModelPricingStatus>
    const Harness = defineComponent({
      setup() {
        state = useModelPricingStatus({
          platform: 'acme_ai',
          groupIds,
          items,
          debounceMs: 50
        })
        return () => null
      }
    })

    const wrapper = mount(Harness)
    expect(state.loading.value).toBe(true)
    vi.advanceTimersByTime(50)
    await flushPromises()

    expect(checkModelsPricingStatus).toHaveBeenCalledTimes(1)
    expect(checkModelsPricingStatus).toHaveBeenCalledWith({
      platform: 'acme_ai',
      group_ids: [10, 20],
      models: [
        { model: 'acme-pro', target_model: 'upstream-pro' },
        { model: 'acme-unpriced' }
      ]
    })
    expect(state.loading.value).toBe(false)
    expect(state.getStatus('ACME-PRO')?.source).toBe('group')
    expect(state.missingModels.value).toEqual(['acme-unpriced'])
    wrapper.unmount()
  })

  it('ignores stale responses when query changes mid-flight', async () => {
    let resolveFirst!: (items: ModelPricingStatusItem[]) => void
    checkModelsPricingStatus
      .mockImplementationOnce(() => new Promise(resolve => { resolveFirst = resolve }))
      .mockResolvedValueOnce([
        { model: 'model-b', configured: true, source: 'channel', input_price: 1e-6, output_price: 2e-6 }
      ])

    const items = ref([{ model: 'model-a' }])
    let state!: ReturnType<typeof useModelPricingStatus>
    const Harness = defineComponent({
      setup() {
        state = useModelPricingStatus({
          platform: 'acme_ai',
          items,
          debounceMs: 0
        })
        return () => null
      }
    })

    const wrapper = mount(Harness)
    await flushPromises()

    items.value = [{ model: 'model-b' }]
    await flushPromises()

    resolveFirst([{ model: 'model-a', configured: false, source: 'missing' }])
    await flushPromises()

    expect(state.getStatus('model-a')).toBeUndefined()
    expect(state.getStatus('model-b')?.source).toBe('channel')
    wrapper.unmount()
  })

  it('checks a 501-model selection in two batches and summarizes the final model', async () => {
    const items = Array.from({ length: 501 }, (_, index) => ({ model: `acme-${index}` }))
    checkModelsPricingStatus
      .mockResolvedValueOnce(items.slice(0, 500).map(({ model }) => ({ model, source: 'default', configured: true })))
      .mockResolvedValueOnce([{ model: 'acme-500', source: 'missing', configured: false }])

    let state!: ReturnType<typeof useModelPricingStatus>
    const wrapper = mount(defineComponent({
      setup() {
        state = useModelPricingStatus({ platform: 'acme_ai', items, debounceMs: 0 })
        return () => null
      }
    }))
    await flushPromises()

    expect(checkModelsPricingStatus.mock.calls.map(([request]) => request.models.length)).toEqual([500, 1])
    expect(state.getStatus('acme-0')?.source).toBe('default')
    expect(state.missingModels.value).toEqual(['acme-500'])
    expect(state.lookupFailed.value).toBe(false)
    wrapper.unmount()
  })

  it('discards previous badges when a replacement lookup fails', async () => {
    checkModelsPricingStatus
      .mockResolvedValueOnce([{ model: 'acme', source: 'group', configured: true }])
      .mockRejectedValueOnce(new Error('lookup failed'))
    const groupIds = ref([10])
    let state!: ReturnType<typeof useModelPricingStatus>
    const wrapper = mount(defineComponent({
      setup() {
        state = useModelPricingStatus({ platform: 'acme_ai', groupIds, items: [{ model: 'acme' }], debounceMs: 0 })
        return () => null
      }
    }))
    await flushPromises()
    expect(state.getStatus('acme')?.source).toBe('group')

    groupIds.value = [20]
    await flushPromises()

    expect(state.lookupFailed.value).toBe(true)
    expect(state.getStatus('acme')).toBeUndefined()
    expect(state.statusByModel.value).toEqual({})
    wrapper.unmount()
  })

  it('shows one currency symbol per token or per-request price in badge tooltips', () => {
    const badge = mount(ModelPricingBadge, {
      props: {
        status: { model: 'acme', configured: true, source: 'group', billing_mode: 'token', input_price: 0.15e-6, output_price: 0.6e-6 }
      }
    })
    expect(badge.get('[data-testid="model-pricing-badge"]').attributes('title')).toContain('$0.15 / $0.60 /M')

    const requestBadge = mount(ModelPricingBadge, {
      props: {
        status: { model: 'acme', configured: true, source: 'channel', billing_mode: 'per_request', per_request_price: 0.05 }
      }
    })
    expect(requestBadge.get('[data-testid="model-pricing-badge"]').attributes('title')).toBe('admin.accounts.modelPricingStatus.tooltipChannel:$0.05')
  })

  it('renders badge and summary banner for missing vs configured models', () => {
    const missingBadge = mount(ModelPricingBadge, {
      props: {
        status: { model: 'acme-unpriced', configured: false, source: 'missing' }
      }
    })
    expect(missingBadge.get('[data-testid="model-pricing-badge"]').attributes('data-pricing-source')).toBe('missing')
    expect(missingBadge.text()).toBe('admin.accounts.modelPricingStatus.badgeMissing')

    const statusByModel: Record<string, ModelPricingStatusItem> = {
      'acme-pro': { model: 'acme-pro', configured: true, source: 'group', input_price: 1e-6, output_price: 2e-6 },
      'acme-unpriced': { model: 'acme-unpriced', configured: false, source: 'missing' }
    }

    const warningBanner = mount(ModelPricingStatusBanner, {
      props: {
        models: ['acme-pro', 'acme-unpriced'],
        statusByModel
      },
      global: { stubs: { Icon: true } }
    })
    expect(warningBanner.find('[data-testid="model-pricing-missing-banner"]').exists()).toBe(true)
    expect(warningBanner.text()).toContain('admin.accounts.modelPricingStatus.missingTitle:1')

    const okBanner = mount(ModelPricingStatusBanner, {
      props: {
        models: ['acme-pro'],
        statusByModel
      },
      global: { stubs: { Icon: true } }
    })
    expect(okBanner.find('[data-testid="model-pricing-missing-banner"]').exists()).toBe(false)
    expect(okBanner.get('[data-testid="model-pricing-all-configured"]').text()).toBe(
      'admin.accounts.modelPricingStatus.allConfigured:1'
    )
  })
})
