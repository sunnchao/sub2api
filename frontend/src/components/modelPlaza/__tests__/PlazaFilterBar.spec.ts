import { describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import PlazaFilterBar from '../PlazaFilterBar.vue'

vi.mock('vue-i18n', async () => {
  const actual = await vi.importActual<typeof import('vue-i18n')>('vue-i18n')
  return {
    ...actual,
    useI18n: () => ({
      t: (key: string) => key
    })
  }
})

function findButton(wrapper: ReturnType<typeof mount>, label: string) {
  const target = label.toLowerCase()
  const btn = wrapper.findAll('button').find((b) => b.text().trim().toLowerCase() === target)
  if (!btn) {
    throw new Error(`Button "${label}" not found`)
  }
  return btn
}

describe('PlazaFilterBar', () => {
  const groups = [
    {
      id: 1,
      name: 'Token Plan',
      platform: 'composite',
      platforms: ['composite', 'openai', 'gemini'],
      rate: 1
    },
    {
      id: 2,
      name: 'codex-pro',
      platform: 'openai',
      platforms: ['openai'],
      rate: 0.45
    },
    {
      id: 3,
      name: 'Claude VIP',
      platform: 'anthropic',
      platforms: ['anthropic'],
      rate: 1
    }
  ]

  const baseProps = {
    platforms: ['anthropic', 'composite', 'gemini', 'openai'],
    groups,
    rates: [0.45, 1],
    platform: 'all',
    groupId: 'all' as number | 'all',
    rate: 'all' as number | 'all',
    search: ''
  }

  it('选中 composite 分组时，其包含的 concrete 平台（openai/gemini）保持可点不置灰，无关平台置灰', () => {
    const wrapper = mount(PlazaFilterBar, {
      props: { ...baseProps, groupId: 1 }
    })

    expect(findButton(wrapper, 'composite').attributes('disabled')).toBeUndefined()
    expect(findButton(wrapper, 'openai').attributes('disabled')).toBeUndefined()
    expect(findButton(wrapper, 'gemini').attributes('disabled')).toBeUndefined()
    expect(findButton(wrapper, 'anthropic').attributes('disabled')).toBeDefined()
    wrapper.unmount()
  })

  it('选中普通分组时仅其自身平台可点', () => {
    const wrapper = mount(PlazaFilterBar, {
      props: { ...baseProps, groupId: 2 }
    })

    expect(findButton(wrapper, 'openai').attributes('disabled')).toBeUndefined()
    expect(findButton(wrapper, 'composite').attributes('disabled')).toBeDefined()
    expect(findButton(wrapper, 'gemini').attributes('disabled')).toBeDefined()
    expect(findButton(wrapper, 'anthropic').attributes('disabled')).toBeDefined()
    wrapper.unmount()
  })

  it('选中具体平台时，包含该平台模型的 composite 分组与对应倍率均保持可点', () => {
    const wrapper = mount(PlazaFilterBar, {
      props: { ...baseProps, platform: 'gemini' }
    })

    expect(findButton(wrapper, 'Token Plan').attributes('disabled')).toBeUndefined()
    expect(findButton(wrapper, 'codex-pro').attributes('disabled')).toBeDefined()
    expect(findButton(wrapper, 'Claude VIP').attributes('disabled')).toBeDefined()
    expect(findButton(wrapper, '1x').attributes('disabled')).toBeUndefined()
    expect(findButton(wrapper, '0.45x').attributes('disabled')).toBeDefined()
    wrapper.unmount()
  })

  it('未传 platforms 时回退使用 group.platform 判断联动', () => {
    const wrapper = mount(PlazaFilterBar, {
      props: {
        ...baseProps,
        groups: [{ id: 10, name: 'legacy', platform: 'openai', rate: 1 }],
        groupId: 10
      }
    })

    expect(findButton(wrapper, 'openai').attributes('disabled')).toBeUndefined()
    expect(findButton(wrapper, 'gemini').attributes('disabled')).toBeDefined()
    wrapper.unmount()
  })
})
