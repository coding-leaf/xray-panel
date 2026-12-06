<template>
  <div class="w-full">
    <component :is="isDesktop ? Table : 'div'" :class="isDesktop ? '' : 'space-y-2.5'">
      <TableHeader v-if="isDesktop">
        <tr>
          <th
            v-for="(col, i) in TABLE_COLS"
            :key="col"
            class="h-9 px-3.5 align-middle font-mono text-[11px] font-medium text-muted-foreground uppercase tracking-wider"
            :class="i === TABLE_COLS.length - 1 ? 'text-right' : 'text-left'"
          >
            {{ col }}
          </th>
        </tr>
      </TableHeader>

      <component :is="isDesktop ? TableBody : 'div'" :class="isDesktop ? '' : 'space-y-2.5'">
        <InboundRowShell
          v-for="(row, idx) in inboundDisplayRows"
          :key="row.inb.id"
          :desktop="isDesktop"
          :active="selectedInbound?.id === row.inb.id"
          :cv-auto="idx >= (isDesktop ? 12 : 6)"
          @select="emit('inspect', row.inb)"
        >
          <template #name>
            <div class="flex items-center gap-1.5 flex-wrap">
              <span class="font-semibold text-foreground text-xs truncate">
                {{ row.displayName }}
              </span>
              <span
                v-if="!isDesktop && row.hasDistinctRemark"
                class="text-[10px] font-mono text-muted-foreground truncate"
              >
                ({{ row.inb.tag }})
              </span>
              <span
                v-if="row.showRouteId"
                class="text-[10px] font-mono px-1 py-0.2 rounded bg-neutral-800 text-neutral-300 border border-neutral-700 shrink-0"
              >
                #{{ row.inb.routeId }}
              </span>
              <button
                type="button"
                :title="`前往节点工作台 (#${Number(row.inb.nodeId || 0)})`"
                class="inline-flex items-center shrink-0 rounded-md cursor-pointer hover:opacity-80 transition-opacity focus:outline-none focus:ring-1 focus:ring-ring"
                @click.stop="goToNodeWorkbench(row.inb.nodeId)"
              >
                <Badge
                  :variant="(row.inb.nodeId || 0) > 0 ? 'outline' : 'secondary'"
                  class="text-[10px]"
                  :class="
                    (row.inb.nodeId || 0) > 0
                      ? 'border-cyan-500/30 bg-cyan-500/10 text-cyan-300'
                      : ''
                  "
                >
                  {{ row.nodeBadgeLabel }}
                </Badge>
              </button>
              <Badge
                v-for="badge in row.exposureBadges"
                :key="badge.label"
                :variant="badge.variant"
                class="shrink-0 text-[10px]"
              >
                {{ badge.label }}
              </Badge>
            </div>
            <div
              v-if="isDesktop"
              class="text-[11px] text-muted-foreground mt-0.5 font-mono truncate max-w-[260px]"
            >
              <span v-if="row.hasDistinctRemark">{{ row.inb.tag }} · </span>
              <span>{{ row.listenAddr }}</span>
            </div>
          </template>

          <template #protocol>
            <div class="flex items-center gap-1.5">
              <Badge :variant="row.protocolBadgeVariant" class="shrink-0 text-[10px]">
                {{ row.inb.protocol?.toUpperCase() }}
              </Badge>
              <span
                v-if="row.inb.protocol === 'vless' && row.flow !== 'none'"
                class="text-[10px] font-mono px-1.5 py-0.5 rounded bg-neutral-900 text-neutral-300 border border-neutral-800 shrink-0"
              >
                {{ row.flow }}
              </span>
            </div>
          </template>

          <template #port>
            <div class="flex items-center gap-1.5 text-xs">
              <span class="text-foreground">:{{ row.displayPort }}</span>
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
                v-if="row.non443RealityWarn"
                class="text-amber-400 text-[10px]"
                title="非 443 端口 REALITY 存在阻断风险"
              >
                ⚠️
              </span>
            </div>
            <div
              v-if="isDesktop ? row.inb.externalHost : true"
              class="text-[10px] text-muted-foreground truncate"
              :class="isDesktop ? 'max-w-[150px]' : ''"
              :title="row.inb.externalHost || row.listenAddr"
            >
              {{ row.inb.externalHost || row.listenAddr }}
            </div>
          </template>

          <template #security>
            <div class="flex items-center gap-1.5">
              <Badge :variant="row.securityBadgeVariant" class="text-[10px]">
                {{ row.security.toUpperCase() }}
              </Badge>
              <span
                v-if="row.isRealityNode && row.realityStatus"
                class="inline-flex items-center gap-1 px-1.5 py-0.5 rounded text-[10px] font-mono border"
                :class="row.realityBadgeClass"
                :title="row.realityStatus.badgeText"
              >
                <span class="w-1 h-1 rounded-full" :class="row.realityDotClass" />
                <span>{{ row.realityStatus.status.toUpperCase() }}</span>
              </span>
            </div>
          </template>

          <template #users>
            <div class="flex items-center gap-1.5">
              <span class="text-foreground">{{ row.clientCount }} 用户</span>
              <span
                v-if="row.inb.subRoutes?.length"
                class="text-[10px] px-1.5 py-0.5 rounded bg-muted/60 text-muted-foreground border border-border/40"
              >
                {{ row.inb.subRoutes.length }} 线路
              </span>
            </div>
          </template>

          <template #traffic>
            <div
              :class="isDesktop ? 'flex flex-col gap-0.5' : 'flex items-center gap-2 text-[11px]'"
            >
              <span class="text-neutral-300">↑ {{ row.upText }}</span>
              <span class="text-neutral-400 text-[11px]">↓ {{ row.downText }}</span>
            </div>
          </template>

          <template #status>
            <div class="inline-flex items-center gap-1.5" :title="row.runtimeState.tooltip">
              <span class="w-1.5 h-1.5 rounded-full shrink-0" :class="row.runtimeState.dotClass" />
              <span :class="[row.runtimeState.textClass, isDesktop ? '' : 'text-[11px]']">
                {{ row.runtimeState.label }}
              </span>
            </div>
          </template>

          <template #actions>
            <div class="flex items-center justify-end gap-1.5 flex-wrap">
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
          </template>
        </InboundRowShell>

        <tr v-if="!inboundDisplayRows.length && isDesktop">
          <td colspan="8" class="p-10 text-center text-muted-foreground">
            <Radio class="w-8 h-8 text-neutral-600 mx-auto mb-1.5" />
            <p class="text-xs font-medium text-neutral-300">没有匹配的入站节点</p>
            <p class="text-[11px] text-muted-foreground mt-0.5">
              可尝试调整搜索条件，或点击右上角添加新节点
            </p>
          </td>
        </tr>
        <div
          v-if="!inboundDisplayRows.length && !isDesktop"
          class="p-8 text-center rounded-lg border border-border bg-neutral-950 text-muted-foreground"
        >
          <Radio class="w-8 h-8 text-neutral-600 mx-auto mb-1.5" />
          <p class="text-xs font-medium text-neutral-300">没有匹配的入站节点</p>
          <p class="text-[11px] text-muted-foreground mt-0.5">
            可尝试调整搜索条件，或点击右上角添加新节点
          </p>
        </div>
      </component>
    </component>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useRouter } from 'vue-router'
import { Radio } from 'lucide-vue-next'
import Badge from '../../../components/ui/Badge.vue'
import Button from '../../../components/ui/Button.vue'
import Table from '../../../components/ui/Table.vue'
import TableBody from '../../../components/ui/TableBody.vue'
import TableHeader from '../../../components/ui/TableHeader.vue'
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
import InboundRowShell from './InboundRowShell.vue'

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

const TABLE_COLS = [
  '订阅显示名称 / Tag',
  '协议与流控',
  '端口映射与网络',
  '传输安全 / 伪装',
  '用户与线路',
  '累计流量',
  '运行状态',
  '操作',
]

const router = useRouter()
const { isDesktop } = useDesktopMedia('(min-width: 640px)')
const goToNodeWorkbench = (nodeId?: number) => router.push(`/nodes/${Number(nodeId || 0)}`)

const clientCountByTag = computed<Map<string, number>>(() => {
  const map = new Map<string, number>()
  if (!Array.isArray(props.usersList) || !props.usersList.length) return map
  for (const u of props.usersList) {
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
    const nodeDirectSubDisabled = nid > 0 && node?.directSubEnabled === false

    const exposureBadges: Array<{ variant: 'secondary' | 'success' | 'warning'; label: string }> =
      []
    if (inb.subExposed === false) {
      exposureBadges.push({ variant: 'secondary', label: '仅内部中转' })
    } else if (!nodeDirectSubDisabled) {
      exposureBadges.push({ variant: 'success', label: '公开订阅' })
    }
    if (nodeDirectSubDisabled) {
      exposureBadges.push({ variant: 'warning', label: '节点仅中转' })
    }

    const clientCount = ['socks', 'http', 'dokodemo-door'].includes(inb.protocol)
      ? 0
      : hasUsersList
        ? countMap.get(inb.tag) || 0
        : getClientCount(inb, [])

    const nodeBadgeLabel =
      nid <= 0
        ? '本机'
        : !node
          ? `节点 #${nid}`
          : node.region
            ? `${node.name} (${node.region})`
            : node.name

    const displayPort = inb.externalPort || inb.port

    return {
      inb,
      displayName: inb.remark?.trim() || inb.tag,
      hasDistinctRemark: Boolean(inb.remark?.trim() && inb.remark.trim() !== inb.tag),
      showRouteId: Boolean(inb.routeId && inb.routeId > 0 && !inb.subRoutes?.length),
      listenAddr: `${inb.listen || '0.0.0.0'}:${inb.port}`,
      displayPort,
      non443RealityWarn: displayPort !== 443 && isRealityNode,
      nodeBadgeLabel,
      exposureBadges,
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
      upText: formatBytes(inb.upBytes || 0),
      downText: formatBytes(inb.downBytes || 0),
      runtimeState: getInboundRuntimeState(inb, node),
    }
  })
})
</script>
