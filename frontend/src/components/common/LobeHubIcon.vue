<template>
  <component
    :is="resolved.component"
    v-if="resolved?.component"
    :size="size"
    :class="svgClass"
    aria-hidden="true"
    data-testid="platform-icon-lobehub"
  />
  <img
    v-else-if="activeCdnUrl"
    :src="activeCdnUrl"
    :alt="alt"
    :class="imgClass"
    referrerpolicy="no-referrer"
    data-testid="platform-icon-lobehub-cdn"
    @error="handleCdnError"
  />
</template>

<script setup lang="ts">
import { computed, ref, shallowRef, watch } from 'vue'
import {
  getLoadedLobeHubRegistry,
  isValidLobeHubIconName,
  loadLobeHubIcons,
  resolveLobeHubIcon,
  type LobeHubIconRegistry,
  type ResolvedLobeHubIcon
} from '@/utils/lobeIcons'

interface Props {
  /** LobeHub 图标名（如 SiliconCloud、open-router、DeepSeek:mono）。 */
  name: string
  /** 图标像素尺寸或 CSS 尺寸（默认 1em，配合外层尺寸类使用）。 */
  size?: number | string
  /** SVG 附加样式类。 */
  svgClass?: string
  /** CDN 兜底图片的附加样式类。 */
  imgClass?: string
  /** 图片 alt 文本。 */
  alt?: string
}

const props = withDefaults(defineProps<Props>(), {
  size: '1em',
  svgClass: '',
  imgClass: 'rounded object-contain',
  alt: ''
})

const emit = defineEmits<{
  (e: 'error'): void
  (e: 'resolved', info: ResolvedLobeHubIcon | null): void
}>()

const registry = shallowRef<LobeHubIconRegistry | null>(getLoadedLobeHubRegistry())
const cdnIndex = ref(0)
const loadFailed = ref(false)

async function ensureRegistry() {
  if (registry.value) return
  try {
    registry.value = await loadLobeHubIcons()
  } catch {
    loadFailed.value = true
    emit('error')
  }
}

const resolved = computed<ResolvedLobeHubIcon | null>(() => {
  if (!props.name || !registry.value) return null
  return resolveLobeHubIcon(registry.value, props.name)
})

const activeCdnUrl = computed(() => {
  const current = resolved.value
  if (!current || current.component || loadFailed.value) return ''
  return current.cdnCandidates[cdnIndex.value] ?? ''
})

watch(
  () => props.name,
  name => {
    cdnIndex.value = 0
    loadFailed.value = false
    if (!isValidLobeHubIconName(name)) {
      emit('resolved', null)
      emit('error')
      return
    }
    if (!registry.value) {
      void ensureRegistry()
    }
  },
  { immediate: true }
)

watch(
  resolved,
  info => {
    if (!registry.value) return
    emit('resolved', info)
    if (!info || (!info.component && info.cdnCandidates.length === 0)) {
      loadFailed.value = true
      emit('error')
    }
  },
  { immediate: true }
)

function handleCdnError() {
  const candidates = resolved.value?.cdnCandidates ?? []
  if (cdnIndex.value + 1 < candidates.length) {
    cdnIndex.value += 1
    return
  }
  loadFailed.value = true
  emit('error')
}
</script>
