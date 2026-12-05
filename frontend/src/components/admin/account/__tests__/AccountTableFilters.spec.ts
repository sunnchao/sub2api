import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'

import AccountTableFilters from '../AccountTableFilters.vue'

vi.mock('vue-i18n', () => ({
  useI18n: () => ({
    t: (key: string) => key
  })
}))

const mountFilters = () => mount(AccountTableFilters, {
  props: {
    searchQuery: '',
    filters: {
      platform: '',
      type: '',
      status: '',
      privacy_mode: '',
      group: '',
      model: ''
    }
  },
  global: {
    stubs: {
      Icon: true
    }
  }
})

describe('AccountTableFilters model search', () => {
  beforeEach(() => vi.useFakeTimers())
  afterEach(() => vi.useRealTimers())

  it('emits the model filter immediately and reloads after debounce', async () => {
    const wrapper = mountFilters()
    const modelInput = wrapper.findAll('input')[1]

    await modelInput.setValue('claude')

    expect(wrapper.emitted('update:filters')?.at(-1)?.[0]).toMatchObject({ model: 'claude' })
    expect(wrapper.emitted('change')).toBeUndefined()
    await vi.advanceTimersByTimeAsync(300)
    expect(wrapper.emitted('change')).toHaveLength(1)
  })

  it('clears the model filter immediately with the clear button', async () => {
    const wrapper = mountFilters()
    await wrapper.setProps({ filters: { ...wrapper.props('filters'), model: 'gpt-5.4' } })

    await wrapper.get('button[aria-label="common.clear"]').trigger('click')

    expect(wrapper.emitted('update:filters')?.at(-1)?.[0]).toMatchObject({ model: '' })
    expect(wrapper.emitted('change')).toHaveLength(1)
  })
})
