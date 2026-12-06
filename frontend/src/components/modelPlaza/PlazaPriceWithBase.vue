<template>
  <span class="inline-flex flex-wrap items-baseline gap-1">
    <span
      v-if="base"
      class="plaza-base-price font-normal text-gray-400 line-through decoration-gray-400/70 dark:text-dark-500 dark:decoration-dark-500/70"
      :title="baseHint"
    >{{ base }}</span>
    <span>{{ effective }}</span>
  </span>
</template>

<script setup lang="ts">
withDefaults(defineProps<{
  effective: string
  base?: string | null
  baseHint?: string
}>(), {
  base: null,
  baseHint: ''
})
</script>
