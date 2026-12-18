<template>
  <div class="plaza-pricing-table overflow-x-auto" :style="accentStyle">
    <table class="w-full min-w-[700px] table-auto border-collapse text-sm tabular-nums">
      <colgroup>
        <col class="w-[32%]" />
        <col class="w-[18%]" />
        <col class="w-[15%]" />
        <col class="w-[35%]" />
      </colgroup>
      <thead>
        <tr
          class="text-xs font-semibold uppercase tracking-wider text-gray-500 dark:text-dark-400"
        >
          <th
            rowspan="2"
            class="min-w-[220px] border-r border-gray-100 py-2.5 pl-5 pr-4 text-left align-middle dark:border-dark-700/60"
          >
            {{ t('modelPlaza.table.model') }}
          </th>
          <th colspan="3" class="pz-bg pt-2 text-center">
            <div class="pz-title border-b pb-2 font-semibold">
              {{ t('modelPlaza.table.paidPrice') }}
              <span class="pz-unit ml-1 normal-case font-normal">{{ t('modelPlaza.table.unitPerMillion') }}</span>
            </div>
          </th>
        </tr>
        <tr
          class="border-b border-gray-200 text-left text-[11px] font-medium uppercase leading-4 tracking-wide text-gray-400 dark:border-dark-700 dark:text-dark-500"
        >
          <th class="pz-bg px-3 py-2 font-medium">{{ t('modelPlaza.table.input') }}</th>
          <th class="pz-bg px-3 py-2 font-medium">{{ t('modelPlaza.table.output') }}</th>
          <th class="pz-bg py-2 pl-3 pr-5 font-medium">{{ t('modelPlaza.table.cache') }}</th>
        </tr>
      </thead>
      <tbody>
        <tr
          v-for="{ model: m, period, datePeriod, upcoming, rate, key } in rows"
          :key="key"
          class="border-b border-gray-100 transition-colors last:border-b-0 hover:bg-gray-50/70 dark:border-dark-800 dark:hover:bg-dark-800/50"
        >
          <!-- 模型名 + 非 token 计费模式徽章;分时时段行额外标注时段 -->
          <td class="border-r border-gray-100 py-2.5 pl-5 pr-4 align-middle dark:border-dark-700/60">
            <div class="flex flex-wrap items-center gap-1.5">
              <span class="inline-flex min-w-0 items-center gap-1">
                <span class="min-w-0 break-words font-medium text-gray-900 dark:text-white">{{ m.name }}</span>
                <button
                  type="button"
                  class="inline-flex h-6 w-6 shrink-0 items-center justify-center rounded text-gray-500 transition-colors hover:bg-gray-100 hover:text-primary-600 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary-500 dark:text-dark-300 dark:hover:bg-dark-700 dark:hover:text-primary-400"
                  :title="t('modelPlaza.table.copyModelId', { model: m.name })"
                  :aria-label="t('modelPlaza.table.copyModelId', { model: m.name })"
                  @click="copyToClipboard(m.name)"
                >
                  <Icon name="copy" size="sm" aria-hidden="true" />
                </button>
              </span>
              <!-- 时段徽章紧跟模型名,其余徽章排在后面,空间不足时先换行的是它们 -->
              <span
                v-if="period"
                class="inline-flex items-center whitespace-nowrap rounded-md bg-gray-100 px-1 py-0.5 font-mono text-[10px] font-medium text-gray-500 dark:bg-dark-700/70 dark:text-dark-300"
                :title="timePricingRowHint(m, datePeriod)"
              >
                <span v-if="m.time_pricing?.weekdays_only" class="mr-1 font-sans">{{
                  t('modelPlaza.table.timePricingWeekdays')
                }}</span>
                {{ formatTimeWindow(period) }}
              </span>
              <span
                v-else-if="datePeriod"
                class="inline-flex items-center gap-1 whitespace-nowrap rounded-md px-1.5 py-0.5 font-mono text-[10px] font-medium"
                :class="upcoming
                  ? 'bg-gray-100 text-gray-600 dark:bg-dark-700/70 dark:text-dark-200'
                  : 'bg-primary-50 text-primary-700 dark:bg-primary-900/30 dark:text-primary-300'"
                :title="datePricingRowHint(m, datePeriod, upcoming)"
              >
                <span v-if="upcoming" class="font-sans">{{ t('modelPlaza.table.datePricingUpcoming') }}</span>
                {{ formatDateWindow(datePeriod) }}
              </span>
              <span
                v-if="platform && m.platform !== platform"
                :class="[
                  'inline-flex items-center rounded-md px-1.5 py-0.5 text-[10px] font-medium',
                  platformBadgeLightClass(m.platform)
                ]"
              >
                {{ platformLabel(m.platform) }}
              </span>
              <span
                v-if="billingMode(m) !== BILLING_MODE_TOKEN"
                class="rounded-md bg-gray-100 px-1.5 py-0.5 text-[10px] font-medium text-gray-500 dark:bg-dark-700/70 dark:text-dark-300"
              >
                {{ billingModeLabel(m) }}
              </span>
              <span
                v-if="m.long_context_basis === 'marginal'"
                class="rounded-md bg-gray-100 px-1.5 py-0.5 text-[10px] font-medium text-gray-500 dark:bg-dark-700/70 dark:text-dark-300"
                :title="t('modelPlaza.table.tierHintMarginal')"
              >
                {{ t('modelPlaza.table.marginalBadge') }}
              </span>
              <span
                v-if="m.group_selling_pricing"
                data-testid="group-selling-badge"
                class="rounded-md bg-teal-50 px-1.5 py-0.5 text-[10px] font-medium text-teal-700 dark:bg-teal-900/20 dark:text-teal-300"
                :title="groupSellingPricingHint(m)"
              >
                {{ groupSellingPricingBadge(m) }}
              </span>
              <span
                v-for="([effort, multiplier]) in reasoningEffortMultipliers(m)"
                :key="effort"
                class="rounded-md bg-amber-50 px-1.5 py-0.5 text-[10px] font-medium text-amber-700 dark:bg-amber-900/20 dark:text-amber-300"
                :title="t('modelPlaza.table.reasoningMultiplierHint', { effort, multiplier })"
                :data-reasoning-effort="effort"
              >
                {{ t('modelPlaza.table.reasoningMultiplierBadge', { effort, multiplier }) }}
              </span>
            </div>
          </td>

          <!-- token 计费:输入 / 输出 / 缓存(写/读),有阶梯时每档一行;档位标签只放输入列,其余列按行对齐 -->
          <td v-if="!hasPaidPrice(m)" colspan="3" class="pz-cell py-2.5 pl-3 pr-5 text-xs text-gray-500 dark:text-dark-400">
            {{ t('modelPlaza.detail.noPricing') }}
          </td>
          <template v-else-if="billingMode(m) === BILLING_MODE_TOKEN">
            <td class="pz-cell px-3 py-2.5 align-middle font-mono font-semibold text-gray-900 dark:text-gray-50">
              <template v-if="tokenIntervals(m).length">
                <div
                  v-for="(iv, idx) in tokenIntervals(m)"
                  :key="idx"
                  class="whitespace-nowrap text-xs leading-5"
                >
                  <span class="mr-1 font-sans font-normal text-gray-400 dark:text-dark-500" :title="tierHint(m)">{{ tierLabel(iv) }}</span>
                  {{ ' ' }}
                  <PlazaPriceWithBase
                    v-if="iv.input_price != null || (iv.image_input_price == null && iv.audio_input_price == null)"
                    :effective="paidPerMillion(iv.input_price, rate)"
                    :base="basePriceText(m, iv.input_price, 'input_price', idx, rate, true)"
                    :base-hint="t('modelPlaza.table.basePriceHint')"
                  />
                  <template v-if="iv.image_input_price != null">
                    <span class="ml-1.5 mr-0.5 font-sans font-normal text-gray-400 dark:text-dark-500">{{ t('modelPlaza.table.imageLabel') }}</span>
                    <PlazaPriceWithBase
                      :effective="paidPerMillion(iv.image_input_price, rate)"
                      :base="basePriceText(m, iv.image_input_price, 'image_input_price', idx, rate, true)"
                      :base-hint="t('modelPlaza.table.basePriceHint')"
                    />
                  </template>
                  <template v-if="iv.audio_input_price != null">
                    <span class="ml-1.5 mr-0.5 font-sans font-normal text-gray-400 dark:text-dark-500">{{ t('modelPlaza.table.audioLabel') }}</span>
                    <PlazaPriceWithBase
                      :effective="paidPerMillion(iv.audio_input_price, rate)"
                      :base="basePriceText(m, iv.audio_input_price, 'audio_input_price', idx, rate, true)"
                      :base-hint="t('modelPlaza.table.basePriceHint')"
                    />
                  </template>
                </div>
              </template>
              <div v-else-if="hasMultimodalInput(m)" class="space-y-0.5 text-xs">
                <div v-if="m.pricing?.input_price != null" class="whitespace-nowrap">
                  <span class="mr-1 font-sans font-normal text-gray-400 dark:text-dark-500">{{ t('modelPlaza.table.textLabel') }}</span>
                  <PlazaPriceWithBase
                    :effective="paidPerMillion(m.pricing.input_price, rate)"
                    :base="basePriceText(m, m.pricing.input_price, 'input_price', null, rate, true)"
                    :base-hint="t('modelPlaza.table.basePriceHint')"
                  />
                </div>
                <div v-if="m.pricing?.image_input_price != null" class="whitespace-nowrap">
                  <span class="mr-1 font-sans font-normal text-gray-400 dark:text-dark-500">{{ t('modelPlaza.table.imageLabel') }}</span>
                  <PlazaPriceWithBase
                    :effective="paidPerMillion(m.pricing.image_input_price, rate)"
                    :base="basePriceText(m, m.pricing.image_input_price, 'image_input_price', null, rate, true)"
                    :base-hint="t('modelPlaza.table.basePriceHint')"
                  />
                </div>
                <div v-if="m.pricing?.audio_input_price != null" class="whitespace-nowrap">
                  <span class="mr-1 font-sans font-normal text-gray-400 dark:text-dark-500">{{ t('modelPlaza.table.audioLabel') }}</span>
                  <PlazaPriceWithBase
                    :effective="paidPerMillion(m.pricing.audio_input_price, rate)"
                    :base="basePriceText(m, m.pricing.audio_input_price, 'audio_input_price', null, rate, true)"
                    :base-hint="t('modelPlaza.table.basePriceHint')"
                  />
                </div>
              </div>
              <template v-else>
                <PlazaPriceWithBase
                  :effective="paidPerMillion(m.pricing?.input_price, rate)"
                  :base="basePriceText(m, m.pricing?.input_price, 'input_price', null, rate, true)"
                  :base-hint="t('modelPlaza.table.basePriceHint')"
                />
              </template>
            </td>
            <td class="pz-cell px-3 py-2.5 align-middle font-mono font-semibold text-gray-900 dark:text-gray-50">
              <template v-if="tokenIntervals(m).length">
                <div
                  v-for="(iv, idx) in tokenIntervals(m)"
                  :key="idx"
                  class="whitespace-nowrap text-xs leading-5"
                  :title="tierHint(m)"
                >
                  <PlazaPriceWithBase
                    v-if="iv.output_price != null || (iv.image_output_price == null && iv.audio_output_price == null)"
                    :effective="paidPerMillion(iv.output_price, rate)"
                    :base="basePriceText(m, iv.output_price, 'output_price', idx, rate, true)"
                    :base-hint="t('modelPlaza.table.basePriceHint')"
                  />
                  <template v-if="iv.image_output_price != null">
                    <span class="ml-1.5 mr-0.5 font-sans font-normal text-gray-400 dark:text-dark-500">{{ t('modelPlaza.table.imageLabel') }}</span>
                    <PlazaPriceWithBase
                      :effective="paidPerMillion(iv.image_output_price, rate)"
                      :base="basePriceText(m, iv.image_output_price, 'image_output_price', idx, rate, true)"
                      :base-hint="t('modelPlaza.table.basePriceHint')"
                    />
                  </template>
                  <template v-if="iv.audio_output_price != null">
                    <span class="ml-1.5 mr-0.5 font-sans font-normal text-gray-400 dark:text-dark-500">{{ t('modelPlaza.table.audioLabel') }}</span>
                    <PlazaPriceWithBase
                      :effective="paidPerMillion(iv.audio_output_price, rate)"
                      :base="basePriceText(m, iv.audio_output_price, 'audio_output_price', idx, rate, true)"
                      :base-hint="t('modelPlaza.table.basePriceHint')"
                    />
                  </template>
                </div>
              </template>
              <div v-else-if="hasMultimodalOutput(m)" class="space-y-0.5 text-xs">
                <div v-if="m.pricing?.output_price != null" class="whitespace-nowrap">
                  <span class="mr-1 font-sans font-normal text-gray-400 dark:text-dark-500">{{ t('modelPlaza.table.textLabel') }}</span>
                  <PlazaPriceWithBase
                    :effective="paidPerMillion(m.pricing.output_price, rate)"
                    :base="basePriceText(m, m.pricing.output_price, 'output_price', null, rate, true)"
                    :base-hint="t('modelPlaza.table.basePriceHint')"
                  />
                </div>
                <div v-if="m.pricing?.image_output_price != null" class="whitespace-nowrap">
                  <span class="mr-1 font-sans font-normal text-gray-400 dark:text-dark-500">{{ t('modelPlaza.table.imageLabel') }}</span>
                  <PlazaPriceWithBase
                    :effective="paidPerMillion(m.pricing.image_output_price, rate)"
                    :base="basePriceText(m, m.pricing.image_output_price, 'image_output_price', null, rate, true)"
                    :base-hint="t('modelPlaza.table.basePriceHint')"
                  />
                </div>
                <div v-if="m.pricing?.audio_output_price != null" class="whitespace-nowrap">
                  <span class="mr-1 font-sans font-normal text-gray-400 dark:text-dark-500">{{ t('modelPlaza.table.audioLabel') }}</span>
                  <PlazaPriceWithBase
                    :effective="paidPerMillion(m.pricing.audio_output_price, rate)"
                    :base="basePriceText(m, m.pricing.audio_output_price, 'audio_output_price', null, rate, true)"
                    :base-hint="t('modelPlaza.table.basePriceHint')"
                  />
                </div>
              </div>
              <template v-else>
                <PlazaPriceWithBase
                  :effective="paidPerMillion(m.pricing?.output_price, rate)"
                  :base="basePriceText(m, m.pricing?.output_price, 'output_price', null, rate, true)"
                  :base-hint="t('modelPlaza.table.basePriceHint')"
                />
              </template>
            </td>
            <td class="pz-cell py-2.5 pl-3 pr-5 align-middle">
              <template v-if="hasTierCachePricing(tokenIntervals(m))">
                <div
                  v-for="(iv, idx) in tokenIntervals(m)"
                  :key="idx"
                  class="whitespace-nowrap font-mono text-xs leading-5 text-gray-800 dark:text-gray-200"
                  :title="tierHint(m)"
                >
                  <template v-if="hasIntervalCachePricing(iv)">
                    <template v-if="hasIntervalCacheWritePricing(iv) || iv.cache_read_price != null">
                      <span class="font-sans font-normal text-gray-400 dark:text-dark-500">{{ t('modelPlaza.table.cacheWriteShort') }}</span>
                      <PlazaPriceWithBase
                        :effective="paidPerMillion(iv.cache_write_price, rate)"
                        :base="basePriceText(m, iv.cache_write_price, 'cache_write_price', idx, rate, true)"
                        :base-hint="t('modelPlaza.table.basePriceHint')"
                      />
                      <template v-if="iv.cache_write_1h_price != null"
                        ><span class="font-sans font-normal text-gray-400 dark:text-dark-500"> (1h </span><PlazaPriceWithBase
                          :effective="paidPerMillion(iv.cache_write_1h_price, rate)"
                          :base="basePriceText(m, iv.cache_write_1h_price, 'cache_write_1h_price', idx, rate, true)"
                          :base-hint="t('modelPlaza.table.basePriceHint')"
                        /><span class="font-sans font-normal text-gray-400 dark:text-dark-500">)</span></template
                      ><template v-if="iv.cache_write_12h_price != null"
                        ><span class="font-sans font-normal text-gray-400 dark:text-dark-500"> (12h </span><PlazaPriceWithBase
                          :effective="paidPerMillion(iv.cache_write_12h_price, rate)"
                          :base="basePriceText(m, iv.cache_write_12h_price, 'cache_write_12h_price', idx, rate, true)"
                          :base-hint="t('modelPlaza.table.basePriceHint')"
                        /><span class="font-sans font-normal text-gray-400 dark:text-dark-500">)</span></template
                      >
                      <span class="ml-1 font-sans font-normal text-gray-400 dark:text-dark-500">{{ t('modelPlaza.table.cacheReadShort') }}</span>
                      <PlazaPriceWithBase
                        :effective="paidPerMillion(iv.cache_read_price, rate)"
                        :base="basePriceText(m, iv.cache_read_price, 'cache_read_price', idx, rate, true)"
                        :base-hint="t('modelPlaza.table.basePriceHint')"
                      />
                    </template>
                    <template v-if="iv.image_cache_read_price != null">
                      <span
                        class="font-sans font-normal text-gray-400 dark:text-dark-500"
                        :class="{ 'ml-1.5': hasIntervalCacheWritePricing(iv) || iv.cache_read_price != null }"
                      >{{ t('modelPlaza.table.imageCacheReadShort') }}</span>
                      <PlazaPriceWithBase
                        :effective="paidPerMillion(iv.image_cache_read_price, rate)"
                        :base="basePriceText(m, iv.image_cache_read_price, 'image_cache_read_price', idx, rate, true)"
                        :base-hint="t('modelPlaza.table.basePriceHint')"
                      />
                    </template>
                  </template>
                  <span v-else class="text-gray-400 dark:text-dark-500">-</span>
                </div>
              </template>
              <div
                v-else-if="hasCachePricing(m)"
                class="space-y-0.5 font-mono text-xs text-gray-800 dark:text-gray-200"
              >
                <div v-if="hasFlatCacheWritePricing(m)">
                  <span class="mr-1 font-sans font-normal text-gray-400 dark:text-dark-500">{{ t('modelPlaza.table.cacheWrite') }}</span>
                  <PlazaPriceWithBase
                    :effective="paidPerMillion(m.pricing?.cache_write_price, rate)"
                    :base="basePriceText(m, m.pricing?.cache_write_price, 'cache_write_price', null, rate, true)"
                    :base-hint="t('modelPlaza.table.basePriceHint')"
                  />
                  <template v-if="m.pricing?.cache_write_1h_price != null"
                    ><span class="font-sans font-normal text-gray-400 dark:text-dark-500"> (1h </span><PlazaPriceWithBase
                      :effective="paidPerMillion(m.pricing.cache_write_1h_price, rate)"
                      :base="basePriceText(m, m.pricing.cache_write_1h_price, 'cache_write_1h_price', null, rate, true)"
                      :base-hint="t('modelPlaza.table.basePriceHint')"
                    /><span class="font-sans font-normal text-gray-400 dark:text-dark-500">)</span></template
                  ><template v-if="m.pricing?.cache_write_12h_price != null"
                    ><span class="font-sans font-normal text-gray-400 dark:text-dark-500"> (12h </span><PlazaPriceWithBase
                      :effective="paidPerMillion(m.pricing.cache_write_12h_price, rate)"
                      :base="basePriceText(m, m.pricing.cache_write_12h_price, 'cache_write_12h_price', null, rate, true)"
                      :base-hint="t('modelPlaza.table.basePriceHint')"
                    /><span class="font-sans font-normal text-gray-400 dark:text-dark-500">)</span></template
                  >
                </div>
                <div v-if="m.pricing?.cache_read_price != null">
                  <span class="mr-1 font-sans font-normal text-gray-400 dark:text-dark-500">{{ t('modelPlaza.table.cacheRead') }}</span>
                  <PlazaPriceWithBase
                    :effective="paidPerMillion(m.pricing.cache_read_price, rate)"
                    :base="basePriceText(m, m.pricing.cache_read_price, 'cache_read_price', null, rate, true)"
                    :base-hint="t('modelPlaza.table.basePriceHint')"
                  />
                </div>
                <div v-if="m.pricing?.image_cache_read_price != null">
                  <span class="mr-1 font-sans font-normal text-gray-400 dark:text-dark-500">{{ t('modelPlaza.table.imageCacheRead') }}</span>
                  <PlazaPriceWithBase
                    :effective="paidPerMillion(m.pricing.image_cache_read_price, rate)"
                    :base="basePriceText(m, m.pricing.image_cache_read_price, 'image_cache_read_price', null, rate, true)"
                    :base-hint="t('modelPlaza.table.basePriceHint')"
                  />
                </div>
              </div>
              <span v-else class="text-gray-400 dark:text-dark-500">-</span>
            </td>
          </template>

          <!-- 按次 / 按图片计费:实付区整体合并,阶梯芯片或单一按次价 -->
          <template v-else>
            <td colspan="3" class="pz-cell py-2.5 pl-3 pr-5 align-middle">
              <div
                v-if="requestIntervals(m).length"
                class="flex flex-wrap items-center gap-1.5"
              >
                <span
                  v-for="(iv, idx) in requestIntervals(m)"
                  :key="idx"
                  class="inline-flex items-center gap-1 rounded-md bg-gray-100 px-2 py-0.5 font-mono text-xs text-gray-800 dark:bg-dark-700/60 dark:text-gray-200"
                >
                  <span class="font-sans text-gray-400 dark:text-dark-500">{{ tierLabel(iv) }}</span>
                  <PlazaPriceWithBase
                    :effective="paidRequestPrice(m, iv.per_request_price)"
                    :base="basePriceText(m, iv.per_request_price, 'per_request_price', idx, requestRate(m), false)"
                    :base-hint="t('modelPlaza.table.basePriceHint')"
                  /><span class="font-sans text-gray-400 dark:text-dark-500">{{ perUnitSuffix(m) }}</span>
                </span>
              </div>
              <template v-else>
                <span class="font-mono font-semibold text-gray-900 dark:text-gray-50">
                  <PlazaPriceWithBase
                    :effective="paidRequestPrice(m, m.pricing?.per_request_price)"
                    :base="basePriceText(m, m.pricing?.per_request_price, 'per_request_price', null, requestRate(m), false)"
                    :base-hint="t('modelPlaza.table.basePriceHint')"
                  />
                </span>
                <span class="ml-1 text-xs text-gray-400 dark:text-dark-500">{{ perUnitSuffix(m) }}</span>
              </template>
            </td>
          </template>
        </tr>
      </tbody>
    </table>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import PlazaPriceWithBase from './PlazaPriceWithBase.vue'
import { useClipboard } from '@/composables/useClipboard'
import { formatScaled, resolveIntervalPrices } from '@/utils/pricing'
import { platformAccentColor, platformBadgeLightClass, platformLabel } from '@/utils/platformColors'
import {
  BILLING_MODE_TOKEN,
  BILLING_MODE_IMAGE,
  BILLING_MODE_VIDEO,
  REASONING_EFFORT_LEVELS,
  type BillingMode
} from '@/constants/channel'
import type { PlazaModel, PlazaTimePricingDatePeriod, PlazaTimePricingPeriod } from '@/api/modelPlaza'
import type { UserPricingInterval, UserSupportedModelPricing } from '@/api/channels'

function reasoningEffortMultipliers(model: PlazaModel): [string, number][] {
  const multipliers = model.pricing?.reasoning_effort_multipliers
  return REASONING_EFFORT_LEVELS.flatMap(effort => {
    const multiplier = multipliers?.[effort]
    return typeof multiplier === 'number' && Number.isFinite(multiplier) && multiplier > 0
      ? [[effort, multiplier] as [string, number]]
      : []
  })
}

const props = defineProps<{
  models: PlazaModel[]
  /** 分组平台;实付分区底色随平台着色,未知平台回退品牌青。 */
  platform?: string
  /** 分组默认倍率。 */
  rateMultiplier: number
  userRateMultiplier?: number | null
  /** 生图独立倍率:true 时图片计费模型的实付倍率取 imageRateMultiplier,不取分组/专属倍率。 */
  imageRateIndependent?: boolean
  imageRateMultiplier?: number | null
  /** 视频独立倍率开启时，覆盖分组/用户专属倍率，与后端视频计费保持一致。 */
  videoRateIndependent?: boolean
  videoRateMultiplier?: number | null
  /**
   * 高峰窗口描述(含倍率与服务器时区标注),空串/缺省 = 分组未启用高峰。
   * 表格所有价格均为不含高峰因子的口径,该窗口仅用于分时时段行的 tooltip 披露:
   * 与高峰重叠的部分实付还会再乘高峰倍率。
   */
  peakWindow?: string
  peakRateMultiplier?: number | null
}>()

const { t } = useI18n()
const { copyToClipboard } = useClipboard()

/** 实付分区只从平台拿一个主色,浅底/标题/下划线全部由 scoped CSS 用 color-mix 派生。 */
const accentStyle = computed(() => ({ '--plaza-accent': platformAccentColor(props.platform ?? '') }))

const PER_MILLION = 1_000_000

/**
 * 展示顺序:
 * 1. token 计费的排在前,按图/按次计费的沉到末尾——它们的官方 token 价与实付的按张/按次价不同量纲,混排无意义;
 * 2. 组内按官方输出价从高到低,无官方价的排最后;
 * 3. 同价按名称降序(新版本号在前,如 gpt-5.6 先于 gpt-5.5)。
 */
const sortedModels = computed(() => {
  return [...props.models].sort((a, b) => {
    const ta = billingMode(a) === BILLING_MODE_TOKEN
    const tb = billingMode(b) === BILLING_MODE_TOKEN
    if (ta !== tb) return ta ? -1 : 1
    const pa = a.official_pricing?.output_price ?? a.official_pricing?.image_output_price ?? null
    const pb = b.official_pricing?.output_price ?? b.official_pricing?.image_output_price ?? null
    if (pa != null && pb != null && pa !== pb) return pb - pa
    if (pa != null && pb == null) return -1
    if (pa == null && pb != null) return 1
    return b.name.localeCompare(a.name)
  })
})

const effectiveRate = computed(() => props.userRateMultiplier ?? props.rateMultiplier)

function billingMode(m: PlazaModel): BillingMode {
  return (m.pricing?.billing_mode || BILLING_MODE_TOKEN) as BillingMode
}

function billingModeLabel(m: PlazaModel): string {
  return billingMode(m) === BILLING_MODE_IMAGE
    ? t('modelPlaza.table.perImage')
    : t('modelPlaza.table.perRequest')
}

/** 价格统一保底 2 位小数,更长的有效小数原样保留。 */
const MIN_DECIMALS = 2
type PricingPriceField = Extract<keyof UserPricingInterval, keyof UserSupportedModelPricing>

interface PlazaRow {
  model: PlazaModel
  period: PlazaTimePricingPeriod | null
  datePeriod: PlazaTimePricingDatePeriod | null
  upcoming: boolean
  rate: number
  key: string
}

const rows = computed<PlazaRow[]>(() =>
  sortedModels.value.flatMap((model) => {
    const schedule = billingMode(model) === BILLING_MODE_TOKEN ? model.time_pricing : undefined
    const key = `${model.platform}:${model.name}`
    const active = schedule?.active_date_period ?? null
    const dateMultiplier = active?.multiplier ?? 1
    const current: PlazaRow = {
      model, period: null, datePeriod: active, upcoming: false, key,
      rate: effectiveRate.value * dateMultiplier
    }
    const dailyRows = (schedule?.periods ?? []).map<PlazaRow>((period, index) => ({
      model, period, datePeriod: active, upcoming: false, key: `${key}:daily:${index}`,
      rate: effectiveRate.value * (dateMultiplier * period.multiplier)
    }))
    const upcomingRows = (schedule?.upcoming_date_periods ?? []).map<PlazaRow>((datePeriod) => ({
      model, period: null, datePeriod, upcoming: true, key: `${key}:date:${datePeriod.start_at}`,
      rate: effectiveRate.value * datePeriod.multiplier
    }))
    return [current, ...dailyRows, ...upcomingRows]
  })
)

function formatStageRate(rate: number): number {
  return Number(rate.toPrecision(12))
}

function paidPerMillion(value: number | null | undefined, rate: number): string {
  if (value == null) return '-'
  return formatScaled(value * rate, PER_MILLION, MIN_DECIMALS)
}

function groupSellingPricingBadge(m: PlazaModel): string {
  const meta = m.group_selling_pricing
  if (!meta) return ''
  return meta.mode === 'multiplier'
    ? t('modelPlaza.table.groupSellingMultiplierBadge', { multiplier: formatStageRate(meta.rate_multiplier) })
    : t('modelPlaza.table.groupSellingPricingBadge')
}

function groupSellingPricingHint(m: PlazaModel): string {
  const meta = m.group_selling_pricing
  if (!meta) return ''
  const scope = meta.scope === 'rule'
    ? t('modelPlaza.table.groupSellingScopeRule')
    : t('modelPlaza.table.groupSellingScopeModel')
  const rule = meta.rule_name || scope
  return meta.mode === 'multiplier'
    ? t('modelPlaza.table.groupSellingMultiplierHint', {
        rule,
        multiplier: formatStageRate(meta.rate_multiplier),
      })
    : t('modelPlaza.table.groupSellingPricingHint', { rule })
}

function basePriceValue(
  m: PlazaModel,
  field: PricingPriceField,
  tierIndex: number | null
): number | null {
  if (m.group_selling_pricing?.mode !== 'multiplier' || !m.base_pricing) return null
  if (tierIndex != null) {
    const intervals = field === 'per_request_price'
      ? sortByContext((m.base_pricing.intervals ?? []).filter(iv => iv.per_request_price != null))
      : sortByContext(m.base_pricing.intervals ?? []).map(iv => resolveIntervalPrices(iv, m.base_pricing!))
    const interval = intervals[tierIndex]
    const value = interval?.[field]
    return typeof value === 'number' ? value : null
  }
  const value = m.base_pricing[field]
  return typeof value === 'number' ? value : null
}

/** 分组售价倍率生效前、按当前行分组/用户倍率折算的基准价；与实付价相同时返回 null，避免重复展示。 */
function basePriceText(
  m: PlazaModel,
  effective: number | null | undefined,
  field: PricingPriceField,
  tierIndex: number | null,
  rate: number,
  perMillion: boolean
): string | null {
  const base = basePriceValue(m, field, tierIndex)
  if (base == null || effective == null || Math.abs(base - effective) < 1e-15) return null
  return perMillion
    ? formatScaled(base * rate, PER_MILLION, MIN_DECIMALS)
    : formatScaled(base * rate, 1, MIN_DECIMALS)
}

/** 非 token 行的生效倍率，图片和视频可分别覆盖通用倍率。 */
function requestRate(m: PlazaModel): number {
  if (billingMode(m) === BILLING_MODE_VIDEO && props.videoRateIndependent === true) {
    return Math.max(0, props.videoRateMultiplier ?? 1)
  }
  return billingMode(m) === BILLING_MODE_IMAGE && props.imageRateIndependent === true
    ? (props.imageRateMultiplier ?? 1)
    : effectiveRate.value
}

/** 非 token 单价乘该行生效倍率，不换算为每百万 token。 */
function paidRequestPrice(m: PlazaModel, value: number | null | undefined): string {
  if (value == null) return '-'
  return formatScaled(value * requestRate(m), 1, MIN_DECIMALS)
}

/** 非 token 计费的单位后缀:按图片 → “/ 张”,按次 → “/ 次”。 */
function perUnitSuffix(m: PlazaModel): string {
  return billingMode(m) === BILLING_MODE_IMAGE
    ? t('modelPlaza.table.perUnitImage')
    : t('modelPlaza.table.perUnitRequest')
}

function hasMultimodalInput(m: PlazaModel): boolean {
  return m.pricing?.image_input_price != null || m.pricing?.audio_input_price != null
}

function hasMultimodalOutput(m: PlazaModel): boolean {
  return m.pricing?.image_output_price != null || m.pricing?.audio_output_price != null
}

function hasFlatCacheWritePricing(m: PlazaModel): boolean {
  return m.pricing?.cache_write_price != null || m.pricing?.cache_write_1h_price != null || m.pricing?.cache_write_12h_price != null
}

function hasCachePricing(m: PlazaModel): boolean {
  return hasFlatCacheWritePricing(m) || m.pricing?.cache_read_price != null || m.pricing?.image_cache_read_price != null
}

function hasPaidPrice(model: PlazaModel): boolean {
  const pricing = model.pricing
  if (!pricing) return false
  if (billingMode(model) !== BILLING_MODE_TOKEN) {
    return pricing.per_request_price != null || requestIntervals(model).length > 0
  }
  const intervals = pricing.intervals ?? []
  return pricing.input_price != null || pricing.output_price != null ||
    pricing.image_input_price != null || pricing.image_output_price != null ||
    pricing.image_cache_read_price != null ||
    pricing.audio_input_price != null || pricing.audio_output_price != null ||
    hasCachePricing(model) || hasTierCachePricing(intervals) ||
    intervals.some(interval =>
      interval.input_price != null || interval.output_price != null ||
      interval.image_input_price != null || interval.image_output_price != null ||
      interval.image_cache_read_price != null ||
      interval.audio_input_price != null || interval.audio_output_price != null
    )
}

function timePricingRowHint(m: PlazaModel, datePeriod: PlazaTimePricingDatePeriod | null): string {
  const { weekdays_only: weekdaysOnly, timezone } = m.time_pricing ?? {}
  if (datePeriod) {
    const key = weekdaysOnly ? 'modelPlaza.table.datePricingWeekdaysHint' : 'modelPlaza.table.datePricingDailyRowHint'
    return withPeakHint(t(key, { timezone }))
  }
  const key = weekdaysOnly ? 'modelPlaza.table.timePricingRowHintWeekdays' : 'modelPlaza.table.timePricingRowHint'
  return withPeakHint(t(key, { timezone }))
}

function datePricingRowHint(m: PlazaModel, period: PlazaTimePricingDatePeriod, upcoming: boolean): string {
  const key = upcoming ? 'modelPlaza.table.datePricingUpcomingHint' : 'modelPlaza.table.datePricingActiveHint'
  const hint = t(key, { timezone: m.time_pricing?.timezone, multiplier: period.multiplier })
  const dailyHint = m.time_pricing?.periods?.length ? t('modelPlaza.table.datePricingDailyHint') : ''
  return withPeakHint(hint + dailyHint)
}

function withPeakHint(hint: string): string {
  if (!props.peakWindow) return hint
  return hint + t('modelPlaza.table.timePricingRowHintPeak', {
    window: props.peakWindow,
    multiplier: props.peakRateMultiplier ?? 1
  })
}

/** “00:30–08:30”;整分钟的 HH:mm:ss 省略秒。 */
function formatTimeWindow(p: PlazaTimePricingPeriod): string {
  const clock = (v: string) => v.replace(/^(\d{2}:\d{2}):00$/, '$1')
  return `${clock(p.start_time)}–${clock(p.end_time)}`
}

function formatDateWindow(period: PlazaTimePricingDatePeriod): string {
  const start = period.start_at?.replace(/(\d{2}:\d{2}):00$/, '$1')
  const end = period.end_at?.replace(/(\d{2}:\d{2}):00$/, '$1')
  if (start && end) return `${start}–${end}`
  if (start) return t('modelPlaza.table.datePricingFrom', { time: start })
  return t('modelPlaza.table.datePricingUntil', { time: end })
}

/** 上下文档位按下限升序展示(后端已升序,此处兜底)。 */
function sortByContext(intervals: UserPricingInterval[]): UserPricingInterval[] {
  return [...intervals].sort((a, b) => a.min_tokens - b.min_tokens)
}

/** token 模式的阶梯定价(内联进输入/输出/缓存列)。 */
function tokenIntervals(m: PlazaModel): UserPricingInterval[] {
  return sortByContext(m.pricing?.intervals ?? []).map(iv => resolveIntervalPrices(iv, m.pricing!))
}

function hasIntervalCacheWritePricing(iv: UserPricingInterval): boolean {
  return iv.cache_write_price != null || iv.cache_write_1h_price != null || iv.cache_write_12h_price != null
}

function hasIntervalCachePricing(iv: UserPricingInterval): boolean {
  return hasIntervalCacheWritePricing(iv) || iv.cache_read_price != null || iv.image_cache_read_price != null
}

/** 任一档带缓存价才按档渲染缓存列;否则沿用平价的写入/读取行。 */
function hasTierCachePricing(intervals: UserPricingInterval[]): boolean {
  return intervals.some((iv) =>
    hasIntervalCachePricing(iv) ||
    iv.cache_write_multiplier != null || iv.cache_read_multiplier != null
  )
}

/** 档位说明:整单按档计价,或(平台旧规则)仅超出部分按档计价。 */
function tierHint(m: PlazaModel): string {
  return m.long_context_basis === 'marginal'
    ? t('modelPlaza.table.tierHintMarginal')
    : t('modelPlaza.table.tierHint')
}


/** 按次/按图模式的阶梯定价(仅保留配了按次价的档位)。 */
function requestIntervals(m: PlazaModel): UserPricingInterval[] {
  return sortByContext((m.pricing?.intervals ?? []).filter((iv) => iv.per_request_price != null))
}

/**
 * 档位标签:优先后端/管理员给出的 tier_label,否则按区间生成统一形态——
 * 有上限为「≤上限」,末档为「>下限」;档位升序排列,相邻的 ≤100K / ≤200K 即表示 (100K,200K]。
 */
function tierLabel(iv: UserPricingInterval): string {
  if (iv.tier_label) return iv.tier_label
  const { min_tokens: min, max_tokens: max } = iv
  return max == null ? `>${formatTokenCount(min)}` : `≤${formatTokenCount(max)}`
}

function formatTokenCount(n: number): string {
  if (n >= 1_000_000) return `${trimZero(n / 1_000_000)}M`
  if (n >= 1_000) return `${trimZero(n / 1_000)}K`
  return String(n)
}

function trimZero(n: number): string {
  return String(Math.round(n * 100) / 100)
}
</script>

<style scoped>
/* 实付分区配色统一从 --plaza-accent(平台主色)派生,新增平台无需扩展样式 */
.plaza-pricing-table {
  --pz-title: color-mix(in srgb, var(--plaza-accent) 88%, black);
  --pz-bg: color-mix(in srgb, var(--plaza-accent) 7%, transparent);
  --pz-bg-hover: color-mix(in srgb, var(--plaza-accent) 13%, transparent);
}

.dark .plaza-pricing-table {
  --pz-title: color-mix(in srgb, var(--plaza-accent) 70%, white);
  --pz-bg: color-mix(in srgb, var(--plaza-accent) 6%, transparent);
  --pz-bg-hover: color-mix(in srgb, var(--plaza-accent) 10%, transparent);
}

.pz-bg,
.pz-cell {
  background-color: var(--pz-bg);
}

.pz-cell {
  transition: background-color 150ms cubic-bezier(0.4, 0, 0.2, 1);
}

tbody tr:hover .pz-cell {
  background-color: var(--pz-bg-hover);
}

.pz-title {
  /* color-mix 不可用的老浏览器回退为平台原色 */
  color: var(--plaza-accent);
  color: var(--pz-title);
  border-color: color-mix(in srgb, var(--pz-title) 30%, transparent);
}

.pz-unit {
  color: color-mix(in srgb, var(--pz-title) 62%, transparent);
}
</style>
