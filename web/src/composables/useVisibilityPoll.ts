import {
  getCurrentInstance,
  onActivated,
  onDeactivated,
  onUnmounted,
  readonly,
  ref,
  type Ref,
} from 'vue'

export interface UseVisibilityPollOptions {
  intervalMs: number
  canRun?: () => boolean
  runOnVisible?: boolean
  keepAlive?: boolean
}

export interface VisibilityPollControls {
  start: (options?: { immediate?: boolean }) => void
  stop: () => void
  triggerNow: () => Promise<void>
  isActive: Readonly<Ref<boolean>>
}

export function useVisibilityPoll(
  task: (fromTimer: boolean) => void | Promise<void>,
  options: UseVisibilityPollOptions
): VisibilityPollControls {
  const runOnVisible = options.runOnVisible ?? true
  const handleKeepAlive = options.keepAlive ?? true

  const isActive = ref(false)
  let desiredActive = false
  let deactivated = false
  let inFlight = false
  let timer: ReturnType<typeof setInterval> | null = null
  let visibilityBound = false

  const isDocumentHidden = () => typeof document !== 'undefined' && document.hidden

  const shouldTimerRun = () => desiredActive && !deactivated && !isDocumentHidden()

  const clearTimer = () => {
    if (timer) {
      clearInterval(timer)
      timer = null
    }
  }

  const runTick = async (fromTimer: boolean) => {
    if (inFlight) return
    if (fromTimer && !shouldTimerRun()) return
    if (options.canRun && !options.canRun()) return
    inFlight = true
    try {
      await task(fromTimer)
    } finally {
      inFlight = false
    }
  }

  const ensureTimer = () => {
    if (timer || !shouldTimerRun()) return
    timer = setInterval(() => {
      void runTick(true)
    }, options.intervalMs)
  }

  const handleVisibilityChange = () => {
    if (!desiredActive || deactivated) {
      clearTimer()
      return
    }
    if (isDocumentHidden()) {
      clearTimer()
    } else {
      if (runOnVisible) {
        void runTick(true)
      }
      ensureTimer()
    }
  }

  const bindVisibility = () => {
    if (!visibilityBound && typeof document !== 'undefined') {
      document.addEventListener('visibilitychange', handleVisibilityChange)
      visibilityBound = true
    }
  }

  const unbindVisibility = () => {
    if (visibilityBound && typeof document !== 'undefined') {
      document.removeEventListener('visibilitychange', handleVisibilityChange)
      visibilityBound = false
    }
  }

  const start = (startOptions?: { immediate?: boolean }) => {
    desiredActive = true
    isActive.value = !deactivated
    if (deactivated) return
    bindVisibility()
    if (startOptions?.immediate && !isDocumentHidden()) {
      void runTick(false)
    }
    ensureTimer()
  }

  const stop = () => {
    desiredActive = false
    isActive.value = false
    clearTimer()
    unbindVisibility()
  }

  const triggerNow = async () => {
    await runTick(false)
  }

  if (getCurrentInstance()) {
    if (handleKeepAlive) {
      onActivated(() => {
        if (!deactivated) return
        deactivated = false
        if (desiredActive) {
          isActive.value = true
          bindVisibility()
          if (runOnVisible && !isDocumentHidden()) {
            void runTick(true)
          }
          ensureTimer()
        }
      })

      onDeactivated(() => {
        deactivated = true
        isActive.value = false
        clearTimer()
        unbindVisibility()
      })
    }

    onUnmounted(() => {
      stop()
    })
  }

  return {
    start,
    stop,
    triggerNow,
    isActive: readonly(isActive),
  }
}
