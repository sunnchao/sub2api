import { describe, expect, it } from 'vitest'
import { mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import zhLocale from '@/i18n/locales/zh'
import enLocale from '@/i18n/locales/en'
import RechargeTermsModal from '../RechargeTermsModal.vue'

function mountModal(
  props: {
    show?: boolean
    siteName?: string
    confirmedAt?: string
    submitting?: boolean
  } = {},
  locale: 'zh' | 'en' = 'zh',
) {
  const i18n = createI18n({
    legacy: false,
    locale,
    messages: { zh: zhLocale, en: enLocale },
  })
  return mount(RechargeTermsModal, {
    props: {
      show: true,
      siteName: '云影API',
      confirmedAt: '',
      submitting: false,
      ...props,
    },
    global: {
      plugins: [i18n],
      stubs: {
        Teleport: true,
        Transition: false,
        Icon: true,
      },
    },
  })
}

describe('RechargeTermsModal', () => {
  it('requires all 3 checklist items before enabling confirm button and emits confirm once checked', async () => {
    const wrapper = mountModal({ siteName: '云影API' }, 'zh')

    expect(wrapper.get('.modal-title').text()).toBe('云影API充值服务条款')
    expect(wrapper.find('[data-testid="recharge-terms-confirmed-at"]').exists()).toBe(false)

    const confirmBtn = wrapper.get('[data-testid="recharge-terms-confirm-btn"]')
    expect(confirmBtn.attributes('disabled')).toBeDefined()

    // Checking only 2 items keeps confirm disabled.
    await wrapper.get('[data-testid="recharge-terms-item-1"]').trigger('click')
    await wrapper.get('[data-testid="recharge-terms-item-2"]').trigger('click')
    expect(confirmBtn.attributes('disabled')).toBeDefined()

    // Checking the 3rd item enables confirm.
    await wrapper.get('[data-testid="recharge-terms-item-3"]').trigger('click')
    expect(confirmBtn.attributes('disabled')).toBeUndefined()

    // Unchecking one disables confirm again.
    await wrapper.get('[data-testid="recharge-terms-item-2"]').trigger('click')
    expect(confirmBtn.attributes('disabled')).toBeDefined()

    // Re-checking enables and emits confirm.
    await wrapper.get('[data-testid="recharge-terms-item-2"]').trigger('click')
    await confirmBtn.trigger('click')
    expect(wrapper.emitted('confirm')).toHaveLength(1)
    wrapper.unmount()
  })

  it('renders read-only confirmed state with formatted local timestamp when confirmedAt is present', async () => {
    const confirmedIso = '2026-12-19T02:54:58Z'
    const wrapper = mountModal({ siteName: '云影API', confirmedAt: confirmedIso }, 'zh')

    for (const i of [1, 2, 3]) {
      const item = wrapper.get(`[data-testid="recharge-terms-item-${i}"]`)
      expect(item.attributes('aria-checked')).toBe('true')
      expect(item.attributes('disabled')).toBeDefined()
    }

    const confirmBtn = wrapper.get('[data-testid="recharge-terms-confirm-btn"]')
    expect(confirmBtn.attributes('disabled')).toBeDefined()
    await confirmBtn.trigger('click')
    expect(wrapper.emitted('confirm')).toBeUndefined()

    const tsNode = wrapper.get('[data-testid="recharge-terms-confirmed-at"]')
    expect(tsNode.text()).toMatch(/^确认时间：\d{4}-\d{2}-\d{2} \d{2}:\d{2}:\d{2}$/)

    await wrapper.get('[data-testid="recharge-terms-close-btn"]').trigger('click')
    expect(wrapper.emitted('close')).toHaveLength(1)
    wrapper.unmount()
  })

  it('resets unchecked state when closed before confirming and supports English locale', async () => {
    const wrapper = mountModal({ siteName: 'CloudShadow', show: true }, 'en')

    expect(wrapper.get('.modal-title').text()).toBe(
      'CloudShadow Recharge Terms of Service',
    )

    await wrapper.get('[data-testid="recharge-terms-item-1"]').trigger('click')
    expect(wrapper.get('[data-testid="recharge-terms-item-1"]').attributes('aria-checked')).toBe('true')

    await wrapper.setProps({ show: false })
    await wrapper.setProps({ show: true })

    expect(wrapper.get('[data-testid="recharge-terms-item-1"]').attributes('aria-checked')).toBe('false')
    expect(wrapper.get('[data-testid="recharge-terms-confirm-btn"]').attributes('disabled')).toBeDefined()
    wrapper.unmount()
  })

  it('prevents closing while submitting and closes on Escape when idle', async () => {
    const wrapper = mountModal({ submitting: true })

    await wrapper.get('[data-testid="recharge-terms-close-btn"]').trigger('click')
    await wrapper.get('.modal-overlay').trigger('click')
    document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }))
    expect(wrapper.emitted('close')).toBeUndefined()

    await wrapper.setProps({ submitting: false })
    document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }))
    expect(wrapper.emitted('close')).toHaveLength(1)
    wrapper.unmount()
  })
})
