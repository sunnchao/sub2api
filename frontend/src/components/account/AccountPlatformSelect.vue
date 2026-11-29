<template>
  <Select
    :id="id"
    :aria-label="t('admin.accounts.platform')"
    :model-value="modelValue"
    :options="options"
    :disabled="disabled"
    searchable
    @update:model-value="selectPlatform"
  >
    <template #selected="{ option }">
      <span v-if="option" class="inline-flex min-w-0 items-center gap-2">
        <PlatformIcon :platform="String(option.value)" size="sm" class="shrink-0" aria-hidden="true" />
        <span class="truncate">{{ option.label }}</span>
      </span>
    </template>
    <template #option="{ option, selected }">
      <PlatformIcon v-if="option.kind !== 'group'" :platform="option.value" size="sm" class="shrink-0" aria-hidden="true" />
      <span class="select-option-label">{{ option.label }}</span>
      <Icon v-if="selected" name="check" size="sm" class="shrink-0 text-primary-500" aria-hidden="true" />
    </template>
  </Select>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import PlatformIcon from '@/components/common/PlatformIcon.vue'
import Select, { type SelectOption } from '@/components/common/Select.vue'
import { getPlatformSpec, listEnabledPlatforms } from '@/constants/platformCatalog'

const props = defineProps<{
  id: string
  modelValue: string
  apiKeyOnly?: boolean
  disabled?: boolean
}>()

const emit = defineEmits<{ 'update:modelValue': [platform: string] }>()
const { t } = useI18n()

const options = computed(() => {
  const platforms = listEnabledPlatforms().filter(platform => !props.apiKeyOnly || platform.id !== 'antigravity')
  const groups: Record<string, SelectOption[]> = { major: [], domestic: [], aggregators: [], custom: [] }
  for (const platform of platforms) {
    const group = platform.custom ? 'custom'
      : platform.cn_provider || platform.id === 'qwen' ? 'domestic'
      : platform.multi_protocol ? 'aggregators' : 'major'
    groups[group].push({ value: platform.id, label: platform.display_name, description: platform.id })
  }
  if (props.modelValue && !platforms.some(platform => platform.id === props.modelValue)) {
    const current = getPlatformSpec(props.modelValue)
    groups.custom.unshift({
      value: props.modelValue,
      label: current?.display_name ?? props.modelValue,
      description: props.modelValue,
      disabled: true
    })
  }
  return Object.entries(groups).flatMap(([key, items]) => items.length ? [
    { value: `group:${key}`, label: t(`admin.accounts.platformGroups.${key}`), kind: 'group', disabled: true },
    ...items
  ] : [])
})

function selectPlatform(value: string | number | boolean | null) {
  if (typeof value === 'string') emit('update:modelValue', value)
}
</script>
