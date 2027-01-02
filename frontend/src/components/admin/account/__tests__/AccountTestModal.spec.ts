import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import AccountTestModal from '../AccountTestModal.vue'

const { getAvailableModels, copyToClipboard, removeAccountModelsMock } = vi.hoisted(() => ({
  getAvailableModels: vi.fn(),
  copyToClipboard: vi.fn(),
  removeAccountModelsMock: vi.fn()
}))

vi.mock('@/api/admin', () => ({
  adminAPI: {
    accounts: {
      getAvailableModels
    }
  }
}))

vi.mock('@/api/admin/accounts', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/api/admin/accounts')>()
  return {
    ...actual,
    removeAccountModels: removeAccountModelsMock
  }
})

vi.mock('@/composables/useClipboard', () => ({
  useClipboard: () => ({
    copyToClipboard
  })
}))

vi.mock('vue-i18n', async () => {
  const actual = await vi.importActual<typeof import('vue-i18n')>('vue-i18n')
  const messages: Record<string, string> = {
    'admin.accounts.imagePromptDefault': 'Generate a cute orange cat astronaut sticker on a clean pastel background.'
  }
  return {
    ...actual,
    useI18n: () => ({
      t: (key: string, params?: Record<string, string | number>) => {
        if (key === 'admin.accounts.imageReceived' && params?.count) {
          return `received-${params.count}`
        }
        if (key === 'admin.accounts.imagePreviewAlt' && params?.index) {
          return `test-image-${params.index}`
        }
        if (params && Object.keys(params).length > 0) {
          const suffix = Object.entries(params)
            .map(([k, v]) => `${k}=${v}`)
            .join(',')
          return `${messages[key] || key}(${suffix})`
        }
        return messages[key] || key
      }
    })
  }
})

function createStreamResponse(lines: string[]) {
  const encoder = new TextEncoder()
  const chunks = lines.map((line) => encoder.encode(line))
  let index = 0

  return {
    ok: true,
    status: 200,
    body: {
      getReader: () => ({
        read: vi.fn().mockImplementation(async () => {
          if (index < chunks.length) {
            return { done: false, value: chunks[index++] }
          }
          return { done: true, value: undefined }
        }),
        releaseLock: vi.fn()
      })
    }
  } as unknown as Response
}

function mountModal(account: Record<string, unknown> = {
  id: 42,
  name: 'Gemini Image Test',
  platform: 'gemini',
  type: 'apikey',
  status: 'active'
}) {
  return mount(AccountTestModal, {
    props: {
      show: false,
      account
    } as any,
    global: {
      stubs: {
        BaseDialog: {
          props: ['show', 'title', 'width'],
          template: '<div v-if="show" :data-width="width" class="base-dialog-stub"><slot /><slot name="footer" /></div>'
        },
        Select: { template: '<div class="select-stub"></div>' },
        TextArea: {
          props: ['modelValue'],
          emits: ['update:modelValue'],
          template: '<textarea class="textarea-stub" :value="modelValue" @input="$emit(\'update:modelValue\', $event.target.value)" />'
        },
        Icon: true
      }
    }
  })
}

describe('AccountTestModal', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    getAvailableModels.mockResolvedValue([
      { id: 'gemini-2.0-flash', display_name: 'Gemini 2.0 Flash' },
      { id: 'gemini-2.5-flash-image', display_name: 'Gemini 2.5 Flash Image' },
      { id: 'gemini-3.1-flash-image', display_name: 'Gemini 3.1 Flash Image' }
    ])
    copyToClipboard.mockReset()
    removeAccountModelsMock.mockReset()
    Object.defineProperty(globalThis, 'localStorage', {
      value: {
        getItem: vi.fn((key: string) => (key === 'auth_token' ? 'test-token' : null)),
        setItem: vi.fn(),
        removeItem: vi.fn(),
        clear: vi.fn()
      },
      configurable: true
    })
    global.fetch = vi.fn().mockResolvedValue(
      createStreamResponse([
        'data: {"type":"test_start","model":"gemini-2.5-flash-image"}\n',
        'data: {"type":"image","image_url":"data:image/png;base64,QUJD","mime_type":"image/png"}\n',
        'data: {"type":"test_complete","success":true,"ttft_ms":120,"latency_ms":340}\n'
      ])
    ) as any
  })

  afterEach(() => {
    vi.restoreAllMocks()
  })

  it('gemini 图片模型测试会携带提示词并渲染图片预览及耗时', async () => {
    const wrapper = mountModal()
    await wrapper.setProps({ show: true })
    await flushPromises()

    const promptInput = wrapper.find('textarea.textarea-stub')
    expect(promptInput.exists()).toBe(true)
    await promptInput.setValue('draw a tiny orange cat astronaut')

    const buttons = wrapper.findAll('button')
    const startButton = buttons.find((button) => button.text().includes('admin.accounts.startTest'))
    expect(startButton).toBeTruthy()

    await startButton!.trigger('click')
    await flushPromises()
    await flushPromises()

    expect(global.fetch).toHaveBeenCalledTimes(1)
    const [, request] = (global.fetch as any).mock.calls[0]
    expect(JSON.parse(request.body)).toEqual({
      model_id: 'gemini-3.1-flash-image',
      prompt: 'draw a tiny orange cat astronaut'
    })

    const preview = wrapper.find('img[alt="test-image-1"]')
    expect(preview.exists()).toBe(true)
    expect(preview.attributes('src')).toBe('data:image/png;base64,QUJD')
    expect(wrapper.text()).toContain('120ms')
    expect(wrapper.text()).toContain('340ms')
  })

  it('grok 账号测试默认选择 Grok 模型', async () => {
    getAvailableModels.mockResolvedValue([
      { id: 'grok-4.3', display_name: 'Grok 4.3' },
      { id: 'grok-build-0.1', display_name: 'Grok Build 0.1' }
    ])
    global.fetch = vi.fn().mockResolvedValue(
      createStreamResponse([
        'data: {"type":"test_start","model":"grok-4.3"}\n',
        'data: {"type":"content","text":"ok"}\n',
        'data: {"type":"test_complete","success":true}\n'
      ])
    ) as any

    const wrapper = mountModal({
      id: 13,
      name: 'Grok Account',
      platform: 'grok',
      type: 'oauth',
      status: 'active'
    })
    await wrapper.setProps({ show: true })
    await flushPromises()

    const buttons = wrapper.findAll('button')
    const startButton = buttons.find((button) => button.text().includes('admin.accounts.startTest'))
    expect(startButton).toBeTruthy()

    await startButton!.trigger('click')
    await flushPromises()

    expect(global.fetch).toHaveBeenCalledTimes(1)
    const [, request] = (global.fetch as any).mock.calls[0]
    expect(JSON.parse(request.body)).toEqual({
      model_id: 'grok-4.3',
      prompt: '',
      mode: 'text'
    })
  })

  it('OpenAI Compact 探测会携带 compact 测试模式', async () => {
    getAvailableModels.mockResolvedValue([
      { id: 'gpt-5.4', display_name: 'GPT-5.4' }
    ])
    global.fetch = vi.fn().mockResolvedValue(
      createStreamResponse([
        'data: {"type":"test_complete","success":true}\n'
      ])
    ) as any

    const wrapper = mountModal({
      id: 42,
      name: 'OpenAI OAuth',
      platform: 'openai',
      type: 'oauth',
      status: 'active'
    })
    await wrapper.setProps({ show: true })
    await flushPromises()

    ;(wrapper.vm as any).selectedModelId = 'gpt-5.4'
    ;(wrapper.vm as any).testMode = 'compact'
    await (wrapper.vm as any).startTest()
    await flushPromises()

    expect(global.fetch).toHaveBeenCalledTimes(1)
    const [, request] = (global.fetch as any).mock.calls[0]
    expect(JSON.parse(request.body)).toMatchObject({
      model_id: 'gpt-5.4',
      prompt: '',
      mode: 'compact'
    })
  })

  it('上游模型列表为空时展示提示，并支持手动输入 OpenAI 图片模型直接测试', async () => {
    getAvailableModels.mockResolvedValue([])
    global.fetch = vi.fn().mockResolvedValue(
      createStreamResponse([
        'data: {"type":"test_start","model":"gpt-image-2.6-sunburst"}\n',
        'data: {"type":"image","image_url":"data:image/png;base64,QUJD","mime_type":"image/png"}\n',
        'data: {"type":"test_complete","success":true}\n'
      ])
    ) as any

    const wrapper = mount(AccountTestModal, {
      props: {
        show: false,
        account: {
          id: 99,
          name: 'OpenAI APIKey Passthrough',
          platform: 'openai',
          type: 'apikey',
          status: 'active'
        }
      } as any,
      global: {
        stubs: {
          BaseDialog: {
            props: ['show'],
            template: '<div v-if="show"><slot /><slot name="footer" /></div>'
          },
          TextArea: {
            props: ['modelValue'],
            emits: ['update:modelValue'],
            template: '<textarea class="textarea-stub" :value="modelValue" @input="$emit(\'update:modelValue\', $event.target.value)" />'
          },
          Icon: true
        }
      }
    })

    await wrapper.setProps({ show: true })
    await flushPromises()

    expect(wrapper.text()).toContain('admin.accounts.emptyTestModelsHint')

    const startButton = wrapper.findAll('button').find((btn) => btn.text().includes('admin.accounts.startTest'))!
    expect(startButton.attributes('disabled')).toBeDefined()

    // 打开模型下拉框并手动输入图片模型 ID
    const triggers = wrapper.findAll('button.select-trigger')
    expect(triggers.length).toBeGreaterThan(0)
    await triggers[0].trigger('click')
    await flushPromises()

    const searchInput = document.body.querySelector<HTMLInputElement>('.select-search-input')
    expect(searchInput).not.toBeNull()
    searchInput!.value = 'gpt-image-2.6-sunburst'
    searchInput!.dispatchEvent(new Event('input'))
    await flushPromises()

    const creatableOption = document.body.querySelector<HTMLElement>('.select-option')
    expect(creatableOption).not.toBeNull()
    creatableOption!.click()
    await flushPromises()

    // 选中 gpt-image-* 后出现生图提示词输入框并解锁开始测试按钮
    const promptInput = wrapper.find('textarea.textarea-stub')
    expect(promptInput.exists()).toBe(true)
    await promptInput.setValue('draw a sunburst poster')
    expect(startButton.attributes('disabled')).toBeUndefined()

    await startButton.trigger('click')
    await flushPromises()
    await flushPromises()

    expect(global.fetch).toHaveBeenCalledTimes(1)
    const [, request] = (global.fetch as any).mock.calls[0]
    expect(JSON.parse(request.body)).toEqual({
      model_id: 'gpt-image-2.6-sunburst',
      prompt: 'draw a sunburst poster',
      mode: 'default'
    })

    wrapper.unmount()
    document.body.innerHTML = ''
  })

  it('批量模式支持流式多模型测试、复制可用模型、仅重试失败模型与原子移除失败模型', async () => {
    getAvailableModels.mockResolvedValue([
      { id: 'claude-sonnet-4-6', display_name: 'Claude Sonnet 4.6' },
      { id: 'claude-opus-4-6', display_name: 'Claude Opus 4.6' },
      { id: 'claude-*', display_name: 'claude-*' }
    ])

    global.fetch = vi.fn()
      .mockResolvedValueOnce(
        createStreamResponse([
          'data: {"type":"batch_start","total":2,"concurrency":2,"models":["claude-sonnet-4-6","claude-opus-4-6"]}\n',
          'data: {"type":"model_start","model_id":"claude-sonnet-4-6","index":0}\n',
          'data: {"type":"model_start","model_id":"claude-opus-4-6","index":1}\n',
          'data: {"type":"model_complete","model_id":"claude-sonnet-4-6","index":0,"status":"success","success":true,"text_preview":"hello","ttft_ms":85,"latency_ms":210}\n',
          'data: {"type":"model_complete","model_id":"claude-opus-4-6","index":1,"status":"error","success":false,"error":"model not permitted","error_category":"model_error","removable_failure":true,"ttft_ms":0,"latency_ms":150}\n',
          'data: {"type":"batch_complete","total":2,"succeeded":1,"failed":1,"skipped":0,"canceled":0,"duration_ms":230}\n'
        ])
      )
      .mockResolvedValueOnce(
        createStreamResponse([
          'data: {"type":"batch_start","total":1,"concurrency":1,"models":["claude-opus-4-6"]}\n',
          'data: {"type":"model_start","model_id":"claude-opus-4-6","index":0}\n',
          'data: {"type":"model_complete","model_id":"claude-opus-4-6","index":0,"status":"error","success":false,"error":"still forbidden","error_category":"model_error","removable_failure":true,"ttft_ms":0,"latency_ms":110}\n',
          'data: {"type":"batch_complete","total":1,"succeeded":0,"failed":1,"skipped":0,"canceled":0,"duration_ms":120}\n'
        ])
      ) as any

    removeAccountModelsMock.mockResolvedValue({
      removed_models: ['claude-opus-4-6'],
      remaining_count: 2,
      skipped_models: [],
      explicit_source: 'model_mapping',
      explicit_models: ['claude-sonnet-4-6'],
      explicit_total_count: 2,
      available_models: [
        { id: 'claude-sonnet-4-6', display_name: 'Claude Sonnet 4.6' },
        { id: 'claude-*', display_name: 'claude-*' }
      ]
    })

    const wrapper = mountModal({
      id: 77,
      name: 'Anthropic Mapped Account',
      platform: 'anthropic',
      type: 'apikey',
      status: 'active',
      credentials: {
        model_mapping: {
          'claude-sonnet-4-6': 'claude-sonnet-4-6',
          'claude-opus-4-6': 'claude-opus-4-6',
          'claude-*': 'claude-sonnet-4-6'
        }
      }
    })
    await wrapper.setProps({ show: true })
    await flushPromises()

    // Switch to Batch tab -> dialog expands to extra-wide
    const batchTabBtn = wrapper.findAll('button').find((b) => b.text().includes('admin.accounts.batchModelTestTab'))!
    await batchTabBtn.trigger('click')
    await flushPromises()
    expect(wrapper.find('.base-dialog-stub').attributes('data-width')).toBe('extra-wide')

    // Wildcard checkbox must be disabled
    const checkboxes = wrapper.findAll('input[type="checkbox"]')
    expect(checkboxes.length).toBe(3)
    expect(checkboxes[2].attributes('disabled')).toBeDefined()

    // Start testing all selectable (2) models
    const runBtn = wrapper.findAll('button').find((b) => b.text().includes('admin.accounts.batchTest.testAll'))!
    await runBtn.trigger('click')
    await flushPromises()
    await flushPromises()

    expect(global.fetch).toHaveBeenCalledTimes(1)
    const [batchUrl, batchReq] = (global.fetch as any).mock.calls[0]
    expect(batchUrl).toContain('/admin/accounts/77/test/batch')
    expect(JSON.parse(batchReq.body)).toMatchObject({
      model_ids: ['claude-sonnet-4-6', 'claude-opus-4-6'],
      concurrency: 2,
      mutate_account_state: false
    })

    expect(wrapper.text()).toContain('85ms')
    expect(wrapper.text()).toContain('210ms')
    expect(wrapper.text()).toContain('model not permitted')

    // Copy available models copies only succeeded models
    const copyBtn = wrapper.findAll('button').find((b) => b.text().includes('admin.accounts.batchTest.copyAvailableModels'))!
    await copyBtn.trigger('click')
    expect(copyToClipboard).toHaveBeenCalledWith(
      'claude-sonnet-4-6',
      expect.stringContaining('admin.accounts.batchTest.availableModelsCopied')
    )

    // Retry failed only sends failed model
    const retryBtn = wrapper.findAll('button').find((b) => b.text().includes('admin.accounts.batchTest.retryFailed'))!
    await retryBtn.trigger('click')
    await flushPromises()
    await flushPromises()
    expect(global.fetch).toHaveBeenCalledTimes(2)
    expect(JSON.parse((global.fetch as any).mock.calls[1][1].body).model_ids).toEqual(['claude-opus-4-6'])

    // Remove failed model opens confirmation dialog and calls atomic remove endpoint
    const removeBtn = wrapper.findAll('button').find((b) => b.text().includes('admin.accounts.batchTest.removeFailedModels'))!
    await removeBtn.trigger('click')
    await flushPromises()

    const confirmRemoveBtn = wrapper.findAll('button').find((b) => b.text().includes('admin.accounts.batchTest.confirmRemove'))!
    expect(confirmRemoveBtn.attributes('disabled')).toBeUndefined()
    await confirmRemoveBtn.trigger('click')
    await flushPromises()

    expect(removeAccountModelsMock).toHaveBeenCalledWith(77, ['claude-opus-4-6'])
    expect(wrapper.emitted('models-updated')).toEqual([[77]])
  })

  it('当移除失败模型会清空全部显式映射时，二次确认框会明确拦截禁止提交', async () => {
    getAvailableModels.mockResolvedValue([
      { id: 'only-model-1', display_name: 'Only Model 1' },
      { id: 'only-model-2', display_name: 'Only Model 2' }
    ])

    global.fetch = vi.fn().mockResolvedValue(
      createStreamResponse([
        'data: {"type":"batch_start","total":2,"concurrency":2,"models":["only-model-1","only-model-2"]}\n',
        'data: {"type":"model_complete","model_id":"only-model-1","index":0,"status":"error","success":false,"error":"404","error_category":"model_error","removable_failure":true,"ttft_ms":0,"latency_ms":50}\n',
        'data: {"type":"model_complete","model_id":"only-model-2","index":1,"status":"error","success":false,"error":"404","error_category":"model_error","removable_failure":true,"ttft_ms":0,"latency_ms":60}\n',
        'data: {"type":"batch_complete","total":2,"succeeded":0,"failed":2,"skipped":0,"canceled":0,"duration_ms":70}\n'
      ])
    ) as any

    const wrapper = mountModal({
      id: 88,
      name: 'Two-Model Exact Account',
      platform: 'openai',
      type: 'apikey',
      status: 'active',
      credentials: {
        model_mapping: {
          'only-model-1': 'only-model-1',
          'only-model-2': 'only-model-2'
        }
      }
    })
    await wrapper.setProps({ show: true })
    await flushPromises()

    await wrapper.findAll('button').find((b) => b.text().includes('admin.accounts.batchModelTestTab'))!.trigger('click')
    await wrapper.findAll('button').find((b) => b.text().includes('admin.accounts.batchTest.testAll'))!.trigger('click')
    await flushPromises()
    await flushPromises()

    const removeBtn = wrapper.findAll('button').find((b) => b.text().includes('admin.accounts.batchTest.removeFailedModels'))!
    await removeBtn.trigger('click')
    await flushPromises()

    expect(wrapper.text()).toContain('admin.accounts.batchTest.removeBlockedEmptyMapping')
    const confirmRemoveBtn = wrapper.findAll('button').find((b) => b.text().includes('admin.accounts.batchTest.confirmRemove'))!
    expect(confirmRemoveBtn.attributes('disabled')).toBeDefined()
    expect(removeAccountModelsMock).not.toHaveBeenCalled()
  })

  it('单模型测试运行中点击停止按钮会触发 AbortController 中断', async () => {
    getAvailableModels.mockResolvedValue([
      { id: 'claude-sonnet-4-6', display_name: 'Claude Sonnet 4.6' }
    ])
    let capturedSignal: AbortSignal | undefined
    global.fetch = vi.fn().mockImplementation((_url: string, init: RequestInit) => {
      capturedSignal = init.signal ?? undefined
      return new Promise((_resolve, reject) => {
        init.signal?.addEventListener('abort', () => {
          reject(new DOMException('Aborted', 'AbortError'))
        })
      })
    }) as any

    const wrapper = mountModal({
      id: 101,
      name: 'Anthropic Key',
      platform: 'anthropic',
      type: 'apikey',
      status: 'active'
    })
    await wrapper.setProps({ show: true })
    await flushPromises()

    const startButton = wrapper.findAll('button').find((b) => b.text().includes('admin.accounts.startTest'))!
    await startButton.trigger('click')
    await flushPromises()

    const stopButton = wrapper.findAll('button').find((b) => b.text().includes('admin.accounts.stopTest'))!
    expect(stopButton.exists()).toBe(true)
    await stopButton.trigger('click')
    await flushPromises()

    expect(capturedSignal?.aborted).toBe(true)
    expect(wrapper.text()).toContain('admin.accounts.testStopped')
  })

  it('P0-2: 超过 50 个模型会被前端拦截且不发请求，网络/401/400 请求失败不会把未测模型纳入可移除集合', async () => {
    const manyModels = Array.from({ length: 51 }, (_, i) => ({
      id: `m-${i + 1}`,
      display_name: `Model ${i + 1}`
    }))
    getAvailableModels.mockResolvedValue(manyModels)
    global.fetch = vi.fn() as any

    const wrapper51 = mountModal({
      id: 201,
      name: 'Too Many Models',
      platform: 'openai',
      type: 'apikey',
      status: 'active'
    })
    await wrapper51.setProps({ show: true })
    await flushPromises()
    await wrapper51.findAll('button').find((b) => b.text().includes('admin.accounts.batchModelTestTab'))!.trigger('click')
    await wrapper51.findAll('button').find((b) => b.text().includes('admin.accounts.batchTest.testAll'))!.trigger('click')
    await flushPromises()

    expect(global.fetch).not.toHaveBeenCalled()
    expect(wrapper51.text()).toContain('admin.accounts.batchTest.maxModelsExceeded')
    wrapper51.unmount()

    // Explicit mapping { a, b }, select only a, fetch fails with network error / 401
    getAvailableModels.mockResolvedValue([
      { id: 'model-a', display_name: 'Model A' },
      { id: 'model-b', display_name: 'Model B' }
    ])
    global.fetch = vi.fn().mockRejectedValue(new Error('network down')) as any

    const wrapper = mountModal({
      id: 202,
      name: 'Mapped Account',
      platform: 'openai',
      type: 'apikey',
      status: 'active',
      credentials: {
        model_mapping: {
          'model-a': 'model-a',
          'model-b': 'model-b'
        }
      }
    })
    await wrapper.setProps({ show: true })
    await flushPromises()
    await wrapper.findAll('button').find((b) => b.text().includes('admin.accounts.batchModelTestTab'))!.trigger('click')
    await flushPromises()

    // Select only model-a
    const checkboxes = wrapper.findAll('input[type="checkbox"]')
    await checkboxes[0].setValue(true)
    await wrapper.findAll('button').find((b) => b.text().includes('admin.accounts.batchTest.testSelected'))!.trigger('click')
    await flushPromises()
    await flushPromises()

    expect(wrapper.text()).toContain('admin.accounts.batchTest.statusUnverified')
    const removeBtn = wrapper.findAll('button').find((b) => b.text().includes('admin.accounts.batchTest.removeFailedModels'))!
    expect(removeBtn.text()).toContain('count=0')
    expect(removeBtn.attributes('disabled')).toBeDefined()
    wrapper.unmount()
  })

  it('P0-2: 服务端返回的账号级错误（account_level: true）不可进入可移除失败模型集合', async () => {
    getAvailableModels.mockResolvedValue([
      { id: 'gpt-5', display_name: 'GPT-5' },
      { id: 'gpt-5.1', display_name: 'GPT-5.1' }
    ])
    global.fetch = vi.fn().mockResolvedValue(
      createStreamResponse([
        'data: {"type":"batch_start","total":2,"concurrency":2,"models":["gpt-5","gpt-5.1"]}\n',
        'data: {"type":"model_complete","model_id":"gpt-5","index":0,"status":"error","success":false,"error":"token refresh failed","error_code":"account_credential_error","account_level":true,"latency_ms":15}\n',
        'data: {"type":"model_complete","model_id":"gpt-5.1","index":1,"status":"success","success":true,"latency_ms":50}\n',
        'data: {"type":"batch_complete","total":2,"succeeded":1,"failed":1,"skipped":0,"canceled":0,"duration_ms":60}\n'
      ])
    ) as any

    const wrapper = mountModal({
      id: 203,
      name: 'Account Level Error',
      platform: 'openai',
      type: 'apikey',
      status: 'active',
      credentials: {
        model_mapping: {
          'gpt-5': 'gpt-5',
          'gpt-5.1': 'gpt-5.1'
        }
      }
    })
    await wrapper.setProps({ show: true })
    await flushPromises()
    await wrapper.findAll('button').find((b) => b.text().includes('admin.accounts.batchModelTestTab'))!.trigger('click')
    await wrapper.findAll('button').find((b) => b.text().includes('admin.accounts.batchTest.testAll'))!.trigger('click')
    await flushPromises()
    await flushPromises()

    const removeBtn = wrapper.findAll('button').find((b) => b.text().includes('admin.accounts.batchTest.removeFailedModels'))!
    expect(removeBtn.text()).toContain('count=0')
    expect(removeBtn.attributes('disabled')).toBeDefined()
    // P2-5: missing ttft_ms displays em dash in the TTFT column instead of 0ms
    const tableRows = wrapper.findAll('tbody tr')
    expect(tableRows.length).toBe(2)
    expect(tableRows[0].findAll('td')[2].text().trim()).toBe('—')
    expect(tableRows[1].findAll('td')[2].text().trim()).toBe('—')
    wrapper.unmount()
  })

  it('P1-1: 批量测试停止 A 后立即启动 B，延迟到达的 A AbortError 不会破坏 B 的运行态与可停止性', async () => {
    getAvailableModels.mockResolvedValue([{ id: 'gpt-5', display_name: 'GPT-5' }])

    let rejectRunA!: (err: unknown) => void
    let signalRunB: AbortSignal | undefined
    let callNum = 0
    global.fetch = vi.fn().mockImplementation((_url: string, init: RequestInit) => {
      callNum++
      if (callNum === 1) {
        return new Promise((_resolve, reject) => {
          rejectRunA = reject
        })
      }
      signalRunB = init.signal ?? undefined
      return new Promise((_resolve, reject) => {
        init.signal?.addEventListener('abort', () => {
          reject(new DOMException('Aborted', 'AbortError'))
        })
      })
    }) as any

    const wrapper = mountModal({
      id: 204,
      name: 'Restart Race',
      platform: 'openai',
      type: 'apikey',
      status: 'active'
    })
    await wrapper.setProps({ show: true })
    await flushPromises()
    await wrapper.findAll('button').find((b) => b.text().includes('admin.accounts.batchModelTestTab'))!.trigger('click')
    await flushPromises()

    // Start run A
    await wrapper.findAll('button').find((b) => b.text().includes('admin.accounts.batchTest.testAll'))!.trigger('click')
    await flushPromises()
    // Stop run A (without resolving run A yet)
    await wrapper.findAll('button').find((b) => b.text().includes('admin.accounts.stopTest'))!.trigger('click')
    await flushPromises()
    // Immediately start run B
    await wrapper.findAll('button').find((b) => b.text().includes('admin.accounts.batchTest.testAll'))!.trigger('click')
    await flushPromises()

    // Now run A settles late with AbortError
    rejectRunA(new DOMException('Aborted', 'AbortError'))
    await flushPromises()

    // Run B must STILL be running with an active Stop button
    const stopBtnForB = wrapper.findAll('button').find((b) => b.text().includes('admin.accounts.stopTest'))
    expect(stopBtnForB).toBeTruthy()
    expect(signalRunB?.aborted).toBe(false)

    // Clicking Stop now must abort run B!
    await stopBtnForB!.trigger('click')
    await flushPromises()
    expect(signalRunB?.aborted).toBe(true)
    wrapper.unmount()
  })

  it('P1-2: 跨账号快速切换且 A 的模型晚于 B 返回时，不会覆盖 B 的可选模型列表', async () => {
    let resolveAccountA!: (models: any[]) => void
    getAvailableModels.mockImplementation((id: number) => {
      if (id === 301) {
        return new Promise((resolve) => {
          resolveAccountA = resolve
        })
      }
      return Promise.resolve([{ id: 'account-b-only-model', display_name: 'Account B Model' }])
    })

    const accountA = { id: 301, name: 'Account A', platform: 'openai', type: 'apikey', status: 'active' }
    const accountB = { id: 302, name: 'Account B', platform: 'openai', type: 'apikey', status: 'active' }

    const wrapper = mountModal(accountA)
    await wrapper.setProps({ show: true, account: accountA as any })
    // Switch directly to account B while account A's getAvailableModels is still pending
    await wrapper.setProps({ show: true, account: accountB as any })
    await flushPromises()

    // Switch to batch tab to inspect rendered model list
    await wrapper.findAll('button').find((b) => b.text().includes('admin.accounts.batchModelTestTab'))!.trigger('click')
    await flushPromises()
    expect(wrapper.text()).toContain('account-b-only-model')

    // Now resolve Account A's stale request late
    resolveAccountA([{ id: 'stale-account-a-model', display_name: 'Stale Account A Model' }])
    await flushPromises()

    expect(wrapper.text()).toContain('account-b-only-model')
    expect(wrapper.text()).not.toContain('stale-account-a-model')
    wrapper.unmount()
  })

  it('P1-3: 批量与单模型 SSE 缺失终态事件提前 EOF 时正确收敛状态，且未完成批测行不可移除', async () => {
    getAvailableModels.mockResolvedValue([
      { id: 'gpt-5', display_name: 'GPT-5' },
      { id: 'gpt-5.1', display_name: 'GPT-5.1' }
    ])

    // 1. Batch SSE ends right after batch_start (no batch_complete)
    global.fetch = vi.fn().mockResolvedValueOnce(
      createStreamResponse([
        'data: {"type":"batch_start","total":2,"concurrency":2,"models":["gpt-5","gpt-5.1"]}\n',
        'data: {"type":"model_start","model_id":"gpt-5","index":0}\n'
      ])
    ) as any

    const wrapper = mountModal({
      id: 401,
      name: 'Premature EOF',
      platform: 'openai',
      type: 'apikey',
      status: 'active',
      credentials: {
        model_mapping: { 'gpt-5': 'gpt-5', 'gpt-5.1': 'gpt-5.1' }
      }
    })
    await wrapper.setProps({ show: true })
    await flushPromises()
    await wrapper.findAll('button').find((b) => b.text().includes('admin.accounts.batchModelTestTab'))!.trigger('click')
    await wrapper.findAll('button').find((b) => b.text().includes('admin.accounts.batchTest.testAll'))!.trigger('click')
    await flushPromises()
    await flushPromises()

    expect(wrapper.text()).toContain('admin.accounts.batchTest.streamInterrupted')
    expect(wrapper.text()).toContain('admin.accounts.batchTest.statusUnverified')
    expect(wrapper.text()).not.toContain('admin.accounts.batchTest.statusPending')
    const removeBtn = wrapper.findAll('button').find((b) => b.text().includes('admin.accounts.batchTest.removeFailedModels'))!
    expect(removeBtn.text()).toContain('count=0')
    expect(removeBtn.attributes('disabled')).toBeDefined()

    // 2. Single-model SSE ends right after test_start (no test_complete/error)
    global.fetch = vi.fn().mockResolvedValueOnce(
      createStreamResponse(['data: {"type":"test_start","model":"gpt-5"}\n'])
    ) as any
    await wrapper.findAll('button').find((b) => b.text().includes('admin.accounts.singleModelTestTab'))!.trigger('click')
    await flushPromises()
    await wrapper.findAll('button').find((b) => b.text().includes('admin.accounts.startTest'))!.trigger('click')
    await flushPromises()
    await flushPromises()

    expect(wrapper.text()).toContain('admin.accounts.batchTest.streamInterrupted')
    expect(wrapper.findAll('button').find((b) => b.text().includes('admin.accounts.stopTest'))).toBeUndefined()
    wrapper.unmount()
  })

  it('P2-4: 移除确认框在存在匹配通配符规则时展示提示，且移除成功后清理 customModels', async () => {
    getAvailableModels.mockResolvedValue([
      { id: 'claude-sonnet-4-6', display_name: 'Claude Sonnet 4.6' },
      { id: 'claude-*', display_name: 'claude-*' }
    ])
    global.fetch = vi.fn().mockResolvedValue(
      createStreamResponse([
        'data: {"type":"batch_start","total":1,"concurrency":1,"models":["claude-bad-custom"]}\n',
        'data: {"type":"model_complete","model_id":"claude-bad-custom","index":0,"status":"error","success":false,"error":"404","error_category":"model_error","removable_failure":true,"latency_ms":90}\n',
        'data: {"type":"batch_complete","total":1,"succeeded":0,"failed":1,"skipped":0,"canceled":0,"duration_ms":95}\n'
      ])
    ) as any
    removeAccountModelsMock.mockResolvedValue({
      removed_models: ['claude-bad-custom'],
      remaining_count: 2,
      skipped_models: [],
      explicit_source: 'model_mapping',
      explicit_models: ['claude-sonnet-4-6'],
      explicit_total_count: 2,
      wildcard_models: ['claude-*'],
      available_models: [
        { id: 'claude-sonnet-4-6', display_name: 'Claude Sonnet 4.6' },
        { id: 'claude-*', display_name: 'claude-*' }
      ]
    })

    const wrapper = mountModal({
      id: 402,
      name: 'Wildcard Hint Account',
      platform: 'anthropic',
      type: 'apikey',
      status: 'active',
      credentials: {
        model_mapping: {
          'claude-sonnet-4-6': 'claude-sonnet-4-6',
          'claude-bad-custom': 'claude-bad-custom',
          'claude-*': 'claude-sonnet-4-6'
        }
      }
    })
    await wrapper.setProps({ show: true })
    await flushPromises()
    await wrapper.findAll('button').find((b) => b.text().includes('admin.accounts.batchModelTestTab'))!.trigger('click')
    await flushPromises()

    // Add claude-bad-custom via custom input (which also auto-selects it)
    const inputs = wrapper.findAll('input[type="text"]')
    const customInput = inputs[1]
    await customInput.setValue('claude-bad-custom')
    await wrapper.findAll('button').find((b) => b.text().includes('admin.accounts.batchTest.addCustomModels'))!.trigger('click')
    await flushPromises()

    // Run batch test on selected model
    await wrapper.findAll('button').find((b) => b.text().includes('admin.accounts.batchTest.testSelected'))!.trigger('click')
    await flushPromises()
    await flushPromises()

    // Open confirm remove modal -> must show wildcard match notice for claude-*
    await wrapper.findAll('button').find((b) => b.text().includes('admin.accounts.batchTest.removeFailedModels'))!.trigger('click')
    await flushPromises()
    expect(wrapper.text()).toContain('admin.accounts.batchTest.removeWildcardStillMatchesHint')
    expect(wrapper.text()).toContain('claude-*')

    await wrapper.findAll('button').find((b) => b.text().includes('admin.accounts.batchTest.confirmRemove'))!.trigger('click')
    await flushPromises()

    // claude-bad-custom must be purged from customModels as well
    expect(wrapper.text()).not.toContain('claude-bad-custom')
    wrapper.unmount()
  })

  it('P1-1: 单模型测试停止 A 后立即启动 B，延迟到达的 A AbortError 不会清空 B 的控制器或中断状态', async () => {
    getAvailableModels.mockResolvedValue([{ id: 'claude-sonnet-4-6', display_name: 'Claude Sonnet 4.6' }])

    let rejectRunA!: (err: unknown) => void
    let signalRunB: AbortSignal | undefined
    let callNum = 0
    global.fetch = vi.fn().mockImplementation((_url: string, init: RequestInit) => {
      callNum++
      if (callNum === 1) {
        return new Promise((_resolve, reject) => {
          rejectRunA = reject
        })
      }
      signalRunB = init.signal ?? undefined
      return new Promise((_resolve, reject) => {
        init.signal?.addEventListener('abort', () => {
          reject(new DOMException('Aborted', 'AbortError'))
        })
      })
    }) as any

    const wrapper = mountModal({
      id: 403,
      name: 'Single Restart Race',
      platform: 'anthropic',
      type: 'apikey',
      status: 'active'
    })
    await wrapper.setProps({ show: true })
    await flushPromises()

    await wrapper.findAll('button').find((b) => b.text().includes('admin.accounts.startTest'))!.trigger('click')
    await flushPromises()
    await wrapper.findAll('button').find((b) => b.text().includes('admin.accounts.stopTest'))!.trigger('click')
    await flushPromises()
    // Retry immediately -> starts Run B
    await wrapper.findAll('button').find((b) => b.text().includes('admin.accounts.retry'))!.trigger('click')
    await flushPromises()

    // Now Run A rejects late with AbortError
    rejectRunA(new DOMException('Aborted', 'AbortError'))
    await flushPromises()

    const stopBtnB = wrapper.findAll('button').find((b) => b.text().includes('admin.accounts.stopTest'))
    expect(stopBtnB).toBeTruthy()
    expect(signalRunB?.aborted).toBe(false)

    await stopBtnB!.trigger('click')
    await flushPromises()
    expect(signalRunB?.aborted).toBe(true)
    wrapper.unmount()
  })

  it('P0-B: 401/未授权移除错误与缺字段/冲突 model_complete 事件不能进入可移除集合，仅 removable_failure=true 允许确认删除', async () => {
    getAvailableModels.mockResolvedValue([
      { id: 'model-a', display_name: 'Model A' },
      { id: 'model-b', display_name: 'Model B' },
      { id: 'model-c', display_name: 'Model C' },
      { id: 'model-d', display_name: 'Model D' }
    ])

    // 1) Backend-shaped TypeSafe 401 + bare error without removable_failure + missing-fields + conflicting fields
    global.fetch = vi.fn().mockResolvedValueOnce(
      createStreamResponse([
        'data: {"type":"batch_start","total":4,"concurrency":2,"models":["model-a","model-b","model-c","model-d"]}\n',
        'data: {"type":"model_complete","model_id":"model-a","index":0,"status":"error","success":false,"error":"API returned 401: invalid credential","error_category":"auth_error","account_level":true,"removable_failure":false,"latency_ms":20}\n',
        'data: {"type":"model_complete","model_id":"model-b","index":1,"status":"error","success":false,"error":"upstream 500","latency_ms":30}\n',
        'data: {"type":"model_complete","model_id":"model-c"}\n',
        'data: {"type":"model_complete","model_id":"model-d","index":3,"status":"success","success":false}\n',
        'data: {"type":"batch_complete","total":4,"succeeded":0,"failed":2,"skipped":0,"canceled":0,"duration_ms":40}\n'
      ])
    ) as any

    const wrapper = mountModal({
      id: 501,
      name: 'Strict Whitelist Account',
      platform: 'typesafe',
      type: 'apikey',
      status: 'active',
      credentials: {
        model_mapping: {
          'model-a': 'model-a',
          'model-b': 'model-b',
          'model-c': 'model-c',
          'model-d': 'model-d'
        }
      }
    })
    await wrapper.setProps({ show: true })
    await flushPromises()
    await wrapper.findAll('button').find((b) => b.text().includes('admin.accounts.batchModelTestTab'))!.trigger('click')
    await wrapper.findAll('button').find((b) => b.text().includes('admin.accounts.batchTest.testAll'))!.trigger('click')
    await flushPromises()
    await flushPromises()

    // Missing/conflicting events must converge to unverified (never inferred as error)
    const rows = wrapper.findAll('tbody tr')
    expect(rows[2].text()).toContain('admin.accounts.batchTest.statusUnverified')
    expect(rows[3].text()).toContain('admin.accounts.batchTest.statusUnverified')
    expect(wrapper.text()).toContain('admin.accounts.batchTest.invalidEventWarning')

    // None of the 4 models can be removed
    const removeBtn = wrapper.findAll('button').find((b) => b.text().includes('admin.accounts.batchTest.removeFailedModels'))!
    expect(removeBtn.text()).toContain('count=0')
    expect(removeBtn.attributes('disabled')).toBeDefined()
    expect(removeAccountModelsMock).not.toHaveBeenCalled()

    // 2) Now re-run with a real backend-confirmed 404 model_error (removable_failure: true)
    global.fetch = vi.fn().mockResolvedValueOnce(
      createStreamResponse([
        'data: {"type":"batch_start","total":4,"concurrency":2,"models":["model-a","model-b","model-c","model-d"]}\n',
        'data: {"type":"model_complete","model_id":"model-a","index":0,"status":"error","success":false,"error":"API returned 404: model_not_found","error_category":"model_error","account_level":false,"removable_failure":true,"latency_ms":25}\n',
        'data: {"type":"model_complete","model_id":"model-b","index":1,"status":"success","success":true,"latency_ms":25}\n',
        'data: {"type":"model_complete","model_id":"model-c","index":2,"status":"success","success":true,"latency_ms":25}\n',
        'data: {"type":"model_complete","model_id":"model-d","index":3,"status":"success","success":true,"latency_ms":25}\n',
        'data: {"type":"batch_complete","total":4,"succeeded":3,"failed":1,"skipped":0,"canceled":0,"duration_ms":30}\n'
      ])
    ) as any
    removeAccountModelsMock.mockResolvedValueOnce({
      removed_models: ['model-a'],
      remaining_count: 3,
      skipped_models: [],
      explicit_source: 'model_mapping',
      explicit_models: ['model-b', 'model-c', 'model-d'],
      explicit_total_count: 3,
      available_models: [
        { id: 'model-b', display_name: 'Model B' },
        { id: 'model-c', display_name: 'Model C' },
        { id: 'model-d', display_name: 'Model D' }
      ]
    })

    await wrapper.findAll('button').find((b) => b.text().includes('admin.accounts.batchTest.testAll'))!.trigger('click')
    await flushPromises()
    await flushPromises()

    const enabledRemoveBtn = wrapper.findAll('button').find((b) => b.text().includes('admin.accounts.batchTest.removeFailedModels'))!
    expect(enabledRemoveBtn.text()).toContain('count=1')
    expect(enabledRemoveBtn.attributes('disabled')).toBeUndefined()
    await enabledRemoveBtn.trigger('click')
    await flushPromises()
    await wrapper.findAll('button').find((b) => b.text().includes('admin.accounts.batchTest.confirmRemove'))!.trigger('click')
    await flushPromises()

    expect(removeAccountModelsMock).toHaveBeenCalledTimes(1)
    expect(removeAccountModelsMock).toHaveBeenCalledWith(501, ['model-a'])
    wrapper.unmount()
  })

  it('P1-D: 确认移除模型后在请求返回前关闭弹窗（卸载子面板），仍向父组件发出 models-updated 通知', async () => {
    getAvailableModels.mockResolvedValue([
      { id: 'keep-m', display_name: 'Keep' },
      { id: 'bad-m', display_name: 'Bad' }
    ])
    global.fetch = vi.fn().mockResolvedValueOnce(
      createStreamResponse([
        'data: {"type":"batch_start","total":2,"concurrency":2,"models":["keep-m","bad-m"]}\n',
        'data: {"type":"model_complete","model_id":"keep-m","index":0,"status":"success","success":true,"latency_ms":20}\n',
        'data: {"type":"model_complete","model_id":"bad-m","index":1,"status":"error","success":false,"error":"API returned 404: model_not_found","error_category":"model_error","removable_failure":true,"latency_ms":20}\n',
        'data: {"type":"batch_complete","total":2,"succeeded":1,"failed":1,"skipped":0,"canceled":0,"duration_ms":25}\n'
      ])
    ) as any

    let resolveRemove!: (val: any) => void
    removeAccountModelsMock.mockImplementationOnce(
      () =>
        new Promise((resolve) => {
          resolveRemove = resolve
        })
    )

    const account = {
      id: 502,
      name: 'Close During Remove',
      platform: 'openai',
      type: 'apikey',
      status: 'active',
      credentials: {
        model_mapping: { 'keep-m': 'keep-m', 'bad-m': 'bad-m' }
      }
    }
    const wrapper = mountModal(account)
    await wrapper.setProps({ show: true, account: account as any })
    await flushPromises()
    await wrapper.findAll('button').find((b) => b.text().includes('admin.accounts.batchModelTestTab'))!.trigger('click')
    await wrapper.findAll('button').find((b) => b.text().includes('admin.accounts.batchTest.testAll'))!.trigger('click')
    await flushPromises()
    await flushPromises()

    // Trigger removal confirmation -> starts in-flight removeAccountModels
    await wrapper.findAll('button').find((b) => b.text().includes('admin.accounts.batchTest.removeFailedModels'))!.trigger('click')
    await flushPromises()
    await wrapper.findAll('button').find((b) => b.text().includes('admin.accounts.batchTest.confirmRemove'))!.trigger('click')
    await flushPromises()
    expect(removeAccountModelsMock).toHaveBeenCalledWith(502, ['bad-m'])

    // Immediately close modal before removal response arrives (BaseDialog unmounts AccountBatchTestPanel)
    await wrapper.setProps({ show: false, account: null as any })
    await flushPromises()
    expect(wrapper.find('.base-dialog-stub').exists()).toBe(false)

    // Now resolve the removal API call
    resolveRemove({
      removed_models: ['bad-m'],
      remaining_count: 1,
      skipped_models: [],
      explicit_source: 'model_mapping',
      explicit_models: ['keep-m'],
      explicit_total_count: 1,
      available_models: [{ id: 'keep-m', display_name: 'Keep' }]
    })
    await flushPromises()

    // Parent must STILL receive models-updated for account 502!
    expect(wrapper.emitted('models-updated')).toEqual([[502]])
    wrapper.unmount()
  })

  it('P2-H: 收到 batch_complete 后仍有未完成行时，将遗留 running/pending 行收敛为 unverified', async () => {
    getAvailableModels.mockResolvedValue([
      { id: 'done-m', display_name: 'Done' },
      { id: 'stuck-m', display_name: 'Stuck' }
    ])
    global.fetch = vi.fn().mockResolvedValueOnce(
      createStreamResponse([
        'data: {"type":"batch_start","total":2,"concurrency":2,"models":["done-m","stuck-m"]}\n',
        'data: {"type":"model_start","model_id":"done-m","index":0}\n',
        'data: {"type":"model_start","model_id":"stuck-m","index":1}\n',
        'data: {"type":"model_complete","model_id":"done-m","index":0,"status":"success","success":true,"latency_ms":20}\n',
        'data: {"type":"batch_complete","total":2,"succeeded":1,"failed":0,"skipped":0,"canceled":0,"duration_ms":30}\n'
      ])
    ) as any

    const wrapper = mountModal({
      id: 503,
      name: 'Incomplete Batch Complete',
      platform: 'openai',
      type: 'apikey',
      status: 'active'
    })
    await wrapper.setProps({ show: true })
    await flushPromises()
    await wrapper.findAll('button').find((b) => b.text().includes('admin.accounts.batchModelTestTab'))!.trigger('click')
    await wrapper.findAll('button').find((b) => b.text().includes('admin.accounts.batchTest.testAll'))!.trigger('click')
    await flushPromises()
    await flushPromises()

    const rows = wrapper.findAll('tbody tr')
    expect(rows[0].text()).toContain('admin.accounts.batchTest.statusSuccess')
    expect(rows[1].text()).toContain('admin.accounts.batchTest.statusUnverified')
    expect(rows[1].text()).not.toContain('admin.accounts.batchTest.statusRunning')
    expect(wrapper.text()).toContain('admin.accounts.batchTest.incompleteBatchResults')
    wrapper.unmount()
  })

  it('P2-J: 账号存在空白映射目标值时，前端禁用移除失败模型操作', async () => {
    getAvailableModels.mockResolvedValue([
      { id: 'a', display_name: 'A' },
      { id: 'b', display_name: 'B' }
    ])
    global.fetch = vi.fn().mockResolvedValueOnce(
      createStreamResponse([
        'data: {"type":"batch_start","total":1,"concurrency":1,"models":["a"]}\n',
        'data: {"type":"model_complete","model_id":"a","index":0,"status":"error","success":false,"error":"API returned 404: model_not_found","error_category":"model_error","removable_failure":true,"latency_ms":20}\n',
        'data: {"type":"batch_complete","total":1,"succeeded":0,"failed":1,"skipped":0,"canceled":0,"duration_ms":25}\n'
      ])
    ) as any

    const wrapper = mountModal({
      id: 504,
      name: 'Blank Target Mapping',
      platform: 'openai',
      type: 'apikey',
      status: 'active',
      credentials: {
        model_mapping: {
          a: 'a',
          b: '   '
        }
      }
    })
    await wrapper.setProps({ show: true })
    await flushPromises()
    await wrapper.findAll('button').find((b) => b.text().includes('admin.accounts.batchModelTestTab'))!.trigger('click')
    await flushPromises()
    const checkboxes = wrapper.findAll('input[type="checkbox"]')
    await checkboxes[0].setValue(true)
    await wrapper.findAll('button').find((b) => b.text().includes('admin.accounts.batchTest.testSelected'))!.trigger('click')
    await flushPromises()
    await flushPromises()

    const removeBtn = wrapper.findAll('button').find((b) => b.text().includes('admin.accounts.batchTest.removeFailedModels'))!
    expect(removeBtn.text()).toContain('count=0')
    expect(removeBtn.attributes('disabled')).toBeDefined()
    expect(removeBtn.attributes('title')).toContain('admin.accounts.batchTest.malformedMappingRemoveDisabledHint')
    expect(removeAccountModelsMock).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it('P2-K: 通配提示严格对齐后端末尾星号前缀匹配，中间星号 foo*bar 不误报，foo-* 与 * 准确提示', async () => {
    // 1) Mid-star foo*bar must NOT match foo-v2-bar
    getAvailableModels.mockResolvedValue([
      { id: 'foo-v2-bar', display_name: 'foo-v2-bar' },
      { id: 'keep', display_name: 'keep' }
    ])
    global.fetch = vi.fn().mockResolvedValueOnce(
      createStreamResponse([
        'data: {"type":"batch_start","total":1,"concurrency":1,"models":["foo-v2-bar"]}\n',
        'data: {"type":"model_complete","model_id":"foo-v2-bar","index":0,"status":"error","success":false,"error":"404","error_category":"model_error","removable_failure":true,"latency_ms":20}\n',
        'data: {"type":"batch_complete","total":1,"succeeded":0,"failed":1,"skipped":0,"canceled":0,"duration_ms":25}\n'
      ])
    ) as any

    const wrapperMidStar = mountModal({
      id: 505,
      name: 'Mid Star Account',
      platform: 'openai',
      type: 'apikey',
      status: 'active',
      credentials: {
        model_mapping: {
          'foo-v2-bar': 'foo-v2-bar',
          'foo*bar': 'target',
          keep: 'keep'
        }
      }
    })
    await wrapperMidStar.setProps({ show: true })
    await flushPromises()
    await wrapperMidStar.findAll('button').find((b) => b.text().includes('admin.accounts.batchModelTestTab'))!.trigger('click')
    await flushPromises()
    const checkboxes1 = wrapperMidStar.findAll('input[type="checkbox"]')
    await checkboxes1[0].setValue(true)
    await wrapperMidStar.findAll('button').find((b) => b.text().includes('admin.accounts.batchTest.testSelected'))!.trigger('click')
    await flushPromises()
    await flushPromises()
    await wrapperMidStar.findAll('button').find((b) => b.text().includes('admin.accounts.batchTest.removeFailedModels'))!.trigger('click')
    await flushPromises()

    expect(wrapperMidStar.text()).not.toContain('admin.accounts.batchTest.removeWildcardStillMatchesHint')
    wrapperMidStar.unmount()

    // 2) Trailing-star foo-* and catch-all * DO match foo-v2-bar
    global.fetch = vi.fn().mockResolvedValueOnce(
      createStreamResponse([
        'data: {"type":"batch_start","total":1,"concurrency":1,"models":["foo-v2-bar"]}\n',
        'data: {"type":"model_complete","model_id":"foo-v2-bar","index":0,"status":"error","success":false,"error":"404","error_category":"model_error","removable_failure":true,"latency_ms":20}\n',
        'data: {"type":"batch_complete","total":1,"succeeded":0,"failed":1,"skipped":0,"canceled":0,"duration_ms":25}\n'
      ])
    ) as any

    const wrapperPrefixStar = mountModal({
      id: 506,
      name: 'Prefix Star Account',
      platform: 'openai',
      type: 'apikey',
      status: 'active',
      credentials: {
        model_mapping: {
          'foo-v2-bar': 'foo-v2-bar',
          'foo-*': 'target',
          '*': 'fallback',
          keep: 'keep'
        }
      }
    })
    await wrapperPrefixStar.setProps({ show: true })
    await flushPromises()
    await wrapperPrefixStar.findAll('button').find((b) => b.text().includes('admin.accounts.batchModelTestTab'))!.trigger('click')
    await flushPromises()
    const checkboxes2 = wrapperPrefixStar.findAll('input[type="checkbox"]')
    await checkboxes2[0].setValue(true)
    await wrapperPrefixStar.findAll('button').find((b) => b.text().includes('admin.accounts.batchTest.testSelected'))!.trigger('click')
    await flushPromises()
    await flushPromises()
    await wrapperPrefixStar.findAll('button').find((b) => b.text().includes('admin.accounts.batchTest.removeFailedModels'))!.trigger('click')
    await flushPromises()

    expect(wrapperPrefixStar.text()).toContain('admin.accounts.batchTest.removeWildcardStillMatchesHint')
    expect(wrapperPrefixStar.text()).toContain('foo-*')
    wrapperPrefixStar.unmount()
  })

  it('P1-2: 缺失 error_category、矛盾错误码/分类及同轮冲突重复终态均不可移除且冲突行降级为 unverified', async () => {
    getAvailableModels.mockResolvedValue([
      { id: 'model-a', display_name: 'Model A' },
      { id: 'model-b', display_name: 'Model B' },
      { id: 'model-c', display_name: 'Model C' },
      { id: 'model-d', display_name: 'Model D' },
      { id: 'model-keep', display_name: 'Keep' }
    ])

    global.fetch = vi.fn().mockResolvedValueOnce(
      createStreamResponse([
        'data: {"type":"batch_start","total":4,"concurrency":2,"models":["model-a","model-b","model-c","model-d"]}\n',
        // 1. Missing error_category despite removable_failure: true
        'data: {"type":"model_complete","model_id":"model-a","index":0,"status":"error","success":false,"error":"failed","removable_failure":true,"latency_ms":10}\n',
        // 2. Contradictory timeout category + error_code=timeout despite removable_failure: true
        'data: {"type":"model_complete","model_id":"model-b","index":1,"status":"error","success":false,"error":"timed out","error_code":"timeout","error_category":"timeout","removable_failure":true,"latency_ms":10}\n',
        // 3. Contradictory upstream_server_error despite removable_failure: true
        'data: {"type":"model_complete","model_id":"model-c","index":2,"status":"error","success":false,"error":"503","error_category":"upstream_server_error","removable_failure":true,"latency_ms":10}\n',
        // 4. Duplicate conflicting terminal events: first success, then removable_failure=true model_error
        'data: {"type":"model_complete","model_id":"model-d","index":3,"status":"success","success":true,"text_preview":"ok","latency_ms":10}\n',
        'data: {"type":"model_complete","model_id":"model-d","index":3,"status":"error","success":false,"error":"404","error_category":"model_error","account_level":false,"removable_failure":true,"latency_ms":15}\n',
        'data: {"type":"batch_complete","total":4,"succeeded":1,"failed":3,"skipped":0,"canceled":0,"duration_ms":20}\n'
      ])
    ) as any

    const wrapper = mountModal({
      id: 601,
      name: 'Strict P1-2 Account',
      platform: 'openai',
      type: 'apikey',
      status: 'active',
      credentials: {
        model_mapping: {
          'model-a': 'model-a',
          'model-b': 'model-b',
          'model-c': 'model-c',
          'model-d': 'model-d',
          'model-keep': 'model-keep'
        }
      }
    })
    await wrapper.setProps({ show: true })
    await flushPromises()
    await wrapper.findAll('button').find((b) => b.text().includes('admin.accounts.batchModelTestTab'))!.trigger('click')
    await flushPromises()

    // Select model-a..model-d
    const checkboxes = wrapper.findAll('input[type="checkbox"]')
    for (let i = 0; i < 4; i++) {
      await checkboxes[i].setValue(true)
    }
    await wrapper.findAll('button').find((b) => b.text().includes('admin.accounts.batchTest.testSelected'))!.trigger('click')
    await flushPromises()
    await flushPromises()

    // Conflicting duplicate terminal row (model-d) must downgrade to unverified
    const rows = wrapper.findAll('tbody tr')
    expect(rows[3].text()).toContain('admin.accounts.batchTest.statusUnverified')

    // None of the 4 rows may enter removableFailedModelIds
    const removeBtn = wrapper.findAll('button').find((b) => b.text().includes('admin.accounts.batchTest.removeFailedModels'))!
    expect(removeBtn.text()).toContain('count=0')
    expect(removeBtn.attributes('disabled')).toBeDefined()
    expect(removeAccountModelsMock).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it('P2-1: 删除中关闭并立即重开同一账号时，晚到的旧目录响应不会覆盖删除后的模型目录', async () => {
    let resolveReopenModels!: (models: any[]) => void
    let loadCall = 0
    getAvailableModels.mockImplementation(() => {
      loadCall++
      if (loadCall === 1) {
        return Promise.resolve([
          { id: 'keep-m', display_name: 'Keep' },
          { id: 'bad-m', display_name: 'Bad' }
        ])
      }
      // Second open returns a slow stale pre-removal catalog response
      return new Promise((resolve) => {
        resolveReopenModels = resolve
      })
    })

    global.fetch = vi.fn().mockResolvedValueOnce(
      createStreamResponse([
        'data: {"type":"batch_start","total":2,"concurrency":2,"models":["keep-m","bad-m"]}\n',
        'data: {"type":"model_complete","model_id":"keep-m","index":0,"status":"success","success":true,"latency_ms":20}\n',
        'data: {"type":"model_complete","model_id":"bad-m","index":1,"status":"error","success":false,"error":"API returned 404: model_not_found","error_category":"model_error","account_level":false,"removable_failure":true,"latency_ms":20}\n',
        'data: {"type":"batch_complete","total":2,"succeeded":1,"failed":1,"skipped":0,"canceled":0,"duration_ms":25}\n'
      ])
    ) as any

    let resolveRemove!: (val: any) => void
    removeAccountModelsMock.mockImplementationOnce(
      () =>
        new Promise((resolve) => {
          resolveRemove = resolve
        })
    )

    const account = {
      id: 602,
      name: 'Reopen During Remove',
      platform: 'openai',
      type: 'apikey',
      status: 'active',
      credentials: {
        model_mapping: { 'keep-m': 'keep-m', 'bad-m': 'bad-m' }
      }
    }
    const wrapper = mountModal(account)
    await wrapper.setProps({ show: true, account: account as any })
    await flushPromises()
    await wrapper.findAll('button').find((b) => b.text().includes('admin.accounts.batchModelTestTab'))!.trigger('click')
    await wrapper.findAll('button').find((b) => b.text().includes('admin.accounts.batchTest.testAll'))!.trigger('click')
    await flushPromises()
    await flushPromises()

    // Confirm remove bad-m -> request stays in flight
    await wrapper.findAll('button').find((b) => b.text().includes('admin.accounts.batchTest.removeFailedModels'))!.trigger('click')
    await flushPromises()
    await wrapper.findAll('button').find((b) => b.text().includes('admin.accounts.batchTest.confirmRemove'))!.trigger('click')
    await flushPromises()

    // Close modal and immediately reopen the SAME account (triggers slow getAvailableModels call #2)
    await wrapper.setProps({ show: false })
    await flushPromises()
    await wrapper.setProps({ show: true, account: account as any })
    await flushPromises()
    expect(loadCall).toBe(2)

    // Removal completes first with updated catalog [keep-m]
    resolveRemove({
      removed_models: ['bad-m'],
      remaining_count: 1,
      skipped_models: [],
      explicit_source: 'model_mapping',
      explicit_models: ['keep-m'],
      explicit_total_count: 1,
      available_models: [{ id: 'keep-m', display_name: 'Keep' }]
    })
    await flushPromises()
    expect(wrapper.emitted('models-updated')).toEqual([[602]])

    // Now the stale pre-removal getAvailableModels call #2 resolves late with [keep-m, bad-m]
    resolveReopenModels([
      { id: 'keep-m', display_name: 'Keep' },
      { id: 'bad-m', display_name: 'Bad' }
    ])
    await flushPromises()

    // R4-5: before switching to batch tab, single-model mode must automatically
    // select a valid default model (keep-m) and enable the Start Test button!
    expect((wrapper.vm as any).selectedModelId).toBe('keep-m')
    const singleStartBtn = wrapper.findAll('button').find((b) => b.text().includes('admin.accounts.startTest'))!
    expect(singleStartBtn.attributes('disabled')).toBeUndefined()

    // Switch to batch tab and verify stale catalog did NOT overwrite [keep-m]
    await wrapper.findAll('button').find((b) => b.text().includes('admin.accounts.batchModelTestTab'))!.trigger('click')
    await flushPromises()
    expect(wrapper.text()).toContain('keep-m')
    expect(wrapper.text()).not.toContain('bad-m')
    wrapper.unmount()
  })

  it('R4-3: 同为 error 的冲突重复终态锁定 unverified 且非白名单 error_code（如 invalid_api_key）不可移除', async () => {
    getAvailableModels.mockResolvedValue([
      { id: 'model-a', display_name: 'Model A' },
      { id: 'model-b', display_name: 'Model B' },
      { id: 'model-c', display_name: 'Model C' },
      { id: 'model-keep', display_name: 'Keep' }
    ])

    global.fetch = vi.fn().mockResolvedValueOnce(
      createStreamResponse([
        'data: {"type":"batch_start","total":3,"concurrency":2,"models":["model-a","model-b","model-c"]}\n',
        // 1) Same-status conflicting errors: auth_error/removable=false followed by model_error/removable=true
        'data: {"type":"model_complete","model_id":"model-a","index":0,"status":"error","success":false,"error":"unauthorized","error_category":"auth_error","account_level":true,"removable_failure":false,"latency_ms":10}\n',
        'data: {"type":"model_complete","model_id":"model-a","index":0,"status":"error","success":false,"error":"model not found","error_category":"model_error","account_level":false,"removable_failure":true,"latency_ms":15}\n',
        // 2) model_error + removable_failure=true but with non-whitelisted error_code=invalid_api_key
        'data: {"type":"model_complete","model_id":"model-b","index":1,"status":"error","success":false,"error":"invalid key","error_code":"invalid_api_key","error_category":"model_error","account_level":false,"removable_failure":true,"latency_ms":10}\n',
        // 3) Duplicate identical valid removable model_error (model_not_found) stays idempotent
        'data: {"type":"model_complete","model_id":"model-c","index":2,"status":"error","success":false,"error":"404 model_not_found","error_code":"model_not_found","error_category":"model_error","account_level":false,"removable_failure":true,"latency_ms":12}\n',
        'data: {"type":"model_complete","model_id":"model-c","index":2,"status":"error","success":false,"error":"404 model_not_found","error_code":"model_not_found","error_category":"model_error","account_level":false,"removable_failure":true,"latency_ms":12}\n',
        'data: {"type":"batch_complete","total":3,"succeeded":0,"failed":3,"skipped":0,"canceled":0,"duration_ms":25}\n'
      ])
    ) as any

    removeAccountModelsMock.mockResolvedValueOnce({
      removed_models: ['model-c'],
      remaining_count: 3,
      skipped_models: [],
      explicit_source: 'model_mapping',
      explicit_models: ['model-a', 'model-b', 'model-keep'],
      explicit_total_count: 3,
      available_models: [
        { id: 'model-a', display_name: 'Model A' },
        { id: 'model-b', display_name: 'Model B' },
        { id: 'model-keep', display_name: 'Keep' }
      ]
    })

    const wrapper = mountModal({
      id: 603,
      name: 'R4-3 Strict Fingerprint Account',
      platform: 'openai',
      type: 'apikey',
      status: 'active',
      credentials: {
        model_mapping: {
          'model-a': 'model-a',
          'model-b': 'model-b',
          'model-c': 'model-c',
          'model-keep': 'model-keep'
        }
      }
    })
    await wrapper.setProps({ show: true })
    await flushPromises()
    await wrapper.findAll('button').find((b) => b.text().includes('admin.accounts.batchModelTestTab'))!.trigger('click')
    await flushPromises()

    const checkboxes = wrapper.findAll('input[type="checkbox"]')
    for (let i = 0; i < 3; i++) {
      await checkboxes[i].setValue(true)
    }
    await wrapper.findAll('button').find((b) => b.text().includes('admin.accounts.batchTest.testSelected'))!.trigger('click')
    await flushPromises()
    await flushPromises()

    const rows = wrapper.findAll('tbody tr')
    // model-a had conflicting same-status error events -> downgraded & locked unverified
    expect(rows[0].text()).toContain('admin.accounts.batchTest.statusUnverified')

    // Only model-c (whitelisted model_not_found + idempotent duplicate) may be removed;
    // model-a (conflict) and model-b (invalid_api_key) are strictly excluded!
    const removeBtn = wrapper.findAll('button').find((b) => b.text().includes('admin.accounts.batchTest.removeFailedModels'))!
    expect(removeBtn.text()).toContain('count=1')
    expect(removeBtn.attributes('disabled')).toBeUndefined()

    await removeBtn.trigger('click')
    await flushPromises()
    await wrapper.findAll('button').find((b) => b.text().includes('admin.accounts.batchTest.confirmRemove'))!.trigger('click')
    await flushPromises()

    expect(removeAccountModelsMock).toHaveBeenCalledTimes(1)
    expect(removeAccountModelsMock).toHaveBeenCalledWith(603, ['model-c'])
    wrapper.unmount()
  })

  it('R5-1: 回放后端 param=messages 的 Model input is invalid 真实事件不能触发移除', async () => {
    getAvailableModels.mockResolvedValue([
      { id: 'jev-a', display_name: 'jev-a' },
      { id: 'jev-b', display_name: 'jev-b' }
    ])

    global.fetch = vi.fn().mockResolvedValueOnce(
      createStreamResponse([
        'data: {"type":"batch_start","total":1,"concurrency":1,"models":["jev-a"]}\n',
        'data: {"error":"API returned 400: {\\"error\\":{\\"code\\":\\"invalid_request_error\\",\\"param\\":\\"messages\\",\\"message\\":\\"Model input is invalid\\"}}","error_category":"unknown_error","index":0,"latency_ms":12,"model_id":"jev-a","removable_failure":false,"status":"error","success":false,"type":"model_complete"}\n',
        'data: {"type":"batch_complete","total":1,"succeeded":0,"failed":1,"skipped":0,"canceled":0,"duration_ms":15}\n'
      ])
    ) as any

    const wrapper = mountModal({
      id: 650,
      name: 'TypeSafe Dual Mapping',
      platform: 'typesafe',
      type: 'apikey',
      status: 'active',
      credentials: {
        model_mapping: { 'jev-a': 'jev-a', 'jev-b': 'jev-b' }
      }
    })
    await wrapper.setProps({ show: true })
    await flushPromises()
    await wrapper.findAll('button').find((b) => b.text().includes('admin.accounts.batchModelTestTab'))!.trigger('click')
    await flushPromises()
    const checkboxes = wrapper.findAll('input[type="checkbox"]')
    await checkboxes[0].setValue(true)
    await wrapper.findAll('button').find((b) => b.text().includes('admin.accounts.batchTest.testSelected'))!.trigger('click')
    await flushPromises()
    await flushPromises()

    const removeBtn = wrapper.findAll('button').find((b) => b.text().includes('admin.accounts.batchTest.removeFailedModels'))!
    expect(removeBtn.text()).toContain('count=0')
    expect(removeBtn.attributes('disabled')).toBeDefined()
    expect(removeAccountModelsMock).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it('R5-2 & R5-4: 非字符串 error_code（数字/null/对象）与原始 account_level 翻转均锁定 unverified 且不可移除', async () => {
    getAvailableModels.mockResolvedValue([
      { id: 'model-num', display_name: 'Num Code' },
      { id: 'model-null', display_name: 'Null Code' },
      { id: 'model-obj', display_name: 'Obj Code' },
      { id: 'model-flip', display_name: 'Account Level Flip' },
      { id: 'model-valid', display_name: 'Valid Removable' },
      { id: 'model-keep', display_name: 'Keep' }
    ])

    global.fetch = vi.fn().mockResolvedValueOnce(
      createStreamResponse([
        'data: {"type":"batch_start","total":5,"concurrency":2,"models":["model-num","model-null","model-obj","model-flip","model-valid"]}\n',
        // R5-2: non-string error_code (number 401, null, object) must lock unverified and never bypass whitelist
        'data: {"type":"model_complete","model_id":"model-num","index":0,"status":"error","success":false,"error":"unauthorized","error_code":401,"error_category":"model_error","account_level":false,"removable_failure":true,"latency_ms":10}\n',
        'data: {"type":"model_complete","model_id":"model-null","index":1,"status":"error","success":false,"error":"null code","error_code":null,"error_category":"model_error","account_level":false,"removable_failure":true,"latency_ms":10}\n',
        'data: {"type":"model_complete","model_id":"model-obj","index":2,"status":"error","success":false,"error":"obj code","error_code":{"code":"x"},"error_category":"model_error","account_level":false,"removable_failure":true,"latency_ms":10}\n',
        // R5-4: two auth_error events identical except raw account_level flips true -> false
        'data: {"type":"model_complete","model_id":"model-flip","index":3,"status":"error","success":false,"error":"cred err","error_code":"account_credential_error","error_category":"auth_error","account_level":true,"removable_failure":false,"latency_ms":10}\n',
        'data: {"type":"model_complete","model_id":"model-flip","index":3,"status":"error","success":false,"error":"cred err","error_code":"account_credential_error","error_category":"auth_error","account_level":false,"removable_failure":false,"latency_ms":12}\n',
        // Valid removable model_error with omitted error_code (undefined) still works
        'data: {"type":"model_complete","model_id":"model-valid","index":4,"status":"error","success":false,"error":"404 model not found","error_category":"model_error","account_level":false,"removable_failure":true,"latency_ms":15}\n',
        'data: {"type":"batch_complete","total":5,"succeeded":0,"failed":5,"skipped":0,"canceled":0,"duration_ms":20}\n'
      ])
    ) as any

    removeAccountModelsMock.mockResolvedValueOnce({
      removed_models: ['model-valid'],
      remaining_count: 5,
      skipped_models: [],
      explicit_source: 'model_mapping',
      explicit_models: ['model-num', 'model-null', 'model-obj', 'model-flip', 'model-keep'],
      explicit_total_count: 5,
      available_models: [
        { id: 'model-num', display_name: 'Num Code' },
        { id: 'model-null', display_name: 'Null Code' },
        { id: 'model-obj', display_name: 'Obj Code' },
        { id: 'model-flip', display_name: 'Account Level Flip' },
        { id: 'model-keep', display_name: 'Keep' }
      ]
    })

    const wrapper = mountModal({
      id: 651,
      name: 'R5-2 and R5-4 Account',
      platform: 'openai',
      type: 'apikey',
      status: 'active',
      credentials: {
        model_mapping: {
          'model-num': 'model-num',
          'model-null': 'model-null',
          'model-obj': 'model-obj',
          'model-flip': 'model-flip',
          'model-valid': 'model-valid',
          'model-keep': 'model-keep'
        }
      }
    })
    await wrapper.setProps({ show: true })
    await flushPromises()
    await wrapper.findAll('button').find((b) => b.text().includes('admin.accounts.batchModelTestTab'))!.trigger('click')
    await flushPromises()

    const checkboxes = wrapper.findAll('input[type="checkbox"]')
    for (let i = 0; i < 5; i++) {
      await checkboxes[i].setValue(true)
    }
    await wrapper.findAll('button').find((b) => b.text().includes('admin.accounts.batchTest.testSelected'))!.trigger('click')
    await flushPromises()
    await flushPromises()

    const rows = wrapper.findAll('tbody tr')
    // R5-2: all 3 malformed error_code rows locked unverified
    expect(rows[0].text()).toContain('admin.accounts.batchTest.statusUnverified')
    expect(rows[1].text()).toContain('admin.accounts.batchTest.statusUnverified')
    expect(rows[2].text()).toContain('admin.accounts.batchTest.statusUnverified')
    // R5-4: raw account_level flip true -> false locked unverified (NOT statusFailed)
    expect(rows[3].text()).toContain('admin.accounts.batchTest.statusUnverified')
    expect(rows[3].text()).not.toContain('admin.accounts.batchTest.statusFailed')

    // Only model-valid (omitted error_code + model_error + removable_failure=true) is removable
    const removeBtn = wrapper.findAll('button').find((b) => b.text().includes('admin.accounts.batchTest.removeFailedModels'))!
    expect(removeBtn.text()).toContain('count=1')
    await removeBtn.trigger('click')
    await flushPromises()
    await wrapper.findAll('button').find((b) => b.text().includes('admin.accounts.batchTest.confirmRemove'))!.trigger('click')
    await flushPromises()

    expect(removeAccountModelsMock).toHaveBeenCalledTimes(1)
    expect(removeAccountModelsMock).toHaveBeenCalledWith(651, ['model-valid'])
    wrapper.unmount()
  })
})
