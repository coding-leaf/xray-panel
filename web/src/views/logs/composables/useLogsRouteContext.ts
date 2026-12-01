import type { Ref } from 'vue'
import type { RouteLocationNormalizedLoaded, Router } from 'vue-router'
import type { LogType } from './useMasterLogs'

export interface UseLogsRouteContextParams {
  embedded?: boolean
  route: RouteLocationNormalizedLoaded
  router: Router
  routeNodeId: Ref<number | null>
  effectiveNodeId: Ref<number>
  logType: Ref<LogType>
  viewMode: Ref<'table' | 'terminal'>
  selectedInbound: Ref<string>
  selectedOutbound: Ref<string>
  selectedUserEmail: Ref<string>
  selectedLevel: Ref<string>
  maxLines: Ref<number>
  searchKeyword: Ref<string>
  remoteKeyword: Ref<string>
  clearEntries: () => void
  fetchLogs: () => Promise<void>
}

export function createLogsContextActions(params: UseLogsRouteContextParams) {
  const {
    embedded,
    route,
    router,
    routeNodeId,
    effectiveNodeId,
    logType,
    viewMode,
    selectedInbound,
    selectedOutbound,
    selectedUserEmail,
    selectedLevel,
    maxLines,
    searchKeyword,
    remoteKeyword,
    clearEntries,
    fetchLogs,
  } = params

  const applyLogContext = (type: LogType, inbound: string, prevType?: string) => {
    const effectiveType: LogType = embedded && type === 'audit' ? 'access' : type
    logType.value = effectiveType
    if (effectiveType === 'access') {
      const tag = inbound.trim()
      const tagChanged = tag !== selectedInbound.value
      selectedInbound.value = tag
      if (tag && (tagChanged || prevType !== effectiveType)) {
        selectedUserEmail.value = ''
        selectedOutbound.value = ''
        searchKeyword.value = ''
      }
      if (effectiveNodeId.value > 0 && tag) remoteKeyword.value = tag
    } else {
      selectedInbound.value = ''
      selectedOutbound.value = ''
    }
    clearEntries()
    if (effectiveType === 'audit') {
      viewMode.value = 'table'
      return
    }
    void fetchLogs()
  }

  const syncRouteQuery = (type: LogType, inbound?: string) => {
    const targetType: LogType = embedded && type === 'audit' ? 'access' : type
    const targetInbound = targetType === 'access' ? inbound || '' : ''
    if (embedded) {
      applyLogContext(targetType, targetInbound, logType.value)
      return
    }
    const currentType = (route.query.type as string) || 'access'
    const currentInbound = (route.query.inbound as string) || ''
    if (currentType === targetType && currentInbound === targetInbound) {
      void fetchLogs()
      return
    }
    const nextQuery: Record<string, string> = {}
    if (routeNodeId.value !== null) nextQuery.nodeId = String(routeNodeId.value)
    if (targetType !== 'access') nextQuery.type = targetType
    if (targetType === 'access' && targetInbound) nextQuery.inbound = targetInbound
    void router.push({ query: nextQuery })
  }

  const switchType = (type: LogType) => {
    if ((embedded && type === 'audit') || logType.value === type) return
    syncRouteQuery(type)
  }

  const clearKeyword = () => {
    searchKeyword.value = ''
    void fetchLogs()
  }
  const onInboundSelectChange = (tag: string) => {
    selectedInbound.value = tag
    syncRouteQuery('access', tag)
  }
  const onOutboundSelectChange = (tag: string) => {
    selectedOutbound.value = tag
    void fetchLogs()
  }
  const onLevelChange = (lvl: string) => {
    selectedLevel.value = lvl
    void fetchLogs()
  }
  const onMaxLinesChange = (n: number) => {
    maxLines.value = n
    void fetchLogs()
  }
  const clearInboundFilter = () => onInboundSelectChange('')
  const clearOutboundFilter = () => onOutboundSelectChange('')
  const setFilterOutbound = (tag: string) => {
    if (tag) onOutboundSelectChange(tag)
  }

  return {
    applyLogContext,
    syncRouteQuery,
    switchType,
    clearKeyword,
    onInboundSelectChange,
    onOutboundSelectChange,
    onLevelChange,
    onMaxLinesChange,
    clearInboundFilter,
    clearOutboundFilter,
    setFilterOutbound,
  }
}
