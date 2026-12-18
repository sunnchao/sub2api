import { describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import PlazaModelPricingTable from '../PlazaModelPricingTable.vue'
import type { PlazaModel } from '@/api/modelPlaza'
import zhDashboard from '@/i18n/locales/zh/dashboard'

const { copyToClipboard } = vi.hoisted(() => ({
  copyToClipboard: vi.fn().mockResolvedValue(true)
}))

vi.mock('@/composables/useClipboard', () => ({
  useClipboard: () => ({ copyToClipboard })
}))

vi.mock('vue-i18n', async () => {
  const actual = await vi.importActual<typeof import('vue-i18n')>('vue-i18n')
  return {
    ...actual,
    useI18n: () => ({
      t: (key: string, params: Record<string, unknown> = {}) =>
        (key.startsWith('modelPlaza.table.datePricing') ||
          key.startsWith('modelPlaza.table.groupSelling') ||
          key === 'modelPlaza.table.paidPrice' ||
          key === 'modelPlaza.table.basePriceHint')
          ? datePricingI18n.global.t(key, params)
          : key
    })
  }
})

const datePricingI18n = createI18n({ legacy: false, locale: 'zh', messages: { zh: zhDashboard } })

function tokenModel(overrides: Partial<PlazaModel> = {}): PlazaModel {
  return {
    name: 'claude-sonnet',
    platform: 'anthropic',
    pricing: {
      billing_mode: 'token',
      input_price: 3e-6,
      output_price: 1.5e-5,
      cache_write_price: 3.75e-6,
      cache_read_price: 3e-7,
      image_input_price: null,
      image_output_price: null,
      per_request_price: null,
      intervals: []
    },
    official_pricing: {
      input_price: 3e-6,
      output_price: 1.5e-5,
      cache_write_price: 3.75e-6,
      cache_write_1h_price: 6e-6,
      cache_read_price: 3e-7
    },
    ...overrides
  }
}

function mountTable(
  models: PlazaModel[],
  rateMultiplier: number,
  userRateMultiplier?: number | null,
  extraProps?: {
    imageRateIndependent?: boolean
    imageRateMultiplier?: number | null
    videoRateIndependent?: boolean
    videoRateMultiplier?: number | null
    peakWindow?: string
    peakRateMultiplier?: number | null
  }
) {
  return mount(PlazaModelPricingTable, {
    props: { models, rateMultiplier, userRateMultiplier: userRateMultiplier ?? null, ...extraProps }
  })
}

describe('PlazaModelPricingTable', () => {
  it('shows models with missing prices and distinguishes an explicit zero', () => {
    const missing = tokenModel({ name: 'hunyuan-custom', pricing: null, official_pricing: null })
    const blank = tokenModel({ name: 'qwen-custom', official_pricing: null })
    blank.pricing = {
      ...blank.pricing!,
      input_price: null,
      output_price: null,
      cache_write_price: null,
      cache_read_price: null
    }
    const free = tokenModel({ name: 'explicit-zero', official_pricing: null })
    free.pricing = { ...blank.pricing, input_price: 0, output_price: 0 }
    const wrapper = mountTable([missing, blank, free], 1)
    const rows = wrapper.findAll('tbody tr')
    expect(rows).toHaveLength(3)
    for (const model of [missing, blank]) {
      const row = rows.find(candidate => candidate.text().includes(model.name))!
      expect(row.findAll('td')).toHaveLength(2)
      expect(row.get('td[colspan="3"]').text()).toBe('modelPlaza.detail.noPricing')
    }
    const freeRow = rows.find(row => row.text().includes(free.name))
    expect(freeRow?.text()).toContain('0.00')
    expect(freeRow?.text()).not.toContain('modelPlaza.detail.noPricing')
  })

  it('shows the original base price and a separate group selling multiplier badge', () => {
    const original = tokenModel().pricing!
    const model = tokenModel({
      name: 'claude-sonnet-selling',
      pricing: {
        ...original,
        input_price: 6e-6,
        output_price: 3e-5,
        cache_write_price: 7.5e-6,
        cache_read_price: 6e-7,
      },
      base_pricing: { ...original },
      group_selling_pricing: {
        rule_name: 'VIP',
        scope: 'rule',
        mode: 'multiplier',
        rate_multiplier: 2,
      },
    })
    const wrapper = mountTable([model], 1)

    const basePrices = wrapper.findAll('.plaza-base-price').map(node => node.text())
    expect(basePrices).toEqual(expect.arrayContaining(['$3.00', '$15.00', '$3.75', '$0.30']))
    const badge = wrapper.get('[data-testid="group-selling-badge"]')
    expect(badge.text()).toBe('分组售价 ×2')
    expect(badge.attributes('title')).toContain('VIP')
    wrapper.unmount()
  })

  it('copies the exact model ID from the clicked pricing row', async () => {
    const model = tokenModel({
      name: 'provider/Model-v2',
      time_pricing: {
        timezone: 'Asia/Shanghai',
        periods: [{ start_time: '09:00', end_time: '12:00', multiplier: 0.5 }]
      }
    })
    const wrapper = mountTable([tokenModel(), model], 1)
    const rows = wrapper.findAll('tbody tr').filter(row => row.text().includes(model.name))
    expect(rows).toHaveLength(2)

    for (const row of rows) {
      const button = row.get('button[aria-label="modelPlaza.table.copyModelId"]')
      await button.trigger('click')
    }

    expect(copyToClipboard.mock.calls).toEqual([[model.name], [model.name]])
    wrapper.unmount()
  })

  it.each([false, true])('shows independent 12h prices without a 1h label (intervals=%s)', (intervals) => {
    const model = tokenModel({ name: 'gpt-6-luna', platform: 'openai' })
    model.pricing!.cache_write_price = null
    model.pricing!.cache_write_12h_price = 2e-6
    model.pricing!.cache_read_price = null
    model.official_pricing = { input_price: 1e-6, output_price: 5e-6, cache_write_price: null, cache_write_12h_price: 4e-6, cache_read_price: null }
    if (intervals) {
      model.pricing!.intervals = [{ min_tokens: 0, max_tokens: null, input_price: null, output_price: null, cache_write_price: null, cache_write_12h_price: 2e-6, cache_read_price: null, per_request_price: null }]
      model.official_pricing.intervals = [{ min_tokens: 0, max_tokens: null, input_price: 1e-6, output_price: 5e-6, cache_write_price: null, cache_write_12h_price: 4e-6, cache_read_price: null, per_request_price: null }]
    }
    const wrapper = mountTable([model], 0.5)
    try {
      expect(wrapper.text()).toContain('(12h $1.00)')
      expect(wrapper.text()).not.toContain('(12h $4.00)')
      expect(wrapper.text()).not.toContain('(1h')
    } finally {
      wrapper.unmount()
    }
  })

  it.each([
    { enabled: true, multiplier: 1, userRate: 0.05, expected: 1 },
    { enabled: true, multiplier: 0.5, userRate: null, expected: 0.5 },
    { enabled: true, multiplier: 0, userRate: 0.05, expected: 0 },
    { enabled: true, multiplier: -1, userRate: null, expected: 0 },
    { enabled: false, multiplier: 1, userRate: 0.05, expected: 0.05 },
    { enabled: false, multiplier: 1, userRate: null, expected: 0.15 }
  ])('uses the video billing multiplier $expected when independent=$enabled', (tc) => {
    const model = tokenModel({ name: 'video-test', official_pricing: null })
    model.pricing!.billing_mode = 'video'
    model.pricing!.per_request_price = 2
    const wrapper = mountTable([model], 0.15, tc.userRate, {
      imageRateIndependent: true,
      imageRateMultiplier: 9,
      videoRateIndependent: tc.enabled,
      videoRateMultiplier: tc.multiplier
    })
    try {
      expect(wrapper.get('td[colspan="3"]').text()).toContain(`$${(2 * tc.expected).toFixed(2)}`)
    } finally {
      wrapper.unmount()
    }
  })

  it('applies video independent rates to resolution tiers', () => {
    const model = tokenModel({ name: 'video-tier-test', official_pricing: null })
    model.pricing!.billing_mode = 'video'
    model.pricing!.intervals = [{
      min_tokens: 0, max_tokens: null, tier_label: '720p',
      input_price: null, output_price: null, cache_write_price: null,
      cache_read_price: null, per_request_price: 2
    }]
    const wrapper = mountTable([model], 0.15, 0.05, {
      videoRateIndependent: true, videoRateMultiplier: 0.5
    })
    expect(wrapper.text()).toContain('720p')
    expect(wrapper.text()).toContain('$1.00')
    wrapper.unmount()
  })

  it('倍率为 1 时展示渠道单价原值($/1M),价格保底 2 位小数', () => {
    const wrapper = mountTable([tokenModel()], 1)
    const text = wrapper.text()
    expect(text).toContain('$3.00')
    expect(text).toContain('$15.00')
    // 缓存写 / 读(超过 2 位小数原样保留)
    expect(text).toContain('$3.75')
    expect(text).toContain('$0.30')
  })

  it('shows all configured reasoning multipliers in level order', () => {
    const model = tokenModel()
    model.pricing!.reasoning_effort_multipliers = { max: 3, none: 0.5, high: 1.5 }
    const wrapper = mountTable([model], 1)

    const badges = wrapper.findAll('[data-reasoning-effort]')
    expect(badges.map(badge => badge.attributes('data-reasoning-effort'))).toEqual(['none', 'high', 'max'])
    expect(badges.every(badge => badge.attributes('title') === 'modelPlaza.table.reasoningMultiplierHint')).toBe(true)
    expect(wrapper.text()).toContain('modelPlaza.table.reasoningMultiplierBadge')
  })

  it('does not show automatic reasoning charges for an unconfigured Fable model', () => {
    const wrapper = mountTable([tokenModel({ name: 'claude-fable-5-1' })], 1)
    expect(wrapper.find('[data-reasoning-effort]').exists()).toBe(false)
  })

  it('omits invalid or unsupported multipliers from display', () => {
    const model = tokenModel()
    model.pricing!.reasoning_effort_multipliers = { max: 0, high: Infinity, unknown: 2, low: 1 }
    const wrapper = mountTable([model], 1)
    expect(wrapper.findAll('[data-reasoning-effort]').map(badge => badge.attributes('data-reasoning-effort'))).toEqual(['low'])
  })

  it('按分组倍率展示实付价，不展示官方价和倍率', () => {
    const wrapper = mountTable([tokenModel()], 0.5)
    const text = wrapper.text()
    // 实付 = 3 × 0.5 / 15 × 0.5
    expect(text).toContain('$1.50')
    expect(text).toContain('$7.50')
    expect(text).not.toContain('$3.00')
    expect(text).not.toContain('$15.00')
    expect(text).not.toContain('0.5x')
  })

  it('按用户专属倍率计算实付价，不展示原倍率和专属倍率', () => {
    const wrapper = mountTable([tokenModel()], 1, 0.8)
    const text = wrapper.text()
    // 实付按 0.8:3 × 0.8 = 2.4
    expect(text).toContain('$2.40')
    expect(text).toContain('$12.00')
    expect(text).not.toContain('1x')
    expect(text).not.toContain('0.8x')
  })

  it('模型按官方输出价从高到低排序,无官方价的排最后', () => {
    const expensive = tokenModel({
      name: 'model-expensive',
      official_pricing: {
        input_price: 1e-5,
        output_price: 7.5e-5,
        cache_write_price: null,
        cache_write_1h_price: null,
        cache_read_price: null
      }
    })
    const cheap = tokenModel({
      name: 'model-cheap',
      official_pricing: {
        input_price: 1e-6,
        output_price: 5e-6,
        cache_write_price: null,
        cache_write_1h_price: null,
        cache_read_price: null
      }
    })
    const noOfficial = tokenModel({ name: 'model-no-official', official_pricing: null })

    const wrapper = mountTable([cheap, noOfficial, expensive], 1)
    const names = wrapper.findAll('tbody tr').map((tr) => tr.find('td').text())
    expect(names).toEqual(['model-expensive', 'model-cheap', 'model-no-official'])
  })

  it('官方输出价相同时按模型名降序(新版本号在前)', () => {
    const older = tokenModel({ name: 'gpt-5.5' })
    const newer = tokenModel({ name: 'gpt-5.6-sol' })

    const wrapper = mountTable([older, newer], 1)
    const names = wrapper.findAll('tbody tr').map((tr) => tr.find('td').text())
    expect(names).toEqual(['gpt-5.6-sol', 'gpt-5.5'])
  })

  it('按图片/按次计费的模型沉到末尾,不与 token 模型按官方价混排', () => {
    // 官方输出价 $10,介于下面两个 token 模型之间,但因计费模式不同应排最后
    const image = tokenModel({
      name: 'gpt-image-2',
      pricing: {
        billing_mode: 'image',
        input_price: null,
        output_price: null,
        cache_write_price: null,
        cache_read_price: null,
        image_input_price: null,
        image_output_price: null,
        per_request_price: 0.002,
        intervals: []
      },
      official_pricing: {
        input_price: 5e-6,
        output_price: 1e-5,
        cache_write_price: null,
        cache_write_1h_price: null,
        cache_read_price: 1.25e-6
      }
    })
    const pricier = tokenModel({
      name: 'gpt-5.6-terra',
      official_pricing: {
        input_price: 2.5e-6,
        output_price: 1.5e-5,
        cache_write_price: null,
        cache_write_1h_price: null,
        cache_read_price: null
      }
    })
    const cheaper = tokenModel({
      name: 'gpt-5.6-luna',
      official_pricing: {
        input_price: 1e-6,
        output_price: 6e-6,
        cache_write_price: null,
        cache_write_1h_price: null,
        cache_read_price: null
      }
    })

    const wrapper = mountTable([pricier, image, cheaper], 1)
    const names = wrapper.findAll('tbody tr').map((tr) => tr.find('td').text())
    expect(names[0]).toBe('gpt-5.6-terra')
    expect(names[1]).toBe('gpt-5.6-luna')
    // 首列含「按图片计费」徽章文本,只断言模型名
    expect(names[2]).toContain('gpt-image-2')
  })

  it('两级表头仅展示模型和实付价格下的输入、输出、缓存三列', () => {
    const wrapper = mountTable([tokenModel()], 1)
    const [headings, prices] = wrapper.findAll('thead tr')
    expect(headings.findAll('th')).toHaveLength(2)
    expect(headings.get('th[rowspan="2"]').text()).toBe('modelPlaza.table.model')
    const paid = headings.get('th[colspan="3"]')
    expect(paid.text()).toContain('实付价格')
    expect(paid.text()).not.toContain('折后')
    expect(paid.text()).toContain('modelPlaza.table.unitPerMillion')
    expect(prices.findAll('th').map(header => header.text())).toEqual([
      'modelPlaza.table.input', 'modelPlaza.table.output', 'modelPlaza.table.cache'
    ])
    expect(wrapper.findAll('tbody td')).toHaveLength(4)
  })

  it('实付价分别展示自定义 5m 与 1h 缓存写入价', () => {
    const model = tokenModel()
    model.pricing!.cache_write_1h_price = 7e-6

    const wrapper = mountTable([model], 1)
    expect(wrapper.text()).toContain('$3.75')
    expect(wrapper.text()).toContain('$7.00')
    expect(wrapper.text()).toContain('(1h')
  })

  it('per_request 模型合并实付价格三列，按单次价 × 倍率展示', () => {
    const model = tokenModel({
      name: 'search-tool',
      pricing: {
        billing_mode: 'per_request',
        input_price: null,
        output_price: null,
        cache_write_price: null,
        cache_read_price: null,
        image_input_price: null,
        image_output_price: null,
        per_request_price: 0.04,
        intervals: []
      },
      official_pricing: null
    })
    const wrapper = mountTable([model], 0.5)
    const text = wrapper.text()
    expect(wrapper.findAll('tbody td')).toHaveLength(2)
    // 0.04 × 0.5 = 0.02,scale=1
    expect(wrapper.get('td[colspan="3"]').text()).toContain('$0.02')
    expect(text).toContain('modelPlaza.table.perRequest')
    // 单位后缀跟在价格后(按次 → / 次)
    expect(text).toContain('modelPlaza.table.perUnitRequest')
  })

  it('token 模型阶梯定价内联进输入/输出列,按倍率折算', () => {
    const model = tokenModel({
      pricing: {
        billing_mode: 'token',
        input_price: 3e-6,
        output_price: 1.5e-5,
        cache_write_price: null,
        cache_read_price: null,
        image_input_price: null,
        image_output_price: null,
        per_request_price: null,
        intervals: [
          {
            min_tokens: 0,
            max_tokens: 200000,
            tier_label: '',
            input_price: 3e-6,
            output_price: 1.5e-5,
            cache_write_price: null,
            cache_read_price: null,
            per_request_price: null
          },
          {
            min_tokens: 200000,
            max_tokens: null,
            tier_label: '',
            input_price: 6e-6,
            output_price: 3e-5,
            cache_write_price: null,
            cache_read_price: null,
            per_request_price: null
          }
        ]
      }
    })
    const wrapper = mountTable([model], 0.5)
    const text = wrapper.text()
    // 区间标签按 token 数生成
    expect(text).toContain('≤200K')
    expect(text).toContain('>200K')
    // 折后:输入 1.5 / 3,输出 7.5 / 15
    expect(text).toContain('$1.50')
    expect(text).toContain('$7.50')
    expect(text).toContain('$15.00')
  })

  it('仅配置区间倍率时按基础价格展示 input/output/cache 各档价格', () => {
    const model = tokenModel({
      pricing: {
        billing_mode: 'token',
        input_price: 10e-6,
        output_price: 50e-6,
        cache_write_price: 12.5e-6,
        cache_write_1h_price: 12.5e-6,
        cache_read_price: 2e-6,
        image_input_price: null,
        image_output_price: null,
        per_request_price: null,
        intervals: [{
          min_tokens: 272000,
          max_tokens: null,
          tier_label: '>272K',
          input_price: null,
          output_price: null,
          cache_write_price: null,
          cache_write_1h_price: null,
          cache_read_price: null,
          input_multiplier: 2,
          output_multiplier: 1.5,
          cache_write_multiplier: 2,
          cache_read_multiplier: 2,
          per_request_price: null
        }]
      },
      official_pricing: null
    })

    const text = mountTable([model], 1).text()
    expect(text).toContain('$20.00')
    expect(text).toContain('$75.00')
    expect(text).toContain('$25.00')
    expect(text).toContain('$4.00')
    model.pricing!.intervals.unshift({
      ...model.pricing!.intervals[0], min_tokens: 0, max_tokens: 272000,
      tier_label: '<=272K', cache_write_multiplier: null, cache_read_multiplier: null
    })
    const cells = mountTable([model], 1).findAll('tbody td')
    expect(cells[3].text()).toContain('$12.50')
    expect(cells[3].text()).toContain('$2.00')
    expect(cells[3].text()).toContain('$25.00')
    expect(cells[3].text()).toContain('$4.00')
  })

  it('生图独立倍率开启时,按图价格 × 独立倍率,不乘分组倍率', () => {
    const model = tokenModel({
      name: 'gpt-image-2',
      pricing: {
        billing_mode: 'image',
        input_price: null,
        output_price: null,
        cache_write_price: null,
        cache_read_price: null,
        image_input_price: null,
        image_output_price: null,
        per_request_price: null,
        intervals: [
          {
            min_tokens: 0,
            max_tokens: null,
            tier_label: '1K',
            input_price: null,
            output_price: null,
            cache_write_price: null,
            cache_read_price: null,
            per_request_price: 0.02
          }
        ]
      },
      official_pricing: null
    })
    const wrapper = mountTable([model], 0.1, null, {
      imageRateIndependent: true,
      imageRateMultiplier: 1
    })
    const text = wrapper.text()
    // 0.02 × 1(独立倍率),而非 0.02 × 0.1
    expect(text).toContain('$0.02')
    expect(text).not.toContain('$0.002')
  })

  it('生图独立倍率关闭时,按图价格仍乘分组/专属生效倍率', () => {
    const model = tokenModel({
      name: 'gpt-image-2',
      pricing: {
        billing_mode: 'image',
        input_price: null,
        output_price: null,
        cache_write_price: null,
        cache_read_price: null,
        image_input_price: null,
        image_output_price: null,
        per_request_price: 0.2,
        intervals: []
      },
      official_pricing: null
    })
    const wrapper = mountTable([model], 0.1, null, { imageRateIndependent: false })
    const text = wrapper.text()
    expect(text).toContain('$0.02')
  })

  it('按图模型主行展示阶梯芯片,不把 image_output_price(每 token)当按次价', () => {
    const model = tokenModel({
      name: 'gpt-image-2',
      pricing: {
        billing_mode: 'image',
        input_price: null,
        output_price: null,
        cache_write_price: null,
        cache_read_price: null,
        image_input_price: null,
        // 每 token 图片输出价:不应被当作按次单价展示
        image_output_price: 3e-5,
        per_request_price: null,
        intervals: [
          {
            min_tokens: 0,
            max_tokens: null,
            tier_label: '1K',
            input_price: null,
            output_price: null,
            cache_write_price: null,
            cache_read_price: null,
            per_request_price: 0.01
          },
          {
            min_tokens: 0,
            max_tokens: null,
            tier_label: '2K',
            input_price: null,
            output_price: null,
            cache_write_price: null,
            cache_read_price: null,
            per_request_price: 0.02
          }
        ]
      },
      official_pricing: null
    })
    const wrapper = mountTable([model], 0.1)
    const text = wrapper.text()
    expect(text).toContain('modelPlaza.table.perImage')
    // 芯片:1K $0.001 / 2K $0.002,单位后缀内嵌(按图 → / 张)
    expect(text).toContain('1K')
    expect(text).toContain('$0.001')
    expect(text).toContain('2K')
    expect(text).toContain('$0.002')
    expect(text).toContain('modelPlaza.table.perUnitImage')
    // 旧 bug:image_output_price × 0.1 = 0.000003 被当按次价
    expect(text).not.toContain('$0.000003')
  })

  it('Composite 分组中相同模型名按具体平台分别展示徽章', () => {
    const anthropic = tokenModel({ name: 'shared-model', platform: 'anthropic' })
    const openai = tokenModel({ name: 'shared-model', platform: 'openai' })
    const wrapper = mount(PlazaModelPricingTable, {
      props: {
        models: [anthropic, openai],
        platform: 'composite',
        rateMultiplier: 1
      }
    })

    const rows = wrapper.findAll('tbody tr')
    expect(rows).toHaveLength(2)
    expect(rows.map((row) => row.find('td').text())).toEqual([
      'shared-modelAnthropic',
      'shared-modelOpenAI'
    ])
    expect(wrapper.text()).toContain('Anthropic')
    expect(wrapper.text()).toContain('OpenAI')
  })
})

describe('PlazaModelPricingTable 长上下文阶梯', () => {
  function ladderIntervals() {
    return [
      {
        min_tokens: 0,
        max_tokens: 272000,
        tier_label: '≤272K',
        input_price: 5e-6,
        output_price: 3e-5,
        cache_write_price: 6.25e-6,
        cache_read_price: 5e-7,
        per_request_price: null
      },
      {
        min_tokens: 272000,
        max_tokens: null,
        tier_label: '>272K',
        input_price: 1e-5,
        output_price: 4.5e-5,
        cache_write_price: 1.25e-5,
        cache_read_price: 1e-6,
        per_request_price: null
      }
    ]
  }

  function ladderModel(overrides: Partial<PlazaModel> = {}): PlazaModel {
    return tokenModel({
      name: 'gpt-5.6-sol',
      platform: 'openai',
      pricing: {
        billing_mode: 'token',
        input_price: 5e-6,
        output_price: 3e-5,
        cache_write_price: 6.25e-6,
        cache_read_price: 5e-7,
        image_input_price: null,
        image_output_price: null,
        per_request_price: null,
        intervals: ladderIntervals()
      },
      official_pricing: {
        input_price: 5e-6,
        output_price: 3e-5,
        cache_write_price: 6.25e-6,
        cache_read_price: 5e-7,
        intervals: ladderIntervals()
      },
      long_context_basis: 'whole_request',
      ...overrides
    })
  }

  it('实付缓存列按档分行并乘倍率,每档一行与输入/输出列对齐;档位标签只在输入列', () => {
    const wrapper = mountTable([ladderModel()], 0.5)
    const cells = wrapper.findAll('tbody td')
    const cacheCell = cells[3]
    const rows = cacheCell.findAll('.leading-5')
    expect(rows).toHaveLength(2)
    // 写 6.25 × 0.5 / 读 0.5 × 0.5;高档 12.5 × 0.5 / 1 × 0.5
    expect(rows[0].text()).toContain('modelPlaza.table.cacheWriteShort')
    expect(rows[0].text()).toContain('$3.125')
    expect(rows[0].text()).toContain('$0.25')
    expect(rows[1].text()).toContain('$6.25')
    expect(rows[1].text()).toContain('$0.50')
    // 输入列带标签,输出/缓存列只按行对齐不重复标签
    expect(cells[1].text()).toContain('≤272K')
    expect(cells[1].text()).toContain('>272K')
    expect(cells[2].text()).not.toContain('272K')
    expect(cacheCell.text()).not.toContain('272K')
    expect(cells[1].findAll('.leading-5')).toHaveLength(2)
    expect(cells[2].findAll('.leading-5')).toHaveLength(2)
  })

  it('有无官方阶梯定价均只展示实付阶梯价格', () => {
    const withOfficial = mountTable([ladderModel()], 0.5)
    const withoutOfficial = mountTable([ladderModel({ official_pricing: null })], 0.5)
    expect(withOfficial.findAll('tbody td')).toHaveLength(4)
    expect(withOfficial.get('tbody').text()).toBe(withoutOfficial.get('tbody').text())
    expect(withOfficial.text()).toContain('$22.50')
    expect(withOfficial.text()).not.toContain('$45.00')
  })

  it('整单计价的档位标签带 tooltip;边际计价在模型名旁加徽章并换用边际说明', () => {
    const whole = mountTable([ladderModel()], 1)
    const wholeLabels = whole.findAll('tbody td span[title="modelPlaza.table.tierHint"]')
    expect(wholeLabels.length).toBeGreaterThan(0)
    expect(whole.text()).not.toContain('modelPlaza.table.marginalBadge')

    const marginal = mountTable([ladderModel({ long_context_basis: 'marginal' })], 1)
    const marginalLabels = marginal.findAll('tbody td span[title="modelPlaza.table.tierHintMarginal"]')
    expect(marginalLabels.length).toBeGreaterThan(0)
    expect(marginal.findAll('tbody td')[0].text()).toContain('modelPlaza.table.marginalBadge')
  })

  it('无标签的多档按区间生成统一形态(≤上限 / >下限),并按下限升序展示', () => {
    const model = ladderModel({
      pricing: {
        ...ladderModel().pricing!,
        // 故意乱序:展示必须按上下文从低到高
        intervals: [
          { ...ladderIntervals()[1], min_tokens: 1000000, tier_label: '' },
          { ...ladderIntervals()[0], min_tokens: 100000, max_tokens: 200000, tier_label: '' },
          { ...ladderIntervals()[0], max_tokens: 100000, tier_label: '' },
          { ...ladderIntervals()[1], min_tokens: 200000, max_tokens: 1000000, tier_label: '' }
        ]
      }
    })
    const rows = mountTable([model], 1).findAll('tbody td')[1].findAll('.leading-5')
    expect(rows.map((r) => r.text().split(/\s+/)[0])).toEqual(['≤100K', '≤200K', '≤1M', '>1M'])
  })

  it('实付无阶梯时缓存列保持两行，不展示仅官方配置的 1h 价格', () => {
    const wrapper = mountTable([tokenModel()], 1)
    const cells = wrapper.findAll('tbody td')
    expect(cells[3].text()).toContain('modelPlaza.table.cacheWrite')
    expect(cells[3].text()).toContain('modelPlaza.table.cacheRead')
    expect(cells[3].findAll('.leading-5')).toHaveLength(0)
    expect(wrapper.text()).not.toContain('(1h')
  })
})

describe('PlazaModelPricingTable 分时计价', () => {
  function timePricedModel() {
    return tokenModel({
      name: 'deepseek-chat',
      platform: 'deepseek',
      time_pricing: {
        timezone: 'Asia/Shanghai',
        periods: [
          { start_time: '00:30', end_time: '08:30:00', multiplier: 0.5 },
          { start_time: '18:00', end_time: '22:00', multiplier: 1.2 }
        ]
      }
    })
  }

  it('有分时倍率的模型展开为标准行 + 每时段一行,时段行价格按倍率折算', () => {
    const wrapper = mountTable([timePricedModel()], 0.8)
    const trs = wrapper.findAll('tbody tr')
    expect(trs).toHaveLength(3)

    // 标准行:输入 3 × 0.8
    const baseCells = trs[0].findAll('td')
    expect(baseCells[0].text()).toBe('deepseek-chat')
    expect(baseCells[1].text()).toContain('$2.40')

    // 夜间时段行:输入 3 × 0.8 × 0.5,倍率 0.4x,标注时段不含时区
    const nightCells = trs[1].findAll('td')
    expect(nightCells[0].text()).toContain('deepseek-chat')
    expect(nightCells[0].text()).toContain('00:30–08:30')
    expect(nightCells[0].text()).not.toContain('Asia/Shanghai')
    // 时区只放在 tooltip 里(i18n mock 不做插值,这里只断言挂了说明)
    expect(nightCells[0].find('[title="modelPlaza.table.timePricingRowHint"]').exists()).toBe(true)
    expect(nightCells[1].text()).toContain('$1.20')
    expect(nightCells[2].text()).toContain('$6.00')
    expect(nightCells[3].text()).toContain('$1.50')

    // 晚高峰行:3 × 0.8 × 1.2 = 2.88,倍率 0.96x
    const peakCells = trs[2].findAll('td')
    expect(peakCells[0].text()).toContain('18:00–22:00')
    expect(peakCells[1].text()).toContain('$2.88')
    for (const cells of [baseCells, nightCells, peakCells]) expect(cells).toHaveLength(4)
  })

  it('仅工作日生效时时段行带工作日前缀,tooltip 换用周末回落文案', () => {
    const model = timePricedModel()
    model.time_pricing!.weekdays_only = true
    const wrapper = mountTable([model], 1)
    const trs = wrapper.findAll('tbody tr')
    expect(trs).toHaveLength(3)

    const nightCells = trs[1].findAll('td')
    expect(nightCells[0].text()).toContain('modelPlaza.table.timePricingWeekdays')
    expect(nightCells[0].text()).toContain('00:30–08:30')
    expect(nightCells[0].find('[title="modelPlaza.table.timePricingRowHintWeekdays"]').exists()).toBe(true)
    expect(nightCells[0].find('[title="modelPlaza.table.timePricingRowHint"]').exists()).toBe(false)
  })

  it('每日生效(无 weekdays_only)不渲染工作日前缀', () => {
    const wrapper = mountTable([timePricedModel()], 1)
    expect(wrapper.find('tbody').text()).not.toContain('modelPlaza.table.timePricingWeekdays')
    expect(wrapper.find('[title="modelPlaza.table.timePricingRowHint"]').exists()).toBe(true)
  })

  it('分组启用高峰倍率时时段行 tooltip 追加高峰披露,价格保持不含高峰的口径', () => {
    const wrapper = mountTable([timePricedModel()], 0.8, null, {
      peakWindow: '14:00-18:00 ×1.5 (UTC+08:00)',
      peakRateMultiplier: 1.5
    })
    const nightCells = wrapper.findAll('tbody tr')[1].findAll('td')
    const title = nightCells[0].find('[title*="modelPlaza.table.timePricingRowHint"]').attributes('title')
    expect(title).toContain('modelPlaza.table.timePricingRowHintPeak')
    // 行内数字仍是 基础倍率 × 时段倍率(0.8 × 0.5),高峰只进披露不进价格
    expect(nightCells[1].text()).toContain('$1.20')
  })

  it('分组未启用高峰(peakWindow 缺省)时 tooltip 不含高峰披露', () => {
    const wrapper = mountTable([timePricedModel()], 1)
    const badge = wrapper.find('[title*="modelPlaza.table.timePricingRowHint"]')
    expect(badge.attributes('title')).not.toContain('modelPlaza.table.timePricingRowHintPeak')
  })

  it('无分时倍率时只有一行,不渲染时段标注', () => {
    const wrapper = mountTable([tokenModel()], 1)
    expect(wrapper.findAll('tbody tr')).toHaveLength(1)
    expect(wrapper.find('[title*="modelPlaza.table.timePricingRowHint"]').exists()).toBe(false)
  })
})

describe('PlazaModelPricingTable 日期阶段', () => {
  const cutoff = '2027-01-01 00:00:00'
  const active = { end_at: cutoff, multiplier: 0.5 }
  const recovery = { start_at: cutoff, multiplier: 1 }
  const daily = { start_time: '09:00:00', end_time: '18:00:00', multiplier: 2 }

  function datePricedModel(timePricing: NonNullable<PlazaModel['time_pricing']>) {
    const model = tokenModel({ time_pricing: timePricing })
    model.pricing!.input_price = 1.5e-6
    model.pricing!.output_price = 7.5e-6
    return model
  }

  it('shows the current promotion and the return to standard pricing', () => {
    const model = datePricedModel({
      timezone: 'Asia/Shanghai',
      active_date_period: active,
      upcoming_date_periods: [recovery]
    })
    const wrapper = mountTable([model], 0.8)
    const rows = wrapper.findAll('tbody tr')
    expect(rows).toHaveLength(2)
    const [current, upcoming] = rows.map(row => row.findAll('td'))
    expect(current[0].text()).toContain('至 2027-01-01 00:00')
    expect(current[0].text()).not.toContain('00:00:00')
    expect(current[1].text()).toBe('$0.60')
    expect(current[2].text()).toBe('$3.00')
    expect(upcoming[0].text()).toContain('2027-01-01 00:00 起')
    expect(upcoming[1].text()).toBe('$1.20')
    expect(upcoming[2].text()).toBe('$6.00')
  })

  it('shows a permanent active stage as a single current row', () => {
    const model = datePricedModel({
      timezone: 'Asia/Shanghai',
      active_date_period: { start_at: cutoff, multiplier: 2 }
    })
    const wrapper = mountTable([model], 0.8)
    const rows = wrapper.findAll('tbody tr')
    expect(rows).toHaveLength(1)
    const cells = rows[0].findAll('td')
    expect(cells[0].text()).toContain('2027-01-01 00:00 起')
    expect(cells[1].text()).toBe('$2.40')
  })

  it('stacks the daily multiplier on the current date price and explains daily pricing on the upcoming row', () => {
    const model = datePricedModel({
      timezone: 'Asia/Shanghai',
      weekdays_only: true,
      active_date_period: active,
      periods: [daily],
      upcoming_date_periods: [recovery]
    })
    const wrapper = mountTable([model], 0.8, null, { peakWindow: '18:00–22:00', peakRateMultiplier: 1.5 })
    const rows = wrapper.findAll('tbody tr')
    expect(rows).toHaveLength(3)
    const [current, dailyRow, upcoming] = rows.map(row => row.findAll('td'))
    expect(current[1].text()).toBe('$0.60')
    expect(dailyRow[0].text()).toContain('09:00–18:00')
    expect(dailyRow[1].text()).toBe('$1.20')
    expect(dailyRow[3].text()).toContain('$3.00')
    expect(upcoming[1].text()).toBe('$1.20')
    const tooltip = upcoming[0].get('[title*="每日时段"]').attributes('title')
    expect(tooltip).toContain('Asia/Shanghai')
    expect(tooltip).toContain('timePricingRowHintPeak')
  })

  it('shows a future-only bounded stage with second precision', () => {
    const model = datePricedModel({
      timezone: 'Asia/Shanghai',
      upcoming_date_periods: [{
        start_at: '2027-01-01 00:00:30', end_at: '2027-02-01 00:00:00', multiplier: 2
      }]
    })
    const wrapper = mountTable([model], 0.8)
    const [current, upcoming] = wrapper.findAll('tbody tr').map(row => row.findAll('td'))
    expect(current[0].text()).toBe(model.name)
    expect(current[1].text()).toBe('$1.20')
    expect(upcoming[0].text()).toContain('2027-01-01 00:00:30–2027-02-01 00:00')
    expect(upcoming[1].text()).toBe('$2.40')
  })

  it('applies user rates to all stages without showing the rate comparison', () => {
    const model = datePricedModel({
      timezone: 'Asia/Shanghai',
      active_date_period: active,
      periods: [daily],
      upcoming_date_periods: [recovery],
    })
    const wrapper = mountTable([model], 1, 0.8)
    const [current, dailyRow, upcoming] = wrapper.findAll('tbody tr').map(row => row.findAll('td'))
    expect(current[1].text()).toBe('$0.60')
    expect(dailyRow[1].text()).toBe('$1.20')
    expect(upcoming[1].text()).toBe('$1.20')
    expect(wrapper.text()).not.toContain('0.5x')
    expect(wrapper.text()).not.toContain('0.4x')
  })

  it('preserves the full combined rate for small daily and date multipliers', () => {
    const model = datePricedModel({
      timezone: 'Asia/Shanghai',
      active_date_period: { ...active, multiplier: 0.01 },
      periods: [{ ...daily, multiplier: 0.01 }]
    })
    const wrapper = mountTable([model], 0.01)
    const dailyRow = wrapper.findAll('tbody tr')[1].findAll('td')
    expect(dailyRow[1].text()).toBe('$0.0000015')
  })

  it('preserves small daily rates when the expired date stage has been omitted', () => {
    const model = datePricedModel({
      timezone: 'Asia/Shanghai',
      periods: [{ ...daily, multiplier: 0.01 }]
    })
    const wrapper = mountTable([model], 0.01)
    const dailyRow = wrapper.findAll('tbody tr')[1].findAll('td')
    expect(dailyRow[1].text()).toBe('$0.00015')
  })
})

describe('PlazaModelPricingTable 多模态图片与音频价格', () => {
  function gptImage26Model(overrides: Partial<PlazaModel> = {}): PlazaModel {
    return {
      name: 'gpt-image-2.6-sunburst',
      platform: 'openai',
      pricing: {
        billing_mode: 'token',
        input_price: 5e-6,
        output_price: null,
        cache_write_price: null,
        cache_read_price: 1.25e-6,
        image_input_price: 8e-6,
        image_output_price: 3e-5,
        image_cache_read_price: 2e-6,
        audio_input_price: null,
        audio_output_price: null,
        per_request_price: null,
        intervals: []
      },
      official_pricing: {
        input_price: 5e-6,
        output_price: null,
        cache_write_price: null,
        cache_read_price: 1.25e-6,
        image_input_price: 8e-6,
        image_output_price: 3e-5,
        image_cache_read_price: 2e-6
      },
      ...overrides
    }
  }

  it('展示文本与图片输入、纯图片输出及图片缓存读取价（无缓存写入时不渲染写入空行）', () => {
    const wrapper = mountTable([gptImage26Model()], 1)
    const cells = wrapper.findAll('tbody td')
    expect(cells).toHaveLength(4)

    // 输入列：文本 $5.00 + 图片 $8.00
    expect(cells[1].text()).toContain('modelPlaza.table.textLabel')
    expect(cells[1].text()).toContain('$5.00')
    expect(cells[1].text()).toContain('modelPlaza.table.imageLabel')
    expect(cells[1].text()).toContain('$8.00')

    // 输出列：无文本输出时仅展示图片 $30.00，不出现 '-'
    expect(cells[2].text()).toContain('modelPlaza.table.imageLabel')
    expect(cells[2].text()).toContain('$30.00')
    expect(cells[2].text()).not.toContain('modelPlaza.table.textLabel')
    expect(cells[2].text()).not.toContain('-')

    // 缓存列：仅展示读取 $1.25 与图片读取 $2.00，不出现多余的写入空行
    expect(cells[3].text()).toContain('modelPlaza.table.cacheRead')
    expect(cells[3].text()).toContain('$1.25')
    expect(cells[3].text()).toContain('modelPlaza.table.imageCacheRead')
    expect(cells[3].text()).toContain('$2.00')
    expect(cells[3].text()).not.toContain('modelPlaza.table.cacheWrite')
    wrapper.unmount()
  })

  it('图文输出同时配置时分两行展示，且分组售价倍率支持图片字段划线原价', () => {
    const base = {
      billing_mode: 'token' as const,
      input_price: 5e-6,
      output_price: 3e-5,
      cache_write_price: 1.25e-6,
      cache_read_price: 1.25e-6,
      image_input_price: 8e-6,
      image_output_price: 3e-5,
      image_cache_read_price: 2e-6,
      per_request_price: null,
      intervals: []
    }
    const model = gptImage26Model({
      pricing: {
        ...base,
        input_price: 1e-5,
        output_price: 6e-5,
        cache_write_price: 2.5e-6,
        cache_read_price: 2.5e-6,
        image_input_price: 1.6e-5,
        image_output_price: 6e-5,
        image_cache_read_price: 4e-6
      },
      base_pricing: base,
      group_selling_pricing: {
        rule_name: 'token-plan',
        scope: 'model',
        mode: 'multiplier',
        rate_multiplier: 2
      }
    })
    const wrapper = mountTable([model], 1)
    const cells = wrapper.findAll('tbody td')

    expect(cells[1].text()).toContain('$10.00')
    expect(cells[1].text()).toContain('$16.00')
    expect(cells[2].text()).toContain('modelPlaza.table.textLabel')
    expect(cells[2].text()).toContain('modelPlaza.table.imageLabel')
    expect(cells[2].text()).toContain('$60.00')
    expect(cells[3].text()).toContain('$2.50')
    expect(cells[3].text()).toContain('$4.00')

    const basePrices = wrapper.findAll('.plaza-base-price').map(node => node.text())
    expect(basePrices).toEqual(expect.arrayContaining(['$5.00', '$8.00', '$30.00', '$1.25', '$2.00']))
    wrapper.unmount()
  })

  it('分组倍率、用户专属倍率与分时倍率均作用于图片单价', () => {
    const model = gptImage26Model({
      time_pricing: {
        timezone: 'Asia/Shanghai',
        periods: [{ start_time: '00:00', end_time: '08:00', multiplier: 0.5 }]
      }
    })
    const wrapper = mountTable([model], 1, 0.5)
    const rows = wrapper.findAll('tbody tr')
    expect(rows).toHaveLength(2)

    // 标准行：userRate = 0.5 -> 图入 $4.00, 图出 $15.00, 图缓存读 $1.00
    const stdCells = rows[0].findAll('td')
    expect(stdCells[1].text()).toContain('$4.00')
    expect(stdCells[2].text()).toContain('$15.00')
    expect(stdCells[3].text()).toContain('$1.00')

    // 分时行：0.5 × 0.5 = 0.25 -> 图入 $2.00, 图出 $7.50, 图缓存读 $0.50
    const nightCells = rows[1].findAll('td')
    expect(nightCells[1].text()).toContain('$2.00')
    expect(nightCells[2].text()).toContain('$7.50')
    expect(nightCells[3].text()).toContain('$0.50')
    wrapper.unmount()
  })

  it('仅配置图片缓存读取价或音频价时不视为未配置定价', () => {
    const imgCacheOnly = gptImage26Model({
      name: 'image-cache-only',
      pricing: {
        billing_mode: 'token',
        input_price: null,
        output_price: null,
        cache_write_price: null,
        cache_read_price: null,
        image_input_price: null,
        image_output_price: null,
        image_cache_read_price: 2e-6,
        per_request_price: null,
        intervals: []
      },
      official_pricing: null
    })
    const audioOnly = gptImage26Model({
      name: 'audio-only',
      pricing: {
        billing_mode: 'token',
        input_price: null,
        output_price: null,
        cache_write_price: null,
        cache_read_price: null,
        image_input_price: null,
        image_output_price: null,
        image_cache_read_price: null,
        audio_input_price: 3.2e-5,
        audio_output_price: 6.4e-5,
        per_request_price: null,
        intervals: []
      },
      official_pricing: null
    })

    const wrapper = mountTable([imgCacheOnly, audioOnly], 1)
    expect(wrapper.text()).not.toContain('modelPlaza.detail.noPricing')
    expect(wrapper.text()).toContain('$2.00')
    expect(wrapper.text()).toContain('$32.00')
    expect(wrapper.text()).toContain('$64.00')
    wrapper.unmount()
  })

  it('多档阶梯支持展示各档图片输入、输出与图片缓存读取价', () => {
    const model = gptImage26Model({
      name: 'gpt-image-tiered',
      pricing: {
        billing_mode: 'token',
        input_price: 5e-6,
        output_price: null,
        cache_write_price: null,
        cache_read_price: 1.25e-6,
        image_input_price: 8e-6,
        image_output_price: 3e-5,
        image_cache_read_price: 2e-6,
        per_request_price: null,
        intervals: [
          {
            min_tokens: 0, max_tokens: 100000, tier_label: '≤100K',
            input_price: 5e-6, output_price: null, cache_write_price: null, cache_read_price: 1.25e-6,
            image_input_price: 8e-6, image_output_price: 3e-5, image_cache_read_price: 2e-6,
            per_request_price: null
          },
          {
            min_tokens: 100000, max_tokens: null, tier_label: '>100K',
            input_price: 5e-6, output_price: null, cache_write_price: null, cache_read_price: 1.25e-6,
            image_input_price: 1.2e-5, image_output_price: 4e-5, image_cache_read_price: 3e-6,
            per_request_price: null
          }
        ]
      }
    })
    const wrapper = mountTable([model], 1)
    const cells = wrapper.findAll('tbody td')
    expect(cells[1].findAll('.leading-5')).toHaveLength(2)
    expect(cells[1].text()).toContain('$8.00')
    expect(cells[1].text()).toContain('$12.00')
    expect(cells[2].text()).toContain('$30.00')
    expect(cells[2].text()).toContain('$40.00')
    expect(cells[3].text()).toContain('modelPlaza.table.imageCacheReadShort')
    expect(cells[3].text()).toContain('$2.00')
    expect(cells[3].text()).toContain('$3.00')
    wrapper.unmount()
  })

  it('模型排序在官方文本输出价缺失时回退按官方图像输出价排序', () => {
    const cheapText = tokenModel({
      name: 'cheap-text',
      official_pricing: { input_price: 1e-6, output_price: 5e-6, cache_write_price: null, cache_read_price: null }
    })
    const imageGen = gptImage26Model() // official image_output_price = 3e-5 ($30)
    const noOfficial = tokenModel({ name: 'no-official', official_pricing: null })

    const wrapper = mountTable([noOfficial, cheapText, imageGen], 1)
    const names = wrapper.findAll('tbody tr').map(tr => tr.find('td').text())
    expect(names).toEqual(['gpt-image-2.6-sunburst', 'cheap-text', 'no-official'])
    wrapper.unmount()
  })
})
