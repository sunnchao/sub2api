/**
 * Admin API Keys API endpoints
 * Handles API key management for administrators
 */

import { apiClient } from '../client'
import type { ApiKey } from '@/types'

export interface UpdateAdminApiKeyRequest {
  group_id?: number | null
  status?: 'active' | 'inactive'
  reset_rate_limit_usage?: boolean
}

export interface UpdateApiKeyGroupResult {
  api_key: ApiKey
  auto_granted_group_access: boolean
  granted_group_id?: number
  granted_group_name?: string
}

/**
 * Update admin-managed fields of an API key (group binding, status, rate limit reset)
 */
export async function updateApiKey(
  id: number,
  updates: UpdateAdminApiKeyRequest
): Promise<UpdateApiKeyGroupResult> {
  const { data } = await apiClient.put<UpdateApiKeyGroupResult>(`/admin/api-keys/${id}`, updates)
  return data
}

/**
 * Update an API key's group binding
 * @param id - API Key ID
 * @param groupId - Group ID (0 to unbind, positive to bind, null/undefined to skip)
 * @returns Updated API key with auto-grant info
 */
export async function updateApiKeyGroup(id: number, groupId: number | null): Promise<UpdateApiKeyGroupResult> {
  return updateApiKey(id, {
    group_id: groupId === null ? 0 : groupId
  })
}

/**
 * Toggle an API key's status between active and inactive
 */
export async function toggleApiKeyStatus(
  id: number,
  status: 'active' | 'inactive'
): Promise<UpdateApiKeyGroupResult> {
  return updateApiKey(id, { status })
}

/**
 * Soft-delete an API key as an administrator
 */
export async function deleteApiKey(id: number): Promise<{ message: string }> {
  const { data } = await apiClient.delete<{ message: string }>(`/admin/api-keys/${id}`)
  return data
}

export const apiKeysAPI = {
  updateApiKey,
  updateApiKeyGroup,
  toggleApiKeyStatus,
  deleteApiKey
}

export default apiKeysAPI
