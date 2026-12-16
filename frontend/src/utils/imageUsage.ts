import type { UsageLog } from '@/types'

type Translate = (key: string) => string

// --- Image output token / cost helpers ---

type ImageOutputTokenRow = Pick<UsageLog, 'output_tokens' | 'image_output_tokens' | 'audio_output_tokens'>
type ImageOutputCostRow = Pick<UsageLog, 'image_output_cost'>

/** Whether the row contains any image-output tokens. */
export const hasImageOutputTokens = (row: ImageOutputTokenRow | null | undefined): boolean =>
  (row?.image_output_tokens ?? 0) > 0

/**
 * Text-only output tokens (total output minus image-output and audio-output).
 * Returns 0 when no text tokens exist.
 */
export const textOutputTokens = (row: ImageOutputTokenRow | null | undefined): number =>
  Math.max(0, (row?.output_tokens ?? 0) - (row?.image_output_tokens ?? 0) - (row?.audio_output_tokens ?? 0))

/** Whether the row has a non-zero image-output cost. */
export const hasImageOutputCost = (row: ImageOutputCostRow | null | undefined): boolean =>
  (row?.image_output_cost ?? 0) > 0

// --- Image input & cache read / Audio token & cost helpers ---

type ImageInputTokenRow = Pick<UsageLog, 'input_tokens' | 'image_input_tokens' | 'audio_input_tokens'>
type ImageInputCostRow = Pick<UsageLog, 'image_input_cost'>
type ImageCacheReadTokenRow = Pick<UsageLog, 'cache_read_tokens' | 'image_cache_read_tokens'>
type ImageCacheReadCostRow = Pick<UsageLog, 'image_cache_read_cost'>
type AudioInputTokenRow = Pick<UsageLog, 'audio_input_tokens'>
type AudioInputCostRow = Pick<UsageLog, 'audio_input_cost'>
type AudioOutputTokenRow = Pick<UsageLog, 'audio_output_tokens'>
type AudioOutputCostRow = Pick<UsageLog, 'audio_output_cost'>

/** Whether the row contains any image-input tokens (e.g. gpt-image-2 image edits). */
export const hasImageInputTokens = (row: ImageInputTokenRow | null | undefined): boolean =>
  (row?.image_input_tokens ?? 0) > 0

/**
 * Text-only input tokens (total input minus image-input and audio-input).
 * Returns 0 when no text tokens exist.
 */
export const textInputTokens = (row: ImageInputTokenRow | null | undefined): number =>
  Math.max(0, (row?.input_tokens ?? 0) - (row?.image_input_tokens ?? 0) - (row?.audio_input_tokens ?? 0))

/** Whether the row has a non-zero image-input cost. */
export const hasImageInputCost = (row: ImageInputCostRow | null | undefined): boolean =>
  (row?.image_input_cost ?? 0) > 0

/** Whether the row contains any image cache-read tokens. */
export const hasImageCacheReadTokens = (row: ImageCacheReadTokenRow | null | undefined): boolean =>
  (row?.image_cache_read_tokens ?? 0) > 0

/** Text/audio cache-read tokens excluding image cache-read tokens. */
export const textCacheReadTokens = (row: ImageCacheReadTokenRow | null | undefined): number =>
  Math.max(0, (row?.cache_read_tokens ?? 0) - (row?.image_cache_read_tokens ?? 0))

/** Whether the row has a non-zero image cache-read cost. */
export const hasImageCacheReadCost = (row: ImageCacheReadCostRow | null | undefined): boolean =>
  (row?.image_cache_read_cost ?? 0) > 0

/** Whether the row contains any audio-input tokens. */
export const hasAudioInputTokens = (row: AudioInputTokenRow | null | undefined): boolean =>
  (row?.audio_input_tokens ?? 0) > 0

/** Whether the row has a non-zero audio-input cost. */
export const hasAudioInputCost = (row: AudioInputCostRow | null | undefined): boolean =>
  (row?.audio_input_cost ?? 0) > 0

/** Whether the row contains any audio-output tokens. */
export const hasAudioOutputTokens = (row: AudioOutputTokenRow | null | undefined): boolean =>
  (row?.audio_output_tokens ?? 0) > 0

/** Whether the row has a non-zero audio-output cost. */
export const hasAudioOutputCost = (row: AudioOutputCostRow | null | undefined): boolean =>
  (row?.audio_output_cost ?? 0) > 0

// --- Image size / billing helpers ---

const knownImageSizeSources = new Set(['output', 'input', 'default', 'legacy'])
const knownImageBillingSizes = new Set(['1K', '2K', '4K', '8K', 'mixed'])

type ImageUsageRow = Pick<
  UsageLog,
  'image_size' | 'image_input_size' | 'image_output_size' | 'image_size_source' | 'image_size_breakdown'
>

const trimmed = (value: string | null | undefined): string => value?.trim() ?? ''

export const formatImageBillingSize = (row: ImageUsageRow | null | undefined, t: Translate): string => {
  const size = trimmed(row?.image_size)
  if (!size) {
    return t('usage.imageSizeNotRecorded')
  }
  if (knownImageBillingSizes.has(size)) {
    return size
  }
  return `${t('usage.imageSizeLegacyUnstandardized')}: ${size}`
}

export const formatImageInputSize = (row: ImageUsageRow | null | undefined, t: Translate): string => {
  const size = trimmed(row?.image_input_size)
  return size || t('usage.imageSizeUnknown')
}

export const formatImageOutputSize = (row: ImageUsageRow | null | undefined, t: Translate): string => {
  const size = trimmed(row?.image_output_size)
  return size || t('usage.imageSizeUnknown')
}

export const formatImageSizeSource = (row: ImageUsageRow | null | undefined, t: Translate): string => {
  const source = trimmed(row?.image_size_source).toLowerCase()
  if (knownImageSizeSources.has(source)) {
    return t(`usage.imageSizeSource${source.charAt(0).toUpperCase()}${source.slice(1)}`)
  }
  if (trimmed(row?.image_size)) {
    return t('usage.imageSizeSourceLegacy')
  }
  return t('usage.imageSizeSourceMissing')
}

export const formatImageSizeBreakdown = (row: ImageUsageRow | null | undefined): string => {
  const breakdown = row?.image_size_breakdown
  if (!breakdown || Object.keys(breakdown).length === 0) {
    return ''
  }
  return ['1K', '2K', '4K', '8K']
    .filter((tier) => (breakdown[tier] ?? 0) > 0)
    .map((tier) => `${tier} x ${breakdown[tier]}`)
    .join(', ')
}
