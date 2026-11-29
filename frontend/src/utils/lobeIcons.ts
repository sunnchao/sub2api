/**
 * LobeHub 图标解析与按需加载工具。
 *
 * 重要：本模块不静态导入 `@lobehub/icons-vue` 任何运行时代码，仅在真正需要渲染
 * `lobehub` 图标或打开 LobeHub 图标选择器时通过动态 import 拉取 `lobeIconsRegistry`
 *（对应独立懒加载分包 `vendor-lobe-icons`），避免增大首页首屏体积。
 */

import type { Component } from 'vue'
import type { IconToc } from '@lobehub/icons-vue/es/toc'
import type { LobeHubIconEntry } from '@/constants/lobeIconsRegistry'

export type LobeHubIconVariant = 'auto' | 'color' | 'mono'

export interface ParsedLobeHubIconName {
  raw: string
  base: string
  variant: LobeHubIconVariant
}

export interface LobeHubIconMeta {
  id: string
  title: string
  fullTitle: string
  docsUrl: string
  color: string
  group: IconToc['group']
  hasColor: boolean
}

export interface LobeHubIconRegistry {
  items: LobeHubIconMeta[]
  byId: Map<string, LobeHubIconMeta>
  byLookupKey: Map<string, LobeHubIconMeta>
  components: Record<string, LobeHubIconEntry>
  getCdnUrl: (
    id: string,
    config?: {
      cdn?: 'github' | 'aliyun' | 'unpkg'
      format?: 'svg' | 'png' | 'webp' | 'avatar'
      isDarkMode?: boolean
      type?: 'mono' | 'color'
    }
  ) => string
}

export interface ResolvedLobeHubIcon {
  raw: string
  meta: LobeHubIconMeta | null
  requestedVariant: LobeHubIconVariant
  component: Component | null
  resolvedVariant: 'color' | 'mono'
  cdnCandidates: string[]
}

/** 与后端 `lobeHubIconNamePattern` 完全对齐的安全名称正则。 */
export const LOBE_HUB_ICON_NAME_PATTERN = /^[A-Za-z0-9][A-Za-z0-9._:-]{0,63}$/

/** 常见平台/渠道别称 → LobeHub 标准图标 ID（仅在精确匹配未命中时生效）。 */
const LOBE_HUB_ICON_ALIASES: Record<string, string> = {
  siliconflow: 'SiliconCloud',
  togetherai: 'Together',
  fireworksai: 'Fireworks',
  '302ai': 'Ai302',
  '01ai': 'ZeroOne',
  dashscope: 'AlibabaCloud',
  aliyun: 'AlibabaCloud',
  glm: 'Zhipu',
  chatglm: 'Zhipu',
  ark: 'Volcengine',
  moonshotai: 'Moonshot',
  novitaai: 'Novita',
  step: 'Stepfun',
  awsbedrock: 'Bedrock',
  googlevertex: 'VertexAI',
  hf: 'HuggingFace'
}

/** 管理端图标选择器空搜索时优先展示的常用 AI 渠道图标。 */
export const POPULAR_LOBE_HUB_ICON_IDS = [
  'SiliconCloud',
  'OpenRouter',
  'AlibabaCloud',
  'Volcengine',
  'DeepSeek',
  'OpenAI',
  'Anthropic',
  'Claude',
  'Gemini',
  'Groq',
  'Together',
  'Fireworks',
  'Ollama',
  'Bedrock',
  'VertexAI',
  'AzureAI',
  'HuggingFace',
  'Cloudflare',
  'Mistral',
  'Perplexity',
  'Ai302',
  'NewAPI',
  'ModelScope',
  'ZeroOne',
  'Stepfun',
  'Cerebras',
  'Novita',
  'SambaNova',
  'Zhipu',
  'Moonshot',
  'Kimi',
  'Minimax',
  'Qwen',
  'Grok',
  'XAI',
  'TencentCloud'
] as const

const VARIANT_SUFFIX_PATTERN = /(?:[:.-])(color|mono)$/i

function normalizeLookupKey(value: string): string {
  return value.toLowerCase().replace(/[-_.\s]/g, '')
}

/**
 * 解析 LobeHub 图标引用字符串，支持：
 * - `SiliconCloud` / `silicon-cloud` / `siliconcloud`（默认 auto：有彩色版则优先彩色，否则单色）
 * - `SiliconCloud:mono` / `SiliconCloud.Mono` / `silicon-cloud-mono`（强制单色，继承 currentColor）
 * - `SiliconCloud:color` / `SiliconCloud.Color` / `silicon-cloud-color`（优先彩色）
 */
export function parseLobeHubIconValue(raw: string): ParsedLobeHubIconName {
  const trimmed = raw.trim()
  if (!trimmed) {
    return { raw: '', base: '', variant: 'auto' }
  }
  const match = VARIANT_SUFFIX_PATTERN.exec(trimmed)
  if (match) {
    const base = trimmed.slice(0, match.index).trim()
    if (base) {
      const variant = match[1].toLowerCase() === 'mono' ? 'mono' : 'color'
      return { raw: trimmed, base, variant }
    }
  }
  return { raw: trimmed, base: trimmed, variant: 'auto' }
}

/** 校验 LobeHub 图标名格式是否合法（与后端校验保持一致）。 */
export function isValidLobeHubIconName(value: string): boolean {
  const trimmed = value.trim()
  if (!LOBE_HUB_ICON_NAME_PATTERN.test(trimmed) || trimmed.includes('..')) {
    return false
  }
  const parsed = parseLobeHubIconValue(trimmed)
  return parsed.base.length > 0 && /^[A-Za-z0-9]/.test(parsed.base)
}

/** 在不改变基础图标名的前提下切换彩色 / 单色后缀（彩色为默认，省略后缀）。 */
export function applyLobeHubIconVariant(value: string, target: 'color' | 'mono'): string {
  const parsed = parseLobeHubIconValue(value)
  if (!parsed.base) return ''
  return target === 'mono' ? `${parsed.base}:mono` : parsed.base
}

let cachedRegistry: LobeHubIconRegistry | null = null
let pendingRegistry: Promise<LobeHubIconRegistry> | null = null

function buildRegistry(mod: typeof import('@/constants/lobeIconsRegistry')): LobeHubIconRegistry {
  const items: LobeHubIconMeta[] = []
  const byId = new Map<string, LobeHubIconMeta>()
  const byLookupKey = new Map<string, LobeHubIconMeta>()

  for (const entry of mod.toc) {
    const compEntry = mod.LOBE_HUB_ICON_COMPONENTS[entry.id]
    if (!compEntry) continue
    const meta: LobeHubIconMeta = {
      id: entry.id,
      title: entry.title,
      fullTitle: entry.fullTitle,
      docsUrl: entry.docsUrl,
      color: entry.color,
      group: entry.group,
      hasColor: Boolean(entry.param?.hasColor && compEntry.color)
    }
    items.push(meta)
    byId.set(meta.id, meta)
    byLookupKey.set(meta.id.toLowerCase(), meta)
    byLookupKey.set(meta.docsUrl.toLowerCase(), meta)
    byLookupKey.set(normalizeLookupKey(meta.id), meta)
    const normDocs = normalizeLookupKey(meta.docsUrl)
    if (!byLookupKey.has(normDocs)) {
      byLookupKey.set(normDocs, meta)
    }
    const normTitle = normalizeLookupKey(meta.title)
    if (normTitle && !byLookupKey.has(normTitle)) {
      byLookupKey.set(normTitle, meta)
    }
  }

  for (const [alias, targetId] of Object.entries(LOBE_HUB_ICON_ALIASES)) {
    const target = byId.get(targetId)
    if (target && !byLookupKey.has(alias)) {
      byLookupKey.set(alias, target)
    }
  }

  return {
    items,
    byId,
    byLookupKey,
    components: mod.LOBE_HUB_ICON_COMPONENTS,
    getCdnUrl: mod.getLobeIconCDN
  }
}

/** 同步读取已缓存的 LobeHub 图标注册表（未加载过时返回 null）。 */
export function getLoadedLobeHubRegistry(): LobeHubIconRegistry | null {
  return cachedRegistry
}

/** 异步懒加载 LobeHub 图标注册表（单例缓存，全局仅拉取一次）。 */
export function loadLobeHubIcons(): Promise<LobeHubIconRegistry> {
  if (cachedRegistry) {
    return Promise.resolve(cachedRegistry)
  }
  if (!pendingRegistry) {
    pendingRegistry = import('@/constants/lobeIconsRegistry')
      .then(mod => {
        cachedRegistry = buildRegistry(mod)
        return cachedRegistry
      })
      .catch(error => {
        pendingRegistry = null
        throw error
      })
  }
  return pendingRegistry
}

/**
 * 解析 LobeHub 图标名：
 * 1. 优先命中本地 `@lobehub/icons-vue` 组件（离线可用，零外网请求）。
 * 2. 若输入合法但尚未收录在本地版本，则生成 LobeHub 静态 SVG CDN 候选地址作为兜底。
 */
export function resolveLobeHubIcon(
  registry: LobeHubIconRegistry,
  raw: string
): ResolvedLobeHubIcon | null {
  if (!isValidLobeHubIconName(raw)) {
    return null
  }
  const parsed = parseLobeHubIconValue(raw)
  const lowerBase = parsed.base.toLowerCase()
  const normBase = normalizeLookupKey(parsed.base)
  const meta =
    registry.byLookupKey.get(lowerBase) ??
    registry.byLookupKey.get(normBase) ??
    null

  if (meta) {
    const entry = registry.components[meta.id]
    if (entry) {
      const useColor = parsed.variant !== 'mono' && Boolean(entry.color)
      return {
        raw: parsed.raw,
        meta,
        requestedVariant: parsed.variant,
        component: useColor && entry.color ? entry.color : entry.mono,
        resolvedVariant: useColor ? 'color' : 'mono',
        cdnCandidates: []
      }
    }
  }

  // 本地未收录时按 LobeHub static-svg 命名规则（纯小写无连字符）构建 CDN SVG 兜底候选。
  const slug = normBase.replace(/[^a-z0-9]/g, '')
  if (!slug) {
    return null
  }
  const cdnCandidates =
    parsed.variant === 'mono'
      ? [registry.getCdnUrl(slug, { format: 'svg', type: 'mono', cdn: 'aliyun' })]
      : [
          registry.getCdnUrl(slug, { format: 'svg', type: 'color', cdn: 'aliyun' }),
          registry.getCdnUrl(slug, { format: 'svg', type: 'mono', cdn: 'aliyun' })
        ]

  return {
    raw: parsed.raw,
    meta: null,
    requestedVariant: parsed.variant,
    component: null,
    resolvedVariant: parsed.variant === 'mono' ? 'mono' : 'color',
    cdnCandidates
  }
}

/** 搜索本地 LobeHub 图标（支持 ID / docsUrl / 中英文标题 / 常用别称）。 */
export function searchLobeHubIcons(
  registry: LobeHubIconRegistry,
  query: string,
  limit = 36
): LobeHubIconMeta[] {
  const trimmed = query.trim()
  if (!trimmed) {
    const popular: LobeHubIconMeta[] = []
    for (const id of POPULAR_LOBE_HUB_ICON_IDS) {
      const meta = registry.byId.get(id)
      if (meta) popular.push(meta)
      if (popular.length >= limit) break
    }
    return popular
  }

  const parsed = parseLobeHubIconValue(trimmed)
  const qLower = parsed.base.toLowerCase()
  const qNorm = normalizeLookupKey(parsed.base)
  const aliasTargetId = LOBE_HUB_ICON_ALIASES[qNorm]

  const scored: Array<{ meta: LobeHubIconMeta; score: number }> = []
  for (const meta of registry.items) {
    const idLower = meta.id.toLowerCase()
    const docsLower = meta.docsUrl.toLowerCase()
    const titleLower = meta.title.toLowerCase()
    const fullLower = meta.fullTitle.toLowerCase()
    const idNorm = normalizeLookupKey(meta.id)

    let score = 0
    if (idLower === qLower || docsLower === qLower || idNorm === qNorm || meta.id === aliasTargetId) {
      score = 100
    } else if (idLower.startsWith(qLower) || docsLower.startsWith(qLower) || idNorm.startsWith(qNorm)) {
      score = 75
    } else if (titleLower.startsWith(qLower) || fullLower.startsWith(qLower)) {
      score = 60
    } else if (
      idLower.includes(qLower) ||
      docsLower.includes(qLower) ||
      idNorm.includes(qNorm) ||
      titleLower.includes(qLower) ||
      fullLower.includes(qLower)
    ) {
      score = 40
    }

    if (score > 0) {
      // 渠道商图标略优先于模型/应用图标
      if (meta.group === 'provider') score += 3
      scored.push({ meta, score })
    }
  }

  scored.sort((a, b) => b.score - a.score || a.meta.id.localeCompare(b.meta.id))
  return scored.slice(0, limit).map(entry => entry.meta)
}
