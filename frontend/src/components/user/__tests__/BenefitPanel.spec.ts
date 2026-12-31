import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import BenefitPanel from '../BenefitPanel.vue'

const { benefits } = vi.hoisted(() => ({ benefits: vi.fn() }))
vi.mock('@/api/benefits', () => ({ benefits, benefitDate: (value: string) => value }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))

const request = {
  request_id: 'benefit-01234567-abcd-1234-9abc-123456789012', model: 'deepseek-v4-flash',
  input: '11', output: '8', cache_read: '6', cache_write: '0', consumed: 25, state: 'settled',
  original_usd: 0.000006468, saved_usd: 0.000006468, actual_cost: 0,
  source: 'subscription', benefit_funding_source: 'benefit',
}

async function mountUsage(showLink: boolean) {
  const wrapper = mount(BenefitPanel, {
    props: { kind: 'usage', expanded: true, showLink },
    global: { stubs: { RouterLink: { props: ['to'], template: '<a :href="to"><slot /></a>' } } },
  })
  await flushPromises()
  return wrapper
}

describe('benefit usage ledger', () => {
  beforeEach(() => benefits.mockReset())

  it('shows the settlement, full selectable request ID and labels in the narrow layout without linking to itself', async () => {
    benefits.mockResolvedValue([request])
    const wrapper = await mountUsage(false)
    expect(wrapper.find('a').exists()).toBe(false)
    expect(wrapper.get('tbody tr').classes()).toEqual(expect.arrayContaining([
      'grid', 'grid-cols-2', 'sm:grid-cols-4', 'min-[1350px]:grid-cols-8', 'min-[1800px]:table-row',
    ]))
    expect(wrapper.get('[data-field="model"]').text()).toContain(request.model)
    expect(wrapper.get('[data-field="input"] span').text()).toBe('benefit.input')
    expect(wrapper.get('[data-field="input"]').classes()).toContain('min-[1800px]:px-3')
    const id = wrapper.get('[data-field="request_id"]')
    expect(id.text()).toContain(request.request_id)
    expect(id.classes()).toEqual(expect.arrayContaining(['select-all', 'break-all', 'col-span-2']))
    expect(wrapper.get('[data-field="source"]').text()).toContain('usage.billingSourceBenefit')
    expect(wrapper.get('[data-field="source"]').text()).not.toContain('Subscription')
    expect(wrapper.get('[data-field="saved"]').text()).toContain('0.000006468')
    expect(wrapper.get('[data-field="net"]').text()).toContain('0.00000000')
  })

  it('retains the link elsewhere and keeps pending usage distinct from a zero-cost settlement', async () => {
    benefits.mockResolvedValue([{ ...request, state: 'review' }])
    const wrapper = await mountUsage(true)
    expect(wrapper.get('a').attributes('href')).toBe('/benefits')
    for (const field of ['source', 'net', 'consumed']) {
      expect(wrapper.get('[data-field="' + field + '"]').text()).toContain('—')
    }
  })

  it('shows summary skeleton when showSkeleton is enabled while loading and transitions to values', async () => {
    let resolveSummary!: (value: Array<Record<string, number>>) => void
    benefits.mockReturnValueOnce(
      new Promise<Array<Record<string, number>>>((resolve) => {
        resolveSummary = resolve
      })
    )
    const wrapper = mount(BenefitPanel, {
      props: { kind: 'summary', showLink: false, showSkeleton: true },
      global: { stubs: { RouterLink: { props: ['to'], template: '<a :href="to"><slot /></a>' } } }
    })

    const skeleton = wrapper.get('[data-test="benefit-panel-summary-skeleton"]')
    expect(skeleton.attributes('role')).toBe('status')
    expect(skeleton.attributes('aria-busy')).toBe('true')

    resolveSummary([{ available: 1000, used: 250, held: 50, saved: 1.5 }])
    await flushPromises()

    expect(wrapper.find('[data-test="benefit-panel-summary-skeleton"]').exists()).toBe(false)
    expect(wrapper.text().replaceAll(',', '')).toContain('1000')
    expect(wrapper.text()).toContain('250')
  })

  it('reloads summary in place when refreshKey increments without hiding existing content', async () => {
    benefits.mockResolvedValueOnce([{ available: 1000, used: 200, held: 0, saved: 0.5 }])
    const wrapper = mount(BenefitPanel, {
      props: { kind: 'summary', showLink: false, showSkeleton: true, refreshKey: 0 },
      global: { stubs: { RouterLink: { props: ['to'], template: '<a :href="to"><slot /></a>' } } }
    })
    await flushPromises()
    expect(wrapper.text().replaceAll(',', '')).toContain('1000')

    let resolveNext!: (value: Array<Record<string, number>>) => void
    benefits.mockReturnValueOnce(
      new Promise<Array<Record<string, number>>>((resolve) => {
        resolveNext = resolve
      })
    )
    await wrapper.setProps({ refreshKey: 1 })

    expect(wrapper.find('[data-test="benefit-panel-summary-skeleton"]').exists()).toBe(false)
    expect(wrapper.text().replaceAll(',', '')).toContain('1000')
    expect(wrapper.get('section').attributes('aria-busy')).toBe('true')

    resolveNext([{ available: 800, used: 400, held: 0, saved: 1.2 }])
    await flushPromises()
    expect(wrapper.text()).toContain('800')
    expect(wrapper.get('section').attributes('aria-busy')).toBe('false')
  })
})
