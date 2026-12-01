import { computed, onUnmounted, ref, shallowRef, toValue, watch, type MaybeRefOrGetter } from 'vue'
import channelsAPI, {
  type ModelPricingStatusItem,
  type ModelPricingStatusQueryItem
} from '@/api/admin/channels'

const maxModelsPerRequest = 500

export interface UseModelPricingStatusOptions {
  enabled?: MaybeRefOrGetter<boolean>
  platform: MaybeRefOrGetter<string | undefined>
  groupIds?: MaybeRefOrGetter<number[] | undefined>
  items: MaybeRefOrGetter<ModelPricingStatusQueryItem[]>
  debounceMs?: number
}

export function normalizePricingLookupKey(model: string): string {
  return model.trim().toLowerCase()
}

export function findModelPricingStatus(
  statuses: Record<string, ModelPricingStatusItem> | undefined,
  model: string
): ModelPricingStatusItem | undefined {
  const key = normalizePricingLookupKey(model)
  return statuses && Object.prototype.hasOwnProperty.call(statuses, key) ? statuses[key] : undefined
}

export function useModelPricingStatus(options: UseModelPricingStatusOptions) {
  const statusMap = shallowRef<Record<string, ModelPricingStatusItem>>({})
  const loading = ref(false)
  const lookupFailed = ref(false)
  const debounceMs = options.debounceMs ?? 150

  let timer: ReturnType<typeof setTimeout> | null = null
  let requestVersion = 0

  const normalizedQuery = computed(() => {
    const enabled = options.enabled == null ? true : Boolean(toValue(options.enabled))
    if (!enabled) {
      return { platform: '', groupIds: [] as number[], items: [] as ModelPricingStatusQueryItem[], signature: '' }
    }

    const platform = (toValue(options.platform) ?? '').trim()
    const groupIds = Array.from(new Set(toValue(options.groupIds) ?? [])).sort((a, b) => a - b)
    const seen = new Set<string>()
    const items: ModelPricingStatusQueryItem[] = []
    for (const raw of toValue(options.items) ?? []) {
      const model = raw.model.trim()
      if (!model || model.includes('*')) continue
      const key = normalizePricingLookupKey(model)
      if (seen.has(key)) continue
      const targetModel = raw.target_model?.trim()
      if (raw.target_model != null && (!targetModel || targetModel.includes('*'))) continue
      seen.add(key)
      items.push(targetModel ? { model, target_model: targetModel } : { model })
    }

    const signature = items.length === 0
      ? ''
      : JSON.stringify({ p: platform, g: groupIds, m: items })
    return { platform, groupIds, items, signature }
  })

  function clearTimer() {
    if (timer != null) {
      clearTimeout(timer)
      timer = null
    }
  }

  async function runLookup(
    version: number,
    platform: string,
    groupIds: number[],
    items: ModelPricingStatusQueryItem[]
  ) {
    try {
      const next = new Map<string, ModelPricingStatusItem>()
      for (let offset = 0; offset < items.length; offset += maxModelsPerRequest) {
        const result = await channelsAPI.checkModelsPricingStatus({
          platform: platform || undefined,
          group_ids: groupIds,
          models: items.slice(offset, offset + maxModelsPerRequest)
        })
        if (version !== requestVersion) return
        for (const item of result) {
          next.set(normalizePricingLookupKey(item.model), item)
        }
      }
      statusMap.value = Object.fromEntries(next)
    } catch {
      if (version !== requestVersion) return
      lookupFailed.value = true
    } finally {
      if (version === requestVersion) {
        loading.value = false
      }
    }
  }

  watch(
    () => normalizedQuery.value.signature,
    (signature) => {
      clearTimer()
      requestVersion += 1
      const currentVersion = requestVersion
      statusMap.value = {}
      lookupFailed.value = false
      loading.value = Boolean(signature)
      if (!signature) return
      const { platform, groupIds, items } = normalizedQuery.value
      if (debounceMs <= 0) {
        void runLookup(currentVersion, platform, groupIds, items)
        return
      }
      timer = setTimeout(() => {
        timer = null
        void runLookup(currentVersion, platform, groupIds, items)
      }, debounceMs)
    },
    { immediate: true }
  )

  onUnmounted(() => {
    clearTimer()
    requestVersion += 1
  })

  function getStatus(model: string): ModelPricingStatusItem | undefined {
    return findModelPricingStatus(statusMap.value, model)
  }

  const missingModels = computed(() => {
    const list: string[] = []
    for (const item of normalizedQuery.value.items) {
      const status = getStatus(item.model)
      if (status && !status.configured) {
        list.push(item.model)
      }
    }
    return list
  })

  return {
    statusByModel: statusMap,
    checkedModels: computed(() => normalizedQuery.value.items.map(item => item.model)),
    loading,
    lookupFailed,
    missingModels,
    getStatus
  }
}
