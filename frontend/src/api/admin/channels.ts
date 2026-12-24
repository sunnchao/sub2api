/**
 * Admin Channels API endpoints
 * Handles channel management for administrators
 */

import { apiClient } from '../client'
import type { BillingMode, ChannelStatus, BillingModelSource } from '@/constants/channel'

export type { BillingMode } from '@/constants/channel'

export interface PricingInterval {
  id?: number
  min_tokens: number
  max_tokens: number | null
  tier_label: string
  input_price: number | null
  output_price: number | null
  cache_write_price: number | null
  cache_write_1h_price?: number | null
  cache_write_12h_price?: number | null
  cache_read_price: number | null
  image_input_price?: number | null
  image_output_price?: number | null
  image_cache_read_price?: number | null
  audio_input_price?: number | null
  audio_output_price?: number | null
  input_multiplier: number | null
  output_multiplier: number | null
  cache_write_multiplier: number | null
  cache_read_multiplier: number | null
  per_request_price: number | null
  sort_order: number
}

export interface ChannelTimePricingPeriod {
  start_time: string
  end_time: string
  multiplier: number
}

export interface ChannelTimePricingDatePeriod {
  start_at?: string
  end_at?: string
  multiplier: number
}

export interface ChannelTimePricing {
  timezone: string
  weekdays_only?: boolean
  periods: ChannelTimePricingPeriod[]
  date_periods?: ChannelTimePricingDatePeriod[]
}

export interface ChannelModelPricing {
  id?: number
  platform: string
  models: string[]
  billing_mode: BillingMode
  rate_multiplier?: number | null
  input_price: number | null
  output_price: number | null
  cache_write_price: number | null
  cache_write_1h_price?: number | null
  cache_write_12h_price?: number | null
  cache_read_price: number | null
  fast_multiplier?: number | null
  flex_multiplier?: number | null
  ultrafast_multiplier?: number | null
  reasoning_effort_multipliers?: Record<string, number> | null
  image_input_price: number | null
  image_output_price: number | null
  image_cache_read_price?: number | null
  audio_input_price?: number | null
  audio_output_price?: number | null
  per_request_price: number | null
  intervals: PricingInterval[]
  time_pricing: ChannelTimePricing | null
}

export interface AccountStatsPricingRule {
  id?: number
  name: string
  group_ids: number[]
  account_ids: number[]
  pricing: ChannelModelPricing[]
}

export interface GroupSellingPricingRule {
  id?: number
  name: string
  group_ids: number[]
  rate_multiplier?: number | null
  pricing: ChannelModelPricing[]
}

export interface Channel {
  id: number
  name: string
  description: string
  status: ChannelStatus
  billing_model_source: BillingModelSource
  restrict_models: boolean
  features_config?: Record<string, unknown>
  group_ids: number[]
  model_pricing: ChannelModelPricing[]
  model_mapping: Record<string, Record<string, string>> // platform → {src→dst}
  apply_pricing_to_account_stats: boolean
  account_stats_pricing_rules: AccountStatsPricingRule[]
  group_selling_pricing_rules: GroupSellingPricingRule[]
  created_at: string
  updated_at: string
}

export interface CreateChannelRequest {
  name: string
  description?: string
  group_ids?: number[]
  model_pricing?: ChannelModelPricing[]
  model_mapping?: Record<string, Record<string, string>>
  billing_model_source?: string
  restrict_models?: boolean
  features_config?: Record<string, unknown>
  apply_pricing_to_account_stats?: boolean
  account_stats_pricing_rules?: AccountStatsPricingRule[]
  group_selling_pricing_rules?: GroupSellingPricingRule[]
}

export interface UpdateChannelRequest {
  name?: string
  description?: string
  status?: string
  group_ids?: number[]
  model_pricing?: ChannelModelPricing[]
  model_mapping?: Record<string, Record<string, string>>
  billing_model_source?: string
  restrict_models?: boolean
  features_config?: Record<string, unknown>
  apply_pricing_to_account_stats?: boolean
  account_stats_pricing_rules?: AccountStatsPricingRule[]
  group_selling_pricing_rules?: GroupSellingPricingRule[]
}

export interface MigrateChannelPlatformRequest {
  platform: string
  target_channel_id: number
}

export interface MigrateChannelPlatformResponse {
  source_channel: Channel
  target_channel: Channel
  moved_group_ids: number[]
  retained_composite_group_ids: number[]
}

interface PaginatedResponse<T> {
  items: T[]
  total: number
}

/**
 * List channels with pagination
 */
export async function list(
  page: number = 1,
  pageSize: number = 20,
  filters?: {
    status?: string
    search?: string
    sort_by?: string
    sort_order?: 'asc' | 'desc'
  },
  options?: { signal?: AbortSignal }
): Promise<PaginatedResponse<Channel>> {
  const { data } = await apiClient.get<PaginatedResponse<Channel>>('/admin/channels', {
    params: {
      page,
      page_size: pageSize,
      ...filters
    },
    signal: options?.signal
  })
  return data
}

/**
 * Get channel by ID
 */
export async function getById(id: number): Promise<Channel> {
  const { data } = await apiClient.get<Channel>(`/admin/channels/${id}`)
  return data
}

/**
 * Create a new channel
 */
export async function create(req: CreateChannelRequest): Promise<Channel> {
  const { data } = await apiClient.post<Channel>('/admin/channels', req)
  return data
}

/**
 * Update a channel
 */
export async function update(id: number, req: UpdateChannelRequest): Promise<Channel> {
  const { data } = await apiClient.put<Channel>(`/admin/channels/${id}`, req)
  return data
}

/**
 * Migrate a concrete platform's configuration from this channel to another channel
 */
export async function migratePlatform(
  id: number,
  req: MigrateChannelPlatformRequest
): Promise<MigrateChannelPlatformResponse> {
  const { data } = await apiClient.post<MigrateChannelPlatformResponse>(
    `/admin/channels/${id}/migrate-platform`,
    req
  )
  return data
}

/**
 * Delete a channel
 */
export async function remove(id: number): Promise<void> {
  await apiClient.delete(`/admin/channels/${id}`)
}

export interface ModelDefaultPricing {
  found: boolean
  input_price?: number    // per-token price
  output_price?: number
  cache_write_price?: number
  cache_write_1h_price?: number | null
  cache_write_12h_price?: number | null
  cache_read_price?: number
  image_input_price?: number
  image_output_price?: number
  image_cache_read_price?: number | null
  audio_input_price?: number | null
  audio_output_price?: number | null
  reasoning_effort_multipliers?: Record<string, number> | null
}

export async function getModelDefaultPricing(model: string, platform?: string): Promise<ModelDefaultPricing> {
  const { data } = await apiClient.get<ModelDefaultPricing>('/admin/channels/model-pricing', {
    params: platform ? { model, platform } : { model }
  })
  return data
}

export interface SyncPricingModelsResult {
  models: string[]
  provider?: string
  provider_available?: boolean
}

/**
 * Fetch the latest model names from the LiteLLM pricing catalog for the given platform
 */
export async function syncPricingModels(platform: string): Promise<SyncPricingModelsResult> {
  const { data } = await apiClient.get<SyncPricingModelsResult>('/admin/channels/pricing/sync-models', {
    params: { platform }
  })
  return data
}

export type ModelPricingStatusSource = 'group' | 'channel' | 'default' | 'partial' | 'missing'

export interface ModelPricingStatusQueryItem {
  model: string
  target_model?: string
}

export interface CheckModelsPricingStatusRequest {
  platform?: string
  group_ids?: number[]
  models: ModelPricingStatusQueryItem[]
}

export interface ModelPricingStatusItem {
  model: string
  configured: boolean
  source: ModelPricingStatusSource
  billing_mode?: BillingMode
  input_price?: number | null
  output_price?: number | null
  per_request_price?: number | null
}

export async function checkModelsPricingStatus(
  req: CheckModelsPricingStatusRequest
): Promise<ModelPricingStatusItem[]> {
  const { data } = await apiClient.post<{ items: ModelPricingStatusItem[] }>(
    '/admin/channels/model-pricing/status',
    req
  )
  return data.items || []
}

const channelsAPI = {
  list,
  getById,
  create,
  update,
  migratePlatform,
  remove,
  getModelDefaultPricing,
  syncPricingModels,
  checkModelsPricingStatus
}
export default channelsAPI
