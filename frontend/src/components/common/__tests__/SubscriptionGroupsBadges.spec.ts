import { enableAutoUnmount, mount } from '@vue/test-utils'
import { afterEach, describe, expect, it } from 'vitest'
import { createI18n } from 'vue-i18n'
import SubscriptionGroupsBadges from '../SubscriptionGroupsBadges.vue'
import type { SubscriptionGroupDisplayItem } from '@/utils/subscriptionGroups'

enableAutoUnmount(afterEach)

const i18n = createI18n({
  legacy: false,
  locale: 'zh',
  fallbackWarn: false,
  missingWarn: false,
  messages: {
    zh: {
      common: { close: '关闭' },
      payment: {
        groupFallback: '分组 #{id}',
        groupUnavailable: '已缺失',
        groupDisabled: '已禁用',
        boundGroupsCount: '共绑定 {count} 个分组',
      },
    },
  },
})

function mountBadges(items: SubscriptionGroupDisplayItem[], props: Record<string, unknown> = {}) {
  return mount(SubscriptionGroupsBadges, {
    props: { items, ...props },
    global: {
      plugins: [i18n],
      stubs: {
        transition: { template: '<slot />' },
        GroupBadge: {
          props: ['name', 'platform', 'rateMultiplier', 'showRate', 'peakRateEnabled', 'peakRateMultiplier'],
          template: '<span data-testid="group-badge-stub" :data-show-rate="String(showRate)">{{ name }}<em v-if="showRate && rateMultiplier !== undefined"> ×{{ rateMultiplier }}</em><em v-if="showRate && peakRateEnabled"> peak:{{ peakRateMultiplier }}</em></span>',
        },
      },
    },
  })
}

describe('SubscriptionGroupsBadges', () => {
  it('renders a single group without a +N button and with showRate=false by default', () => {
    const wrapper = mountBadges([
      { id: 1, name: 'Claude Sub', platform: 'anthropic', rate_multiplier: 1.2, status: 'active' },
    ])
    const badges = wrapper.findAll('[data-testid="group-badge-stub"]')
    expect(badges).toHaveLength(1)
    expect(badges[0].text()).toContain('Claude Sub')
    expect(badges[0].attributes('data-show-rate')).toBe('false')
    expect(wrapper.find('[data-testid="subscription-groups-more-btn"]').exists()).toBe(false)
  })

  it('caps visible badges at maxVisible, opens Teleport popover with details and model scopes, and closes on Escape', async () => {
    const wrapper = mountBadges([
      { id: 1, name: 'Claude Sub', platform: 'anthropic', rate_multiplier: 1.0, status: 'active' },
      { id: 2, name: 'OpenAI Std', platform: 'openai', rate_multiplier: 1.5, peak_rate_enabled: true, peak_rate_multiplier: 2.0, status: 'active' },
      { id: 3, name: 'Antigravity', platform: 'antigravity', rate_multiplier: 0.8, status: 'active', supported_model_scopes: ['claude', 'gemini_text'] },
    ])
    expect(wrapper.findAll('[data-testid="group-badge-stub"]')).toHaveLength(2)
    const moreBtn = wrapper.get('[data-testid="subscription-groups-more-btn"]')
    expect(moreBtn.text()).toBe('+1')

    await moreBtn.trigger('click')
    const popover = document.body.querySelector('[data-testid="subscription-groups-popover"]')
    expect(popover).not.toBeNull()
    const text = popover?.textContent || ''
    expect(text).toContain('共绑定 3 个分组')
    expect(text).toContain('Claude Sub ×1')
    expect(text).toContain('OpenAI Std ×1.5 peak:2')
    expect(text).toContain('Antigravity ×0.8')
    expect(text).toContain('Claude')
    expect(text).toContain('Gemini')

    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }))
    await wrapper.vm.$nextTick()
    expect(document.body.querySelector('[data-testid="subscription-groups-popover"]')).toBeNull()
  })

  it('renders fallback unavailable badge for soft-deleted/missing groups and disabled badge for inactive groups', () => {
    const wrapper = mountBadges([
      { id: 99, name: '', missing: true },
      { id: 2, name: 'Paused OpenAI', platform: 'openai', status: 'inactive', inactive: true, rate_multiplier: 1.0 },
    ])
    const missing = wrapper.get('[data-testid="subscription-group-missing"]')
    expect(missing.text()).toContain('分组 #99')
    expect(missing.text()).toContain('已缺失')
    expect(missing.text()).not.toContain('0x')

    const disabled = wrapper.get('[data-testid="subscription-group-disabled"]')
    expect(disabled.text()).toBe('已禁用')
  })
})
