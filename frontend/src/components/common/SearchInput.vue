<template>
  <div class="relative w-full">
    <div class="pointer-events-none absolute inset-y-0 left-0 flex items-center pl-3">
      <Icon :name="icon" size="md" class="text-gray-400" />
    </div>
    <input
      v-model="searchValue"
      type="text"
      :class="['input pl-10', clearable && modelValue ? 'pr-10' : '']"
      :placeholder="placeholder"
    />
    <button
      v-if="clearable && modelValue"
      type="button"
      class="absolute inset-y-0 right-0 flex items-center pr-3 text-gray-400 transition-colors hover:text-gray-600 dark:hover:text-gray-200"
      :aria-label="clearLabel"
      :title="clearLabel"
      @click="clear"
    >
      <Icon name="x" size="sm" />
    </button>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useDebounceFn } from '@vueuse/core'
import Icon from '@/components/icons/Icon.vue'

const props = withDefaults(defineProps<{
  modelValue: string
  placeholder?: string
  debounceMs?: number
  icon?: InstanceType<typeof Icon>['$props']['name']
  clearable?: boolean
  clearLabel?: string
}>(), {
  placeholder: 'Search...',
  debounceMs: 300,
  icon: 'search',
  clearable: false,
  clearLabel: 'Clear'
})

const emit = defineEmits<{
  (e: 'update:modelValue', value: string): void
  (e: 'search', value: string): void
}>()

let searchEpoch = 0

const debouncedEmitSearch = useDebounceFn((value: string, epoch: number) => {
  if (epoch !== searchEpoch) return
  emit('search', value)
}, props.debounceMs)

const searchValue = computed({
  get: () => props.modelValue,
  set: (value: string) => {
    emit('update:modelValue', value)
    searchEpoch += 1
    debouncedEmitSearch(value, searchEpoch)
  }
})

const clear = () => {
  searchEpoch += 1
  emit('update:modelValue', '')
  emit('search', '')
}
</script>
