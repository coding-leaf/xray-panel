<template>
  <div class="rounded-lg border border-border bg-card p-4 space-y-3">
    <div class="flex items-center justify-between gap-2 flex-wrap">
      <div class="font-semibold text-xs text-foreground flex items-center gap-1.5">
        <Activity class="w-3.5 h-3.5 text-cyan-400" />
        <span>周期流量与配额监控</span>
      </div>
      <span class="text-[11px] font-mono text-muted-foreground">
        计费口径：{{ node.trafficCountMode || 'both' }} · 系数
        {{ node.trafficMultiplier > 0 ? node.trafficMultiplier : 1 }}x ·
        {{ node.billingResetDay > 0 ? `每月 ${node.billingResetDay} 日重置` : '手动重置' }}
      </span>
    </div>

    <div v-if="quotaStats?.hasLimit" class="space-y-1.5 font-mono">
      <div class="flex items-center justify-between text-[11px]">
        <span class="text-foreground">
          周期已用 {{ formatBytes(quotaStats.usedBytes) }} /
          {{ formatBytes(quotaStats.limitBytes) }}
        </span>
        <span :class="['font-semibold', quotaStats.textClass]">{{ quotaStats.displayPct }}%</span>
      </div>
      <div class="w-full h-2 rounded-full bg-neutral-800 overflow-hidden">
        <div
          :class="['h-full rounded-full transition-all', quotaStats.barClass]"
          :style="{ width: `${quotaStats.barWidth}%` }"
        />
      </div>
      <div class="text-[10px] text-muted-foreground">
        预警 {{ node.warnThresholdPct || 80 }}% / 摘流 {{ node.drainThresholdPct || 90 }}% / 熔断
        {{ node.breakThresholdPct || 95 }}%
      </div>
    </div>
    <div v-else class="text-[11px] font-mono text-muted-foreground">
      本周期已计费流量：
      <span class="text-foreground font-semibold">{{
        formatBytes(quotaStats?.usedBytes || 0)
      }}</span>
      （未配置月上限）
    </div>

    <div class="grid grid-cols-1 sm:grid-cols-2 gap-2.5 font-mono text-[11px]">
      <div class="p-2.5 rounded-md bg-neutral-950 border border-border/70 space-y-1">
        <div class="text-[10px] text-muted-foreground">本周期 Xray 精确统计</div>
        <div class="text-foreground">
          ↑ {{ formatBytes(node.cycleXrayUpBytes || 0) }} / ↓
          {{ formatBytes(node.cycleXrayDownBytes || 0) }}
        </div>
        <div class="text-[10px] text-muted-foreground">
          历史累计：↑ {{ formatBytes(node.xrayUpBytes || 0) }} / ↓
          {{ formatBytes(node.xrayDownBytes || 0) }}
        </div>
      </div>
      <div class="p-2.5 rounded-md bg-neutral-950 border border-border/70 space-y-1">
        <div class="text-[10px] text-muted-foreground">本周期物理网卡 (NIC) 统计</div>
        <div class="text-foreground">
          ↑ {{ formatBytes(node.cycleNicUpBytes || 0) }} / ↓
          {{ formatBytes(node.cycleNicDownBytes || 0) }}
        </div>
        <div class="text-[10px] text-muted-foreground">
          历史累计：↑ {{ formatBytes(node.nicUpBytes || 0) }} / ↓
          {{ formatBytes(node.nicDownBytes || 0) }}
        </div>
      </div>
    </div>

    <div
      class="p-2.5 rounded-md bg-amber-500/5 border border-amber-500/20 text-amber-200/90 text-[11px] leading-relaxed"
    >
      <span class="font-semibold text-amber-300">离线流量口径说明：</span>
      当节点离线或 Xray gRPC 统计短暂不可用期间，Agent
      会使用物理网卡增量作为兜底统计口径（可能包含宿主机非 Xray 外部流量）；恢复上线并重连后自动切回
      Xray 精确统计口径。
    </div>

    <div class="pt-2 border-t border-border/60 flex flex-wrap items-center gap-2">
      <Button
        variant="secondary"
        size="sm"
        :loading="resettingId === node.id"
        @click="$emit('resetTraffic')"
      >
        <RotateCw class="w-3.5 h-3.5 mr-1.5 text-emerald-400" />
        <span>重置周期流量</span>
      </Button>

      <Button
        v-if="node.desiredState === 'active'"
        variant="outline"
        size="sm"
        :loading="togglingDrain"
        @click="$emit('toggleDrain')"
      >
        <PauseCircle class="w-3.5 h-3.5 mr-1.5 text-amber-400" />
        <span>摘流排空 (draining)</span>
      </Button>
      <Button
        v-else
        variant="outline"
        size="sm"
        :loading="togglingDrain"
        @click="$emit('toggleDrain')"
      >
        <PlayCircle class="w-3.5 h-3.5 mr-1.5 text-emerald-400" />
        <span>恢复活跃 (active)</span>
      </Button>

      <Button variant="outline" size="sm" @click="$emit('toggleEnabled')">
        <span>{{ node.enabled ? '停用节点' : '启用节点' }}</span>
      </Button>
    </div>
  </div>
</template>

<script setup lang="ts">
import { Activity, PauseCircle, PlayCircle, RotateCw } from 'lucide-vue-next'
import Button from '../../../components/ui/Button.vue'
import type { NodeItem } from '../../../api/nodes'
import { formatBytes } from '../../../utils/format'
import type { NodeQuotaStats } from '../composables/useNodes'

defineProps<{
  node: NodeItem
  quotaStats: NodeQuotaStats | null
  resettingId: number | null
  togglingDrain: boolean
}>()

defineEmits<{
  (e: 'resetTraffic'): void
  (e: 'toggleDrain'): void
  (e: 'toggleEnabled'): void
}>()
</script>
