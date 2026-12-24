import { afterEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import { nextTick } from 'vue'
import BaseDialog from '../BaseDialog.vue'

vi.mock('vue-i18n', () => ({
  useI18n: () => ({ t: (key: string) => key })
}))

describe('BaseDialog', () => {
  afterEach(() => {
    document.body.innerHTML = ''
    document.body.classList.remove('modal-open')
  })

  it('resets body scroll position when reopened', async () => {
    const wrapper = mount(BaseDialog, {
      attachTo: document.body,
      props: { show: false, title: 'Details' },
      slots: { default: '<div style="height: 2000px">content</div>' },
      global: { stubs: { Icon: true } }
    })

    await wrapper.setProps({ show: true })
    await nextTick()
    const body = document.body.querySelector<HTMLElement>('.modal-body')
    expect(body).not.toBeNull()
    body!.scrollTop = 480

    await wrapper.setProps({ show: false })
    await wrapper.setProps({ show: true })
    await nextTick()

    expect(document.body.querySelector<HTMLElement>('.modal-body')?.scrollTop).toBe(0)
    wrapper.unmount()
  })

  it('applies fullHeight layout classes and non-submit close button type', async () => {
    const wrapper = mount(BaseDialog, {
      attachTo: document.body,
      props: { show: true, title: 'Workspace', fullHeight: true, bodyClass: '!p-0' },
      slots: {
        default: '<div>body</div>',
        footer: '<button type="button">Close</button>'
      },
      global: { stubs: { Icon: true } }
    })

    await nextTick()
    const content = document.body.querySelector<HTMLElement>('.modal-content')
    const body = document.body.querySelector<HTMLElement>('.modal-body')
    const closeBtn = document.body.querySelector<HTMLButtonElement>('button[aria-label="Close modal"]')

    expect(content?.classList.contains('modal-content-full-height')).toBe(true)
    expect(body?.classList.contains('modal-body-flex')).toBe(true)
    expect(body?.classList.contains('!p-0')).toBe(true)
    expect(closeBtn?.type).toBe('button')
    expect(document.body.querySelector('.modal-footer')?.textContent).toContain('Close')
    wrapper.unmount()
  })
})
