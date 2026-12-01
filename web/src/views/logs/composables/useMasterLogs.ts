import { computed, onUnmounted, ref, shallowRef, type Ref } from 'vue'
import type { RouteLocationNormalizedLoaded, Router } from 'vue-router'
import api from '../../../api'
import { toast } from '../../../utils/toast'
import { createLogsContextActions } from './useLogsRouteContext'
import { highlightLogLine, withStableKeys } from './useRemoteLogs'

export type LogType = 'access' | 'error' | 'audit'

export interface UseMasterLogsOptions {
  embedded?: boolean
  route: RouteLocationNormalizedLoaded
  router: Router
  routeNodeId: Ref<number | null>
  effectiveNodeId: Ref<number>
  isEffectiveRemoteNode: Ref<boolean>
  remoteKeyword: Ref<string>
}

export function useMasterLogs(options: UseMasterLogsOptions) {
  const { isEffectiveRemoteNode } = options
  const viewMode = ref<'table' | 'terminal'>('table')
  const logType = ref<LogType>('access')
  const autoRefresh = ref(false)
  const loading = ref(false)
  const clearing = ref(false)
  const sortOrder = ref<'desc' | 'asc'>('desc')
  const searchKeyword = ref('')
  const selectedUserEmail = ref('')
  const selectedInbound = ref('')
  const selectedOutbound = ref('')
  const selectedLevel = ref('')
  const maxLines = ref(200)
  const showClearModal = ref(false)

  const rawAccessEntries = shallowRef<any[]>([])
  const rawErrorEntries = shallowRef<any[]>([])
  const rawLines = shallowRef<string[]>([])
  const knownUsers = shallowRef<any[]>([])
  const knownInbounds = shallowRef<any[]>([])
  const knownOutbounds = shallowRef<any[]>([])

  let currentRequestId = 0
  let isUnmounted = false
  let timer: ReturnType<typeof setInterval> | null = null
  let pollInFlight = false

  const stopTimer = () => {
    if (timer) {
      clearInterval(timer)
      timer = null
    }
  }

  const clearEntries = () => {
    rawAccessEntries.value = []
    rawErrorEntries.value = []
    rawLines.value = []
  }

  const fetchLogs = async () => {
    if (logType.value === 'audit' || isEffectiveRemoteNode.value) return
    const requestId = ++currentRequestId
    loading.value = true
    try {
      const params = new URLSearchParams()
      params.append('type', logType.value)
      params.append('lines', maxLines.value.toString())
      if (logType.value === 'access') {
        if (selectedInbound.value) params.append('inbound', selectedInbound.value)
        if (selectedOutbound.value) params.append('outbound', selectedOutbound.value)
      } else if (logType.value === 'error' && selectedLevel.value) {
        params.append('level', selectedLevel.value)
      }
      if (searchKeyword.value) params.append('keyword', searchKeyword.value)

      const res: any = await api.get(`/logs?${params.toString()}`)
      if (isUnmounted || requestId !== currentRequestId) return
      if (res) {
        rawAccessEntries.value = res.access || []
        rawErrorEntries.value = res.errors || []
        rawLines.value = res.lines || []
      }
    } catch (err: any) {
      if (isUnmounted || requestId !== currentRequestId) return
      console.error('Failed to fetch logs', err)
      toast.error('获取日志失败：' + (err?.message || err))
    } finally {
      if (!isUnmounted && requestId === currentRequestId) loading.value = false
    }
  }

  const fetchMasterOptions = async () => {
    try {
      const [uList, inbounds, outbounds]: any = await Promise.all([
        api.get('/users').catch((e) => (console.error(e), [])),
        api.get('/inbounds').catch((e) => (console.error(e), [])),
        api.get('/outbounds').catch((e) => (console.error(e), [])),
      ])
      if (isUnmounted) return
      knownUsers.value = uList || []
      knownInbounds.value = inbounds || []
      knownOutbounds.value = outbounds || []
    } catch (e) {
      console.error(e)
    }
  }

  const pollLogs = async () => {
    if (pollInFlight || loading.value || logType.value === 'audit' || isEffectiveRemoteNode.value) {
      return
    }
    pollInFlight = true
    try {
      await fetchLogs()
    } finally {
      pollInFlight = false
    }
  }

  const toggleAutoRefresh = () => {
    autoRefresh.value = !autoRefresh.value
    stopTimer()
    if (autoRefresh.value) timer = setInterval(pollLogs, 5000)
  }

  const handleVisibilityChange = () => {
    if (document.hidden) {
      stopTimer()
    } else if (autoRefresh.value) {
      void pollLogs()
      if (!timer) timer = setInterval(pollLogs, 5000)
    }
  }

  const handleClearConfirm = async () => {
    if (logType.value === 'audit') return
    clearing.value = true
    try {
      await api.post(`/logs/clear?type=${logType.value}`)
      toast.success(`Xray ${logType.value === 'access' ? '访问' : '错误'}日志已清空`)
      showClearModal.value = false
      await fetchLogs()
    } catch (err: any) {
      toast.error('清空失败：' + (err?.message || err))
    } finally {
      clearing.value = false
    }
  }

  const searchPlaceholder = computed(() =>
    logType.value === 'access'
      ? '快速搜索关键词 (如 IP、目标域名、分流出站)...'
      : '快速搜索错误内容 (如 DNS, account, timeout, rejected)...'
  )

  const userOptions = computed(() => {
    const emailSet = new Set<string>()
    for (const u of knownUsers.value) if (u.email) emailSet.add(u.email)
    for (const item of rawAccessEntries.value) if (item.email) emailSet.add(item.email)
    return Array.from(emailSet)
  })
  const inboundOptions = computed(() => {
    const tagSet = new Set<string>()
    if (selectedInbound.value) tagSet.add(selectedInbound.value)
    for (const inb of knownInbounds.value) if (inb.tag) tagSet.add(inb.tag)
    for (const item of rawAccessEntries.value) if (item.inbound_tag) tagSet.add(item.inbound_tag)
    return Array.from(tagSet)
  })
  const outboundOptions = computed(() => {
    const tagSet = new Set<string>()
    if (selectedOutbound.value) tagSet.add(selectedOutbound.value)
    for (const out of knownOutbounds.value) if (out.tag) tagSet.add(out.tag)
    for (const item of rawAccessEntries.value) if (item.outbound_tag) tagSet.add(item.outbound_tag)
    return Array.from(tagSet)
  })

  const keyedAccessEntries = computed(() =>
    withStableKeys(
      rawAccessEntries.value,
      (item) =>
        item.raw ||
        `${item.time || ''}|${item.from_ip || ''}|${item.target || ''}|${item.inbound_tag || ''}|${item.outbound_tag || item.route || ''}|${item.email || ''}`
    )
  )
  const keyedErrorEntries = computed(() =>
    withStableKeys(
      rawErrorEntries.value,
      (item) =>
        item.raw ||
        `${item.time || ''}|${item.level || ''}|${item.module || ''}|${item.message || ''}`
    )
  )
  const keyedRawLines = computed(() => {
    if (!rawLines.value) return []
    const counts = new Map<string, number>()
    return rawLines.value.map((text: string) => {
      const seq = counts.get(text) || 0
      counts.set(text, seq + 1)
      return { text, _rowKey: `${text}#${seq}`, _lineClass: highlightLogLine(text) }
    })
  })

  const filteredAccessLogs = computed(() => {
    if (logType.value !== 'access') return []
    const kw = searchKeyword.value.toLowerCase()
    const filterEmail = selectedUserEmail.value.toLowerCase()
    const targetInbound = selectedInbound.value
    const targetOutbound = selectedOutbound.value
    const list = keyedAccessEntries.value.filter((item) => {
      if (filterEmail && (!item.email || !item.email.toLowerCase().includes(filterEmail)))
        return false
      if (targetInbound && item.inbound_tag !== targetInbound) return false
      if (targetOutbound && item.outbound_tag !== targetOutbound) return false
      if (kw) {
        const match =
          (item.target && item.target.toLowerCase().includes(kw)) ||
          (item.from_ip && item.from_ip.includes(kw)) ||
          (item.route && item.route.toLowerCase().includes(kw)) ||
          (item.inbound_tag && item.inbound_tag.toLowerCase().includes(kw)) ||
          (item.outbound_tag && item.outbound_tag.toLowerCase().includes(kw)) ||
          (item.email && item.email.toLowerCase().includes(kw))
        if (!match) return false
      }
      return true
    })
    return sortOrder.value === 'desc' ? [...list].reverse() : list
  })

  const filteredErrorLogs = computed(() => {
    if (logType.value !== 'error') return []
    const kw = searchKeyword.value.toLowerCase()
    const filterLvl = selectedLevel.value.toUpperCase()
    const list = keyedErrorEntries.value.filter((item) => {
      if (filterLvl && item.level !== filterLvl) return false
      if (kw) {
        const match =
          (item.message && item.message.toLowerCase().includes(kw)) ||
          (item.module && item.module.toLowerCase().includes(kw)) ||
          (item.smartTip && item.smartTip.toLowerCase().includes(kw))
        if (!match) return false
      }
      return true
    })
    return sortOrder.value === 'desc' ? [...list].reverse() : list
  })

  const filteredRawLines = computed(() => {
    if (!keyedRawLines.value.length) return []
    const kw = searchKeyword.value.toLowerCase()
    const filterEmail = selectedUserEmail.value.toLowerCase()
    const targetInbound = selectedInbound.value
    const filterLvl = selectedLevel.value.toLowerCase()
    const list = keyedRawLines.value.filter(({ text: line }) => {
      const l = line.toLowerCase()
      if (kw && !l.includes(kw)) return false
      if (logType.value === 'access') {
        if (filterEmail && !l.includes(filterEmail)) return false
        if (
          targetInbound &&
          !line.includes(`[${targetInbound} ->`) &&
          !line.includes(`[${targetInbound}]`) &&
          !line.includes(`[${targetInbound} >>`)
        ) {
          return false
        }
        if (
          selectedOutbound.value &&
          !line.includes(`-> ${selectedOutbound.value}]`) &&
          !line.includes(`>> ${selectedOutbound.value}]`) &&
          !line.includes(`[${selectedOutbound.value}]`)
        ) {
          return false
        }
      }
      if (logType.value === 'error' && filterLvl && !l.includes(filterLvl)) return false
      return true
    })
    return sortOrder.value === 'desc' ? [...list].reverse() : list
  })

  const resetForNodeSwitch = (isRemote: boolean) => {
    currentRequestId += 1
    loading.value = false
    clearEntries()
    if (isRemote) {
      stopTimer()
      autoRefresh.value = false
    } else if (
      !knownUsers.value.length ||
      !knownInbounds.value.length ||
      !knownOutbounds.value.length
    ) {
      void fetchMasterOptions()
    }
  }

  onUnmounted(() => {
    isUnmounted = true
    currentRequestId += 1
    stopTimer()
  })

  const contextActions = createLogsContextActions({
    ...options,
    logType,
    viewMode,
    selectedInbound,
    selectedOutbound,
    selectedUserEmail,
    selectedLevel,
    maxLines,
    searchKeyword,
    clearEntries,
    fetchLogs,
  })

  return {
    viewMode,
    logType,
    autoRefresh,
    loading,
    clearing,
    sortOrder,
    searchKeyword,
    selectedUserEmail,
    selectedInbound,
    selectedOutbound,
    selectedLevel,
    maxLines,
    showClearModal,
    searchPlaceholder,
    userOptions,
    inboundOptions,
    outboundOptions,
    filteredAccessLogs,
    filteredErrorLogs,
    filteredRawLines,
    ...contextActions,
    fetchLogs,
    fetchMasterOptions,
    toggleAutoRefresh,
    handleVisibilityChange,
    handleClearConfirm,
    resetForNodeSwitch,
  }
}
