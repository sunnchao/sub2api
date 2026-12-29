<template>
  <span class="inline-flex shrink-0 items-center justify-center overflow-hidden rounded-full bg-primary-100 text-xs font-semibold text-primary-700 dark:bg-primary-900/30 dark:text-primary-300" aria-hidden="true">
    <img v-if="!failed && image" :src="image" alt="" referrerpolicy="no-referrer" class="h-full w-full object-contain" @error="failed = true" />
    <template v-else>{{ name.charAt(0).toUpperCase() || 'C' }}</template>
  </span>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { buildApiUrl } from '@/api/url'

const props = defineProps<{ name: string; preview?: string }>()
const image = computed(() => props.preview ?? buildApiUrl('/auth/oauth/newapi/logo'))
const failed = ref(false)
watch(image, () => { failed.value = false })
</script>
