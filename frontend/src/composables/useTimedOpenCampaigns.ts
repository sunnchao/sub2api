import { onMounted, ref } from 'vue'
import { useEventListener, useIntervalFn, useTimestamp } from '@vueuse/core'
import { getUserTimedOpenCampaigns, type UserTimedOpenItem } from '@/api/benefits'

export function useTimedOpenCampaigns(onError?: () => void) {
  const items = ref<UserTimedOpenItem[]>([])
  const loading = ref(true)
  const error = ref(false)
  const nowMs = useTimestamp({ interval: 1000 })
  let requestId = 0
  let pending = false

  async function load(background: boolean) {
    const id = ++requestId
    pending = true
    if (!background) {
      loading.value = true
      error.value = false
    }
    try {
      const list = await getUserTimedOpenCampaigns()
      if (id !== requestId) return
      items.value = list || []
      error.value = false
    } catch {
      if (id !== requestId) return
      error.value = true
      if (!background) onError?.()
    } finally {
      if (id === requestId) {
        loading.value = false
        pending = false
      }
    }
  }

  // The local countdown cannot detect republished rules or a blind-box opening.
  // Keep the cards visible and let an explicit refresh supersede a slow poll.
  function refreshVisible() {
    if (!document.hidden && !pending) void load(true)
  }
  const reload = () => load(false)
  onMounted(reload)
  useIntervalFn(() => {
    if (items.value.length) refreshVisible()
  }, 30_000)
  useEventListener(document, 'visibilitychange', refreshVisible)

  return { items, nowMs, loading, error, reload }
}
