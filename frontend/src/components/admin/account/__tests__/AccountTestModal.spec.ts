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
          'data: {"type":"model_complete","model_id":"claude-opus-4-6","index":1,"status":"error","success":false,"error":"model not permitted","ttft_ms":0,"latency_ms":150}\n',
          'data: {"type":"batch_complete","total":2,"succeeded":1,"failed":1,"skipped":0,"canceled":0,"duration_ms":230}\n'
        ])
      )
      .mockResolvedValueOnce(
        createStreamResponse([
          'data: {"type":"batch_start","total":1,"concurrency":1,"models":["claude-opus-4-6"]}\n',
          'data: {"type":"model_start","model_id":"claude-opus-4-6","index":0}\n',
          'data: {"type":"model_complete","model_id":"claude-opus-4-6","index":0,"status":"error","success":false,"error":"still forbidden","ttft_ms":0,"latency_ms":110}\n',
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
        'data: {"type":"model_complete","model_id":"only-model-1","index":0,"status":"error","success":false,"error":"404","ttft_ms":0,"latency_ms":50}\n',
        'data: {"type":"model_complete","model_id":"only-model-2","index":1,"status":"error","success":false,"error":"404","ttft_ms":0,"latency_ms":60}\n',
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
})
