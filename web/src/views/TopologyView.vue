<template>
  <div class="space-y-6">
    <!-- Header 区域 -->
    <div class="flex flex-col sm:flex-row items-start sm:items-center justify-between gap-4">
      <div>
        <div class="flex items-center gap-2.5 flex-wrap">
          <h1 class="text-2xl font-extrabold text-foreground tracking-tight">
            线路与拓扑中心 (Topology)
          </h1>
          <span
            class="px-2.5 py-0.5 rounded-full text-[11px] font-semibold bg-indigo-500/15 text-indigo-400 border border-indigo-500/30 flex items-center gap-1"
          >
            <span class="w-1.5 h-1.5 rounded-full bg-indigo-400 animate-pulse"></span>
            <span>强类型编译器实时拓扑</span>
          </span>
          <span
            v-if="isRemoteNode"
            class="px-2 py-0.5 rounded text-[10px] font-mono bg-sky-500/10 text-sky-300 border border-sky-500/30"
          >
            远程节点：{{ selectedNode?.name || `#${selectedNodeId}` }}
          </span>
          <span
            v-else
            class="px-2 py-0.5 rounded text-[10px] font-mono bg-muted text-muted-foreground border border-border"
          >
            当前节点：本机 Master
          </span>
        </div>
        <p class="text-xs text-muted-foreground mt-0.5">
          {{
            isRemoteNode
              ? '管理当前远端托管节点的接入网关、分流通道与落地出口拓扑'
              : '一体化接入网关、分流通道与落地出口，全协议路由流向可视化'
          }}
        </p>
      </div>

      <!-- Action Buttons & View Mode Switcher -->
      <div class="flex flex-wrap items-center gap-2.5">
        <select
          v-model.number="selectedNodeId"
          @change="onNodeSelectChange"
          aria-label="选择拓扑节点"
          class="h-8 bg-neutral-950 border border-border text-foreground text-xs rounded-md px-2.5 font-mono focus:outline-none focus:ring-1 focus:ring-ring"
        >
          <option :value="0">0 — 本机 Master</option>
          <option v-for="n in nodesList" :key="n.id" :value="n.id">
            {{ n.id }} — {{ n.name }}{{ n.region ? ` (${n.region})` : '' }}
          </option>
        </select>

        <!-- View Switcher (Segmented Control) -->
        <div class="flex items-center p-0.5 bg-muted rounded-md border border-border">
          <button
            type="button"
            @click="viewMode = 'canvas'"
            class="px-3 py-1.5 rounded-[4px] text-xs font-medium transition-all flex items-center gap-1.5"
            :class="
              viewMode === 'canvas'
                ? 'bg-background text-foreground shadow-sm font-semibold'
                : 'text-muted-foreground hover:text-foreground'
            "
          >
            <Workflow class="w-3.5 h-3.5 text-cyan-400" />
            <span>拓扑画布</span>
          </button>
          <button
            type="button"
            @click="viewMode = 'pools'"
            class="px-3 py-1.5 rounded-[4px] text-xs font-medium transition-all flex items-center gap-1.5"
            :class="
              viewMode === 'pools'
                ? 'bg-background text-foreground shadow-sm font-semibold'
                : 'text-muted-foreground hover:text-foreground'
            "
          >
            <LayoutGrid class="w-3.5 h-3.5 text-indigo-400" />
            <span>分组卡片池</span>
          </button>
        </div>

        <button
          type="button"
          :disabled="probingRtt"
          @click="probeOutboundRtt(selectedNodeId)"
          class="px-3 py-1.5 bg-muted text-foreground hover:bg-muted/80 border border-border text-xs font-medium rounded-md transition-colors flex items-center gap-1.5 disabled:opacity-50"
          title="测试当前节点外部与中转代理出站延迟"
        >
          <Gauge
            class="w-3.5 h-3.5 text-cyan-400"
            :class="{ 'animate-spin': probingRtt }"
            aria-hidden="true"
          />
          <span>{{ probingRtt ? '测速中...' : '测速' }}</span>
        </button>

        <button
          type="button"
          @click="openCreateGatewayModal"
          class="px-3 py-1.5 bg-muted text-foreground hover:bg-muted/80 border border-border text-xs font-medium rounded-md transition-colors flex items-center gap-1.5"
        >
          <Plus class="w-3.5 h-3.5" />
          <span>新建接入网关</span>
        </button>

        <button
          type="button"
          @click="openCreateExitModal"
          class="px-3 py-1.5 bg-muted text-foreground hover:bg-muted/80 border border-border text-xs font-medium rounded-md transition-colors flex items-center gap-1.5"
        >
          <Plus class="w-3.5 h-3.5" />
          <span>新建落地出口</span>
        </button>
      </div>
    </div>

    <!-- VIEW 1: 动态脉冲连线画布 (Topology Canvas) -->
    <TopologyCanvas
      v-if="viewMode === 'canvas'"
      :node-id="selectedNodeId"
      :graph="graph"
      :stream-pipelines="streamPipelines"
      :compute-active-subgraph="computeActiveSubgraph"
      :show-global-rules="showGlobalRules"
      :hidden-global-rules-count="hiddenGlobalGroupsCount"
      :rtt-by-tag="rttByTag"
      @toggle-global-rules="showGlobalRules = !showGlobalRules"
      @open-create-gateway="openCreateGatewayModal"
      @open-create-exit="openCreateExitModal"
      @toggle-channel-status="toggleChannelStatus"
      @delete-channel="deleteChannel"
      @edit-gateway="editGateway"
      @delete-gateway="deleteGateway"
      @logs="viewLogs"
      @edit-outbound="editOutbound"
      @delete-outbound="deleteOutbound"
    />

    <!-- VIEW 2: 传统分组池视图 (Topology Pools View) -->
    <TopologyPoolsView
      v-else
      :node-id="selectedNodeId"
      :inbounds="inbounds"
      :outbounds="outbounds"
      :all-channels="allChannels"
      @open-create-gateway="openCreateGatewayModal"
      @open-create-exit="openCreateExitModal"
      @toggle-channel-status="toggleChannelStatus"
      @delete-channel="deleteChannel"
      @edit-gateway="editGateway"
      @delete-gateway="deleteGateway"
      @edit-outbound="editOutbound"
      @delete-outbound="deleteOutbound"
    />
  </div>
</template>

<script setup lang="ts">
import { ref, computed, watch, onMounted, onActivated, onDeactivated } from 'vue'

defineOptions({ name: 'TopologyView' })
import { useRoute, useRouter } from 'vue-router'
import { Gauge, Plus, Workflow, LayoutGrid } from 'lucide-vue-next'
import api from '../api'
import { toast } from '../utils/toast'
import { confirmDialog } from '../utils/confirm'
import { useActiveNode } from '../composables/useActiveNode'
import { useOutboundRtt } from './nodes/composables/useOutboundRtt'
import { useTopologyGraph } from './topology/composables/useTopologyGraph'
import TopologyCanvas from './topology/components/TopologyCanvas.vue'
import TopologyPoolsView from './topology/components/TopologyPoolsView.vue'

const route = useRoute()
const router = useRouter()
const { nodesList, loadNodes, refreshNodesNow } = useActiveNode()

const parseNodeIdQuery = (raw: unknown): number => {
  const val = Array.isArray(raw) ? raw[0] : raw
  if (typeof val !== 'string') return 0
  const trimmed = val.trim()
  if (!/^\d+$/.test(trimmed)) return 0
  const parsed = Number(trimmed)
  return Number.isInteger(parsed) && parsed > 0 ? parsed : 0
}

const selectedNodeId = ref<number>(parseNodeIdQuery(route.query.nodeId))
const { probingRtt, rttByTag, loadCachedRtt, probeOutboundRtt } = useOutboundRtt(selectedNodeId)
const selectedNode = computed(() =>
  selectedNodeId.value > 0
    ? nodesList.value.find((n) => n.id === selectedNodeId.value) || null
    : null
)
const isRemoteNode = computed(() => selectedNodeId.value > 0)

const onNodeSelectChange = () => {
  const nextQuery = { ...route.query }
  if (selectedNodeId.value > 0) {
    nextQuery.nodeId = String(selectedNodeId.value)
  } else {
    delete nextQuery.nodeId
  }
  router.replace({ query: nextQuery })
}

const viewMode = ref<'canvas' | 'pools'>('canvas')

const inbounds = ref<any[]>([])
const outbounds = ref<any[]>([])
const routing = ref<any>({ rules: [] })
const usersList = ref<any[]>([])
const showGlobalRules = ref(false)

// Topology Graph Derivation Engine
const { graph, streamPipelines, computeActiveSubgraph, hiddenGlobalGroupsCount } = useTopologyGraph(
  inbounds,
  outbounds,
  routing,
  usersList,
  showGlobalRules
)

// Aggregate channels for traditional pools view
const allChannels = computed(() => {
  const list: any[] = []
  for (const inb of inbounds.value) {
    const srs = inb.subRoutes || []
    if (srs.length > 0) {
      for (const sr of srs) {
        list.push({
          id: `${inb.tag}_${sr.routeId}`,
          name: sr.name || sr.remark || `线路 #${sr.routeId}`,
          gatewayTag: inb.tag,
          gatewayPort: inb.port,
          externalPort: inb.externalPort,
          routeId: sr.routeId,
          outboundTag: sr.outboundTag || 'direct',
          enabled: sr.enabled !== false,
          inboundId: inb.id,
        })
      }
    } else {
      list.push({
        id: `${inb.tag}_direct`,
        name: inb.remark || inb.tag,
        gatewayTag: inb.tag,
        gatewayPort: inb.port,
        externalPort: inb.externalPort,
        routeId: inb.routeId || 0,
        outboundTag: 'direct',
        enabled: inb.enabled,
        inboundId: inb.id,
      })
    }
  }
  return list
})

const openCreateGatewayModal = () => {
  router.push({
    path: '/inbounds',
    query: { action: 'create', nodeId: String(selectedNodeId.value) },
  })
}

const openCreateExitModal = () => {
  router.push({
    path: `/nodes/${selectedNodeId.value}`,
    query: { tab: 'outbounds', action: 'create' },
  })
}

const editGateway = (inb: any) => {
  router.push({
    path: '/inbounds',
    query: {
      edit: inb.tag || inb.id,
      nodeId: String(inb.nodeId ?? selectedNodeId.value),
    },
  })
}

const deleteGateway = async (id: number) => {
  const confirmed = await confirmDialog({
    title: '删除接入网关',
    message: '确定删除该网关吗？',
    confirmText: '确认删除',
    variant: 'destructive',
  })
  if (!confirmed) return
  try {
    await api.delete(`/inbounds/${id}`)
    toast.success('网关已删除')
    await fetchAll()
    if (isRemoteNode.value) void refreshNodesNow()
  } catch {
    toast.error('删除网关失败')
  }
}

const viewLogs = (tag: string) => {
  router.push({
    path: `/nodes/${selectedNodeId.value}`,
    query: { tab: 'logs', type: 'access', inbound: tag },
  })
}

const editOutbound = (ob: any) => {
  router.push({
    path: `/nodes/${selectedNodeId.value}`,
    query: { tab: 'outbounds', edit: ob.tag },
  })
}

const deleteOutbound = async (tag: string) => {
  const confirmed = await confirmDialog({
    title: '删除落地出站',
    message: `确定删除出站 ${tag} 吗？`,
    confirmText: '确认删除',
    variant: 'destructive',
  })
  if (!confirmed) return
  try {
    await api.delete(`/outbounds/${encodeURIComponent(tag)}?nodeId=${selectedNodeId.value}`)
    toast.success('出站已删除')
    await fetchAll()
    if (isRemoteNode.value) void refreshNodesNow()
  } catch {
    toast.error('删除出站失败')
  }
}

const toggleChannelStatus = async (item: any) => {
  try {
    const boundRoutes = item.raw?.boundRoutes
    if (boundRoutes && Array.isArray(boundRoutes) && boundRoutes.length > 0) {
      // Aggregated SubRoute: toggle all bound routes across inbounds
      const newEnabled = item.status === 'paused'
      const routeId = item.routeId ?? item.raw?.routeId
      const promises = []

      for (const bound of boundRoutes) {
        const targetGateway = inbounds.value.find(
          (i) => i.id === bound.inboundId || i.tag === bound.gatewayTag
        )
        if (targetGateway) {
          const srs = targetGateway.subRoutes || []
          for (const sr of srs) {
            if (sr.routeId === (routeId ?? bound.subRoute?.routeId)) {
              sr.enabled = newEnabled
            }
          }
          promises.push(
            api.put(`/inbounds/${targetGateway.id}`, {
              ...targetGateway,
              subRoutesJson: JSON.stringify(srs),
            })
          )
        }
      }
      await Promise.all(promises)
      toast.success(newEnabled ? '线路已同步启用' : '线路已同步暂停')
      await fetchAll()
      if (isRemoteNode.value) void refreshNodesNow()
      return
    }

    // Single SubRoute or Fallback
    const routeId = item.routeId ?? item.raw?.routeId
    const inboundId = item.inboundId ?? item.raw?.inboundId
    const gatewayTag = item.gatewayTag ?? item.raw?.gatewayTag

    const targetGateway = inbounds.value.find((i) => i.id === inboundId || i.tag === gatewayTag)
    if (!targetGateway) return

    if (routeId && routeId > 0) {
      const srs = targetGateway.subRoutes || []
      for (const sr of srs) {
        if (sr.routeId === routeId) {
          const currentEnabled = sr.enabled !== false
          sr.enabled = !currentEnabled
        }
      }
      await api.put(`/inbounds/${targetGateway.id}`, {
        ...targetGateway,
        subRoutesJson: JSON.stringify(srs),
      })
    } else {
      const currentEnabled = targetGateway.enabled !== false
      await api.put(`/inbounds/${targetGateway.id}`, {
        ...targetGateway,
        enabled: !currentEnabled,
      })
    }
    toast.success('状态已更新')
    await fetchAll()
    if (isRemoteNode.value) void refreshNodesNow()
  } catch {
    toast.error('更新状态失败')
  }
}

const deleteChannel = async (item: any) => {
  const isFallback = item.category === 'fallback' || !item.routeId || item.routeId <= 0
  const name = item.name || item.title || item.raw?.name || '线路'
  const boundRoutes = item.raw?.boundRoutes
  const isAggregated = boundRoutes && Array.isArray(boundRoutes) && boundRoutes.length > 0

  const confirmMsg = isFallback
    ? `确定删除接入网关 "${item.gatewayTag || name}" 及其直通链路吗？`
    : isAggregated
      ? `确定删除聚合分流线路 "${name}" 吗？将从所有关联入口中同步移除。`
      : `确定删除分流线路 "${name}" 吗？`
  const confirmed = await confirmDialog({
    title: '删除分流链路',
    message: confirmMsg,
    confirmText: '确认删除',
    variant: 'destructive',
  })
  if (!confirmed) return

  try {
    if (isAggregated) {
      const routeId = item.routeId ?? item.raw?.routeId
      const promises = []

      for (const bound of boundRoutes) {
        const targetGateway = inbounds.value.find(
          (i) => i.id === bound.inboundId || i.tag === bound.gatewayTag
        )
        if (targetGateway) {
          const srs = (targetGateway.subRoutes || []).filter(
            (s: any) => s.routeId !== (routeId ?? bound.subRoute?.routeId)
          )
          promises.push(
            api.put(`/inbounds/${targetGateway.id}`, {
              ...targetGateway,
              subRoutesJson: JSON.stringify(srs),
            })
          )
        }
      }
      await Promise.all(promises)
      toast.success('聚合线路已从所有入口同步删除')
      await fetchAll()
      if (isRemoteNode.value) void refreshNodesNow()
      return
    }

    const routeId = item.routeId ?? item.raw?.routeId
    const inboundId = item.inboundId ?? item.raw?.inboundId
    const gatewayTag = item.gatewayTag ?? item.raw?.gatewayTag

    const targetGateway = inbounds.value.find((i) => i.id === inboundId || i.tag === gatewayTag)
    if (!targetGateway) return

    if (routeId && routeId > 0) {
      const srs = (targetGateway.subRoutes || []).filter((s: any) => s.routeId !== routeId)
      await api.put(`/inbounds/${targetGateway.id}`, {
        ...targetGateway,
        subRoutesJson: JSON.stringify(srs),
      })
      toast.success('线路已删除')
    } else {
      await api.delete(`/inbounds/${targetGateway.id}`)
      toast.success('网关及线路已删除')
    }
    await fetchAll()
    if (isRemoteNode.value) void refreshNodesNow()
  } catch {
    toast.error('删除线路失败')
  }
}

let fetchSeq = 0

const fetchAll = async () => {
  const seq = ++fetchSeq
  const nodeQuery = `?nodeId=${selectedNodeId.value}`
  try {
    const [inbRes, obRes, routeRes, uRes]: any = await Promise.all([
      api.get(`/inbounds${nodeQuery}`),
      api.get(`/outbounds${nodeQuery}`).catch(() => []),
      api.get(`/routing${nodeQuery}`).catch(() => ({ rules: [] })),
      api.get('/users').catch(() => []),
    ])
    if (seq !== fetchSeq) return

    inbounds.value = (inbRes || []).map((ib: any) => {
      let srs: any[] = []
      try {
        srs = JSON.parse(ib.subRoutesJson || '[]')
      } catch {
        /* ignore */
      }
      return { ...ib, subRoutes: srs }
    })
    outbounds.value = obRes || []
    routing.value = routeRes || { rules: [] }
    usersList.value = uRes || []
  } catch (err) {
    console.error(err)
  }
}

watch(
  () => route.query.nodeId,
  (rawNodeId) => {
    const parsed = parseNodeIdQuery(rawNodeId)
    if (selectedNodeId.value !== parsed) {
      selectedNodeId.value = parsed
    }
  }
)

watch(selectedNodeId, (nextId) => {
  void fetchAll()
  void loadCachedRtt(nextId)
})

let isDeactivated = false

onMounted(() => {
  if (nodesList.value.length === 0) {
    void loadNodes()
  }
  void fetchAll()
  void loadCachedRtt(selectedNodeId.value)
})

onActivated(() => {
  if (!isDeactivated) return
  isDeactivated = false
  void fetchAll()
  void loadCachedRtt(selectedNodeId.value)
})

onDeactivated(() => {
  isDeactivated = true
})
</script>
