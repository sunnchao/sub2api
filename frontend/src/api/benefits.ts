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
  version: number
  spec: T
  status: string
  published_version?: number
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
export async function marketing<T>(kind: string, id?: number, offset = 0) {
  return (await apiClient.get<T[]>('/admin/marketing/' + kind, { params: { id, offset } })).data
}
export async function editMarketing<T>(kind: string, body: object) {
  return (await apiClient.post<T>('/admin/marketing/' + kind, body)).data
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
