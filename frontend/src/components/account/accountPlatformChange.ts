import { getProviderProfile } from '@/constants/platformCatalog'

export function defaultAPIKeyBaseUrl(platform: string): string {
  switch (platform) {
    case 'openai': return 'https://api.openai.com'
    case 'gemini': return 'https://generativelanguage.googleapis.com'
    case 'grok': return 'https://api.x.ai/v1'
    case 'typesafe': return 'https://api.typesafe.ai'
    case 'anthropic': return 'https://api.anthropic.com'
    default: return ''
  }
}

export function customPlatformBaseUrl(platform: string, value: string): string {
  const url = value.trim()
  const normalized = url.replace(/\/+$/, '')
  const profile = getProviderProfile(platform)
  if (profile) {
    const isDefault = profile.modes.some(mode => Object.values(mode.base_urls)
      .some(baseUrl => baseUrl?.replace(/\/+$/, '') === normalized))
    return isDefault ? '' : url
  }
  const root = defaultAPIKeyBaseUrl(platform).replace(/\/v1$/, '')
  if (root && [root, `${root}/v1`, ...(platform === 'gemini' ? [`${root}/v1beta`] : [])].includes(normalized)) {
    return ''
  }
  return url
}

const platformCredentialKeys = new Set([
  'account_mode', 'api_protocol', 'api_base_urls', 'protocol_rules',
  'openai_capabilities', 'compact_model_mapping', 'tier_id',
  'explicit_cache_upstream', 'explicit_cache_upstream_max_ttl_seconds',
  'zhipu_organization', 'zhipu_project'
])

export function portablePlatformCredentials(credentials: Record<string, unknown>): Record<string, unknown> {
  return Object.fromEntries(Object.entries(credentials).filter(([key]) => !platformCredentialKeys.has(key)))
}

const platformExtraPrefix = /^(openai_|codex_|anthropic_|grok_|auto_pause_|auto_reset_credit_|passive_usage_|ollama_cloud_usage_|opencode_go_usage_|qwen_token_plan_exhausted)/
const platformExtraKeys = new Set([
  'images_url_to_b64_json', 'responses_websockets_v2_enabled', 'web_search_emulation',
  'model_rate_limits', 'session_window_utilization', 'cline_usage_limits', 'command_code_usage',
  'command_code_usage_limit', 'upstream_model_metadata', 'upstream_billing_probe'
])

export function portablePlatformExtra(extra: Record<string, unknown>): Record<string, unknown> {
  return Object.fromEntries(Object.entries(extra)
    .filter(([key]) => !platformExtraPrefix.test(key) && !platformExtraKeys.has(key)))
}
