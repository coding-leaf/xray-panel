import { computed, onUnmounted, ref, shallowRef, type Ref } from 'vue'
import type { RouteLocationNormalizedLoaded, Router } from 'vue-router'
import { clearLogs, getInbounds, getLogs, getOutbounds, getUsers } from '../../../api'
import { runAsyncAction } from '../../../composables/useConfirmedAction'
import { useVisibilityPoll } from '../../../composables/useVisibilityPoll'
import { getErrorMessage } from '../../../utils/error'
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
      const res = await getLogs({
        type: logType.value,
        lines: maxLines.value,
        ...(logType.value === 'access'
          ? {
              inbound: selectedInbound.value || undefined,
              outbound: selectedOutbound.value || undefined,
            }
          : {}),
        ...(logType.value === 'error' && selectedLevel.value ? { level: selectedLevel.value } : {}),
        ...(searchKeyword.value ? { keyword: searchKeyword.value } : {}),
      })
      if (isUnmounted || requestId !== currentRequestId) return
      if (res) {
        rawAccessEntries.value = res.access || []
        rawErrorEntries.value = res.errors || []
        rawLines.value = res.lines || []
      }
    } catch (err) {
      if (isUnmounted || requestId !== currentRequestId) return
      console.error('Failed to fetch logs', err)
      toast.error('获取日志失败：' + getErrorMessage(err))
    } finally {
      if (!isUnmounted && requestId === currentRequestId) loading.value = false
    }
  }

  const fetchMasterOptions = async () => {
    try {
      const [usersRes, inboundsRes, outboundsRes] = await Promise.allSettled([
        getUsers(),
        getInbounds(),
        getOutbounds(),
      ])
      if (isUnmounted) return

      const failedParts: string[] = []
      if (usersRes.status === 'fulfilled') {
        knownUsers.value = Array.isArray(usersRes.value) ? usersRes.value : []
      } else {
        console.error(usersRes.reason)
        failedParts.push(`用户列表（${getErrorMessage(usersRes.reason)}）`)
      }
      if (inboundsRes.status === 'fulfilled') {
        knownInbounds.value = Array.isArray(inboundsRes.value) ? inboundsRes.value : []
      } else {
        console.error(inboundsRes.reason)
        failedParts.push(`入站列表（${getErrorMessage(inboundsRes.reason)}）`)
      }
      if (outboundsRes.status === 'fulfilled') {
        knownOutbounds.value = Array.isArray(outboundsRes.value) ? outboundsRes.value : []
      } else {
        console.error(outboundsRes.reason)
        failedParts.push(`出站列表（${getErrorMessage(outboundsRes.reason)}）`)
      }

      if (failedParts.length > 0) {
        toast.error('加载日志筛选项失败：' + failedParts.join('；'))
      }
    } catch (err) {
      if (isUnmounted) return
      console.error(err)
      toast.error('加载日志筛选项失败：' + getErrorMessage(err))
    }
  }

  const logsPoll = useVisibilityPoll(
    async () => {
      await fetchLogs()
    },
    {
      intervalMs: 5000,
      canRun: () =>
        autoRefresh.value &&
        !loading.value &&
        logType.value !== 'audit' &&
        !isEffectiveRemoteNode.value,
      runOnVisible: true,
    }
  )

  const toggleAutoRefresh = () => {
    autoRefresh.value = !autoRefresh.value
    if (autoRefresh.value) logsPoll.start()
    else logsPoll.stop()
  }

  const handleClearConfirm = async () => {
    if (logType.value === 'audit') return
    await runAsyncAction({
      loading: clearing,
      action: () => clearLogs(logType.value),
      successMessage: `Xray ${logType.value === 'access' ? '访问' : '错误'}日志已清空`,
      errorPrefix: '清空失败',
      onSuccess: async () => {
        showClearModal.value = false
        await fetchLogs()
      },
    })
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
      logsPoll.stop()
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
    logsPoll.stop()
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
    handleClearConfirm,
    resetForNodeSwitch,
  }
}
