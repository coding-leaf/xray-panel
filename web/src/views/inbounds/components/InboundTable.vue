<template>
  <div class="w-full">
    <!-- Desktop Table View (Single-branch DOM) -->
    <div
      v-if="isDesktop"
      class="relative w-full overflow-x-auto rounded-lg border border-border bg-neutral-950"
    >
      <table class="w-full caption-bottom text-xs border-collapse">
        <thead class="border-b border-border bg-neutral-900">
          <tr>
            <th
              class="h-9 px-3.5 text-left align-middle font-mono text-[11px] font-medium text-muted-foreground uppercase tracking-wider"
            >
              订阅显示名称 / Tag
            </th>
            <th
              class="h-9 px-3.5 text-left align-middle font-mono text-[11px] font-medium text-muted-foreground uppercase tracking-wider"
            >
              协议与流控
            </th>
            <th
              class="h-9 px-3.5 text-left align-middle font-mono text-[11px] font-medium text-muted-foreground uppercase tracking-wider"
            >
              端口映射与网络
            </th>
            <th
              class="h-9 px-3.5 text-left align-middle font-mono text-[11px] font-medium text-muted-foreground uppercase tracking-wider"
            >
              传输安全 / 伪装
            </th>
            <th
              class="h-9 px-3.5 text-left align-middle font-mono text-[11px] font-medium text-muted-foreground uppercase tracking-wider"
            >
              用户与线路
            </th>
            <th
              class="h-9 px-3.5 text-left align-middle font-mono text-[11px] font-medium text-muted-foreground uppercase tracking-wider"
            >
              累计流量
            </th>
            <th
              class="h-9 px-3.5 text-left align-middle font-mono text-[11px] font-medium text-muted-foreground uppercase tracking-wider"
            >
              运行状态
            </th>
            <th
              class="h-9 px-3.5 text-right align-middle font-mono text-[11px] font-medium text-muted-foreground uppercase tracking-wider"
            >
              操作
            </th>
          </tr>
        </thead>
        <tbody class="divide-y divide-border/40">
          <tr
            v-for="(row, idx) in inboundDisplayRows"
            :key="row.inb.id"
            @click="emit('inspect', row.inb)"
            class="border-b border-border/30 transition-colors hover:bg-muted/30 cursor-pointer"
            :class="[
              { 'bg-muted/20': selectedInbound?.id === row.inb.id },
              idx >= 12 ? 'cv-auto-row' : '',
            ]"
          >
            <!-- 1. Display Name, Tag & Exposure -->
            <td class="p-3.5 align-middle">
              <div class="flex items-center gap-1.5 flex-wrap">
                <span class="font-semibold text-foreground text-xs">{{ row.displayName }}</span>
                <span
                  v-if="
                    row.inb.routeId &&
                    row.inb.routeId > 0 &&
                    (!row.inb.subRoutes || row.inb.subRoutes.length === 0)
                  "
                  class="text-[10px] font-mono px-1 py-0.2 rounded bg-neutral-800 text-neutral-300 border border-neutral-700"
                >
                  #{{ row.inb.routeId }}
                </span>
                <button
                  type="button"
                  @click.stop="goToNodeWorkbench(row.inb.nodeId)"
                  :title="`前往节点工作台 (#${Number(row.inb.nodeId || 0)})`"
                  class="inline-flex items-center rounded-md cursor-pointer hover:opacity-80 transition-opacity focus:outline-none focus:ring-1 focus:ring-ring"
                >
                  <Badge
                    v-if="(row.inb.nodeId || 0) > 0"
                    variant="outline"
                    class="text-[10px] border-cyan-500/30 bg-cyan-500/10 text-cyan-300"
                  >
                    {{ row.nodeBadgeLabel }}
                  </Badge>
                  <Badge v-else variant="secondary" class="text-[10px]">
                    {{ row.nodeBadgeLabel }}
                  </Badge>
                </button>
                <Badge v-if="row.inb.subExposed === false" variant="secondary" class="text-[10px]">
                  仅内部中转
                </Badge>
                <Badge v-else-if="!row.nodeDirectSubDisabled" variant="success" class="text-[10px]">
                  公开订阅
                </Badge>
                <Badge v-if="row.nodeDirectSubDisabled" variant="warning" class="text-[10px]">
                  节点仅中转
                </Badge>
              </div>
              <div
                class="text-[11px] text-muted-foreground mt-0.5 font-mono truncate max-w-[260px]"
              >
                <span v-if="row.inb.remark?.trim() && row.inb.remark.trim() !== row.inb.tag">
                  {{ row.inb.tag }} ·
                </span>
                <span>{{ row.inb.listen || '0.0.0.0' }}:{{ row.inb.port }}</span>
              </div>
            </td>

            <!-- 2. Protocol & Flow -->
            <td class="p-3.5 align-middle">
              <div class="flex items-center gap-1.5">
                <Badge :variant="row.protocolBadgeVariant">
                  {{ row.inb.protocol?.toUpperCase() }}
                </Badge>
                <span
                  v-if="row.inb.protocol === 'vless' && row.flow !== 'none'"
                  class="text-[10px] font-mono px-1.5 py-0.5 rounded bg-neutral-900 text-neutral-300 border border-neutral-800"
                >
                  {{ row.flow }}
                </span>
              </div>
            </td>

            <!-- 3. Port & Network -->
            <td class="p-3.5 align-middle font-mono">
              <div class="flex items-center gap-1.5 text-xs">
                <span class="text-foreground">:{{ row.inb.externalPort || row.inb.port }}</span>
                <span class="text-neutral-600">/</span>
                <span class="text-neutral-400 text-[11px] uppercase">{{ row.network }}</span>
                <span
                  v-if="row.hasProxy"
                  class="px-1 py-0.2 rounded text-[10px] font-mono bg-indigo-500/10 text-indigo-400 border border-indigo-500/20"
                  title="接收 PROXY Protocol 反代 IP 透传"
                >
                  PROXY
                </span>
                <span
                  v-if="(row.inb.externalPort || row.inb.port) !== 443 && row.isRealityNode"
                  class="text-amber-400 text-[10px]"
                  title="非 443 端口 REALITY 存在阻断风险"
                >
                  ⚠️
                </span>
              </div>
              <div
                v-if="row.inb.externalHost"
                class="text-[10px] text-muted-foreground truncate max-w-[150px]"
              >
                {{ row.inb.externalHost }}
              </div>
            </td>

            <!-- 4. Security & Reality -->
            <td class="p-3.5 align-middle">
              <div class="flex items-center gap-1.5">
                <Badge :variant="row.securityBadgeVariant">
                  {{ row.security.toUpperCase() }}
                </Badge>
                <!-- Reality Status Indicator -->
                <div v-if="row.isRealityNode && row.realityStatus">
                  <span
                    class="inline-flex items-center gap-1 px-1.5 py-0.5 rounded text-[10px] font-mono border"
                    :class="row.realityBadgeClass"
                    :title="row.realityStatus.badgeText"
                  >
                    <span class="w-1 h-1 rounded-full" :class="row.realityDotClass"></span>
                    <span>{{ row.realityStatus.status.toUpperCase() }}</span>
                  </span>
                </div>
              </div>
            </td>

            <!-- 5. Users & SubRoutes -->
            <td class="p-3.5 align-middle font-mono text-xs">
              <div class="flex flex-col gap-1">
                <div class="flex items-center gap-2">
                  <span class="text-foreground">{{ row.clientCount }} 用户</span>
                  <span
                    v-if="row.inb.subRoutes?.length"
                    class="text-[10px] px-1.5 py-0.5 rounded bg-muted/60 text-muted-foreground border border-border/40"
                  >
                    {{ row.inb.subRoutes.length }} 线路
                  </span>
                </div>
              </div>
            </td>

            <!-- 6. Traffic Stats (Up/Down) -->
            <td class="p-3.5 align-middle font-mono text-xs">
              <div class="flex flex-col gap-0.5">
                <span class="text-neutral-300">↑ {{ formatBytes(row.inb.upBytes || 0) }}</span>
                <span class="text-neutral-400 text-[11px]"
                  >↓ {{ formatBytes(row.inb.downBytes || 0) }}</span
                >
              </div>
            </td>

            <!-- 7. Runtime Status -->
            <td class="p-3.5 align-middle font-mono text-xs">
              <div class="inline-flex items-center gap-1.5" :title="row.runtimeState.tooltip">
                <span
                  class="w-1.5 h-1.5 rounded-full shrink-0"
                  :class="row.runtimeState.dotClass"
                />
                <span :class="row.runtimeState.textClass">
                  {{ row.runtimeState.label }}
                </span>
              </div>
            </td>

            <!-- 8. Actions -->
            <td class="p-3.5 align-middle text-right" @click.stop>
              <div class="flex items-center justify-end gap-1.5">
                <Button
                  variant="ghost"
                  size="sm"
                  class="h-7 px-2 text-[11px] text-cyan-400 hover:text-cyan-300 hover:bg-cyan-500/10"
                  @click="emit('logs', row.inb)"
                >
                  访问日志
                </Button>
                <Button
                  variant="ghost"
                  size="sm"
                  class="h-7 px-2 text-[11px]"
                  @click="emit('inspect', row.inb)"
                >
                  详情
                </Button>
                <Button
                  variant="secondary"
                  size="sm"
                  class="h-7 px-2 text-[11px]"
                  @click="emit('edit', row.inb)"
                >
                  编辑
                </Button>
                <Button
                  variant="ghost"
                  size="sm"
                  class="h-7 px-2 text-[11px] text-rose-400 hover:text-rose-300 hover:bg-rose-500/10"
                  @click="emit('delete', row.inb.id)"
                >
                  删除
                </Button>
              </div>
            </td>
          </tr>

          <!-- Empty State -->
          <tr v-if="!inboundDisplayRows.length">
            <td colspan="8" class="p-10 text-center text-muted-foreground">
              <div class="flex flex-col items-center justify-center gap-2">
                <Radio class="w-8 h-8 text-neutral-600 mb-1" />
                <p class="text-xs font-medium text-neutral-300">没有匹配的入站节点</p>
                <p class="text-[11px] text-muted-foreground">
                  可尝试调整搜索条件，或点击右上角添加新节点
                </p>
              </div>
            </td>
          </tr>
        </tbody>
      </table>
    </div>

    <!-- Mobile Card Stream View (< sm, Single-branch DOM) -->
    <div v-else class="space-y-2.5">
      <div
        v-for="(row, idx) in inboundDisplayRows"
        :key="row.inb.id"
        @click="emit('inspect', row.inb)"
        class="rounded-lg border bg-neutral-950 p-3 space-y-2.5 transition-all cursor-pointer"
        :class="[
          selectedInbound?.id === row.inb.id
            ? 'border-indigo-500/70 bg-indigo-500/5'
            : 'border-border hover:border-border/80',
          idx >= 6 ? 'cv-auto-card' : '',
        ]"
      >
        <!-- Card Top Bar: Display Name + Tag + Exposure + Protocol + Flow + Alive Status -->
        <div class="flex items-center justify-between gap-2 pb-2 border-b border-border/50">
          <div class="flex items-center gap-1.5 flex-wrap min-w-0">
            <span class="font-semibold text-foreground text-xs truncate">{{
              row.displayName
            }}</span>
            <span
              v-if="row.inb.remark?.trim() && row.inb.remark.trim() !== row.inb.tag"
              class="text-[10px] font-mono text-muted-foreground truncate"
            >
              ({{ row.inb.tag }})
            </span>
            <span
              v-if="
                row.inb.routeId &&
                row.inb.routeId > 0 &&
                (!row.inb.subRoutes || row.inb.subRoutes.length === 0)
              "
              class="text-[10px] font-mono px-1 py-0.2 rounded bg-neutral-800 text-neutral-300 border border-neutral-700 shrink-0"
            >
              #{{ row.inb.routeId }}
            </span>
            <Badge :variant="row.protocolBadgeVariant" class="shrink-0 text-[10px]">
              {{ row.inb.protocol?.toUpperCase() }}
            </Badge>
            <button
              type="button"
              @click.stop="goToNodeWorkbench(row.inb.nodeId)"
              :title="`前往节点工作台 (#${Number(row.inb.nodeId || 0)})`"
              class="inline-flex items-center shrink-0 rounded-md cursor-pointer hover:opacity-80 transition-opacity focus:outline-none focus:ring-1 focus:ring-ring"
            >
              <Badge
                v-if="(row.inb.nodeId || 0) > 0"
                variant="outline"
                class="text-[10px] border-cyan-500/30 bg-cyan-500/10 text-cyan-300"
              >
                {{ row.nodeBadgeLabel }}
              </Badge>
              <Badge v-else variant="secondary" class="text-[10px]">
                {{ row.nodeBadgeLabel }}
              </Badge>
            </button>
            <Badge
              v-if="row.inb.subExposed === false"
              variant="secondary"
              class="shrink-0 text-[10px]"
            >
              仅内部中转
            </Badge>
            <Badge
              v-else-if="!row.nodeDirectSubDisabled"
              variant="success"
              class="shrink-0 text-[10px]"
            >
              公开订阅
            </Badge>
            <Badge v-if="row.nodeDirectSubDisabled" variant="warning" class="shrink-0 text-[10px]">
              节点仅中转
            </Badge>
            <span
              v-if="row.inb.protocol === 'vless' && row.flow !== 'none'"
              class="text-[10px] font-mono px-1.5 py-0.2 rounded bg-neutral-900 text-neutral-300 border border-neutral-800 shrink-0"
            >
              {{ row.flow }}
            </span>
          </div>

          <!-- Runtime status -->
          <div
            class="flex items-center gap-1.5 shrink-0 font-mono text-xs"
            :title="row.runtimeState.tooltip"
          >
            <span class="w-1.5 h-1.5 rounded-full shrink-0" :class="row.runtimeState.dotClass" />
            <span :class="row.runtimeState.textClass" class="text-[11px]">
              {{ row.runtimeState.label }}
            </span>
          </div>
        </div>

        <!-- Port Mapping & Stream Network / Security -->
        <div class="grid grid-cols-2 gap-2 text-xs font-mono">
          <div>
            <span class="text-muted-foreground text-[11px] block">端口映射/网络:</span>
            <div class="flex items-center gap-1 text-foreground mt-0.5">
              <span>:{{ row.inb.externalPort || row.inb.port }}</span>
              <span class="text-neutral-600">/</span>
              <span class="text-neutral-400 text-[11px] uppercase">{{ row.network }}</span>
              <span
                v-if="row.hasProxy"
                class="px-1 py-0.2 rounded text-[10px] font-mono bg-indigo-500/10 text-indigo-400 border border-indigo-500/20"
                title="接收 PROXY Protocol 反代 IP 透传"
              >
                PROXY
              </span>
              <span
                v-if="(row.inb.externalPort || row.inb.port) !== 443 && row.isRealityNode"
                class="text-amber-400 text-[10px]"
                title="非 443 端口 REALITY 存在阻断风险"
              >
                ⚠️
              </span>
            </div>
            <div
              class="text-[10px] text-muted-foreground truncate"
              :title="row.inb.externalHost || `${row.inb.listen || '0.0.0.0'}:${row.inb.port}`"
            >
              {{ row.inb.externalHost || `${row.inb.listen || '0.0.0.0'}:${row.inb.port}` }}
            </div>
          </div>

          <div>
            <span class="text-muted-foreground text-[11px] block">传输安全:</span>
            <div class="flex items-center gap-1.5 mt-0.5">
              <Badge :variant="row.securityBadgeVariant" class="text-[10px]">
                {{ row.security.toUpperCase() }}
              </Badge>
              <div v-if="row.isRealityNode && row.realityStatus">
                <span
                  class="inline-flex items-center gap-1 px-1.5 py-0.2 rounded text-[10px] font-mono border"
                  :class="row.realityBadgeClass"
                  :title="row.realityStatus.badgeText"
                >
                  <span class="w-1 h-1 rounded-full" :class="row.realityDotClass"></span>
                  <span>{{ row.realityStatus.status.toUpperCase() }}</span>
                </span>
              </div>
            </div>
          </div>
        </div>

        <!-- Users & Routes & Traffic Stats -->
        <div class="flex items-center justify-between text-xs font-mono pt-1">
          <div class="flex items-center gap-1.5">
            <span class="text-foreground">{{ row.clientCount }} 用户</span>
            <span
              v-if="row.inb.subRoutes?.length"
              class="text-[10px] px-1.5 py-0.5 rounded bg-muted/60 text-muted-foreground border border-border/40"
            >
              {{ row.inb.subRoutes.length }} 线路
            </span>
          </div>
          <div class="flex items-center gap-2 text-[11px]">
            <span class="text-neutral-300">↑ {{ formatBytes(row.inb.upBytes || 0) }}</span>
            <span class="text-neutral-400">↓ {{ formatBytes(row.inb.downBytes || 0) }}</span>
          </div>
        </div>

        <!-- Card Action Buttons -->
        <div
          class="pt-2 border-t border-border/40 flex flex-wrap items-center justify-end gap-1.5"
          @click.stop
        >
          <Button
            variant="ghost"
            size="sm"
            class="h-7 px-2 text-[11px] text-cyan-400 hover:text-cyan-300 hover:bg-cyan-500/10"
            @click="emit('logs', row.inb)"
          >
            访问日志
          </Button>
          <Button
            variant="ghost"
            size="sm"
            class="h-7 px-2 text-[11px]"
            @click="emit('inspect', row.inb)"
          >
            详情
          </Button>
          <Button
            variant="secondary"
            size="sm"
            class="h-7 px-2 text-[11px]"
            @click="emit('edit', row.inb)"
          >
            编辑
          </Button>
          <Button
            variant="ghost"
            size="sm"
            class="h-7 px-2 text-[11px] text-rose-400 hover:text-rose-300 hover:bg-rose-500/10"
            @click="emit('delete', row.inb.id)"
          >
            删除
          </Button>
        </div>
      </div>

      <!-- Empty State for Mobile -->
      <div
        v-if="!inboundDisplayRows.length"
        class="p-8 text-center rounded-lg border border-border bg-neutral-950 text-muted-foreground"
      >
        <Radio class="w-8 h-8 text-neutral-600 mx-auto mb-1.5" />
        <p class="text-xs font-medium text-neutral-300">没有匹配的入站节点</p>
        <p class="text-[11px] text-muted-foreground mt-0.5">
          可尝试调整搜索条件，或点击右上角添加新节点
        </p>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useRouter } from 'vue-router'
import { Radio } from 'lucide-vue-next'
import Badge from '../../../components/ui/Badge.vue'
import Button from '../../../components/ui/Button.vue'
import { useDesktopMedia } from '../../../composables/useDesktopMedia'
import { formatBytes } from '../../../utils/format'
import type { RealitySummaryStatus } from '../../../api/reality'
import type { NodeItem } from '../../../api/nodes'
import type { InboundItem } from '../types'
import {
  getProtocolBadgeVariant,
  getSecurityBadgeVariant,
  getNodeFlow,
  getStreamNetwork,
  getSecurityType,
  hasProxyProtocol,
  getClientCount,
  getInboundRealityOverallStatus,
  getRealityBadgeClass,
  getRealityDotClass,
  getInboundRuntimeState,
} from '../composables/useInboundList'

const props = defineProps<{
  inbounds: InboundItem[]
  selectedInbound?: InboundItem | null
  usersList?: any[]
  nodeMap?: Record<number, NodeItem>
  realitySummary?: RealitySummaryStatus | null
}>()

const emit = defineEmits<{
  (e: 'inspect', inb: InboundItem): void
  (e: 'edit', inb: InboundItem): void
  (e: 'delete', id: number): void
  (e: 'logs', inb: InboundItem): void
}>()

const router = useRouter()
const { isDesktop } = useDesktopMedia('(min-width: 640px)')

const goToNodeWorkbench = (nodeId?: number) => {
  const targetId = Number(nodeId || 0)
  router.push(`/nodes/${targetId}`)
}

// Pre-aggregate user count per inbound tag in O(U) instead of O(N*U) in template render
const clientCountByTag = computed<Map<string, number>>(() => {
  const map = new Map<string, number>()
  const users = props.usersList
  if (!Array.isArray(users) || users.length === 0) return map
  for (const u of users) {
    const raw = u?.inboundTags || u?.inboundTag || ''
    if (!raw) continue
    const seen = new Set<string>()
    for (const part of String(raw).split(',')) {
      const tag = part.trim()
      if (tag && !seen.has(tag)) {
        seen.add(tag)
        map.set(tag, (map.get(tag) || 0) + 1)
      }
    }
  }
  return map
})

const inboundDisplayRows = computed(() => {
  const hasUsersList = Array.isArray(props.usersList) && props.usersList.length > 0
  const countMap = clientCountByTag.value
  const nodes = props.nodeMap
  const summary = props.realitySummary || null

  return props.inbounds.map((inb) => {
    const nid = Number(inb.nodeId || 0)
    const node = nid > 0 ? nodes?.[nid] : null
    const network = getStreamNetwork(inb)
    const security = getSecurityType(inb)
    const isRealityNode = security === 'reality'
    const realityStatus = isRealityNode ? getInboundRealityOverallStatus(inb.tag, summary) : null

    let clientCount = 0
    if (!['socks', 'http', 'dokodemo-door'].includes(inb.protocol)) {
      clientCount = hasUsersList ? countMap.get(inb.tag) || 0 : getClientCount(inb, [])
    }

    const nodeBadgeLabel =
      nid <= 0
        ? '本机'
        : !node
          ? `节点 #${nid}`
          : node.region
            ? `${node.name} (${node.region})`
            : node.name

    return {
      inb,
      displayName: inb.remark?.trim() || inb.tag,
      nodeBadgeLabel,
      nodeDirectSubDisabled: nid > 0 && node?.directSubEnabled === false,
      protocolBadgeVariant: getProtocolBadgeVariant(inb.protocol),
      flow: inb.protocol === 'vless' ? getNodeFlow(inb) : 'none',
      network,
      security,
      securityBadgeVariant: getSecurityBadgeVariant(security),
      isRealityNode,
      hasProxy: hasProxyProtocol(inb),
      realityStatus,
      realityBadgeClass: realityStatus ? getRealityBadgeClass(realityStatus.status) : '',
      realityDotClass: realityStatus ? getRealityDotClass(realityStatus.status) : '',
      clientCount,
      runtimeState: getInboundRuntimeState(inb, node),
    }
  })
})
</script>
