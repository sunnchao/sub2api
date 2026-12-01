<template>
  <div v-if="checkedModels.length > 0 && !loading && !lookupFailed" class="mt-2">
    <div
      v-if="missingModels.length > 0"
      data-testid="model-pricing-missing-banner"
      role="status"
      class="rounded-lg border border-amber-200 bg-amber-50 px-3 py-2 text-xs text-amber-800 dark:border-amber-800/50 dark:bg-amber-900/20 dark:text-amber-200"
    >
      <p class="flex items-start gap-1.5 font-medium">
        <Icon name="exclamationTriangle" size="xs" class="mt-0.5 h-3.5 w-3.5 shrink-0" />
        <span>
          {{ t('admin.accounts.modelPricingStatus.missingTitle', { count: missingModels.length }) }}
        </span>
      </p>
      <p class="mt-1 pl-5 text-amber-700/90 dark:text-amber-300/90">
        {{ t('admin.accounts.modelPricingStatus.missingHint') }}
      </p>
    </div>
    <p
      v-else-if="resolvedCount === checkedModels.length"
      data-testid="model-pricing-all-configured"
      class="text-xs text-emerald-600 dark:text-emerald-400"
    >
      {{ t('admin.accounts.modelPricingStatus.allConfigured', { count: checkedModels.length }) }}
    </p>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import type { ModelPricingStatusItem } from '@/api/admin/channels'
import { findModelPricingStatus, normalizePricingLookupKey } from '@/composables/useModelPricingStatus'

const props = defineProps<{
  models: string[]
  statusByModel?: Record<string, ModelPricingStatusItem>
  loading?: boolean
  lookupFailed?: boolean
}>()

const { t } = useI18n()

const checkedModels = computed(() => {
  const seen = new Set<string>()
  const out: string[] = []
  for (const raw of props.models) {
    const m = raw.trim()
    if (!m || m.includes('*')) continue
    const key = normalizePricingLookupKey(m)
    if (seen.has(key)) continue
    seen.add(key)
    out.push(m)
  }
  return out
})

const resolvedModels = computed(() =>
  checkedModels.value
    .map(model => findModelPricingStatus(props.statusByModel, model))
    .filter((status): status is ModelPricingStatusItem => status != null)
)
const resolvedCount = computed(() => resolvedModels.value.length)
const missingModels = computed(() => resolvedModels.value.filter(status => !status.configured))
</script>
