import { describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import ModelPlazaContent from '../ModelPlazaContent.vue'
import PlazaGroupSection from '../PlazaGroupSection.vue'
import type { ModelPlazaGroup, ModelPlazaResponse, PlazaModel } from '@/api/modelPlaza'

vi.mock('vue-i18n', async () => {
  const actual = await vi.importActual<typeof import('vue-i18n')>('vue-i18n')
  return {
    ...actual,
    useI18n: () => ({
      t: (key: string) => key
    })
  }
})

vi.mock('@/stores/auth', () => ({
  useAuthStore: () => ({ isAuthenticated: true })
}))

function makeModel(name: string, platform: string): PlazaModel {
  return {
    name,
    platform,
    pricing: {
      billing_mode: 'token',
      input_price: 1e-6,
      output_price: 2e-6,
      cache_write_price: null,
      cache_read_price: null,
      image_input_price: null,
      image_output_price: null,
      per_request_price: null,
      intervals: []
    },
    official_pricing: null
  }
}

function makeGroup(overrides: Partial<ModelPlazaGroup> & Pick<ModelPlazaGroup, 'id' | 'name' | 'platform' | 'models'>): ModelPlazaGroup {
  return {
    description: '',
    subscription_type: 'standard',
    rate_multiplier: 1,
    peak_rate_enabled: false,
    peak_start: '',
    peak_end: '',
    peak_rate_multiplier: 1,
    is_exclusive: false,
    image_rate_independent: false,
    image_rate_multiplier: 1,
    video_rate_independent: false,
    video_rate_multiplier: 1,
    long_context_pricing_enabled: true,
    ...overrides
  }
}

function mountContent(response: ModelPlazaResponse) {
  return mount(ModelPlazaContent, {
    props: {
      response,
      loading: false,
      embedded: true
    },
    global: {
      stubs: {
        Icon: true,
        PlazaGroupSection: true
      }
    }
  })
}

function findButton(wrapper: ReturnType<typeof mount>, label: string) {
  const target = label.toLowerCase()
  const btn = wrapper.findAll('button').find((b) => b.text().trim().toLowerCase() === target)
  if (!btn) {
    throw new Error(`Button "${label}" not found`)
  }
  return btn
}

describe('ModelPlazaContent composite 平台与分组联动筛选', () => {
  const response: ModelPlazaResponse = {
    description: '',
    groups: [
      makeGroup({
        id: 106,
        name: 'Token Plan',
        platform: 'composite',
        rate_multiplier: 1,
        models: [
          makeModel('gpt-5.4', 'openai'),
          makeModel('gemini-3.8-flash', 'gemini'),
          makeModel('deepseek-v4-pro', 'deepseek')
        ]
      }),
      makeGroup({
        id: 103,
        name: 'codex-pro',
        platform: 'openai',
        rate_multiplier: 0.45,
        models: [makeModel('gpt-6-sol', 'openai')]
      }),
      makeGroup({
        id: 99,
        name: 'Gemini官转',
        platform: 'gemini',
        rate_multiplier: 1,
        models: [makeModel('gemini-4-argon', 'gemini')]
      }),
      makeGroup({
        id: 100,
        name: '国模特惠',
        platform: 'composite',
        rate_multiplier: 0.25,
        models: [makeModel('kimi-k3', 'kimi')]
      })
    ]
  }

  it('平台筛选栏展示 composite 分组引用到的所有具体平台，选中 Token Plan 时其引用的平台均不置灰', async () => {
    const wrapper = mountContent(response)

    // deepseek / kimi 仅存在于 composite 分组内，也应出现在平台筛选栏中
    expect(findButton(wrapper, 'composite').exists()).toBe(true)
    expect(findButton(wrapper, 'openai').exists()).toBe(true)
    expect(findButton(wrapper, 'gemini').exists()).toBe(true)
    expect(findButton(wrapper, 'deepseek').exists()).toBe(true)
    expect(findButton(wrapper, 'kimi').exists()).toBe(true)

    await findButton(wrapper, 'Token Plan').trigger('click')

    // Token Plan 覆盖 composite / openai / gemini / deepseek，均应启用不置灰；kimi 不在其中，置灰
    expect(findButton(wrapper, 'composite').attributes('disabled')).toBeUndefined()
    expect(findButton(wrapper, 'openai').attributes('disabled')).toBeUndefined()
    expect(findButton(wrapper, 'gemini').attributes('disabled')).toBeUndefined()
    expect(findButton(wrapper, 'deepseek').attributes('disabled')).toBeUndefined()
    expect(findButton(wrapper, 'kimi').attributes('disabled')).toBeDefined()

    // 平台按钮携带平台图标（PlatformIcon SVG）
    expect(findButton(wrapper, 'openai').find('svg').exists()).toBe(true)
    expect(findButton(wrapper, 'gemini').find('svg').exists()).toBe(true)

    // 选中 Token Plan 后，可继续点击 gemini 仅看其 Gemini 模型
    await findButton(wrapper, 'gemini').trigger('click')
    const sections = wrapper.findAllComponents(PlazaGroupSection)
    expect(sections).toHaveLength(1)
    const renderedGroup = sections[0].props('group') as ModelPlazaGroup
    expect(renderedGroup.id).toBe(106)
    expect(renderedGroup.models.map((m) => m.name)).toEqual(['gemini-3.8-flash'])

    // 切换为 openai 仅看其 OpenAI 模型
    await findButton(wrapper, 'openai').trigger('click')
    const openAISections = wrapper.findAllComponents(PlazaGroupSection)
    expect(openAISections).toHaveLength(1)
    expect((openAISections[0].props('group') as ModelPlazaGroup).models.map((m) => m.name)).toEqual([
      'gpt-5.4'
    ])

    // 切换为 composite 展示该 composite 分组下全部模型
    await findButton(wrapper, 'composite').trigger('click')
    const compositeSections = wrapper.findAllComponents(PlazaGroupSection)
    expect(compositeSections).toHaveLength(1)
    expect((compositeSections[0].props('group') as ModelPlazaGroup).models.map((m) => m.name)).toEqual([
      'gpt-5.4',
      'gemini-3.8-flash',
      'deepseek-v4-pro'
    ])

    wrapper.unmount()
  })

  it('按具体平台筛选（未限定分组）时，保留同平台普通分组与包含该平台模型的 composite 分组（且 composite 仅展示该平台模型）', async () => {
    const wrapper = mountContent(response)

    await findButton(wrapper, 'gemini').trigger('click')

    // 分组栏中 Gemini官转 与 Token Plan 可点，codex-pro 与 国模特惠 置灰
    expect(findButton(wrapper, 'Gemini官转').attributes('disabled')).toBeUndefined()
    expect(findButton(wrapper, 'Token Plan').attributes('disabled')).toBeUndefined()
    expect(findButton(wrapper, 'codex-pro').attributes('disabled')).toBeDefined()
    expect(findButton(wrapper, '国模特惠').attributes('disabled')).toBeDefined()

    const sections = wrapper.findAllComponents(PlazaGroupSection)
    const byName = new Map(
      sections.map((s) => {
        const g = s.props('group') as ModelPlazaGroup
        return [g.name, g.models.map((m) => m.name)]
      })
    )
    expect(byName.get('Gemini官转')).toEqual(['gemini-4-argon'])
    expect(byName.get('Token Plan')).toEqual(['gemini-3.8-flash'])
    expect(byName.size).toBe(2)

    wrapper.unmount()
  })

  it('仅有 composite 分组（无独立 openai/gemini 分组）时，平台栏仍展示其包含的 openai 与 gemini', async () => {
    const onlyComposite: ModelPlazaResponse = {
      description: '',
      groups: [
        makeGroup({
          id: 1,
          name: 'Token Plan',
          platform: 'composite',
          models: [makeModel('gpt-5.4', 'openai'), makeModel('gemini-3.8-flash', 'gemini')]
        })
      ]
    }
    const wrapper = mountContent(onlyComposite)

    await findButton(wrapper, 'Token Plan').trigger('click')
    expect(findButton(wrapper, 'composite').attributes('disabled')).toBeUndefined()
    expect(findButton(wrapper, 'openai').attributes('disabled')).toBeUndefined()
    expect(findButton(wrapper, 'gemini').attributes('disabled')).toBeUndefined()

    wrapper.unmount()
  })
})
