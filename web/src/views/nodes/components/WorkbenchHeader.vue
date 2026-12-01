<template>
  <div class="rounded-lg border border-border bg-card p-3.5 sm:p-4 space-y-3">
    <div class="flex flex-col lg:flex-row lg:items-center justify-between gap-3">
      <div class="flex flex-wrap items-center gap-2 min-w-0">
        <button
          type="button"
          class="inline-flex items-center gap-1.5 px-2.5 h-8 rounded-md border border-border bg-neutral-950 text-xs font-mono text-muted-foreground hover:text-foreground hover:bg-muted/40 transition-colors shrink-0"
          @click="$emit('back')"
        >
          <ArrowLeft class="w-3.5 h-3.5" />
          <span>节点列表</span>
        </button>

        <span class="text-muted-foreground/60 text-xs font-mono select-none">/</span>

        <div class="flex items-center gap-2 min-w-0">
          <label :for="nodeSwitcherId" class="sr-only">快速切换工作台节点</label>
          <select
            :id="nodeSwitcherId"
            :value="switcherValue"
            class="h-8 max-w-[260px] sm:max-w-[320px] bg-neutral-950 border border-border text-foreground text-xs rounded-md px-2.5 font-mono focus:outline-none focus:ring-1 focus:ring-ring"
            @change="$emit('switchNode', $event)"
          >
            <option value="0">#0 — 本机 Master (主控)</option>
            <option v-for="n in nodesList" :key="n.id" :value="String(n.id)">
              #{{ n.id }} — {{ n.name }}{{ n.region ? ` (${n.region})` : ''
              }}{{ n.online ? '' : ' [离线]' }}
            </option>
            <option v-if="!hasSwitcherMatch && rawRouteId" :value="switcherValue" disabled>
              #{{ rawRouteId }} — 未知节点
            </option>
          </select>
        </div>

        <div v-if="isMaster" class="flex items-center gap-1.5 flex-wrap">
          <Badge :variant="masterStatusBadge.variant" :dot="true" class="text-[10px]">
            {{ masterStatusBadge.label }}
          </Badge>
          <Badge variant="outline" class="text-[10px]">Xray {{ masterXrayVersion }}</Badge>
          <Badge variant="success" class="text-[10px]">本地直管</Badge>
        </div>

        <div v-else-if="currentNode" class="flex items-center gap-1.5 flex-wrap">
          <Badge
            :variant="currentNode.online ? 'success' : 'secondary'"
            :dot="true"
            class="text-[10px]"
            :title="
              currentNode.lastSeenAt ? formatDateTime(currentNode.lastSeenAt) : '尚未收到心跳'
            "
          >
            {{ currentNode.online ? '在线' : '离线' }} ·
            {{ formatLastSeen(currentNode.lastSeenAt) }}
          </Badge>
          <Badge
            :variant="getDesiredStateBadge(currentNode.desiredState).variant"
            class="text-[10px]"
          >
            {{ getDesiredStateBadge(currentNode.desiredState).label }}
          </Badge>
          <Badge
            v-if="getAutoStateReasonBadge(currentNode.autoStateReason)"
            :variant="getAutoStateReasonBadge(currentNode.autoStateReason)!.variant"
            class="text-[10px]"
          >
            {{ getAutoStateReasonBadge(currentNode.autoStateReason)!.label }}
          </Badge>
          <Badge v-if="!currentNode.enabled" variant="secondary" class="text-[10px]">已停用</Badge>
          <Badge
            v-if="remoteSyncStatus === 'error'"
            variant="destructive"
            :dot="true"
            class="text-[10px]"
            :title="currentNode.lastSyncError || '配置同步失败'"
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
      </div>

      <div class="flex flex-wrap items-center gap-1.5 shrink-0">
        <Button
          variant="secondary"
          size="sm"
          class="h-8 px-2.5 text-xs"
          :loading="headerRefreshing"
          @click="$emit('refresh')"
        >
          <RefreshCw class="w-3.5 h-3.5 mr-1.5" />
          <span>刷新</span>
        </Button>

        <template v-if="isMaster">
          <Button
            variant="outline"
            size="sm"
            class="h-8 px-2.5 text-xs"
            :loading="restartingCore"
            @click="$emit('restartMaster')"
          >
            <RotateCw class="w-3.5 h-3.5 mr-1.5 text-amber-400" />
            <span>重启本机核心</span>
          </Button>
        </template>

        <template v-else-if="currentNode">
          <Button
            v-if="currentNode.desiredState === 'active'"
            variant="outline"
            size="sm"
            class="h-8 px-2.5 text-xs"
            :loading="togglingDrain"
            @click="$emit('toggleDrain')"
          >
            <PauseCircle class="w-3.5 h-3.5 mr-1.5 text-amber-400" />
            <span>摘流排空</span>
          </Button>
          <Button
            v-else
            variant="outline"
            size="sm"
            class="h-8 px-2.5 text-xs"
            :loading="togglingDrain"
            @click="$emit('toggleDrain')"
          >
            <PlayCircle class="w-3.5 h-3.5 mr-1.5 text-emerald-400" />
            <span>恢复活跃</span>
          </Button>

          <Button
            variant="outline"
            size="sm"
            class="h-8 px-2.5 text-xs"
            @click="$emit('openInstall')"
          >
            <Terminal class="w-3.5 h-3.5 mr-1.5 text-cyan-400" />
            <span>安装脚本 / Token</span>
          </Button>

          <Button variant="outline" size="sm" class="h-8 px-2.5 text-xs" @click="$emit('openEdit')">
            <Pencil class="w-3.5 h-3.5 mr-1.5" />
            <span>编辑</span>
          </Button>

          <Button
            variant="ghost"
            size="sm"
            class="h-8 px-2.5 text-xs text-rose-400 hover:text-rose-300 hover:bg-rose-500/10"
            @click="$emit('openDelete')"
          >
            <Trash2 class="w-3.5 h-3.5 mr-1.5" />
            <span>删除</span>
          </Button>
        </template>
      </div>
    </div>

    <div
      v-if="isMaster"
      class="text-[11px] font-mono text-muted-foreground flex flex-wrap items-center gap-x-3 gap-y-1 pt-1 border-t border-border/50"
    >
      <span>本机主控节点 (ID #0)</span>
      <span>·</span>
      <span>入站：{{ masterInboundCount }} 条</span>
      <span>·</span>
      <span>服务状态：{{ masterSubState }}</span>
    </div>
    <div
      v-else-if="currentNode"
      class="text-[11px] font-mono text-muted-foreground flex flex-wrap items-center gap-x-3 gap-y-1 pt-1 border-t border-border/50"
    >
      <span>接入地址：{{ currentNode.host }}</span>
      <span v-if="currentNode.region">· 地区：{{ currentNode.region }}</span>
      <span>· Agent {{ currentNode.agentVersion || '-' }}</span>
      <span>· Xray {{ currentNode.xrayVersion || '-' }}</span>
      <span v-if="currentNode.remark" class="truncate max-w-md" :title="currentNode.remark">
        · {{ currentNode.remark }}
      </span>
    </div>
  </div>
</template>

<script setup lang="ts">
import {
  ArrowLeft,
  PauseCircle,
  Pencil,
  PlayCircle,
  RefreshCw,
  RotateCw,
  Terminal,
  Trash2,
} from 'lucide-vue-next'
import Badge from '../../../components/ui/Badge.vue'
import Button from '../../../components/ui/Button.vue'
import type { NodeItem, NodeSyncStatus } from '../../../api/nodes'
import { formatDateTime } from '../../../utils/format'
import { nextUid } from '../../../utils/uid'
import {
  formatLastSeen,
  getAutoStateReasonBadge,
  getDesiredStateBadge,
} from '../composables/useNodes'

const nodeSwitcherId = nextUid('workbench-node-select')

defineProps<{
  nodesList: NodeItem[]
  switcherValue: string
  hasSwitcherMatch: boolean
  rawRouteId: string
  isMaster: boolean
  currentNode: NodeItem | null
  remoteSyncStatus: NodeSyncStatus
  headerRefreshing: boolean
  restartingCore: boolean
  togglingDrain: boolean
  masterStatusBadge: { label: string; variant: 'secondary' | 'success' | 'destructive' }
  masterXrayVersion: string
  masterInboundCount: number
  masterSubState: string
}>()

defineEmits<{
  (e: 'back'): void
  (e: 'switchNode', event: Event): void
  (e: 'refresh'): void
  (e: 'restartMaster'): void
  (e: 'toggleDrain'): void
  (e: 'openInstall'): void
  (e: 'openEdit'): void
  (e: 'openDelete'): void
}>()
</script>
