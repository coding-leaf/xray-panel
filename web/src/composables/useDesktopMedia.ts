import { ref, onMounted, onUnmounted } from 'vue'

export const DEFAULT_DESKTOP_MEDIA_QUERY = '(min-width: 768px)'

export function useDesktopMedia(query = DEFAULT_DESKTOP_MEDIA_QUERY) {
  const isDesktop = ref(
    typeof window !== 'undefined' && typeof window.matchMedia === 'function'
      ? window.matchMedia(query).matches
      : true
  )

  let mediaQueryList: MediaQueryList | null = null

  const handleMediaChange = (e: MediaQueryListEvent) => {
    isDesktop.value = e.matches
  }

  onMounted(() => {
    if (typeof window !== 'undefined' && typeof window.matchMedia === 'function') {
      mediaQueryList = window.matchMedia(query)
      isDesktop.value = mediaQueryList.matches
      if (typeof mediaQueryList.addEventListener === 'function') {
        mediaQueryList.addEventListener('change', handleMediaChange)
      } else if (typeof (mediaQueryList as any).addListener === 'function') {
        ;(mediaQueryList as any).addListener(handleMediaChange)
      }
    }
  })

  onUnmounted(() => {
    if (mediaQueryList) {
      if (typeof mediaQueryList.removeEventListener === 'function') {
        mediaQueryList.removeEventListener('change', handleMediaChange)
      } else if (typeof (mediaQueryList as any).removeListener === 'function') {
        ;(mediaQueryList as any).removeListener(handleMediaChange)
      }
      mediaQueryList = null
    }
  })

  return {
    isDesktop,
  }
}
