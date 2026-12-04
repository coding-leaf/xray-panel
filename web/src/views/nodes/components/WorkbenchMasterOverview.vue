<template>
  <div class="space-y-4">
    <div class="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-4 gap-3">
      <div class="rounded-lg border border-border bg-card p-4 space-y-2">
        <div class="flex items-center justify-between text-[11px] font-mono text-muted-foreground">
          <span>本机核心状态</span>
          <Server class="w-3.5 h-3.5 text-emerald-400" />
        </div>
        <div class="flex items-center gap-2">
          <Badge :variant="masterStatusBadge.variant" :dot="true">{{
            masterStatusBadge.label
          }}</Badge>
          <span class="text-[11px] font-mono text-muted-foreground">{{ masterSubState }}</span>
        </div>
        <div class="text-[11px] font-mono text-muted-foreground">Xray {{ masterXrayVersion }}</div>
      </div>

      <div class="rounded-lg border border-border bg-card p-4 space-y-2">
        <div class="flex items-center justify-between text-[11px] font-mono text-muted-foreground">
          <span>本机 CPU / 内存</span>
          <Cpu class="w-3.5 h-3.5 text-cyan-400" />
        </div>
        <div class="text-base font-semibold font-mono text-foreground">
          {{ masterCpuPercent.toFixed(1) }}%
          <span class="text-xs font-normal text-muted-foreground">CPU</span>
          <span class="mx-1.5 text-muted-foreground/50">/</span>
          {{ masterMemPercent.toFixed(1) }}%
          <span class="text-xs font-normal text-muted-foreground">MEM</span>
        </div>
        <div class="text-[11px] font-mono text-muted-foreground truncate">
          内存：{{ formatBytes(masterMemUsedBytes) }} / {{ formatBytes(masterMemTotalBytes) }}
        </div>
      </div>

      <div class="rounded-lg border border-border bg-card p-4 space-y-2">
        <div class="flex items-center justify-between text-[11px] font-mono text-muted-foreground">
          <span>本机入站网关</span>
          <Layers class="w-3.5 h-3.5 text-cyan-400" />
        </div>
        <div class="flex items-baseline justify-between gap-2">
          <span class="text-xl font-semibold font-mono text-foreground">{{
            masterInboundCount
          }}</span>
          <button
            type="button"
            class="text-[11px] font-mono text-cyan-400 hover:text-cyan-300 transition-colors"
            @click="$emit('switchTab', 'inbounds')"
          >
            管理入站 →
          </button>
        </div>
        <div class="text-[11px] font-mono text-muted-foreground">
          ↑ {{ formatBytes(masterUpBytes) }} / ↓ {{ formatBytes(masterDownBytes) }}
        </div>
      </div>

      <div class="rounded-lg border border-border bg-card p-4 space-y-2">
        <div class="flex items-center justify-between text-[11px] font-mono text-muted-foreground">
          <span>系统运行时长</span>
          <Activity class="w-3.5 h-3.5 text-indigo-400" />
        </div>
        <div class="text-base font-semibold font-mono text-foreground">
          {{ formatUptime(masterUptimeSeconds) }}
        </div>
        <div class="text-[11px] font-mono text-muted-foreground">
          磁盘占用：{{ masterDiskPercent.toFixed(1) }}%
        </div>
      </div>
    </div>

    <div class="grid grid-cols-1 lg:grid-cols-2 gap-4">
      <div class="rounded-lg border border-border bg-card p-4 space-y-3">
        <div class="flex items-center justify-between gap-2">
          <div class="font-semibold text-xs text-foreground flex items-center gap-1.5">
            <RotateCw class="w-3.5 h-3.5 text-amber-400" />
            <span>本机 Xray 核心控制</span>
          </div>
          <Badge variant="outline" class="text-[10px]">Master #0</Badge>
        </div>
        <p class="text-[11px] text-muted-foreground leading-relaxed">
          本机 Master 节点的入站、出站、路由与 DNS
          变更会自动编译并热重载。如遇底层端口占用或核心异常，可手动触发一次全量平滑重启。
        </p>
        <div class="pt-1 flex flex-wrap items-center gap-2">
          <Button
            variant="secondary"
            size="sm"
            :loading="restartingCore"
            @click="$emit('restartMaster')"
          >
            <RotateCw class="w-3.5 h-3.5 mr-1.5 text-amber-400" />
            <span>{{ restartingCore ? '正在重启核心...' : '平滑重启本机 Xray 核心' }}</span>
          </Button>
          <Button variant="outline" size="sm" @click="$emit('switchTab', 'config')">
            <FileCode2 class="w-3.5 h-3.5 mr-1.5" />
            <span>查看配置与快照</span>
          </Button>
        </div>
      </div>

      <div class="rounded-lg border border-border bg-card p-4 space-y-3">
        <div class="flex items-center justify-between gap-2">
          <div class="font-semibold text-xs text-foreground flex items-center gap-1.5">
            <Database class="w-3.5 h-3.5 text-cyan-400" />
            <span>本机 GeoData 规则库维护</span>
          </div>
          <Badge variant="outline" class="text-[10px]">系统设置</Badge>
        </div>
        <p class="text-[11px] text-muted-foreground leading-relaxed">
          本机 Master 的 geoip.dat / geosite.dat
          路径配置与在线更新维护统一收口于「系统与审计」设置页的核心解耦配置区。
        </p>
        <div class="pt-1 flex flex-wrap items-center gap-2">
          <Button variant="secondary" size="sm" @click="$emit('openSettings')">
            <Settings class="w-3.5 h-3.5 mr-1.5 text-cyan-400" />
            <span>前往系统设置维护 GeoData</span>
          </Button>
        </div>
      </div>
    </div>

    <NodeOutboundRttCard
      :node-id="0"
      :loading="rttLoading"
      :probing="rttProbing"
      :results="rttResults"
      :probed-at="rttProbedAt"
      :status="rttStatus"
      :command-id="rttCommandId"
      :error="rttError"
      @probe="$emit('probeRtt')"
    />
  </div>
</template>

<script setup lang="ts">
import {
  Activity,
  Cpu,
  Database,
  FileCode2,
  Layers,
  RotateCw,
  Server,
  Settings,
} from 'lucide-vue-next'
import type { OutboundProbeResult } from '../../../api/nodes'
import Badge from '../../../components/ui/Badge.vue'
import Button from '../../../components/ui/Button.vue'
import { formatBytes } from '../../../utils/format'
import NodeOutboundRttCard from './NodeOutboundRttCard.vue'

defineProps<{
  masterStatusBadge: { label: string; variant: 'secondary' | 'success' | 'destructive' }
  masterSubState: string
  masterXrayVersion: string
  masterCpuPercent: number
  masterMemPercent: number
  masterMemUsedBytes: number
  masterMemTotalBytes: number
  masterInboundCount: number
  masterUpBytes: number
  masterDownBytes: number
  masterUptimeSeconds: number
  masterDiskPercent: number
  restartingCore: boolean
  rttLoading: boolean
  rttProbing: boolean
  rttResults: OutboundProbeResult[]
  rttProbedAt?: string
  rttStatus?: string
  rttCommandId?: string
  rttError?: string
}>()

defineEmits<{
  (e: 'switchTab', tab: 'inbounds' | 'config'): void
  (e: 'restartMaster'): void
  (e: 'openSettings'): void
  (e: 'probeRtt'): void
}>()

const formatUptime = (seconds: number): string => {
  if (!seconds || seconds <= 0) return '-'
  const days = Math.floor(seconds / 86400)
  const hours = Math.floor((seconds % 86400) / 3600)
  const mins = Math.floor((seconds % 3600) / 60)
  if (days > 0) return `${days}天 ${hours}小时 ${mins}分`
  return `${hours}小时 ${mins}分`
}
</script>
