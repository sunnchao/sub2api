import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { streamAccountBatchTest, streamAccountTest } from '@/api/admin/accounts'

const { refreshAuthTokensMock } = vi.hoisted(() => ({
  refreshAuthTokensMock: vi.fn()
}))

vi.mock('@/api/tokenRefresh', () => ({
  refreshAuthTokens: refreshAuthTokensMock
}))

function createChunkedResponse(chunks: string[], status = 200) {
  const encoder = new TextEncoder()
  const encoded = chunks.map((chunk) => encoder.encode(chunk))
  let i = 0
  return {
    ok: status >= 200 && status < 300,
    status,
    text: vi.fn().mockResolvedValue('{"message":"unauthorized","reason":"UNAUTHORIZED"}'),
    body: {
      getReader: () => ({
        read: vi.fn().mockImplementation(async () => {
          if (i < encoded.length) {
            return { done: false, value: encoded[i++] }
          }
          return { done: true, value: undefined }
        }),
        releaseLock: vi.fn()
      })
    }
  } as unknown as Response
}

describe('admin accounts SSE streaming helpers', () => {
  beforeEach(() => {
    refreshAuthTokensMock.mockReset()
    Object.defineProperty(globalThis, 'localStorage', {
      value: {
        getItem: vi.fn((key: string) => {
          if (key === 'auth_token') return 'expired-token'
          if (key === 'refresh_token') return 'valid-refresh'
          return null
        }),
        setItem: vi.fn(),
        removeItem: vi.fn(),
        clear: vi.fn()
      },
      configurable: true
    })
  })

  afterEach(() => {
    vi.restoreAllMocks()
  })

  it('handles data: without space, keepalive comments, CRLF, and final EOF buffer flush', async () => {
    global.fetch = vi.fn().mockResolvedValue(
      createChunkedResponse([
        ': keepalive\r\n\r\n',
        'data:{"type":"batch_start","total":1,"concurrency":1}\r\n',
        'data: {"type":"model_complete","model_id":"m1","status":"success","success":true,"ttft_ms":12,"latency_ms":30}\n',
        'data: {"type":"batch_complete","total":1,"succeeded":1,"failed":0}' // intentionally no trailing newline
      ])
    ) as any

    const received: any[] = []
    await streamAccountBatchTest(
      10,
      { model_ids: ['m1'], concurrency: 1 },
      { onEvent: (ev) => received.push(ev) }
    )

    expect(received.map((e) => e.type)).toEqual(['batch_start', 'model_complete', 'batch_complete'])
    const [, init] = (global.fetch as any).mock.calls[0]
    expect(init.credentials).toBe('include')
    expect(init.headers['X-Admin-UI-Request']).toBe('1')
    expect(init.headers['Accept-Language']).toBeTruthy()
  })

  it('retries once after refreshing access token on 401 response', async () => {
    refreshAuthTokensMock.mockResolvedValue({
      access_token: 'fresh-token',
      refresh_token: 'new-refresh',
      expires_in: 3600,
      token_type: 'Bearer'
    })
    global.fetch = vi.fn()
      .mockResolvedValueOnce(createChunkedResponse([], 401))
      .mockResolvedValueOnce(
        createChunkedResponse([
          'data: {"type":"test_complete","success":true,"latency_ms":25}\n'
        ])
      ) as any

    const events: any[] = []
    await streamAccountTest(
      10,
      { model_id: 'gpt-5' },
      { onEvent: (ev) => events.push(ev) }
    )

    expect(refreshAuthTokensMock).toHaveBeenCalledTimes(1)
    expect(global.fetch).toHaveBeenCalledTimes(2)
    expect((global.fetch as any).mock.calls[1][1].headers.Authorization).toBe('Bearer fresh-token')
    expect(events).toEqual([{ type: 'test_complete', success: true, latency_ms: 25 }])
  })

  it('cancels initial 401 body and preserves AbortError when retried fetch is aborted (P1-3)', async () => {
    refreshAuthTokensMock.mockResolvedValue({
      access_token: 'fresh-token',
      refresh_token: 'new-refresh',
      expires_in: 3600,
      token_type: 'Bearer'
    })

    const cancelMock = vi.fn().mockResolvedValue(undefined)
    const first401 = {
      ok: false,
      status: 401,
      text: vi.fn().mockResolvedValue('{"message":"token expired","reason":"UNAUTHORIZED"}'),
      body: {
        cancel: cancelMock,
        getReader: vi.fn()
      }
    } as unknown as Response

    const controller = new AbortController()
    global.fetch = vi.fn()
      .mockResolvedValueOnce(first401)
      .mockImplementationOnce((_url: string, init: RequestInit) => {
        return new Promise((_resolve, reject) => {
          init.signal?.addEventListener('abort', () => {
            reject(new DOMException('The operation was aborted.', 'AbortError'))
          })
          controller.abort()
        })
      }) as any

    await expect(
      streamAccountBatchTest(
        10,
        { model_ids: ['gpt-5'] },
        { signal: controller.signal, onEvent: vi.fn() }
      )
    ).rejects.toMatchObject({ name: 'AbortError' })

    expect(cancelMock).toHaveBeenCalledTimes(1)
    expect(global.fetch).toHaveBeenCalledTimes(2)
  })

  it('surfaces malformed SSE JSON instead of silently swallowing it (P1-3)', async () => {
    const consoleError = vi.spyOn(console, 'error').mockImplementation(() => {})
    global.fetch = vi.fn().mockResolvedValue(
      createChunkedResponse(['data: {broken-json\n'])
    ) as any

    await expect(
      streamAccountBatchTest(10, { model_ids: ['gpt-5'] }, { onEvent: vi.fn() })
    ).rejects.toThrow(/Malformed SSE event payload/)

    consoleError.mockRestore()
  })

  it('throws AbortError instead of original 401 when aborted during in-flight refreshAuthTokens (P1-G)', async () => {
    let rejectRefresh!: (err: unknown) => void
    refreshAuthTokensMock.mockImplementationOnce(
      () =>
        new Promise((_resolve, reject) => {
          rejectRefresh = reject
        })
    )

    const cancelMock = vi.fn().mockResolvedValue(undefined)
    const first401 = {
      ok: false,
      status: 401,
      text: vi.fn().mockResolvedValue('{"message":"token expired","reason":"UNAUTHORIZED"}'),
      body: {
        cancel: cancelMock,
        getReader: vi.fn()
      }
    } as unknown as Response
    global.fetch = vi.fn().mockResolvedValueOnce(first401) as any

    const controller = new AbortController()
    const promise = streamAccountBatchTest(
      10,
      { model_ids: ['gpt-5'] },
      { signal: controller.signal, onEvent: vi.fn() }
    )

    // Wait a microtask so refreshAuthTokens is in-flight, then abort and reject refresh.
    await Promise.resolve()
    await Promise.resolve()
    controller.abort()
    rejectRefresh(new Error('refresh endpoint failed'))

    await expect(promise).rejects.toMatchObject({ name: 'AbortError' })
    expect(cancelMock).toHaveBeenCalledTimes(1)
    expect(global.fetch).toHaveBeenCalledTimes(1)
  })

  it('cancels underlying ReadableStream when SSE JSON parsing or onEvent throws (P1-G)', async () => {
    const consoleError = vi.spyOn(console, 'error').mockImplementation(() => {})
    const encoder = new TextEncoder()

    // Case 1: malformed JSON on an open ReadableStream cancels the stream
    const streamCancel1 = vi.fn()
    const openStream1 = new ReadableStream<Uint8Array>({
      start(controller) {
        controller.enqueue(encoder.encode('data: {broken-json\n'))
        // intentionally keep stream open (no controller.close())
      },
      cancel: streamCancel1
    })
    global.fetch = vi.fn().mockResolvedValueOnce(new Response(openStream1, { status: 200 })) as any

    await expect(
      streamAccountBatchTest(10, { model_ids: ['gpt-5'] }, { onEvent: vi.fn() })
    ).rejects.toThrow(/Malformed SSE event payload/)
    expect(streamCancel1).toHaveBeenCalledTimes(1)

    // Case 2: onEvent callback throws on an open ReadableStream -> cancels stream & rethrows
    const streamCancel2 = vi.fn()
    const openStream2 = new ReadableStream<Uint8Array>({
      start(controller) {
        controller.enqueue(encoder.encode('data: {"type":"batch_start","total":1,"concurrency":1}\n'))
      },
      cancel: streamCancel2
    })
    global.fetch = vi.fn().mockResolvedValueOnce(new Response(openStream2, { status: 200 })) as any

    await expect(
      streamAccountBatchTest(
        10,
        { model_ids: ['gpt-5'] },
        {
          onEvent: () => {
            throw new Error('handler boom')
          }
        }
      )
    ).rejects.toThrow('handler boom')
    expect(streamCancel2).toHaveBeenCalledTimes(1)

    consoleError.mockRestore()
  })
})
