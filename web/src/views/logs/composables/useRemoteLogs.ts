import { computed, ref, shallowRef, watch, type Ref } from 'vue'
import api, { type RemoteLogResponse } from '../../../api'
import { useNodeCommandPoll } from '../../../composables/useNodeCommandPoll'
import { copyText } from '../../../utils/clipboard'
import { toast } from '../../../utils/toast'

export function highlightLogLine(line: string): string {
  const lower = line.toLowerCase()
  if (lower.includes('warn') || lower.includes('[warning]')) return 'text-amber-300 bg-amber-500/5'
  if (
    lower.includes('error') ||
    lower.includes('[error]') ||
    lower.includes('failed') ||
    lower.includes('rejected')
  ) {
    return 'text-rose-300 bg-rose-500/10 font-bold'
  }
  if (lower.includes('accepted')) return 'text-emerald-300'
  if (lower.includes('warp')) return 'text-cyan-300'
  if (lower.includes('doh')) return 'text-indigo-300'
  return 'text-gray-300'
}

export function withStableKeys<T extends Record<string, any>>(
  items: T[],
  getBaseKey: (item: T) => string
): (T & { _rowKey: string })[] {
  const counts = new Map<string, number>()
  return items.map((item) => {
    const base = getBaseKey(item)
    const seq = counts.get(base) || 0
    counts.set(base, seq + 1)
    return { ...item, _rowKey: `${base}#${seq}` }
  })
}

export function parseQueryNodeId(raw: unknown): number | null {
  const val = Array.isArray(raw) ? raw[0] : raw
  if (typeof val !== 'string') return null
  const trimmed = val.trim()
  if (!/^\d+$/.test(trimmed)) return null
  const parsed = Number(trimmed)
  return Number.isInteger(parsed) && parsed >= 0 ? parsed : null
}

export function useRemoteLogs(effectiveNodeId: Ref<number>) {
  const remoteService = ref<'xray' | 'xray-agent'>('xray')
  const remoteLines = ref<number>(100)
  const remoteLoading = ref(false)
  const remoteError = ref('')
  const remoteKeyword = ref('')
  const remoteSortOrder = ref<'asc' | 'desc'>('asc')
  const remoteLogResult = shallowRef<RemoteLogResponse | null>(null)

  const commandPoll = useNodeCommandPoll({
    intervalMs: 2000,
    isTargetValid: (nodeId) => effectiveNodeId.value === nodeId,
  })

  const resetRemoteState = () => {
    commandPoll.cancel()
    remoteLoading.value = false
    remoteLogResult.value = null
    remoteError.value = ''
  }

  const fetchRemoteLogs = async () => {
    const nodeId = effectiveNodeId.value
    if (nodeId <= 0) return

    const reqSeq = commandPoll.nextSeq()
    remoteLoading.value = true
    remoteError.value = ''

    try {
      const params = new URLSearchParams()
      params.append('nodeId', String(nodeId))
      params.append('service', remoteService.value)
      params.append('lines', String(remoteLines.value))
      params.append('refresh', 'true')

      const res = await api.get<RemoteLogResponse>(`/logs?${params.toString()}`)
      if (commandPoll.isStale(reqSeq, nodeId)) return

      remoteLogResult.value = res || null
      if (res?.error) {
        remoteError.value = res.error
      } else if (res?.pending && res.commandId) {
        commandPoll.startPoll({
          nodeId,
          commandId: res.commandId,
          reqSeq,
          onProgress: (snap) => {
            remoteLogResult.value = {
              nodeId,
              service: remoteLogResult.value?.service || remoteService.value,
              lines: remoteLogResult.value?.lines || [],
              cached: false,
              pending: true,
              commandId: snap.id,
              status: snap.status,
            }
          },
          onSucceeded: (snap) => {
            remoteError.value = ''
            remoteLogResult.value = {
              nodeId,
              service: snap.logResult?.service || remoteService.value,
              lines: Array.isArray(snap.logResult?.lines) ? snap.logResult.lines : [],
              cached: false,
              pending: false,
              commandId: snap.id,
              status: 'succeeded',
              collectedAt: snap.logResult?.collectedAt || snap.updatedAt,
            }
          },
          onFailed: (snap) => {
            const errMsg =
              snap.error ||
              (snap.status === 'expired'
                ? '采集指令已超时过期，请重新拉取'
                : '远端节点采集日志失败')
            remoteError.value = errMsg
            remoteLogResult.value = {
              nodeId,
              service: remoteLogResult.value?.service || remoteService.value,
              lines: [],
              cached: false,
              pending: false,
              commandId: snap.id,
              status: snap.status,
              error: errMsg,
            }
          },
          onError: (err: any, commandId) => {
            const msg = typeof err === 'string' ? err : err?.message || '查询远端日志状态失败'
            remoteError.value = msg
            remoteLogResult.value = {
              nodeId,
              service: remoteLogResult.value?.service || remoteService.value,
              lines: [],
              cached: false,
              pending: false,
              commandId,
              status: 'failed',
              error: msg,
            }
            toast.error('查询远端日志状态失败：' + msg)
          },
        })
      }
    } catch (err: any) {
      if (commandPoll.isStale(reqSeq, nodeId)) return
      const msg = typeof err === 'string' ? err : err?.message || '拉取远端日志失败'
      remoteError.value = msg
      toast.error('拉取远端日志失败：' + msg)
    } finally {
      if (!commandPoll.isStale(reqSeq)) {
        remoteLoading.value = false
      }
    }
  }

  const remoteCollectedTimeText = computed(() => {
    const raw = remoteLogResult.value?.collectedAt
    if (!raw) return ''
    try {
      const date = new Date(raw)
      if (Number.isNaN(date.getTime())) return ''
      return date.toLocaleTimeString('zh-CN', { hour12: false })
    } catch {
      return ''
    }
  })

  const keyedRemoteLines = computed(() => {
    const lines = remoteLogResult.value?.lines
    if (!Array.isArray(lines) || lines.length === 0) return []
    const counts = new Map<string, number>()
    return lines.map((text) => {
      const seq = counts.get(text) || 0
      counts.set(text, seq + 1)
      return {
        text,
        lower: text.toLowerCase(),
        _rowKey: `${text}#${seq}`,
        _lineClass: highlightLogLine(text),
      }
    })
  })

  const filteredRemoteLines = computed(() => {
    const keyed = keyedRemoteLines.value
    if (keyed.length === 0) return []
    const kw = remoteKeyword.value.trim().toLowerCase()
    const matched = kw ? keyed.filter((item) => item.lower.includes(kw)) : keyed
    return remoteSortOrder.value === 'desc' ? [...matched].reverse() : matched
  })

  const copyRemoteLogs = () => {
    if (!filteredRemoteLines.value.length) return
    const text = filteredRemoteLines.value.map((item) => item.text).join('\n')
    copyText(text, '远端日志已复制')
  }

  watch(remoteService, resetRemoteState)

  return {
    remoteService,
    remoteLines,
    remoteLoading,
    remoteError,
    remoteKeyword,
    remoteSortOrder,
    remoteLogResult,
    remoteCollectedTimeText,
    filteredRemoteLines,
    fetchRemoteLogs,
    copyRemoteLogs,
    resetRemoteState,
  }
}
