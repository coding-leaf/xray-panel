<template>
  <div class="space-y-6">
    <!-- Top Statistics Bar & Legend -->
    <div
      class="flex flex-col md:flex-row items-start md:items-center justify-between gap-4 p-3.5 rounded-lg bg-card border border-border"
    >
      <div class="flex flex-wrap items-center gap-2 text-xs font-mono">
        <span
          v-for="chip in summaryChips"
          :key="chip.label"
          class="px-2.5 py-1 rounded-md bg-muted text-foreground border border-border flex items-center gap-1.5"
        >
          <span class="w-1.5 h-1.5 rounded-full" :class="chip.dotClass" />
          <span>
            {{ chip.label }}：
            <strong class="font-bold" :class="chip.valueClass">{{ chip.value }}</strong>
            {{ chip.suffix }}
          </span>
          <span
            v-if="chip.extraBadge"
            class="ml-1 px-1.5 py-0.2 rounded bg-amber-500/20 text-amber-300 text-[10px]"
          >
            {{ chip.extraBadge }}
          </span>
        </span>

        <button
          type="button"
          class="px-2.5 py-1 rounded-md text-xs font-mono transition-colors flex items-center gap-1.5 border"
          :class="
            showGlobalRules
              ? 'bg-sky-500/15 text-sky-300 border-sky-500/35 font-semibold'
              : 'bg-muted text-muted-foreground border-border hover:text-foreground'
          "
          :title="showGlobalRules ? '收起全局分流规则' : '展开显示全部底层域名/IP分流规则'"
          @click="$emit('toggleGlobalRules')"
        >
          <Filter class="w-3 h-3" />
          <span>{{ globalRulesLabel }}</span>
        </button>
      </div>

      <div class="flex flex-wrap items-center gap-3 text-[11px] text-muted-foreground select-none">
        <span v-for="item in LEGEND_ITEMS" :key="item.label" class="flex items-center gap-1">
          <span class="w-3 h-0.5 rounded-full" :class="item.barClass" />
          <span>{{ item.label }}</span>
        </span>
      </div>
    </div>

    <!-- Desktop Three-Column Canvas with Animated SVG Layer -->
    <div
      ref="canvasRef"
      class="relative hidden lg:block rounded-xl border border-border bg-neutral-950/40 p-5 min-h-[360px]"
    >
      <svg
        class="absolute inset-0 w-full h-full pointer-events-none z-0 overflow-visible"
        xmlns="http://www.w3.org/2000/svg"
      >
        <defs>
          <filter id="glow-pulse" x="-100%" y="-100%" width="300%" height="300%">
            <feGaussianBlur stdDeviation="3" result="blur" />
            <feMerge>
              <feMergeNode in="blur" />
              <feMergeNode in="SourceGraphic" />
            </feMerge>
          </filter>
        </defs>

        <g v-for="ce in computedEdges" :key="ce.edge.id">
          <path
            :id="`edge-path-${ce.edge.id}`"
            :d="ce.pathD"
            fill="none"
            :stroke="getEdgeColor(ce)"
            stroke-dasharray="5 5"
            :stroke-width="ce.isActive ? 2.5 : 1.5"
            :opacity="ce.isDimmed ? 0.08 : ce.isActive ? 1 : 0.45"
            class="transition-all duration-200"
          />

          <path
            v-if="ce.status === 'active'"
            :d="ce.pathD"
            fill="none"
            :stroke="getEdgeColor(ce)"
            stroke-dasharray="6 14"
            :stroke-width="ce.isActive ? 2.8 : 1.8"
            :opacity="ce.isDimmed ? 0.05 : ce.isActive ? 1 : 0.65"
            :class="[
              ce.isActive ? 'flowing-dash-fast' : 'flowing-dash',
              'transition-all duration-200',
            ]"
          />

          <circle
            v-if="ce.status === 'active' && !ce.isDimmed"
            :key="`${ce.edge.id}-${ce.pathD}-${ce.isActive}`"
            r="3"
            :fill="getEdgeColor(ce)"
            filter="url(#glow-pulse)"
            :opacity="ce.isActive ? 1 : 0.7"
          >
            <animateMotion
              :path="ce.pathD"
              :dur="ce.isActive ? '1.5s' : '2.6s'"
              repeatCount="indefinite"
            >
              <mpath :href="`#edge-path-${ce.edge.id}`" />
            </animateMotion>
          </circle>
        </g>
      </svg>

      <!-- 3-Column Nodes Grid -->
      <div class="grid grid-cols-3 gap-10 lg:gap-14 relative z-10 items-center">
        <div class="space-y-3">
          <div class="flex items-center justify-between pb-2 border-b border-border/80">
            <div class="flex items-center gap-2">
              <span class="w-2 h-2 rounded-full bg-cyan-400" />
              <h3 class="text-xs font-bold text-foreground uppercase tracking-wider font-mono">
                接入网关 (Gateways)
              </h3>
            </div>
            <button
              type="button"
              class="text-[11px] text-muted-foreground hover:text-foreground font-medium transition-colors"
              @click="$emit('openCreateGateway')"
            >
              + 新增
            </button>
          </div>
          <div class="space-y-2.5">
            <InboundNodeCard
              v-for="inb in graph.inboundNodes"
              :key="inb.id"
              :node="inb"
              :is-active="highlightState.activeNodeIds.has(inb.id)"
              :is-dimmed="isNodeDimmed(inb.id)"
              @hover="onNodeHover"
              @leave="onNodeLeave"
              @edit="$emit('editGateway', $event)"
              @delete="$emit('deleteGateway', $event)"
              @logs="$emit('logs', $event)"
            />
          </div>
        </div>

        <div class="space-y-3">
          <div class="flex items-center gap-2 pb-2 border-b border-border/80">
            <span class="w-2 h-2 rounded-full bg-indigo-400" />
            <h3 class="text-xs font-bold text-foreground uppercase tracking-wider font-mono">
              分流通道与规则 (Pipeline)
            </h3>
          </div>
          <div class="space-y-2.5">
            <ChannelNodeCard
              v-for="ch in graph.channelNodes"
              :key="ch.id"
              :node="ch"
              :is-active="highlightState.activeNodeIds.has(ch.id)"
              :is-dimmed="isNodeDimmed(ch.id)"
              @hover="onNodeHover"
              @leave="onNodeLeave"
              @toggle-status="$emit('toggleChannelStatus', $event)"
              @delete="$emit('deleteChannel', $event)"
            />
          </div>
        </div>

        <div class="space-y-3">
          <div class="flex items-center justify-between pb-2 border-b border-border/80">
            <div class="flex items-center gap-2">
              <span class="w-2 h-2 rounded-full bg-emerald-400" />
              <h3 class="text-xs font-bold text-foreground uppercase tracking-wider font-mono">
                落地出口 (Exit Nodes)
              </h3>
            </div>
            <button
              type="button"
              class="text-[11px] text-muted-foreground hover:text-foreground font-medium transition-colors"
              @click="$emit('openCreateExit')"
            >
              + 新增
            </button>
          </div>
          <div class="space-y-2.5">
            <OutboundNodeCard
              v-for="ob in graph.outboundNodes"
              :key="ob.id"
              :node="ob"
              :node-id="props.nodeId ?? 0"
              :rtt="props.rttByTag?.[ob.tag] || null"
              :is-active="highlightState.activeNodeIds.has(ob.id)"
              :is-dimmed="isNodeDimmed(ob.id)"
              @hover="onNodeHover"
              @leave="onNodeLeave"
              @edit="$emit('editOutbound', $event)"
              @delete="$emit('deleteOutbound', $event)"
            />
          </div>
        </div>
      </div>
    </div>

    <!-- Mobile Responsive Stream Cards (< lg) -->
    <div class="block lg:hidden space-y-4">
      <div class="p-3 bg-muted/40 rounded-lg border border-border text-xs text-muted-foreground">
        小屏模式已自动优化为流式链路流水线，展示入站至落地节点的完整流向：
      </div>

      <div class="space-y-3">
        <div
          v-for="unit in streamPipelines"
          :key="unit.id"
          class="p-4 rounded-lg bg-card border border-border space-y-3"
        >
          <div class="flex items-center justify-between">
            <div class="flex items-center gap-2">
              <span class="text-sm font-bold text-foreground">{{ unit.name }}</span>
              <span
                v-if="unit.routeId && unit.routeId > 0"
                class="px-2 py-0.5 rounded text-[10px] font-mono bg-indigo-950/60 text-indigo-300 border border-indigo-800/40"
              >
                Route #{{ unit.routeId }}
              </span>
            </div>
            <span class="text-xs font-mono" :class="getMobileStatusMeta(unit.status).cls">
              {{ getMobileStatusMeta(unit.status).label }}
            </span>
          </div>

          <div
            class="bg-background p-3 rounded-md border border-border text-xs font-mono space-y-2"
          >
            <div class="flex items-center justify-between">
              <span class="text-muted-foreground">接入网关：</span>
              <span class="text-cyan-400 font-semibold">
                {{ unit.inbound.tag }} (:{{ unit.inbound.externalPort || unit.inbound.listenPort }})
              </span>
            </div>
            <div class="flex items-center justify-center text-neutral-600 text-[10px]">
              <span>↓ {{ unit.channel.title }}</span>
            </div>
            <div class="flex items-center justify-between gap-2">
              <span class="text-muted-foreground">落地出口：</span>
              <div class="flex items-center gap-1.5 min-w-0">
                <span class="text-emerald-400 font-semibold truncate">
                  {{ unit.outbound.tag }} ({{ unit.outbound.protocol }})
                </span>
                <span
                  v-if="props.rttByTag?.[unit.outbound.tag]"
                  class="px-1.5 py-0 rounded text-[10px] font-mono border shrink-0"
                  :class="getMobileRttClass(props.rttByTag[unit.outbound.tag])"
                >
                  {{ formatMobileRtt(props.rttByTag[unit.outbound.tag]) }}
                </span>
              </div>
            </div>
          </div>

          <div
            v-if="unit.channel.category === 'subroute'"
            class="pt-2 border-t border-border flex items-center justify-between text-xs"
          >
            <button
              type="button"
              class="text-muted-foreground hover:text-foreground font-medium"
              @click="$emit('toggleChannelStatus', unit.channel)"
            >
              {{ unit.channel.status === 'paused' ? '启用线路' : '暂停线路' }}
            </button>
            <button
              type="button"
              class="text-rose-400 hover:text-rose-300 font-medium"
              @click="$emit('deleteChannel', unit.channel)"
            >
              删除线路
            </button>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { ref, computed } from 'vue'
import { Filter } from 'lucide-vue-next'
import type { OutboundProbeResult } from '../../../api/nodes'
import type {
  TopologyGraph,
  TopologyNode,
  StreamPipelineUnit,
  HoverHighlightState,
  ComputedBezierEdge,
} from '../types'
import { useSvgBezier } from '../composables/useSvgBezier'
import InboundNodeCard from './InboundNodeCard.vue'
import ChannelNodeCard from './ChannelNodeCard.vue'
import OutboundNodeCard from './OutboundNodeCard.vue'

interface Props {
  nodeId?: number
  graph: TopologyGraph
  streamPipelines: StreamPipelineUnit[]
  computeActiveSubgraph: (nodeId: string | null, edgeId: string | null) => HoverHighlightState
  showGlobalRules?: boolean
  hiddenGlobalRulesCount?: number
  rttByTag?: Record<string, OutboundProbeResult>
}

const props = defineProps<Props>()

defineEmits<{
  (e: 'openCreateGateway'): void
  (e: 'openCreateExit'): void
  (e: 'toggleChannelStatus', node: TopologyNode): void
  (e: 'deleteChannel', node: TopologyNode): void
  (e: 'editGateway', inb: any): void
  (e: 'deleteGateway', id: number): void
  (e: 'logs', tag: string): void
  (e: 'editOutbound', ob: any): void
  (e: 'deleteOutbound', tag: string): void
  (e: 'toggleGlobalRules'): void
}>()

const LEGEND_ITEMS = [
  { label: '脉冲虚线：活跃分流', barClass: 'bg-cyan-400 shadow-[0_0_6px_rgba(34,211,238,0.8)]' },
  { label: '规则直通', barClass: 'bg-indigo-400/80' },
  { label: '已暂停', barClass: 'bg-neutral-600' },
  { label: '阻断拦截', barClass: 'bg-rose-500' },
]

const MOBILE_STATUS_META: Record<string, { label: string; cls: string }> = {
  active: { label: '● 启用', cls: 'text-emerald-400' },
  blocked: { label: '● 拦截', cls: 'text-rose-400' },
  paused: { label: '○ 暂停', cls: 'text-neutral-500' },
}

const EDGE_CATEGORY_COLOR: Record<string, string> = {
  subroute: '#38bdf8',
  scoped_rule: '#a78bfa',
  global_rule: '#38bdf8',
}

const canvasRef = ref<HTMLElement | null>(null)
const highlightState = ref<HoverHighlightState>({
  hoveredNodeId: null,
  hoveredEdgeId: null,
  activeNodeIds: new Set(),
  activeEdgeIds: new Set(),
})

const edgesRef = computed(() => props.graph.edges)
const { computedEdges } = useSvgBezier(canvasRef, edgesRef, highlightState)

const summaryChips = computed(() => {
  const activeGateways = props.graph.inboundNodes.filter((i) => i.status === 'online').length
  const idleOutbounds = props.graph.outboundNodes.filter((o) => o.metrics?.isIdle).length
  return [
    {
      label: '网关',
      value: `${activeGateways}/${props.graph.inboundNodes.length}`,
      suffix: '在线',
      dotClass: 'bg-cyan-400',
      valueClass: 'text-cyan-400',
    },
    {
      label: '分流线路/规则',
      value: props.graph.channelNodes.length,
      suffix: '条',
      dotClass: 'bg-indigo-400',
      valueClass: 'text-indigo-300',
    },
    {
      label: '落地出口',
      value: props.graph.outboundNodes.length,
      suffix: '个',
      dotClass: 'bg-emerald-400',
      valueClass: 'text-emerald-400',
      extraBadge: idleOutbounds > 0 ? `${idleOutbounds} 闲置` : '',
    },
  ]
})

const globalRulesLabel = computed(() => {
  if (props.showGlobalRules) return '收起全局分流规则'
  if (props.hiddenGlobalRulesCount && props.hiddenGlobalRulesCount > 0) {
    return `显示全局分流规则 (${props.hiddenGlobalRulesCount}组)`
  }
  return '显示全局分流规则'
})

const onNodeHover = (nodeId: string) => {
  highlightState.value = props.computeActiveSubgraph(nodeId, null)
}

const onNodeLeave = () => {
  highlightState.value = props.computeActiveSubgraph(null, null)
}

const isNodeDimmed = (nodeId: string) => {
  const { activeNodeIds, activeEdgeIds } = highlightState.value
  return (activeNodeIds.size > 0 || activeEdgeIds.size > 0) && !activeNodeIds.has(nodeId)
}

const getMobileStatusMeta = (status: string) =>
  MOBILE_STATUS_META[status] || MOBILE_STATUS_META.paused

const getMobileRttClass = (rtt: OutboundProbeResult): string => {
  if (!rtt.ok) return 'bg-rose-500/15 text-rose-300 border-rose-500/30'
  const worst = Math.max(rtt.tcpRttMs, rtt.tlsRttMs || 0)
  if (worst < 80) return 'bg-emerald-500/15 text-emerald-300 border-emerald-500/30'
  if (worst < 200) return 'bg-amber-500/15 text-amber-300 border-amber-500/30'
  return 'bg-rose-500/15 text-rose-300 border-rose-500/30'
}

const formatMobileRtt = (rtt: OutboundProbeResult): string =>
  !rtt.ok
    ? '探测失败'
    : rtt.tlsRttMs > 0
      ? `${rtt.tcpRttMs}/${rtt.tlsRttMs}ms`
      : `${rtt.tcpRttMs}ms`

const getEdgeColor = (ce: ComputedBezierEdge) => {
  if (ce.status === 'paused') return '#525252'
  if (ce.status === 'blocked') return '#f43f5e'
  return EDGE_CATEGORY_COLOR[ce.category || ''] || '#34d399'
}
</script>

<style scoped>
@keyframes flowDash {
  to {
    stroke-dashoffset: -40;
  }
}

.flowing-dash {
  animation: flowDash 2.4s linear infinite;
}

.flowing-dash-fast {
  animation: flowDash 1.2s linear infinite;
}
</style>
