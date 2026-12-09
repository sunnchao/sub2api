import { afterEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import GroupBadge from '../GroupBadge.vue'
import { BUILTIN_PLATFORM_CATALOG, resetPlatformCatalog, setPlatformCatalog } from '@/constants/platformCatalog'

vi.mock('vue-i18n', async () => {
  const actual = await vi.importActual<typeof import('vue-i18n')>('vue-i18n')
  return {
    ...actual,
    useI18n: () => ({ t: (key: string) => key }),
  }
})

vi.mock('@/stores/app', () => ({
  useAppStore: () => ({ cachedPublicSettings: null }),
}))

const PlatformIconStub = {
  props: ['platform', 'size'],
  template: '<span data-test="platform-icon" :data-platform="platform" :data-size="size" />',
}

describe('GroupBadge composite supported platforms', () => {
  afterEach(() => {
    resetPlatformCatalog()
  })

  it('renders concrete platform icons, overflow +N badge, and display-name tooltip for composite groups', () => {
    setPlatformCatalog({
      platforms: [
        ...BUILTIN_PLATFORM_CATALOG.platforms,
        { id: 'acme_router', display_name: 'Acme Router', gateway: 'openai', cn_provider: false, custom: true },
      ],
      composite_precedence: BUILTIN_PLATFORM_CATALOG.composite_precedence,
    })

    const wrapper = mount(GroupBadge, {
      props: {
        name: 'CN Mix',
        platform: 'composite',
        supportedPlatforms: ['composite', 'kimi', 'kimi', 'zhipu', 'deepseek', 'minimax', 'acme_router'],
        rateMultiplier: 1,
      },
      global: {
        stubs: {
          PlatformIcon: PlatformIconStub,
        },
      },
    })

    const strip = wrapper.get('[data-test="composite-supported-platforms"]')
    expect(strip.attributes('title')).toBe('Kimi / Zhipu GLM / DeepSeek / MiniMax / Acme Router')

    const icons = strip.findAll('[data-test="platform-icon"]')
    expect(icons.map((el) => el.attributes('data-platform'))).toEqual([
      'kimi',
      'zhipu',
      'deepseek',
      'minimax',
    ])
    expect(icons.every((el) => el.attributes('data-size') === 'xs')).toBe(true)
    expect(strip.text()).toContain('+1')
  })

  it('does not render supported-platform strip for non-composite groups or empty arrays', () => {
    const standardWrapper = mount(GroupBadge, {
      props: {
        name: 'OpenAI Std',
        platform: 'openai',
        supportedPlatforms: ['kimi', 'deepseek'],
        rateMultiplier: 1,
      },
      global: {
        stubs: { PlatformIcon: PlatformIconStub },
      },
    })
    expect(standardWrapper.find('[data-test="composite-supported-platforms"]').exists()).toBe(false)

    const emptyCompositeWrapper = mount(GroupBadge, {
      props: {
        name: 'Empty Comp',
        platform: 'composite',
        supportedPlatforms: [],
        rateMultiplier: 1,
      },
      global: {
        stubs: { PlatformIcon: PlatformIconStub },
      },
    })
    expect(emptyCompositeWrapper.find('[data-test="composite-supported-platforms"]').exists()).toBe(false)
  })
})
