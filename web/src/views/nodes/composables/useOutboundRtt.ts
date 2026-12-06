import { computed, ref, shallowRef, type Ref } from 'vue'
import {
  getNodeOutboundRtt,
  triggerNodeOutboundProbe,
  type NodeCommandSnapshot,
  type NodeOutboundRTTResponse,
  type OutboundProbeResult,
} from '../../../api/nodes'
import { useNodeCommandPoll } from '../../../composables/useNodeCommandPoll'
import { getErrorMessage } from '../../../utils/error'
import { toast } from '../../../utils/toast'

export function useOutboundRtt(nodeIdRef: Ref<number | null>) {
  const loadingRtt = ref(false)
  const probingRtt = ref(false)
  const rttResponse = shallowRef<NodeOutboundRTTResponse | null>(null)
  const rttError = ref('')

  let loadSeq = 0

  const rttPoll = useNodeCommandPoll({
    intervalMs: 1500,
    isTargetValid: (id) => nodeIdRef.value === id,
  })

  const rttResults = computed<OutboundProbeResult[]>(() =>
    Array.isArray(rttResponse.value?.results) ? rttResponse.value.results : []
  )

  const rttByTag = computed<Record<string, OutboundProbeResult>>(() => {
    const map: Record<string, OutboundProbeResult> = {}
    for (const item of rttResults.value) {
      if (item?.tag) {
        map[item.tag] = item
      }
    }
    return map
  })

  const resetRttState = () => {
    loadSeq += 1
    rttPoll.cancel()
    loadingRtt.value = false
    probingRtt.value = false
    rttResponse.value = null
    rttError.value = ''
  }

  const startProbePoll = (
    targetNodeId: number,
    commandId: string,
    reqSeq: number,
    notifyResult: boolean
  ) => {
    probingRtt.value = true
    rttPoll.startPoll({
      nodeId: targetNodeId,
      commandId,
      reqSeq,
      onProgress: (snap) => {
        const prev = rttResponse.value
        rttResponse.value = {
          nodeId: targetNodeId,
          cached: prev?.cached ?? false,
          pending: true,
          commandId: snap.id,
          status: snap.status,
          probedAt: prev?.probedAt || '',
          results: Array.isArray(prev?.results) ? prev.results : [],
        }
      },
      onSucceeded: async (snap: NodeCommandSnapshot) => {
        probingRtt.value = false
        rttError.value = ''
        if (Array.isArray(snap.probeResults)) {
          rttResponse.value = {
            nodeId: targetNodeId,
            cached: false,
            pending: false,
            commandId: snap.id,
            status: 'succeeded',
            probedAt: snap.updatedAt || new Date().toISOString(),
            results: snap.probeResults,
          }
        }
        try {
          const fresh = await getNodeOutboundRtt(targetNodeId)
          if (!rttPoll.isStale(reqSeq, targetNodeId) && fresh) {
            rttResponse.value = fresh
          }
        } catch {
          // Keep results already received from command snapshot
        }
        if (notifyResult) {
          const count = rttResults.value.length
          toast.success(
            count > 0 ? `出站延迟探测完成，共 ${count} 条链路` : '当前节点暂无外部代理出站'
          )
        }
      },
      onFailed: (snap) => {
        probingRtt.value = false
        const errMsg =
          snap.error ||
          (snap.status === 'expired'
            ? '延迟探测指令已超时过期，请重试'
            : '远端节点出站延迟探测失败')
        rttError.value = errMsg
        if (notifyResult) {
          toast.error('出站延迟探测失败：' + errMsg)
        }
      },
      onError: (err) => {
        probingRtt.value = false
        const errMsg = getErrorMessage(err, '查询探测状态失败')
        rttError.value = errMsg
        if (notifyResult) {
          toast.error('出站延迟探测失败：' + errMsg)
        }
      },
    })
  }

  const loadCachedRtt = async (explicitNodeId?: number) => {
    const targetNodeId = explicitNodeId ?? nodeIdRef.value
    if (targetNodeId === null || targetNodeId < 0) return

    const seq = ++loadSeq
    rttPoll.cancel()
    loadingRtt.value = true
    probingRtt.value = false
    rttError.value = ''

    try {
      const res = await getNodeOutboundRtt(targetNodeId)
      if (seq !== loadSeq || nodeIdRef.value !== targetNodeId) return
      rttResponse.value = res
      if (res?.pending && res.commandId && targetNodeId > 0) {
        const pollSeq = rttPoll.nextSeq()
        startProbePoll(targetNodeId, res.commandId, pollSeq, false)
      }
    } catch (err) {
      if (seq !== loadSeq || nodeIdRef.value !== targetNodeId) return
      rttResponse.value = null
      rttError.value = getErrorMessage(err, '获取出站延迟缓存失败')
    } finally {
      if (seq === loadSeq) {
        loadingRtt.value = false
      }
    }
  }

  const probeOutboundRtt = async (explicitNodeId?: number) => {
    const targetNodeId = explicitNodeId ?? nodeIdRef.value
    if (targetNodeId === null || targetNodeId < 0 || probingRtt.value) return

    const reqSeq = rttPoll.nextSeq()
    probingRtt.value = true
    rttError.value = ''

    try {
      const res = await triggerNodeOutboundProbe(targetNodeId)
      if (rttPoll.isStale(reqSeq, targetNodeId)) return
      rttResponse.value = res

      if (res?.pending && res.commandId && targetNodeId > 0) {
        startProbePoll(targetNodeId, res.commandId, reqSeq, true)
        return
      }

      probingRtt.value = false
      const count = Array.isArray(res?.results) ? res.results.length : 0
      toast.success(
        count > 0 ? `出站延迟探测完成，共 ${count} 条链路` : '当前节点暂无外部或中转代理出站'
      )
    } catch (err) {
      if (rttPoll.isStale(reqSeq, targetNodeId)) return
      probingRtt.value = false
      const errMsg = getErrorMessage(err, '请求失败')
      rttError.value = errMsg
      toast.error('出站延迟探测失败：' + errMsg)
    }
  }

  return {
    loadingRtt,
    probingRtt,
    rttResponse,
    rttResults,
    rttByTag,
    rttError,
    resetRttState,
    loadCachedRtt,
    probeOutboundRtt,
  }
}
