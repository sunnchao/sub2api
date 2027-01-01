import { apiClient } from './client'

export interface BenefitRoute {
  group: number
  platform: string
  model: string
  aliases?: string[]
  input_limit: number
  output_limit: number
}
export interface Reward {
  name: string
  tokens: number
  days: number
  routes: BenefitRoute[]
}
export interface Tier {
  cents: number
  rewards: Reward[]
}
export interface Campaign {
  name: string
  mode: 'shared' | 'independent' | 'choice'
  first: boolean
  starts: string
  ends: string
  priority: number
  choose_days: number
  budget: number
  count: number
  per_user: number
  daily: number
  tiers: Tier[]
}
export interface Definition<T> {
  id: number
  campaign_type?: 'recharge_token_benefit' | 'group_timed_open'
  version: number
  spec: T
  published?: T | null
  status: string
  published_version?: number
}

export interface TimedOpenTimeRange {
  start: string
  end: string
}

export interface TimedOpenManualRule {
  default_windows: TimedOpenTimeRange[]
  weekday_rules?: Record<string, TimedOpenTimeRange[]>
}

export interface TimedOpenRandomRule {
  allowed_start: string
  allowed_end: string
  segments_min: number
  segments_max: number
  duration_min_minutes: number
  duration_max_minutes: number
  total_daily_minutes_cap: number
  min_gap_minutes: number
  step_minutes: number
  active_weekdays: number[]
  generate_ahead_days: number
}

export interface TimedOpenAudienceRule {
  mode: 'all' | 'filtered' | 'whitelist'
  include_restricted_public_users: boolean
  whitelist_user_ids?: number[]
  blacklist_user_ids?: number[]
  min_account_age_days: number
  min_total_recharged: number
  require_real_payment: boolean
  min_balance: number
  allowed_signup_sources?: string[]
  subscription_filter: 'any' | 'has_active' | 'no_active'
  subscription_group_ids?: number[]
}

export interface TimedOpenCampaignSpec {
  name: string
  description?: string
  group_id: number
  starts_at: string
  ends_at: string
  timezone: string
  visibility_mode: 'advance_preview' | 'blind_box'
  allow_prebind?: boolean
  preview_ahead_hours: number
  schedule_mode: 'manual' | 'auto_random'
  manual_rule: TimedOpenManualRule
  random_rule: TimedOpenRandomRule
  audience: TimedOpenAudienceRule
}

export interface TimedOpenMaterializedWindow {
  starts_at: string
  ends_at: string
}

export interface TimedOpenDayPreview {
  schedule_date: string
  weekday: number
  timezone: string
  source: string
  seed?: number
  is_closed: boolean
  windows: TimedOpenMaterializedWindow[]
}

export interface TimedOpenWindowDTO {
  id: number
  schedule_id: number
  campaign_id: number
  group_id: number
  starts_at: string
  ends_at: string
  status: string
}

export interface TimedOpenScheduleDTO {
  id: number
  campaign_id: number
  schedule_date: string
  timezone: string
  source: string
  seed?: number
  is_closed: boolean
  locked: boolean
  generated_at: string
  updated_at: string
  windows: TimedOpenWindowDTO[]
}

export interface TimedOpenWindowStatsDTO {
  window_id: number
  schedule_date: string
  starts_at: string
  ends_at: string
  status: string
  granted_requests: number
  granted_users: number
  granted_actual_usd: number
  granted_original_usd: number
  granted_tokens: number
  baseline_requests: number
  baseline_users: number
  baseline_actual_usd: number
}

export interface TimedOpenStatsSummaryDTO {
  campaign_id: number
  campaign_name: string
  group_id: number
  group_name: string
  granted_requests: number
  granted_users: number
  granted_actual_usd: number
  granted_original_usd: number
  granted_tokens: number
  baseline_requests: number
  baseline_users: number
  baseline_actual_usd: number
}

export interface TimedOpenStatsResponse {
  summary: TimedOpenStatsSummaryDTO
  windows: TimedOpenWindowStatsDTO[]
}

export type TimedOpenSignupSource =
  | 'email'
  | 'linuxdo'
  | 'wechat'
  | 'oidc'
  | 'github'
  | 'google'
  | 'dingtalk'
  | 'newapi'

export interface TimedOpenEligibilityCheck {
  code: string
  passed: boolean
  required_amount?: number
  current_amount?: number
  required_days?: number
  current_days?: number
  allowed_sources?: string[]
  current_source?: string
  subscription_group_names?: string[]
}

export interface UserTimedOpenItem {
  campaign_id: number
  name: string
  description?: string
  group_id: number
  group_name: string
  group_platform: string
  rate_multiplier: number
  timezone: string
  visibility_mode: 'advance_preview' | 'blind_box'
  blind_box: boolean
  status: 'open' | 'upcoming' | 'closed_today' | 'blind_box' | 'prewarm' | 'ended'
  starts_at: string
  ends_at: string
  allow_prebind: boolean
  can_bind_now: boolean
  already_permanent: boolean
  eligible: boolean
  ineligible_reason?: string
  eligibility_checks?: TimedOpenEligibilityCheck[]
  current_window_ends_at: string | null
  next_window_starts_at: string | null
  next_window_ends_at: string | null
  today_windows: TimedOpenMaterializedWindow[]
  bound_key_ids: number[]
  bound_key_names: string[]
}
export interface TokenPack {
  id: number
  scope: Reward
  order_id: number
  available: number
  used: number
  held: number
  total: number
  expired: number
  revoked: number
  blocked: boolean
  expires_at: string
}
export interface BenefitOrder {
  order_id: number
  state: string
  status?: string
  frozen: boolean
}
export interface Grant extends BenefitOrder {
  id: number
  mode: string
  tier: Tier
  choose_by: string
}
export interface Preview {
  revision?: string
  paid: number
  credited: number
  currency: string
  campaign?: string
  mode: string
  tier: Tier
  gap: number
  choose_days: number
  restricted: boolean
  limited: boolean
}
export interface BenefitUsage {
  request_id: string
  model: string
  created_at: string
  state: string
  consumed: number
  reserved: number
  original_usd: number
  saved_usd: number
  source: string
  benefit_funding_source?: 'benefit' | 'balance' | 'subscription' | null
  actual_cost?: number
  input: string
  output: string
  cache_read: string
  cache_write: string
}
export async function benefits<T>(resource = '', id?: number, offset = 0) {
  return (
    await apiClient.get<T[]>('/benefits' + (resource ? '/' + resource : ''), { params: { id, offset } })
  ).data
}
export async function marketing<T>(
  kind: string,
  id?: number,
  offset = 0,
  extraParams?: Record<string, string | number | undefined>
) {
  return (
    await apiClient.get<T[]>('/admin/marketing/' + kind, {
      params: { id, offset, ...extraParams }
    })
  ).data
}
export async function editMarketing<T>(kind: string, body: object) {
  return (await apiClient.post<T>('/admin/marketing/' + kind, body)).data
}
export async function previewTimedOpenSchedule(spec: TimedOpenCampaignSpec, days = 7, from?: string) {
  return (
    await apiClient.post<TimedOpenDayPreview[]>('/admin/marketing/timed-open/preview-schedule', {
      spec,
      days,
      from
    })
  ).data
}
export async function listTimedOpenSchedules(id: number, from?: string, to?: string) {
  return (
    await apiClient.get<TimedOpenScheduleDTO[]>(`/admin/marketing/timed-open/${id}/schedules`, {
      params: { from, to }
    })
  ).data
}
export async function overrideTimedOpenSchedule(
  id: number,
  body: {
    schedule_date: string
    is_closed: boolean
    windows: TimedOpenTimeRange[]
    reason?: string
  }
) {
  return (
    await apiClient.post<TimedOpenScheduleDTO>(`/admin/marketing/timed-open/${id}/schedules/override`, body)
  ).data
}
export async function regenerateTimedOpenSchedule(
  id: number,
  body: { schedule_date: string; force: boolean; reason?: string }
) {
  return (
    await apiClient.post<TimedOpenScheduleDTO>(
      `/admin/marketing/timed-open/${id}/schedules/regenerate`,
      body
    )
  ).data
}
export async function emergencyToggleTimedOpen(
  id: number,
  body: { mode: 'open_now' | 'close_now'; duration_minutes?: number; reason?: string }
) {
  return (
    await apiClient.post<Record<string, unknown>>(
      `/admin/marketing/timed-open/${id}/emergency-toggle`,
      body
    )
  ).data
}
export async function getTimedOpenStats(campaignId: number, from?: string, to?: string) {
  return (
    await apiClient.get<TimedOpenStatsResponse>('/admin/marketing/timed-open/stats', {
      params: { campaign_id: campaignId, from, to }
    })
  ).data
}
export async function getUserTimedOpenCampaigns() {
  return (await apiClient.get<UserTimedOpenItem[]>('/benefits/timed-open')).data
}
export async function previewBenefits(amount: number, method: string) {
  return (await apiClient.post<Preview>('/payment/benefits/preview', { amount, payment_type: method })).data
}
export function chooseBenefit(id: number, item: number) {
  return apiClient.post(`/benefits/grants/` + id + '/choose', { item })
}
export function rewardBudget(mode: string, tier: Tier) {
  return tier.rewards.reduce(
    (amount, item) => (mode === 'choice' ? Math.max(amount, item.tokens) : amount + item.tokens),
    0
  )
}
export function benefitDate(value: string) {
  return value ? new Date(value).toLocaleString(undefined, { timeZone: 'Asia/Shanghai', hour12: false }) : '—'
}
export function orderBenefitState(row: BenefitOrder) {
  return row.frozen ? (row.state === 'review' ? 'review' : 'frozen') : row.status || row.state
}
