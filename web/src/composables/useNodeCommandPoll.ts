import { getCurrentInstance, onUnmounted, ref } from 'vue'
import { getNodeCommandStatus, type NodeCommandSnapshot } from '../api/nodes'

export interface UseNodeCommandPollOptions {
  intervalMs?: number
  isTargetValid?: (nodeId: number) => boolean
}

export interface StartNodeCommandPollParams {
  nodeId: number
  commandId: string
  reqSeq?: number
  onProgress?: (snap: NodeCommandSnapshot) => void
  onSucceeded: (snap: NodeCommandSnapshot) => void
  onFailed: (snap: NodeCommandSnapshot) => void
  onError?: (err: unknown, commandId: string) => void
}

export function useNodeCommandPoll(options: UseNodeCommandPollOptions = {}) {
  const intervalMs = options.intervalMs ?? 2000
  const polling = ref(false)

  let timer: ReturnType<typeof setInterval> | null = null
  let inFlight = false
  let reqSeq = 0
  let unmounted = false

  const stopPoll = () => {
    if (timer) {
      clearInterval(timer)
      timer = null
    }
    inFlight = false
    polling.value = false
  }

  const nextSeq = () => {
    stopPoll()
    reqSeq += 1
    return reqSeq
  }

  const isStale = (seq: number, nodeId?: number) => {
    if (unmounted || seq !== reqSeq) return true
    if (nodeId !== undefined && options.isTargetValid && !options.isTargetValid(nodeId)) {
      return true
    }
    return false
  }

  const cancel = () => {
    stopPoll()
    reqSeq += 1
  }

  const startPoll = (params: StartNodeCommandPollParams) => {
    stopPoll()
    const activeSeq = params.reqSeq ?? ++reqSeq
    polling.value = true

    const pollOnce = async () => {
      if (isStale(activeSeq, params.nodeId)) {
        stopPoll()
        return
      }
      if (inFlight) return
      inFlight = true
      try {
        const snap = await getNodeCommandStatus(params.nodeId, params.commandId)
        if (isStale(activeSeq, params.nodeId)) return

        if (snap.status === 'queued' || snap.status === 'dispatched') {
          params.onProgress?.(snap)
          return
        }

        stopPoll()
        if (snap.status === 'succeeded') {
          params.onSucceeded(snap)
          return
        }
        params.onFailed(snap)
      } catch (err) {
        if (isStale(activeSeq, params.nodeId)) return
        stopPoll()
        params.onError?.(err, params.commandId)
      } finally {
        inFlight = false
      }
    }

    timer = setInterval(() => {
      void pollOnce()
    }, intervalMs)
  }

  if (getCurrentInstance()) {
    onUnmounted(() => {
      unmounted = true
      cancel()
    })
  }

  return {
    polling,
    nextSeq,
    isStale,
    startPoll,
    stopPoll,
    cancel,
  }
}
