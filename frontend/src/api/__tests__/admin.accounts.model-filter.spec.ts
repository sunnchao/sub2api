import { beforeEach, describe, expect, it, vi } from 'vitest'

const { get } = vi.hoisted(() => ({ get: vi.fn() }))
vi.mock('../client', () => ({ apiClient: { get } }))

import { exportData, getUpstreamBillingRatesWithEtag, list, listWithEtag } from '../admin/accounts'

describe('admin account model filters', () => {
  beforeEach(() => {
    get.mockReset()
    get.mockResolvedValue({ data: { items: [], total: 0, page: 1, page_size: 20, pages: 0 } })
  })

  it('sends model on the paginated list request', async () => {
    await list(2, 50, { model: 'claude-opus', platform: 'anthropic' })

    expect(get).toHaveBeenCalledWith('/admin/accounts', {
      params: { page: 2, page_size: 50, model: 'claude-opus', platform: 'anthropic' },
      signal: undefined
    })
  })

  it('sends model on ETag and upstream billing refresh requests', async () => {
    get.mockResolvedValueOnce({ status: 200, data: { items: [], total: 0, page: 1, page_size: 20, pages: 0 }, headers: {} })
    await listWithEtag(1, 20, { model: 'gpt-5.4' }, { etag: '"abc"' })

    get.mockResolvedValueOnce({ status: 200, data: { items: [], total: 0, page: 1, page_size: 20 }, headers: {} })
    await getUpstreamBillingRatesWithEtag(1, 20, { model: 'gpt-5.4' }, { etag: '"def"' })

    expect(get).toHaveBeenNthCalledWith(1, '/admin/accounts', expect.objectContaining({
      params: expect.objectContaining({ model: 'gpt-5.4' }),
      headers: { 'If-None-Match': '"abc"' }
    }))
    expect(get).toHaveBeenNthCalledWith(2, '/admin/accounts/upstream-billing-rates', expect.objectContaining({
      params: expect.objectContaining({ model: 'gpt-5.4' }),
      headers: { 'If-None-Match': '"def"' }
    }))
  })

  it('sends model when exporting the current filtered result', async () => {
    get.mockResolvedValueOnce({ data: { type: 'sub2api-data', version: 1, exported_at: '', data: {} } })

    await exportData({ filters: { model: 'gemini-3.8-flash', search: 'prod' } })

    expect(get).toHaveBeenCalledWith('/admin/accounts/data', {
      params: { model: 'gemini-3.8-flash', search: 'prod' }
    })
  })
})
