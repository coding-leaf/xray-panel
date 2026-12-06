<template>
  <div class="space-y-4">
    <div
      class="flex flex-col sm:flex-row sm:items-center justify-between gap-3 pb-2 border-b border-border/60"
    >
      <div>
        <div class="flex items-center gap-2 flex-wrap">
          <h1 class="text-lg font-semibold text-foreground tracking-tight">节点工作台 (Nodes)</h1>
          <Badge variant="outline" class="text-[10px]"
            >1 主控 + {{ filteredNodes.length }} 远端</Badge
          >
          <Badge
            v-if="summary.errorCount > 0"
            variant="destructive"
            :dot="true"
            class="text-[10px]"
          >
            {{ summary.errorCount }} 个同步异常
          </Badge>
        </div>
        <p class="text-xs text-muted-foreground mt-0.5">
          统一管理本机主控 Master (#0) 与分布式 Xray Agent 托管节点，点击任意节点直达工作台
        </p>
      </div>

      <div class="flex items-center gap-2">
        <Button
          variant="secondary"
          size="sm"
          :loading="loading || masterLoading"
          @click="handleRefreshAll"
        >
          <RefreshCw class="w-3.5 h-3.5 mr-1.5" />
          <span>刷新</span>
        </Button>
        <Button variant="default" size="sm" @click="openCreateDrawer">
          <Plus class="w-3.5 h-3.5 mr-1" />
          <span>新增节点</span>
        </Button>
      </div>
    </div>

    <NodesSummaryCards
      :summary="summary"
      v-model:search-query="searchQuery"
      v-model:online-filter="onlineFilter"
      v-model:state-filter="stateFilter"
    />

    <component
      :is="isDesktop ? NodesDesktopTable : NodesMobileList"
      :rows="nodeDisplayRows"
      :total-nodes-count="nodes.length"
      :master-inbound-count="masterInboundCount"
      :master-status-badge="masterStatusBadge"
      :master-cpu-percent="masterCpuPercent"
      :master-mem-percent="masterMemPercent"
      :master-xray-version="masterXrayVersion"
      :master-up-bytes="masterUpBytes"
      :master-down-bytes="masterDownBytes"
      @open-workbench="openWorkbench"
      @open-install="openInstallScriptModal"
      @open-edit="openEditDrawer"
      @toggle-enabled="toggleNodeEnabled"
      @open-delete="openDeleteModal"
    />

    <NodeFormDrawer
      v-if="showFormDrawer"
      v-model="showFormDrawer"
      :is-editing="isEditing"
      :initial-data="editingNode"
      @created="onNodeCreated"
      @saved="refreshNodesNow"
    />
    <NodeTokenModal v-if="showTokenModal" v-model="showTokenModal" :modal-state="tokenModalState" />
    <NodeDeleteModal
      v-if="showDeleteModal"
      v-model="showDeleteModal"
      :node="deletingNode"
      @deleted="onNodeDeleted"
    />
  </div>
</template>

<script setup lang="ts">
import { computed, onActivated, onDeactivated, onMounted, onUnmounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { Plus, RefreshCw } from 'lucide-vue-next'
import Badge from '../components/ui/Badge.vue'
import Button from '../components/ui/Button.vue'
import api from '../api'
import { getNodeSyncStatus, type CreateNodeResult, type NodeItem } from '../api/nodes'
import { useDesktopMedia } from '../composables/useDesktopMedia'
import { useMasterDashboard } from '../composables/useMasterDashboard'
import { prefetchRoute } from '../router/prefetch'
import { createAsyncComponent } from '../utils/asyncComponent'

defineOptions({ name: 'NodesView' })
import {
  getAutoStateReasonBadge,
  getDesiredStateBadge,
  getNodeQuotaStats,
  useNodes,
} from './nodes/composables/useNodes'
import type { NodeTokenModalState } from './nodes/types'
import NodesSummaryCards from './nodes/components/NodesSummaryCards.vue'
import NodesDesktopTable from './nodes/components/NodesDesktopTable.vue'
import NodesMobileList from './nodes/components/NodesMobileList.vue'

const NodeFormDrawer = createAsyncComponent(() => import('./nodes/components/NodeFormDrawer.vue'))
const NodeTokenModal = createAsyncComponent(() => import('./nodes/components/NodeTokenModal.vue'))
const NodeDeleteModal = createAsyncComponent(() => import('./nodes/components/NodeDeleteModal.vue'))

const router = useRouter()
const { isDesktop } = useDesktopMedia()

const {
  nodes,
  loading,
  showDeleteModal,
  deletingNode,
  searchQuery,
  stateFilter,
  onlineFilter,
  summary,
  filteredNodes,
  fetchNodes,
  refreshNodesNow,
  startListPolling,
  stopListPolling,
  openDeleteModal,
  closeDeleteModal,
  toggleNodeEnabled,
} = useNodes()

const {
  masterDashboard,
  masterLoading,
  masterInboundCount,
  masterUpBytes,
  masterDownBytes,
  masterStatusBadge,
  masterCpuPercent,
  masterMemPercent,
  masterXrayVersion,
  fetchMasterDashboard,
} = useMasterDashboard()

const nodeDisplayRows = computed(() =>
  filteredNodes.value.map((node) => ({
    node,
    quota: getNodeQuotaStats(node),
    syncStatus: getNodeSyncStatus(node),
    desiredBadge: getDesiredStateBadge(node.desiredState),
    reasonBadge: getAutoStateReasonBadge(node.autoStateReason),
  }))
)

const handleRefreshAll = () => {
  api.invalidateCache('/admin/nodes')
  api.invalidateCache('/dashboard')
  return Promise.all([fetchNodes(false), fetchMasterDashboard({ force: true })])
}
const openWorkbench = (id: number, tab?: string) =>
  void router.push(tab ? { path: `/nodes/${id}`, query: { tab } } : `/nodes/${id}`)

const showFormDrawer = ref(false)
const isEditing = ref(false)
const editingNode = ref<NodeItem | null>(null)
const showTokenModal = ref(false)
const tokenModalState = ref<NodeTokenModalState | null>(null)

const openCreateDrawer = () => {
  isEditing.value = false
  editingNode.value = null
  showFormDrawer.value = true
}
const openEditDrawer = (node: NodeItem) => {
  isEditing.value = true
  editingNode.value = node
  showFormDrawer.value = true
}
const openInstallScriptModal = (node: NodeItem) => {
  tokenModalState.value = {
    nodeId: node.id,
    nodeName: node.name,
    tokenPrefix: node.tokenPrefix,
    mode: 'install',
  }
  showTokenModal.value = true
}
const onNodeCreated = async (created: CreateNodeResult) => {
  await refreshNodesNow()
  tokenModalState.value = {
    nodeId: created.id,
    nodeName: created.name,
    token: created.token,
    tokenPrefix: created.tokenPrefix,
    mode: 'created',
  }
  showTokenModal.value = true
}
const onNodeDeleted = async () => {
  closeDeleteModal()
  await refreshNodesNow()
}

let isDeactivated = false
let pollingActive = false

const ensurePollingStarted = () => {
  if (pollingActive) return
  pollingActive = true
  startListPolling()
}

const ensurePollingStopped = () => {
  if (!pollingActive) return
  pollingActive = false
  stopListPolling()
}

onMounted(() => {
  void fetchNodes(nodes.value.length > 0)
  void fetchMasterDashboard({ silent: Boolean(masterDashboard.value) })
  ensurePollingStarted()
  // Warm NodeWorkbenchView chunk so clicking any node opens instantaneously
  prefetchRoute('/nodes/0')
})

onActivated(() => {
  if (!isDeactivated) return
  isDeactivated = false
  ensurePollingStarted()
  void fetchNodes(true)
  void fetchMasterDashboard({ silent: true })
})

onDeactivated(() => {
  isDeactivated = true
  ensurePollingStopped()
})

onUnmounted(() => ensurePollingStopped())
</script>
