<template>
  <div class="relative w-full overflow-x-auto rounded-lg border border-border bg-neutral-950">
    <table class="w-full caption-bottom text-xs border-collapse">
      <thead class="border-b border-border bg-neutral-900">
        <tr>
          <th
            class="h-9 px-3.5 text-left align-middle font-mono text-[11px] font-medium text-muted-foreground uppercase tracking-wider"
          >
            节点与地区
          </th>
          <th
            class="h-9 px-3.5 text-left align-middle font-mono text-[11px] font-medium text-muted-foreground uppercase tracking-wider"
          >
            公网 Host
          </th>
          <th
            class="h-9 px-3.5 text-left align-middle font-mono text-[11px] font-medium text-muted-foreground uppercase tracking-wider"
          >
            入站与配置
          </th>
          <th
            class="h-9 px-3.5 text-left align-middle font-mono text-[11px] font-medium text-muted-foreground uppercase tracking-wider"
          >
            在线与调度状态
          </th>
          <th
            class="h-9 px-3.5 text-left align-middle font-mono text-[11px] font-medium text-muted-foreground uppercase tracking-wider"
          >
            版本与负载
          </th>
          <th
            class="h-9 px-3.5 text-left align-middle font-mono text-[11px] font-medium text-muted-foreground uppercase tracking-wider"
          >
            周期配额与流量
          </th>
          <th
            class="h-9 px-3.5 text-left align-middle font-mono text-[11px] font-medium text-muted-foreground uppercase tracking-wider"
          >
            同步状态
          </th>
          <th
            class="h-9 px-3.5 text-right align-middle font-mono text-[11px] font-medium text-muted-foreground uppercase tracking-wider"
          >
            操作
          </th>
        </tr>
      </thead>
      <tbody class="divide-y divide-border/40">
        <NodesMasterRow
          :master-inbound-count="masterInboundCount"
          :master-status-badge="masterStatusBadge"
          :master-cpu-percent="masterCpuPercent"
          :master-mem-percent="masterMemPercent"
          :master-xray-version="masterXrayVersion"
          :master-up-bytes="masterUpBytes"
          :master-down-bytes="masterDownBytes"
          @open-workbench="(id, tab) => $emit('openWorkbench', id, tab)"
        />

        <!-- Remote Nodes -->
        <tr
          v-for="{ node, quota, syncStatus, desiredBadge, reasonBadge } in rows"
          :key="node.id"
          class="border-b border-border/30 transition-colors hover:bg-muted/25 cursor-pointer"
          @click="$emit('openWorkbench', node.id)"
        >
          <td class="p-3.5 align-middle">
            <div class="flex items-center gap-1.5 flex-wrap">
              <span class="font-mono font-semibold text-foreground text-xs">{{ node.name }}</span>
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
            <div class="text-[11px] text-muted-foreground mt-0.5 font-mono flex items-center gap-2">
              <span>ID #{{ node.id }}</span
              ><span>·</span><span>Token: {{ node.tokenPrefix || '-' }}*</span>
            </div>
            <div
              v-if="node.remark"
              class="text-[10px] text-muted-foreground/80 mt-0.5 truncate max-w-[220px]"
              :title="node.remark"
            >
              {{ node.remark }}
            </div>
          </td>
          <td class="p-3.5 align-middle font-mono">
            <div class="text-foreground text-xs truncate max-w-[180px]" :title="node.host">
              {{ node.host }}
            </div>
          </td>
          <td class="p-3.5 align-middle">
            <div class="flex flex-col items-start gap-1.5">
              <button
                type="button"
                :class="[
                  'inline-flex items-center gap-1 px-2 py-0.5 rounded-md text-[11px] font-mono border font-medium transition-colors',
                  (node.inboundCount ?? 0) > 0
                    ? 'bg-cyan-500/10 text-cyan-300 border-cyan-500/25 hover:bg-cyan-500/20'
                    : 'bg-muted/30 text-muted-foreground border-border/50 hover:text-foreground hover:bg-muted/60',
                ]"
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
                  >独立出站</Badge
                >
                <Badge
                  v-if="node.hasCustomRouting"
                  variant="outline"
                  class="text-[10px] px-1.5 py-0 border-violet-500/30 text-violet-300 bg-violet-500/5"
                  >独立路由</Badge
                >
                <Badge
                  v-if="node.hasCustomDNS"
                  variant="outline"
                  class="text-[10px] px-1.5 py-0 border-amber-500/30 text-amber-300 bg-amber-500/5"
                  >独立DNS</Badge
                >
              </div>
            </div>
          </td>
          <td class="p-3.5 align-middle">
            <div class="flex items-center gap-1.5 flex-wrap">
              <Badge
                :variant="node.online ? 'success' : 'secondary'"
                :dot="true"
                :title="node.lastSeenAt ? formatDateTime(node.lastSeenAt) : '尚未收到心跳'"
              >
                {{ node.online ? '在线' : '离线' }} · {{ formatLastSeen(node.lastSeenAt) }}
              </Badge>
              <Badge :variant="desiredBadge.variant">{{ desiredBadge.label }}</Badge>
              <Badge v-if="reasonBadge" :variant="reasonBadge.variant" class="text-[10px]">{{
                reasonBadge.label
              }}</Badge>
            </div>
          </td>
          <td class="p-3.5 align-middle font-mono text-[11px]">
            <div class="flex items-center gap-2 text-foreground">
              <span>CPU {{ (node.cpuPercent || 0).toFixed(1) }}%</span>
              <span class="text-neutral-600">/</span>
              <span>MEM {{ (node.memPercent || 0).toFixed(1) }}%</span>
            </div>
            <div class="text-[10px] text-muted-foreground mt-0.5 truncate max-w-[190px]">
              Agent {{ node.agentVersion || '-' }} · Xray {{ node.xrayVersion || '-' }}
            </div>
          </td>
          <td class="p-3.5 align-middle font-mono text-[11px] min-w-[190px]">
            <div v-if="quota.hasLimit" class="mb-1.5">
              <div class="flex items-center justify-between gap-2 text-[10px]">
                <span class="text-neutral-200"
                  >周期 {{ formatBytes(quota.usedBytes) }} /
                  {{ formatBytes(quota.limitBytes) }}</span
                >
                <span :class="['font-semibold', quota.textClass]">{{ quota.displayPct }}%</span>
              </div>
              <div class="w-full h-1.5 rounded-full bg-neutral-800 overflow-hidden mt-1">
                <div
                  :class="['h-full rounded-full transition-all', quota.barClass]"
                  :style="{ width: `${quota.barWidth}%` }"
                />
              </div>
            </div>
            <div v-else class="text-[10px] text-neutral-300 mb-1">
              周期已用：{{ formatBytes(quota.usedBytes) }} · 不限
            </div>
            <div class="text-[10px] text-muted-foreground">
              Xray: ↑ {{ formatBytes(node.xrayUpBytes || 0) }} / ↓
              {{ formatBytes(node.xrayDownBytes || 0) }}
            </div>
            <div class="text-[10px] text-muted-foreground mt-0.5">
              NIC: ↑ {{ formatBytes(node.nicUpBytes || 0) }} / ↓
              {{ formatBytes(node.nicDownBytes || 0) }}
            </div>
          </td>
          <td class="p-3.5 align-middle max-w-[220px]">
            <NodeSyncStatusBadge :node="node" :sync-status="syncStatus" />
          </td>
          <td class="p-3.5 align-middle text-right" @click.stop>
            <div class="flex items-center justify-end gap-1.5 flex-wrap">
              <Button
                variant="secondary"
                size="sm"
                class="h-7 px-2.5 text-[11px]"
                @click="$emit('openWorkbench', node.id)"
                >工作台</Button
              >
              <Button
                variant="ghost"
                size="sm"
                class="h-7 px-2 text-[11px]"
                title="查看 Agent 安装脚本"
                @click="$emit('openInstall', node)"
                >脚本</Button
              >
              <Button
                variant="ghost"
                size="sm"
                class="h-7 px-2 text-[11px]"
                @click="$emit('openEdit', node)"
                >编辑</Button
              >
              <Button
                variant="ghost"
                size="sm"
                class="h-7 px-2 text-[11px]"
                @click="$emit('toggleEnabled', node)"
                >{{ node.enabled ? '停用' : '启用' }}</Button
              >
              <Button
                variant="ghost"
                size="sm"
                class="h-7 px-2 text-[11px] text-rose-400 hover:text-rose-300 hover:bg-rose-500/10"
                @click="$emit('openDelete', node)"
                >删除</Button
              >
            </div>
          </td>
        </tr>

        <tr v-if="!rows.length">
          <td colspan="8" class="p-8 text-center text-muted-foreground">
            <div class="flex flex-col items-center justify-center gap-1.5">
              <Server class="w-7 h-7 text-neutral-600 mb-0.5" />
              <p class="text-xs font-medium text-neutral-300">
                {{ totalNodesCount ? '没有匹配的远端节点记录' : '暂未注册远端托管节点' }}
              </p>
              <p class="text-[11px] text-muted-foreground">
                {{
                  totalNodesCount
                    ? '可尝试调整搜索关键字或状态筛选条件'
                    : '点击右上角「新增节点」生成 Token 并部署 xray-agent'
                }}
              </p>
            </div>
          </td>
        </tr>
      </tbody>
    </table>
  </div>
</template>

<script setup lang="ts">
import { Layers, Server } from 'lucide-vue-next'
import Badge from '../../../components/ui/Badge.vue'
import Button from '../../../components/ui/Button.vue'
import type { NodeItem, NodeSyncStatus } from '../../../api/nodes'
import { formatBytes, formatDateTime } from '../../../utils/format'
import { formatLastSeen, type NodeQuotaStats } from '../composables/useNodes'
import NodeSyncStatusBadge from './NodeSyncStatusBadge.vue'
import NodesMasterRow from './NodesMasterRow.vue'

export interface NodeDisplayRow {
  node: NodeItem
  quota: NodeQuotaStats
  syncStatus: NodeSyncStatus
  desiredBadge: { label: string; variant: 'success' | 'warning' | 'destructive' | 'secondary' }
  reasonBadge: { label: string; variant: 'warning' | 'destructive' | 'secondary' } | null
}

defineProps<{
  rows: NodeDisplayRow[]
  totalNodesCount: number
  masterInboundCount: number
  masterStatusBadge: { label: string; variant: 'secondary' | 'success' | 'destructive' }
  masterCpuPercent: number
  masterMemPercent: number
  masterXrayVersion: string
  masterUpBytes: number
  masterDownBytes: number
}>()

defineEmits<{
  (e: 'openWorkbench', id: number, tab?: string): void
  (e: 'openInstall', node: NodeItem): void
  (e: 'openEdit', node: NodeItem): void
  (e: 'toggleEnabled', node: NodeItem): void
  (e: 'openDelete', node: NodeItem): void
}>()
</script>
