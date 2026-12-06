<template>
  <component :is="mobile ? 'div' : Table" :class="mobile ? 'space-y-2.5' : ''">
    <TableHeader v-if="!mobile">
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

    <component :is="mobile ? 'div' : TableBody" :class="mobile ? 'space-y-2.5' : ''">
      <!-- Pinned Master (ID 0) -->
      <NodesMasterRow
        v-if="!mobile"
        :master-inbound-count="masterInboundCount"
        :master-status-badge="masterStatusBadge"
        :master-cpu-percent="masterCpuPercent"
        :master-mem-percent="masterMemPercent"
        :master-xray-version="masterXrayVersion"
        :master-up-bytes="masterUpBytes"
        :master-down-bytes="masterDownBytes"
        @open-workbench="(id, tab) => $emit('openWorkbench', id, tab)"
      />
      <div
        v-else
        class="rounded-lg border border-border bg-card p-3 space-y-2.5 cursor-pointer"
        @click="$emit('openWorkbench', 0)"
      >
        <div class="flex items-start justify-between gap-2 pb-2 border-b border-border/50">
          <div class="min-w-0 flex-1 space-y-1">
            <div class="flex items-center gap-1.5 flex-wrap">
              <span class="font-mono font-semibold text-foreground text-xs">本机 Master</span>
              <Badge variant="default" class="text-[10px]">主控 Master</Badge>
              <Badge variant="outline" class="text-[10px]">本机</Badge>
            </div>
            <div class="font-mono text-[11px] text-muted-foreground truncate">
              Local (主控本机) · #0
            </div>
          </div>
          <div class="flex flex-col items-end gap-1 shrink-0">
            <Badge :variant="masterStatusBadge.variant" :dot="true" class="text-[10px]">
              {{ masterStatusBadge.label }}
            </Badge>
            <Badge variant="success" :dot="true" class="text-[10px]">本地直管</Badge>
          </div>
        </div>

        <div class="flex items-center gap-1.5 flex-wrap">
          <button
            type="button"
            :class="getInboundBtnClass(masterInboundCount)"
            title="点击直达本机 Master 工作台的「入站网关」标签页"
            @click.stop="$emit('openWorkbench', 0, 'inbounds')"
          >
            <Layers class="w-3 h-3 shrink-0" />
            <span>{{ masterInboundCount }} 条入站</span>
          </button>
          <Badge variant="outline" class="text-[10px] px-1.5 py-0 text-muted-foreground">
            Xray {{ masterXrayVersion }}
          </Badge>
        </div>

        <div class="grid grid-cols-2 gap-2 text-[11px] font-mono">
          <div>
            <span class="text-muted-foreground block text-[10px]">本机系统负载</span>
            <span class="text-foreground">
              CPU {{ masterCpuPercent.toFixed(1) }}% · MEM {{ masterMemPercent.toFixed(1) }}%
            </span>
          </div>
          <div>
            <span class="text-muted-foreground block text-[10px]">本机入站流量</span>
            <span class="text-foreground block">↑ {{ formatBytes(masterUpBytes) }}</span>
            <span class="text-muted-foreground block">↓ {{ formatBytes(masterDownBytes) }}</span>
          </div>
        </div>

        <div class="pt-2 border-t border-border/40 flex justify-end" @click.stop>
          <Button
            variant="secondary"
            size="sm"
            class="h-7 px-2.5 text-[11px]"
            @click="$emit('openWorkbench', 0)"
          >
            进入工作台
          </Button>
        </div>
      </div>

      <!-- Remote Nodes -->
      <NodeRowShell
        v-for="{ node, quota, syncStatus, desiredBadge, reasonBadge } in rows"
        :key="node.id"
        :mobile="mobile"
        @select="$emit('openWorkbench', node.id)"
      >
        <template #identity>
          <div class="flex items-center gap-1.5 flex-wrap">
            <span class="font-mono font-semibold text-foreground text-xs truncate">
              {{ node.name }}
            </span>
            <Badge v-if="node.region" variant="outline" class="text-[10px]">{{
              node.region
            }}</Badge>
            <Badge
              :variant="node.directSubEnabled === false ? 'warning' : 'success'"
              class="text-[10px]"
            >
              {{ node.directSubEnabled === false ? '仅中转落地' : '直连开放' }}
            </Badge>
            <Badge v-if="!node.enabled" variant="secondary" class="text-[10px]">已停用</Badge>
          </div>
          <div
            v-if="!mobile"
            class="text-[11px] text-muted-foreground mt-0.5 font-mono flex items-center gap-2"
          >
            <span>ID #{{ node.id }}</span
            ><span>·</span>
            <span>Token: {{ node.tokenPrefix || '-' }}*</span>
          </div>
          <div v-else class="font-mono text-[11px] text-muted-foreground truncate">
            {{ node.host }} · #{{ node.id }}
          </div>
          <div
            v-if="!mobile && node.remark"
            class="text-[10px] text-muted-foreground/80 mt-0.5 truncate max-w-[220px]"
            :title="node.remark"
          >
            {{ node.remark }}
          </div>
        </template>

        <template #host>
          <div class="text-foreground text-xs truncate max-w-[180px]" :title="node.host">
            {{ node.host }}
          </div>
        </template>

        <template #config>
          <div
            :class="
              mobile ? 'flex items-center gap-1.5 flex-wrap' : 'flex flex-col items-start gap-1.5'
            "
          >
            <button
              type="button"
              :class="getInboundBtnClass(node.inboundCount ?? 0)"
              title="点击直达该节点工作台的「入站网关」标签页"
              @click.stop="$emit('openWorkbench', node.id, 'inbounds')"
            >
              <Layers class="w-3 h-3 shrink-0" />
              <span>{{ node.inboundCount ?? 0 }} 条入站</span>
            </button>
            <div
              v-if="node.hasCustomOutbounds || node.hasCustomRouting || node.hasCustomDNS"
              class="flex items-center gap-1 flex-wrap"
            >
              <Badge
                v-if="node.hasCustomOutbounds"
                variant="outline"
                class="text-[10px] px-1.5 py-0 border-cyan-500/30 text-cyan-300 bg-cyan-500/5"
              >
                独立出站
              </Badge>
              <Badge
                v-if="node.hasCustomRouting"
                variant="outline"
                class="text-[10px] px-1.5 py-0 border-violet-500/30 text-violet-300 bg-violet-500/5"
              >
                独立路由
              </Badge>
              <Badge
                v-if="node.hasCustomDNS"
                variant="outline"
                class="text-[10px] px-1.5 py-0 border-amber-500/30 text-amber-300 bg-amber-500/5"
              >
                独立DNS
              </Badge>
            </div>
          </div>
        </template>

        <template #status>
          <div
            :class="
              mobile ? 'flex flex-col items-end gap-1' : 'flex items-center gap-1.5 flex-wrap'
            "
          >
            <Badge
              :variant="node.online ? 'success' : 'secondary'"
              :dot="true"
              :class="mobile ? 'text-[10px]' : ''"
              :title="node.lastSeenAt ? formatDateTime(node.lastSeenAt) : '尚未收到心跳'"
            >
              {{
                mobile
                  ? node.online
                    ? '在线'
                    : '离线'
                  : `${node.online ? '在线' : '离线'} · ${formatLastSeen(node.lastSeenAt)}`
              }}
            </Badge>
            <Badge :variant="desiredBadge.variant" :class="mobile ? 'text-[10px]' : ''">
              {{ desiredBadge.label }}
            </Badge>
            <Badge v-if="reasonBadge" :variant="reasonBadge.variant" class="text-[10px]">
              {{ reasonBadge.label }}
            </Badge>
          </div>
        </template>

        <template #load>
          <template v-if="!mobile">
            <div class="flex items-center gap-2 text-foreground">
              <span>CPU {{ (node.cpuPercent || 0).toFixed(1) }}%</span>
              <span class="text-neutral-600">/</span>
              <span>MEM {{ (node.memPercent || 0).toFixed(1) }}%</span>
            </div>
            <div class="text-[10px] text-muted-foreground mt-0.5 truncate max-w-[190px]">
              Agent {{ node.agentVersion || '-' }} · Xray {{ node.xrayVersion || '-' }}
            </div>
          </template>
          <template v-else>
            <div>
              <span class="text-muted-foreground block text-[10px]">系统负载 / 心跳</span>
              <span class="text-foreground">
                CPU {{ (node.cpuPercent || 0).toFixed(1) }}% · MEM
                {{ (node.memPercent || 0).toFixed(1) }}%
              </span>
              <span class="block text-[10px] text-muted-foreground">
                {{ formatLastSeen(node.lastSeenAt) }}
              </span>
            </div>
            <div>
              <span class="text-muted-foreground block text-[10px]">累计 Xray 流量</span>
              <span class="text-foreground block">↑ {{ formatBytes(node.xrayUpBytes || 0) }}</span>
              <span class="text-muted-foreground block">
                ↓ {{ formatBytes(node.xrayDownBytes || 0) }}
              </span>
            </div>
          </template>
        </template>

        <template #quota>
          <div v-if="quota.hasLimit" :class="mobile ? 'space-y-1' : 'mb-1.5'">
            <div class="flex items-center justify-between gap-2 text-[10px]">
              <span :class="mobile ? 'text-muted-foreground' : 'text-neutral-200'">
                {{ mobile ? '周期流量' : '周期' }} {{ formatBytes(quota.usedBytes) }} /
                {{ formatBytes(quota.limitBytes) }}
              </span>
              <span :class="['font-semibold', quota.textClass]">{{ quota.displayPct }}%</span>
            </div>
            <div
              class="w-full h-1.5 rounded-full bg-neutral-800 overflow-hidden"
              :class="mobile ? '' : 'mt-1'"
            >
              <div
                :class="['h-full rounded-full transition-all', quota.barClass]"
                :style="{ width: `${quota.barWidth}%` }"
              />
            </div>
          </div>
          <div
            v-else
            class="text-[10px]"
            :class="mobile ? 'text-muted-foreground' : 'text-neutral-300 mb-1'"
          >
            周期已用：{{ formatBytes(quota.usedBytes) }} · 不限
          </div>
          <template v-if="!mobile">
            <div class="text-[10px] text-muted-foreground">
              Xray: ↑ {{ formatBytes(node.xrayUpBytes || 0) }} / ↓
              {{ formatBytes(node.xrayDownBytes || 0) }}
            </div>
            <div class="text-[10px] text-muted-foreground mt-0.5">
              NIC: ↑ {{ formatBytes(node.nicUpBytes || 0) }} / ↓
              {{ formatBytes(node.nicDownBytes || 0) }}
            </div>
          </template>
        </template>

        <template #sync>
          <NodeSyncStatusBadge :node="node" :sync-status="syncStatus" :mobile="mobile" />
        </template>

        <template #actions>
          <div class="flex items-center justify-end gap-1.5 flex-wrap">
            <Button
              variant="secondary"
              size="sm"
              class="h-7 px-2.5 text-[11px]"
              @click="$emit('openWorkbench', node.id)"
            >
              工作台
            </Button>
            <Button
              variant="ghost"
              size="sm"
              class="h-7 px-2 text-[11px]"
              title="查看 Agent 安装脚本"
              @click="$emit('openInstall', node)"
            >
              脚本
            </Button>
            <Button
              variant="ghost"
              size="sm"
              class="h-7 px-2 text-[11px]"
              @click="$emit('openEdit', node)"
            >
              编辑
            </Button>
            <Button
              variant="ghost"
              size="sm"
              class="h-7 px-2 text-[11px]"
              @click="$emit('toggleEnabled', node)"
            >
              {{ node.enabled ? '停用' : '启用' }}
            </Button>
            <Button
              variant="ghost"
              size="sm"
              class="h-7 px-2 text-[11px] text-rose-400 hover:text-rose-300 hover:bg-rose-500/10"
              @click="$emit('openDelete', node)"
            >
              删除
            </Button>
          </div>
        </template>
      </NodeRowShell>

      <!-- Empty State -->
      <tr v-if="!rows.length && !mobile">
        <td colspan="8" class="p-8 text-center text-muted-foreground">
          <Server class="w-7 h-7 text-neutral-600 mx-auto mb-1" />
          <p class="text-xs font-medium text-neutral-300">{{ emptyTitle }}</p>
          <p class="text-[11px] text-muted-foreground mt-0.5">{{ emptyDesc }}</p>
        </td>
      </tr>
      <div
        v-if="!rows.length && mobile"
        class="p-6 text-center rounded-lg border border-border bg-neutral-950 text-muted-foreground"
      >
        <Server class="w-7 h-7 text-neutral-600 mx-auto mb-1.5" />
        <p class="text-xs font-medium text-neutral-300">{{ emptyTitle }}</p>
        <p class="text-[11px] text-muted-foreground mt-0.5">{{ emptyDesc }}</p>
      </div>
    </component>
  </component>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { Layers, Server } from 'lucide-vue-next'
import Badge from '../../../components/ui/Badge.vue'
import Button from '../../../components/ui/Button.vue'
import Table from '../../../components/ui/Table.vue'
import TableBody from '../../../components/ui/TableBody.vue'
import TableHeader from '../../../components/ui/TableHeader.vue'
import type { NodeItem, NodeSyncStatus } from '../../../api/nodes'
import { formatBytes, formatDateTime } from '../../../utils/format'
import { formatLastSeen, type NodeQuotaStats } from '../composables/useNodes'
import NodeRowShell from './NodeRowShell.vue'
import NodeSyncStatusBadge from './NodeSyncStatusBadge.vue'
import NodesMasterRow from './NodesMasterRow.vue'

export interface NodeDisplayRow {
  node: NodeItem
  quota: NodeQuotaStats
  syncStatus: NodeSyncStatus
  desiredBadge: { label: string; variant: 'success' | 'warning' | 'destructive' | 'secondary' }
  reasonBadge: { label: string; variant: 'warning' | 'destructive' | 'secondary' } | null
}

const TABLE_COLS = [
  '节点与地区',
  '公网 Host',
  '入站与配置',
  '在线与调度状态',
  '版本与负载',
  '周期配额与流量',
  '同步状态',
  '操作',
]

export interface NodesTableProps {
  rows: NodeDisplayRow[]
  totalNodesCount: number
  masterInboundCount: number
  masterStatusBadge: { label: string; variant: 'secondary' | 'success' | 'destructive' }
  masterCpuPercent: number
  masterMemPercent: number
  masterXrayVersion: string
  masterUpBytes: number
  masterDownBytes: number
  mobile?: boolean
}

const props = withDefaults(defineProps<NodesTableProps>(), { mobile: false })

defineEmits<{
  (e: 'openWorkbench', id: number, tab?: string): void
  (e: 'openInstall', node: NodeItem): void
  (e: 'openEdit', node: NodeItem): void
  (e: 'toggleEnabled', node: NodeItem): void
  (e: 'openDelete', node: NodeItem): void
}>()

const getInboundBtnClass = (count: number) => [
  'inline-flex items-center gap-1 px-2 py-0.5 rounded-md text-[11px] font-mono border font-medium transition-colors',
  count > 0
    ? 'bg-cyan-500/10 text-cyan-300 border-cyan-500/25 hover:bg-cyan-500/20'
    : 'bg-muted/30 text-muted-foreground border-border/50 hover:text-foreground hover:bg-muted/60',
]

const emptyTitle = computed(() =>
  props.totalNodesCount ? '没有匹配的远端节点记录' : '暂未注册远端托管节点'
)
const emptyDesc = computed(() =>
  props.totalNodesCount
    ? '可尝试调整搜索关键字或状态筛选条件'
    : '点击右上角「新增节点」生成 Token 并部署 xray-agent'
)
</script>
