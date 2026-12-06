import { computed, onUnmounted, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import api, { getNodeSyncStatus, restartService, type NodeItem } from '../../../api'
import { useMasterDashboard } from '../../../composables/useMasterDashboard'
import { getErrorMessage } from '../../../utils/error'
import { toast } from '../../../utils/toast'
import { confirmDialog } from '../../../utils/confirm'
import { WORKBENCH_VALID_TABS, type NodeTokenModalState, type WorkbenchTabKey } from '../types'
import { getNodeQuotaStats, useNodes } from './useNodes'
import { useRemoteGeoUpdate } from './useRemoteGeoUpdate'

export function useNodeWorkbench() {
  const route = useRoute()
  const router = useRouter()

  const {
    nodes: nodesList,
    loading: nodesLoading,
    resettingId,
    fetchNodes,
    refreshNodesNow,
    startListPolling,
    stopListPolling,
    toggleNodeEnabled,
    setNodeDesiredState,
    rotateToken,
    handleResetTraffic,
  } = useNodes()

  const master = useMasterDashboard({ runningLabel: 'Xray 运行中' })

  const nodesInitialized = ref(false)
  const restartingCore = ref(false)
  const togglingDrain = ref(false)
  const showFormDrawer = ref(false)
  const showTokenModal = ref(false)
  const tokenModalState = ref<NodeTokenModalState | null>(null)
  const showDeleteModal = ref(false)
  let isUnmounted = false

  const rawRouteId = computed(() =>
    (Array.isArray(route.params.id) ? route.params.id[0] : route.params.id || '').trim()
  )
  const isValidRouteId = computed(() => /^\d+$/.test(rawRouteId.value))
  const parsedNodeId = computed<number | null>(() => {
    if (!isValidRouteId.value) return null
    const num = Number(rawRouteId.value)
    return Number.isSafeInteger(num) && num >= 0 ? num : null
  })
  const activeNodeIdNum = computed<number>(() => parsedNodeId.value ?? 0)
  const isMaster = computed(() => parsedNodeId.value === 0)
  const isRemote = computed(() => parsedNodeId.value !== null && parsedNodeId.value > 0)
  const currentNode = computed<NodeItem | null>(() =>
    isRemote.value && parsedNodeId.value !== null
      ? (nodesList.value.find((n) => n.id === parsedNodeId.value) ?? null)
      : null
  )
  const switcherValue = computed(() =>
    parsedNodeId.value !== null ? String(parsedNodeId.value) : rawRouteId.value
  )
  const hasSwitcherMatch = computed(() =>
    parsedNodeId.value === 0
      ? true
      : parsedNodeId.value === null
        ? false
        : nodesList.value.some((n) => n.id === parsedNodeId.value)
  )
  const activeTab = computed<WorkbenchTabKey>(() => {
    const raw = Array.isArray(route.query.tab) ? route.query.tab[0] : route.query.tab
    const candidate = String(raw || '').trim() as WorkbenchTabKey
    return WORKBENCH_VALID_TABS.has(candidate) ? candidate : 'overview'
  })

  const remoteSyncStatus = computed(() => getNodeSyncStatus(currentNode.value))
  const remoteQuotaStats = computed(() =>
    currentNode.value ? getNodeQuotaStats(currentNode.value) : null
  )
  const headerRefreshing = computed(() =>
    isMaster.value ? master.masterLoading.value : nodesLoading.value
  )

  const geo = useRemoteGeoUpdate(parsedNodeId, refreshNodesNow)

  const fetchMasterDashboard = (silent = false) =>
    master.fetchMasterDashboard({
      silent,
      onError: (err) => !silent && toast.error('获取本机 Master 状态失败：' + getErrorMessage(err)),
    })

  const ensureNodesLoaded = async (silent = true) => {
    await fetchNodes(silent)
    if (!isUnmounted) nodesInitialized.value = true
  }

  const goBackToNodes = () => router.push('/nodes')

  const switchTab = (tab: WorkbenchTabKey) => {
    if (activeTab.value === tab && route.query.tab === tab) return
    void router.replace({ query: { tab } })
  }

  const onNodeSwitch = (event: Event) => {
    const nextId = Number((event.target as HTMLSelectElement | null)?.value)
    if (Number.isSafeInteger(nextId) && nextId >= 0 && parsedNodeId.value !== nextId) {
      void router.push({ path: `/nodes/${nextId}`, query: { tab: activeTab.value } })
    }
  }

  const handleHeaderRefresh = () => {
    api.invalidateCache('/admin/nodes')
    api.invalidateCache('/dashboard')
    return isMaster.value
      ? Promise.all([
          master.fetchMasterDashboard({
            silent: false,
            force: true,
            onError: (err) => toast.error('获取本机 Master 状态失败：' + getErrorMessage(err)),
          }),
          ensureNodesLoaded(true),
        ])
      : ensureNodesLoaded(false)
  }

  const onInboundsChanged = () =>
    isMaster.value ? void fetchMasterDashboard(true) : void refreshNodesNow()

  const handleRestartMasterCore = async () => {
    if (restartingCore.value) return
    const confirmed = await confirmDialog({
      title: '重启本机 Master 核心',
      message: '确认全量重启本机 Master Xray 核心进程吗？（重启耗时约 1 秒）',
      confirmText: '确认重启',
      variant: 'warning',
    })
    if (!confirmed) {
      return
    }
    restartingCore.value = true
    try {
      await restartService()
      await fetchMasterDashboard(true)
      toast.success('本机 Xray 核心已重启')
    } catch (err) {
      toast.error('重启本机核心失败：' + getErrorMessage(err))
    } finally {
      restartingCore.value = false
    }
  }

  const handleToggleDrain = async () => {
    const node = currentNode.value
    if (!node || togglingDrain.value) return
    togglingDrain.value = true
    try {
      await setNodeDesiredState(node, node.desiredState === 'active' ? 'draining' : 'active')
    } finally {
      togglingDrain.value = false
    }
  }

  const handleResetCurrentTraffic = () =>
    currentNode.value ? handleResetTraffic(currentNode.value) : Promise.resolve(false)

  const openInstallScriptModal = () => {
    if (!currentNode.value) return
    tokenModalState.value = {
      nodeId: currentNode.value.id,
      nodeName: currentNode.value.name,
      tokenPrefix: currentNode.value.tokenPrefix,
      mode: 'install',
    }
    showTokenModal.value = true
  }

  const handleRotateToken = async () => {
    if (!currentNode.value) return
    const res = await rotateToken(currentNode.value)
    if (!res) return
    tokenModalState.value = {
      nodeId: res.nodeId,
      nodeName: currentNode.value.name,
      token: res.token,
      tokenPrefix: res.tokenPrefix,
      mode: 'rotated',
    }
    showTokenModal.value = true
  }

  const openEditDrawer = () => {
    if (currentNode.value) showFormDrawer.value = true
  }
  const openDeleteNodeModal = () => {
    if (currentNode.value) showDeleteModal.value = true
  }
  const onNodeDeleted = async () => {
    showDeleteModal.value = false
    await refreshNodesNow()
    void router.replace('/nodes')
  }

  onUnmounted(() => {
    isUnmounted = true
    geo.resetGeoState()
    stopListPolling()
  })

  return {
    router,
    nodesList,
    nodesLoading,
    nodesInitialized,
    resettingId,
    refreshNodesNow,
    startListPolling,
    toggleNodeEnabled,
    ...master,
    restartingCore,
    togglingDrain,
    showFormDrawer,
    showTokenModal,
    tokenModalState,
    showDeleteModal,
    rawRouteId,
    isValidRouteId,
    parsedNodeId,
    activeNodeIdNum,
    isMaster,
    isRemote,
    currentNode,
    switcherValue,
    hasSwitcherMatch,
    activeTab,
    remoteSyncStatus,
    remoteQuotaStats,
    headerRefreshing,
    ...geo,
    fetchMasterDashboard,
    ensureNodesLoaded,
    goBackToNodes,
    switchTab,
    onNodeSwitch,
    handleHeaderRefresh,
    onInboundsChanged,
    handleRestartMasterCore,
    handleToggleDrain,
    handleResetCurrentTraffic,
    openInstallScriptModal,
    handleRotateToken,
    openEditDrawer,
    openDeleteNodeModal,
    onNodeDeleted,
  }
}
