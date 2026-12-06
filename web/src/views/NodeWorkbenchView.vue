<template>
  <div class="space-y-4">
    <WorkbenchHeader
      :nodes-list="nodesList"
      :switcher-value="switcherValue"
      :has-switcher-match="hasSwitcherMatch"
      :raw-route-id="rawRouteId"
      :is-master="isMaster"
      :current-node="currentNode"
      :remote-sync-status="remoteSyncStatus"
      :header-refreshing="headerRefreshing"
      :restarting-core="restartingCore"
      :toggling-drain="togglingDrain"
      :master-status-badge="masterStatusBadge"
      :master-xray-version="masterXrayVersion"
      :master-inbound-count="masterInboundCount"
      :master-sub-state="masterSubState"
      @back="goBackToNodes"
      @switch-node="onNodeSwitch"
      @refresh="handleHeaderRefresh"
      @restart-master="handleRestartMasterCore"
      @toggle-drain="handleToggleDrain"
      @open-install="openInstallScriptModal"
      @open-edit="openEditDrawer"
      @open-delete="openDeleteNodeModal"
    />

    <NodeWorkbenchEmptyState
      v-if="!isValidRouteId || (isRemote && !currentNode)"
      :is-valid-route-id="isValidRouteId"
      :is-loading="Boolean(isRemote && !currentNode && (!nodesInitialized || nodesLoading))"
      :raw-route-id="rawRouteId"
      :parsed-node-id="parsedNodeId"
      @back="goBackToNodes"
      @go-master="router.push('/nodes/0')"
    />

    <template v-else>
      <div
        role="tablist"
        aria-label="节点工作台功能分区"
        class="flex items-center gap-1 overflow-x-auto border-b border-border pb-px"
      >
        <button
          v-for="tab in workbenchTabs"
          :key="tab.key"
          type="button"
          role="tab"
          :aria-selected="activeTab === tab.key"
          :class="[
            'inline-flex items-center gap-1.5 px-3 py-2 text-xs font-medium whitespace-nowrap border-b-2 transition-colors shrink-0',
            activeTab === tab.key
              ? 'border-foreground text-foreground bg-muted/25 rounded-t-md'
              : 'border-transparent text-muted-foreground hover:text-foreground hover:bg-muted/15 rounded-t-md',
          ]"
          @pointerenter="prefetchWorkbenchTab(tab.key)"
          @focusin="prefetchWorkbenchTab(tab.key)"
          @click="switchTab(tab.key)"
        >
          <component :is="tab.icon" class="w-3.5 h-3.5 shrink-0" />
          <span>{{ tab.label }}</span>
          <span
            v-if="tab.key === 'inbounds'"
            class="px-1.5 py-0 rounded bg-muted text-[10px] font-mono text-muted-foreground"
          >
            {{ isMaster ? masterInboundCount : (currentNode?.inboundCount ?? 0) }}
          </span>
        </button>
      </div>

      <div v-if="activeTab === 'overview'" class="space-y-4">
        <WorkbenchMasterOverview
          v-if="isMaster"
          :master-status-badge="masterStatusBadge"
          :master-sub-state="masterSubState"
          :master-xray-version="masterXrayVersion"
          :master-cpu-percent="masterCpuPercent"
          :master-mem-percent="masterMemPercent"
          :master-mem-used-bytes="masterMemUsedBytes"
          :master-mem-total-bytes="masterMemTotalBytes"
          :master-inbound-count="masterInboundCount"
          :master-up-bytes="masterUpBytes"
          :master-down-bytes="masterDownBytes"
          :master-uptime-seconds="masterUptimeSeconds"
          :master-disk-percent="masterDiskPercent"
          :restarting-core="restartingCore"
          :rtt-loading="loadingRtt"
          :rtt-probing="probingRtt"
          :rtt-results="rttResults"
          :rtt-probed-at="rttResponse?.probedAt"
          :rtt-status="rttResponse?.status"
          :rtt-command-id="rttResponse?.commandId"
          :rtt-error="rttError"
          @switch-tab="switchTab"
          @restart-master="handleRestartMasterCore"
          @open-settings="router.push('/settings')"
          @probe-rtt="probeOutboundRtt(0)"
        />
        <WorkbenchRemoteOverview
          v-else-if="currentNode"
          :node="currentNode"
          :remote-sync-status="remoteSyncStatus"
          :quota-stats="remoteQuotaStats"
          :resetting-id="resettingId"
          :toggling-drain="togglingDrain"
          :geo-updating="geoUpdating"
          :geo-result="geoResult"
          :agent-upgrading="upgrading"
          :agent-upgrade-state="upgradeState"
          :rtt-loading="loadingRtt"
          :rtt-probing="probingRtt"
          :rtt-results="rttResults"
          :rtt-probed-at="rttResponse?.probedAt"
          :rtt-status="rttResponse?.status"
          :rtt-command-id="rttResponse?.commandId"
          :rtt-error="rttError"
          @switch-tab="switchTab"
          @reset-traffic="handleResetCurrentTraffic"
          @toggle-drain="handleToggleDrain"
          @toggle-enabled="toggleNodeEnabled(currentNode)"
          @trigger-geo="triggerRemoteGeoUpdate(currentNode)"
          @trigger-agent-upgrade="startAgentUpgrade(currentNode, $event)"
          @probe-rtt="probeOutboundRtt(currentNode.id)"
          @open-install="openInstallScriptModal"
          @rotate-token="handleRotateToken"
        />
      </div>

      <keep-alive
        v-else-if="activeTabComponent"
        :key="activeNodeIdNum"
        :exclude="['LogsView']"
        :max="4"
      >
        <component
          :is="activeTabComponent"
          :key="`${activeTab}-${activeNodeIdNum}`"
          :node-id="activeNodeIdNum"
          :embedded="true"
          @inbounds-changed="onInboundsChanged"
        />
      </keep-alive>
    </template>

    <NodeFormDrawer
      v-if="showFormDrawer && currentNode"
      v-model="showFormDrawer"
      :is-editing="true"
      :initial-data="currentNode"
      @saved="refreshNodesNow"
    />
    <NodeTokenModal v-if="showTokenModal" v-model="showTokenModal" :modal-state="tokenModalState" />
    <NodeDeleteModal
      v-if="showDeleteModal && currentNode"
      v-model="showDeleteModal"
      :node="currentNode"
      @deleted="onNodeDeleted"
    />
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, watch, type Component } from 'vue'
import {
  Activity,
  ArrowUpRight,
  FileCode2,
  GitBranch,
  Globe,
  Layers,
  ScrollText,
} from 'lucide-vue-next'
import { useAgentUpgrade } from './nodes/composables/useAgentUpgrade'
import { useNodeWorkbench } from './nodes/composables/useNodeWorkbench'
import { useOutboundRtt } from './nodes/composables/useOutboundRtt'
import {
  loadConfigView,
  loadDNSView,
  loadInboundsView,
  loadLogsView,
  loadOutboundsView,
  loadRoutingView,
  prefetchWorkbenchTab,
} from '../router/prefetch'
import { createAsyncComponent } from '../utils/asyncComponent'
import type { WorkbenchTabKey } from './nodes/types'
import WorkbenchHeader from './nodes/components/WorkbenchHeader.vue'
import WorkbenchMasterOverview from './nodes/components/WorkbenchMasterOverview.vue'
import WorkbenchRemoteOverview from './nodes/components/WorkbenchRemoteOverview.vue'
import NodeWorkbenchEmptyState from './nodes/components/NodeWorkbenchEmptyState.vue'

const workbenchTabs: Array<{ key: WorkbenchTabKey; label: string; icon: any }> = [
  { key: 'overview', label: '概览与运维', icon: Activity },
  { key: 'inbounds', label: '入站网关', icon: Layers },
  { key: 'outbounds', label: '出站出口', icon: ArrowUpRight },
  { key: 'routing', label: '路由分流', icon: GitBranch },
  { key: 'dns', label: 'DNS 设置', icon: Globe },
  { key: 'config', label: '配置与快照', icon: FileCode2 },
  { key: 'logs', label: '运行日志', icon: ScrollText },
]

const TAB_COMPONENTS: Partial<Record<WorkbenchTabKey, Component>> = {
  inbounds: createAsyncComponent(loadInboundsView as any),
  outbounds: createAsyncComponent(loadOutboundsView as any),
  routing: createAsyncComponent(loadRoutingView as any),
  dns: createAsyncComponent(loadDNSView as any),
  config: createAsyncComponent(loadConfigView as any),
  logs: createAsyncComponent(loadLogsView as any),
}
const NodeFormDrawer = createAsyncComponent(() => import('./nodes/components/NodeFormDrawer.vue'))
const NodeTokenModal = createAsyncComponent(() => import('./nodes/components/NodeTokenModal.vue'))
const NodeDeleteModal = createAsyncComponent(() => import('./nodes/components/NodeDeleteModal.vue'))

const {
  router,
  nodesList,
  nodesLoading,
  nodesInitialized,
  resettingId,
  refreshNodesNow,
  startListPolling,
  toggleNodeEnabled,
  masterLoading: _ml,
  masterInboundCount,
  masterUpBytes,
  masterDownBytes,
  masterStatusBadge,
  masterSubState,
  masterXrayVersion,
  masterCpuPercent,
  masterMemPercent,
  masterMemUsedBytes,
  masterMemTotalBytes,
  masterDiskPercent,
  masterUptimeSeconds,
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
  geoUpdating,
  geoResult,
  resetGeoState,
  triggerRemoteGeoUpdate,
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
} = useNodeWorkbench()

const { upgrading, upgradeState, resetUpgradeState, startAgentUpgrade } = useAgentUpgrade(
  parsedNodeId,
  refreshNodesNow
)
const {
  loadingRtt,
  probingRtt,
  rttResponse,
  rttResults,
  rttError,
  resetRttState,
  loadCachedRtt,
  probeOutboundRtt,
} = useOutboundRtt(parsedNodeId)

const activeTabComponent = computed(() => TAB_COMPONENTS[activeTab.value] || null)

watch(
  parsedNodeId,
  (nextId) => {
    resetGeoState()
    resetUpgradeState()
    resetRttState()
    showFormDrawer.value = false
    showDeleteModal.value = false
    if (nextId === 0) {
      void fetchMasterDashboard(false)
      void loadCachedRtt(0)
    } else if (nextId !== null && nextId > 0) {
      if (!nodesList.value.some((n) => n.id === nextId)) {
        void ensureNodesLoaded(true)
      }
      void loadCachedRtt(nextId)
    }
  },
  { immediate: true }
)

onMounted(() => {
  void ensureNodesLoaded(true)
  startListPolling()
})
</script>
