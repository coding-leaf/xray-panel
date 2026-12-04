<template>
  <div class="space-y-4">
    <div class="grid grid-cols-1 lg:grid-cols-2 gap-4">
      <div class="rounded-lg border border-border bg-card p-4 space-y-3">
        <div class="flex items-center justify-between gap-2">
          <span class="text-xs font-semibold text-foreground flex items-center gap-1.5">
            <Server class="w-3.5 h-3.5 text-cyan-400" />
            <span>节点信息与在线心跳 (180s 口径)</span>
          </span>
          <Badge :variant="node.online ? 'success' : 'secondary'" :dot="true" class="text-[10px]">
            {{ node.online ? '在线' : '离线' }} · {{ formatLastSeen(node.lastSeenAt) }}
          </Badge>
        </div>

        <div class="flex items-center gap-1.5 flex-wrap">
          <Badge
            :variant="node.directSubEnabled === false ? 'warning' : 'success'"
            class="text-[10px]"
          >
            {{ node.directSubEnabled === false ? '仅中转落地' : '直连开放' }}
          </Badge>
          <Badge :variant="getDesiredStateBadge(node.desiredState).variant" class="text-[10px]">
            {{ getDesiredStateBadge(node.desiredState).label }}
          </Badge>
          <Badge v-if="!node.enabled" variant="secondary" class="text-[10px]">已停用</Badge>
          <Badge
            v-if="getAutoStateReasonBadge(node.autoStateReason)"
            :variant="getAutoStateReasonBadge(node.autoStateReason)!.variant"
            class="text-[10px]"
          >
            {{ getAutoStateReasonBadge(node.autoStateReason)!.label }}
          </Badge>
        </div>

        <div class="grid grid-cols-1 sm:grid-cols-2 gap-2 font-mono text-[11px]">
          <div class="p-2.5 rounded-md bg-neutral-950 border border-border/70">
            <div class="text-[10px] text-muted-foreground">节点名称 / ID</div>
            <div class="text-foreground mt-0.5 truncate" :title="node.name">
              {{ node.name }} (#{{ node.id }})
            </div>
          </div>
          <div class="p-2.5 rounded-md bg-neutral-950 border border-border/70">
            <div class="text-[10px] text-muted-foreground">公网 Host / 地区</div>
            <div class="text-foreground mt-0.5 truncate" :title="node.host">
              {{ node.host }}{{ node.region ? ` · ${node.region}` : '' }}
            </div>
          </div>
          <div class="p-2.5 rounded-md bg-neutral-950 border border-border/70">
            <div class="text-[10px] text-muted-foreground">Agent / Xray 版本</div>
            <div class="text-foreground mt-0.5 truncate">
              {{ node.agentVersion || '-' }} / {{ node.xrayVersion || '-' }}
            </div>
          </div>
          <div class="p-2.5 rounded-md bg-neutral-950 border border-border/70">
            <div class="text-[10px] text-muted-foreground">最近心跳上报</div>
            <div class="text-foreground mt-0.5 truncate">
              {{ node.lastSeenAt ? formatDateTime(node.lastSeenAt) : '从未上报' }}
            </div>
          </div>
        </div>

        <div v-if="node.remark" class="text-[11px] text-muted-foreground font-mono pt-0.5">
          备注：{{ node.remark }}
        </div>
      </div>

      <div class="rounded-lg border border-border bg-card p-4 space-y-3">
        <div class="flex items-center justify-between gap-2">
          <span class="text-xs font-semibold text-foreground flex items-center gap-1.5">
            <Cpu class="w-3.5 h-3.5 text-indigo-400" />
            <span>系统负载与配置同步</span>
          </span>
          <Badge
            v-if="remoteSyncStatus === 'error'"
            variant="destructive"
            :dot="true"
            class="text-[10px]"
          >
            同步失败
          </Badge>
          <Badge
            v-else-if="remoteSyncStatus === 'synced'"
            variant="success"
            :dot="true"
            class="text-[10px]"
          >
            已同步
          </Badge>
          <Badge
            v-else
            variant="warning"
            :dot="true"
            dot-color="bg-amber-400 animate-pulse"
            class="text-[10px]"
          >
            待同步
          </Badge>
        </div>

        <div class="grid grid-cols-2 gap-3 font-mono text-[11px]">
          <div class="p-2.5 rounded-md bg-neutral-950 border border-border/70 space-y-1.5">
            <div class="flex items-center justify-between">
              <span class="text-[10px] text-muted-foreground">CPU 负载</span>
              <span class="text-foreground font-semibold"
                >{{ (node.cpuPercent || 0).toFixed(1) }}%</span
              >
            </div>
            <div class="w-full h-1.5 rounded-full bg-neutral-800 overflow-hidden">
              <div
                class="h-full rounded-full bg-cyan-500 transition-all"
                :style="{ width: `${Math.min(100, Math.max(0, node.cpuPercent || 0))}%` }"
              />
            </div>
          </div>
          <div class="p-2.5 rounded-md bg-neutral-950 border border-border/70 space-y-1.5">
            <div class="flex items-center justify-between">
              <span class="text-[10px] text-muted-foreground">内存占用</span>
              <span class="text-foreground font-semibold"
                >{{ (node.memPercent || 0).toFixed(1) }}%</span
              >
            </div>
            <div class="w-full h-1.5 rounded-full bg-neutral-800 overflow-hidden">
              <div
                class="h-full rounded-full bg-indigo-500 transition-all"
                :style="{ width: `${Math.min(100, Math.max(0, node.memPercent || 0))}%` }"
              />
            </div>
          </div>
        </div>

        <div class="font-mono text-[11px] text-muted-foreground space-y-1">
          <div class="flex flex-wrap items-center gap-x-4 gap-y-1">
            <span>
              期望 Hash：<span class="text-foreground">{{
                formatShortHash(node.expectedConfigHash)
              }}</span>
            </span>
            <span>
              当前 Hash：<span class="text-foreground">{{
                formatShortHash(node.lastConfigHash)
              }}</span>
            </span>
          </div>
          <div class="flex items-center gap-1.5 flex-wrap pt-1">
            <button
              type="button"
              class="inline-flex items-center gap-1 px-2 py-0.5 rounded border border-cyan-500/25 bg-cyan-500/10 text-cyan-300 hover:bg-cyan-500/20 text-[10px] font-mono transition-colors"
              @click="$emit('switchTab', 'inbounds')"
            >
              <Layers class="w-3 h-3" />
              <span>{{ node.inboundCount ?? 0 }} 条关联入站</span>
            </button>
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

        <div
          v-if="node.lastSyncError"
          class="p-2.5 rounded-md bg-rose-500/10 border border-rose-500/20 text-rose-300 font-mono text-[10px] break-all flex items-start gap-1.5"
        >
          <AlertTriangle class="w-3.5 h-3.5 text-rose-400 shrink-0 mt-0.5" />
          <span>{{ node.lastSyncError }}</span>
        </div>
      </div>
    </div>

    <NodeTrafficQuotaCard
      :node="node"
      :quota-stats="quotaStats"
      :resetting-id="resettingId"
      :toggling-drain="togglingDrain"
      @reset-traffic="$emit('resetTraffic')"
      @toggle-drain="$emit('toggleDrain')"
      @toggle-enabled="$emit('toggleEnabled')"
    />

    <div class="grid grid-cols-1 lg:grid-cols-2 gap-4">
      <NodeAgentUpgradeCard
        :node="node"
        :upgrading="agentUpgrading"
        :upgrade-state="agentUpgradeState"
        @trigger="$emit('triggerAgentUpgrade', $event)"
      />

      <NodeGeoUpdateCard
        :node="node"
        :geo-updating="geoUpdating"
        :geo-result="geoResult"
        @trigger="$emit('triggerGeo')"
      />
    </div>

    <NodeOutboundRttCard
      :node-id="node.id"
      :loading="rttLoading"
      :probing="rttProbing"
      :results="rttResults"
      :probed-at="rttProbedAt"
      :status="rttStatus"
      :command-id="rttCommandId"
      :error="rttError"
      @probe="$emit('probeRtt')"
    />

    <div class="rounded-lg border border-border bg-card p-4 space-y-3">
      <div class="font-semibold text-xs text-foreground flex items-center gap-1.5">
        <Terminal class="w-3.5 h-3.5 text-amber-400" />
        <span>Agent 部署脚本与认证凭证</span>
      </div>
      <div class="grid grid-cols-1 sm:grid-cols-2 gap-2.5 font-mono text-[11px]">
        <div class="p-2.5 rounded-md bg-neutral-950 border border-border/70">
          <div class="text-[10px] text-muted-foreground">节点接入地址</div>
          <div class="text-foreground mt-0.5 truncate" :title="node.host">{{ node.host }}</div>
        </div>
        <div class="p-2.5 rounded-md bg-neutral-950 border border-border/70">
          <div class="text-[10px] text-muted-foreground">当前 Token 前缀</div>
          <div class="text-foreground mt-0.5">{{ node.tokenPrefix || '-' }}*</div>
        </div>
      </div>
      <div class="flex flex-wrap items-center gap-2 pt-1">
        <Button variant="secondary" size="sm" @click="$emit('openInstall')">
          <Terminal class="w-3.5 h-3.5 mr-1.5 text-cyan-400" />
          <span>查看安装脚本</span>
        </Button>
        <Button variant="outline" size="sm" @click="$emit('rotateToken')">
          <KeyRound class="w-3.5 h-3.5 mr-1.5 text-amber-400" />
          <span>轮换 Agent Token</span>
        </Button>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { AlertTriangle, Cpu, KeyRound, Layers, Server, Terminal } from 'lucide-vue-next'
import Badge from '../../../components/ui/Badge.vue'
import Button from '../../../components/ui/Button.vue'
import {
  formatShortHash,
  type AgentUpgradePayload,
  type NodeItem,
  type NodeSyncStatus,
  type OutboundProbeResult,
  type RemoteGeoUpdateResult,
} from '../../../api/nodes'
import { formatDateTime } from '../../../utils/format'
import {
  formatLastSeen,
  getAutoStateReasonBadge,
  getDesiredStateBadge,
  type NodeQuotaStats,
} from '../composables/useNodes'
import type { AgentUpgradeViewState } from '../types'
import NodeAgentUpgradeCard from './NodeAgentUpgradeCard.vue'
import NodeGeoUpdateCard from './NodeGeoUpdateCard.vue'
import NodeOutboundRttCard from './NodeOutboundRttCard.vue'
import NodeTrafficQuotaCard from './NodeTrafficQuotaCard.vue'

defineProps<{
  node: NodeItem
  remoteSyncStatus: NodeSyncStatus
  quotaStats: NodeQuotaStats | null
  resettingId: number | null
  togglingDrain: boolean
  geoUpdating: boolean
  geoResult: RemoteGeoUpdateResult | null
  agentUpgrading: boolean
  agentUpgradeState: AgentUpgradeViewState | null
  rttLoading: boolean
  rttProbing: boolean
  rttResults: OutboundProbeResult[]
  rttProbedAt?: string
  rttStatus?: string
  rttCommandId?: string
  rttError?: string
}>()

defineEmits<{
  (e: 'switchTab', tab: 'inbounds'): void
  (e: 'resetTraffic'): void
  (e: 'toggleDrain'): void
  (e: 'toggleEnabled'): void
  (e: 'triggerGeo'): void
  (e: 'triggerAgentUpgrade', payload?: AgentUpgradePayload): void
  (e: 'probeRtt'): void
  (e: 'openInstall'): void
  (e: 'rotateToken'): void
}>()
</script>
