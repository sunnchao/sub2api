import type { Account } from '@/types'

const ACCOUNT_MODEL_FILTER_MAX_LENGTH = 100
const CLAUDE_CODE_LONG_CONTEXT_SUFFIX = '[1m]'

export function normalizeAccountModelFilter(value: unknown): string {
  if (typeof value !== 'string') return ''
  const trimmed = value.trim()
  if (trimmed.length > ACCOUNT_MODEL_FILTER_MAX_LENGTH) {
    return trimmed.slice(0, ACCOUNT_MODEL_FILTER_MAX_LENGTH)
  }
  return trimmed
}

function normalizeClaudeCodeLongContextModel(model: string): string {
  let result = model
  while (
    result.length > CLAUDE_CODE_LONG_CONTEXT_SUFFIX.length &&
    result.toLowerCase().endsWith(CLAUDE_CODE_LONG_CONTEXT_SUFFIX)
  ) {
    result = result.slice(0, -CLAUDE_CODE_LONG_CONTEXT_SUFFIX.length)
  }
  return result
}

function normalizeRequestedModelForLookup(platform: string, model: string): string {
  const trimmed = model.trim()
  if (!trimmed) return ''
  if (platform !== 'gemini' && platform !== 'antigravity') {
    return trimmed
  }
  if (trimmed === 'gemini-3.1-pro-preview-customtools') {
    return 'gemini-3.1-pro-preview'
  }
  return trimmed
}

function buildAccountModelQueryVariants(platform: string, value: string): string[] {
  const variants = new Set<string>()
  const add = (candidate: string) => {
    const normalized = candidate.trim().toLowerCase()
    if (normalized) variants.add(normalized)
  }

  add(value)
  const claudeNormalized = normalizeClaudeCodeLongContextModel(value).trim().toLowerCase()
  add(claudeNormalized)
  add(normalizeRequestedModelForLookup(platform, claudeNormalized))

  for (const current of Array.from(variants)) {
    const stripped = current.replace(/^models\//, '')
    add(stripped)
    add(normalizeRequestedModelForLookup(platform, stripped))
  }
  return Array.from(variants)
}

export function wildcardMatchFold(pattern: string, value: string): boolean {
  const normalizedPattern = pattern.trim().toLowerCase()
  const normalizedValue = value.trim().toLowerCase()
  if (!normalizedPattern) return false
  if (!normalizedPattern.includes('*')) return normalizedPattern === normalizedValue

  const parts = normalizedPattern.split('*')
  if (!normalizedValue.startsWith(parts[0])) return false
  let position = parts[0].length
  for (let index = 1; index < parts.length - 1; index += 1) {
    const part = parts[index]
    if (!part) continue
    const found = normalizedValue.indexOf(part, position)
    if (found < 0) return false
    position = found + part.length
  }
  const suffix = parts[parts.length - 1]
  return suffix === '' || (normalizedValue.endsWith(suffix) && normalizedValue.length - suffix.length >= position)
}

function configuredModelMappingKeys(account: Pick<Account, 'credentials'>): string[] | null {
  const rawMapping = account.credentials?.model_mapping
  if (!rawMapping || typeof rawMapping !== 'object' || Array.isArray(rawMapping)) {
    return null
  }
  const keys: string[] = []
  for (const [rawKey, rawValue] of Object.entries(rawMapping as Record<string, unknown>)) {
    if (typeof rawValue !== 'string') continue
    const key = rawKey.trim()
    if (key) keys.push(key)
  }
  return keys
}

/**
 * Optimistic local exact-match predicate used by AccountsView while waiting for
 * the debounced server reconciliation. Accounts without an explicit mapping
 * (or OpenAI passthrough without model filtering) defer to the server catalog.
 */
export function accountMatchesModelFilterLocally(
  account: Pick<Account, 'platform' | 'credentials' | 'extra'>,
  modelFilter: string
): boolean {
  const normalizedQuery = normalizeAccountModelFilter(modelFilter)
  if (!normalizedQuery) return true

  let mappingKeys = configuredModelMappingKeys(account)
  const isOpenAIPassthrough =
    account.platform === 'openai' && account.extra?.openai_passthrough === true
  if (isOpenAIPassthrough) {
    if (account.extra?.openai_passthrough_model_filter === true) {
      mappingKeys = mappingKeys ?? []
    } else {
      return true
    }
  } else if (!mappingKeys || mappingKeys.length === 0) {
    return true
  }

  const queryVariants = buildAccountModelQueryVariants(account.platform, normalizedQuery)
  if (queryVariants.length === 0) return true

  return mappingKeys.some((rawKey) => {
    const keyVariants = buildAccountModelQueryVariants(account.platform, rawKey)
    return keyVariants.some((keyVariant) => {
      const hasWildcard = keyVariant.includes('*')
      return queryVariants.some((queryVariant) => {
        if (keyVariant === queryVariant) return true
        return (
          hasWildcard &&
          !queryVariant.includes('*') &&
          wildcardMatchFold(keyVariant, queryVariant)
        )
      })
    })
  })
}
