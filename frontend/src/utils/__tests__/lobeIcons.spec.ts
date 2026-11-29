import { describe, expect, it } from 'vitest'
import {
  applyLobeHubIconVariant,
  getLoadedLobeHubRegistry,
  isValidLobeHubIconName,
  loadLobeHubIcons,
  parseLobeHubIconValue,
  resolveLobeHubIcon,
  searchLobeHubIcons
} from '@/utils/lobeIcons'

describe('lobeIcons utilities', () => {
  it('parses icon names and optional color/mono suffixes', () => {
    expect(parseLobeHubIconValue('SiliconCloud')).toEqual({
      raw: 'SiliconCloud',
      base: 'SiliconCloud',
      variant: 'auto'
    })
    expect(parseLobeHubIconValue('SiliconCloud:mono')).toEqual({
      raw: 'SiliconCloud:mono',
      base: 'SiliconCloud',
      variant: 'mono'
    })
    expect(parseLobeHubIconValue('deepseek-color')).toEqual({
      raw: 'deepseek-color',
      base: 'deepseek',
      variant: 'color'
    })
    expect(parseLobeHubIconValue('OpenAI.Mono')).toEqual({
      raw: 'OpenAI.Mono',
      base: 'OpenAI',
      variant: 'mono'
    })
  })

  it('validates icon name safety and rejects unsafe strings', () => {
    expect(isValidLobeHubIconName('SiliconCloud')).toBe(true)
    expect(isValidLobeHubIconName('open-router')).toBe(true)
    expect(isValidLobeHubIconName('DeepSeek:mono')).toBe(true)
    expect(isValidLobeHubIconName('OpenAI.Color')).toBe(true)

    expect(isValidLobeHubIconName('')).toBe(false)
    expect(isValidLobeHubIconName('   ')).toBe(false)
    expect(isValidLobeHubIconName('Open AI')).toBe(false)
    expect(isValidLobeHubIconName('foo..bar')).toBe(false)
    expect(isValidLobeHubIconName('icons/openai')).toBe(false)
    expect(isValidLobeHubIconName('<script>')).toBe(false)
    expect(isValidLobeHubIconName(':mono')).toBe(false)
  })

  it('toggles mono/color suffixes cleanly', () => {
    expect(applyLobeHubIconVariant('SiliconCloud', 'mono')).toBe('SiliconCloud:mono')
    expect(applyLobeHubIconVariant('SiliconCloud:mono', 'color')).toBe('SiliconCloud')
    expect(applyLobeHubIconVariant('deepseek-mono', 'color')).toBe('deepseek')
  })

  it('loads the local @lobehub/icons-vue registry and resolves IDs, slugs, and aliases', async () => {
    const registry = await loadLobeHubIcons()
    expect(getLoadedLobeHubRegistry()).toBe(registry)
    expect(registry.items.length).toBeGreaterThan(200)

    // Exact PascalCase ID with color variant
    const sf = resolveLobeHubIcon(registry, 'SiliconCloud')
    expect(sf?.meta?.id).toBe('SiliconCloud')
    expect(sf?.resolvedVariant).toBe('color')
    expect(sf?.component).toBe(registry.components.SiliconCloud.color)
    expect(sf?.cdnCandidates).toEqual([])

    // Explicit mono suffix forces Mono component
    const sfMono = resolveLobeHubIcon(registry, 'SiliconCloud:mono')
    expect(sfMono?.meta?.id).toBe('SiliconCloud')
    expect(sfMono?.resolvedVariant).toBe('mono')
    expect(sfMono?.component).toBe(registry.components.SiliconCloud.mono)

    // docsUrl kebab-case slug and provider alias
    expect(resolveLobeHubIcon(registry, 'open-router')?.meta?.id).toBe('OpenRouter')
    expect(resolveLobeHubIcon(registry, 'siliconflow')?.meta?.id).toBe('SiliconCloud')
    expect(resolveLobeHubIcon(registry, '302ai')?.meta?.id).toBe('Ai302')

    // Mono-only brand falls back to Mono even in auto/color mode
    const openai = resolveLobeHubIcon(registry, 'OpenAI')
    expect(openai?.meta?.id).toBe('OpenAI')
    expect(openai?.resolvedVariant).toBe('mono')
    expect(openai?.component).toBe(registry.components.OpenAI.mono)
  })

  it('builds CDN SVG fallback candidates for valid names missing from the local catalog', async () => {
    const registry = await loadLobeHubIcons()
    const unknown = resolveLobeHubIcon(registry, 'FutureVendorAI')
    expect(unknown?.meta).toBeNull()
    expect(unknown?.component).toBeNull()
    expect(unknown?.cdnCandidates).toHaveLength(2)
    expect(unknown?.cdnCandidates[0]).toContain('/icons/futurevendorai-color.svg')
    expect(unknown?.cdnCandidates[1]).toContain('/icons/futurevendorai.svg')

    const unknownMono = resolveLobeHubIcon(registry, 'future-vendor:mono')
    expect(unknownMono?.cdnCandidates).toHaveLength(1)
    expect(unknownMono?.cdnCandidates[0]).toContain('/icons/futurevendor.svg')
  })

  it('searches icons by popular defaults, English names, aliases, and Chinese fullTitle', async () => {
    const registry = await loadLobeHubIcons()

    const defaults = searchLobeHubIcons(registry, '', 12)
    expect(defaults).toHaveLength(12)
    expect(defaults.map(item => item.id)).toContain('SiliconCloud')

    const chineseHits = searchLobeHubIcons(registry, '阿里云', 10)
    expect(chineseHits.some(item => item.id === 'AlibabaCloud')).toBe(true)

    const aliasHits = searchLobeHubIcons(registry, 'siliconflow', 10)
    expect(aliasHits[0]?.id).toBe('SiliconCloud')
  })
})
