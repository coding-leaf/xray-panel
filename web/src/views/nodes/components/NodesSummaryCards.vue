<template>
  <div class="space-y-4">
    <div class="grid grid-cols-2 lg:grid-cols-4 gap-3">
      <div class="rounded-lg border border-border bg-card p-3.5 space-y-1">
        <div class="flex items-center justify-between text-[11px] font-mono text-muted-foreground">
          <span>集群节点总数</span>
          <Server class="w-3.5 h-3.5 text-neutral-400" />
        </div>
        <div class="text-xl font-semibold font-mono text-foreground">{{ summary.total + 1 }}</div>
        <div class="text-[10px] font-mono text-muted-foreground">
          含本机 Master (#0) 与 {{ summary.total }} 台远端节点
        </div>
      </div>

      <div class="rounded-lg border border-border bg-card p-3.5 space-y-1">
        <div class="flex items-center justify-between text-[11px] font-mono text-muted-foreground">
          <span>远端在线心跳 (180s 内)</span>
          <Activity class="w-3.5 h-3.5 text-emerald-400" />
        </div>
        <div class="text-xl font-semibold font-mono text-foreground">
          <span class="text-emerald-400">{{ summary.onlineCount }}</span>
          <span class="text-xs text-muted-foreground font-normal"> / {{ summary.total }}</span>
        </div>
        <div class="text-[10px] font-mono text-muted-foreground">
          离线远端：{{ Math.max(0, summary.total - summary.onlineCount) }}
        </div>
      </div>

      <div class="rounded-lg border border-border bg-card p-3.5 space-y-1">
        <div class="flex items-center justify-between text-[11px] font-mono text-muted-foreground">
          <span>活跃可分发远端</span>
          <CheckCircle2 class="w-3.5 h-3.5 text-cyan-400" />
        </div>
        <div class="text-xl font-semibold font-mono text-foreground">{{ summary.activeCount }}</div>
        <div class="text-[10px] font-mono text-muted-foreground">需同时满足 已启用 + active</div>
      </div>

      <div class="rounded-lg border border-border bg-card p-3.5 space-y-1">
        <div class="flex items-center justify-between text-[11px] font-mono text-muted-foreground">
          <span>远端累计节点流量</span>
          <ArrowUpDown class="w-3.5 h-3.5 text-neutral-400" />
        </div>
        <div class="text-xl font-semibold font-mono text-foreground">
          {{ formatBytes(summary.totalXrayBytes) }}
        </div>
        <div class="text-[10px] font-mono text-muted-foreground">
          网卡累计：{{ formatBytes(summary.totalNicBytes) }}
        </div>
      </div>
    </div>

    <div class="flex flex-col sm:flex-row items-stretch sm:items-center justify-between gap-2.5">
      <div class="flex flex-1 flex-wrap sm:flex-nowrap items-center gap-2 max-w-2xl">
        <div class="relative flex-1 min-w-[200px]">
          <Search class="absolute left-2.5 top-2.5 w-3.5 h-3.5 text-muted-foreground" />
          <input
            :value="searchQuery"
            @input="$emit('update:searchQuery', ($event.target as HTMLInputElement).value)"
            type="text"
            placeholder="搜索远端节点名 / 公网 Host / 地区 / Token 前缀..."
            class="w-full bg-neutral-950 border border-border text-foreground text-xs rounded-md pl-8 pr-3 h-8 placeholder:text-muted-foreground font-mono focus:outline-none focus:ring-1 focus:ring-ring"
          />
        </div>

        <select
          :value="onlineFilter"
          @change="$emit('update:onlineFilter', ($event.target as HTMLSelectElement).value as any)"
          aria-label="按在线状态筛选远端节点"
          class="h-8 bg-neutral-950 border border-border text-foreground text-xs rounded-md px-2.5 font-mono focus:outline-none focus:ring-1 focus:ring-ring shrink-0"
        >
          <option value="all">全部在线状态</option>
          <option value="online">仅在线</option>
          <option value="offline">仅离线</option>
        </select>

        <select
          :value="stateFilter"
          @change="$emit('update:stateFilter', ($event.target as HTMLSelectElement).value as any)"
          aria-label="按调度状态筛选远端节点"
          class="h-8 bg-neutral-950 border border-border text-foreground text-xs rounded-md px-2.5 font-mono focus:outline-none focus:ring-1 focus:ring-ring shrink-0"
        >
          <option value="all">全部调度状态</option>
          <option value="active">active (活跃)</option>
          <option value="draining">draining (排空)</option>
          <option value="circuit_broken">circuit_broken (熔断)</option>
        </select>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { Activity, ArrowUpDown, CheckCircle2, Search, Server } from 'lucide-vue-next'
import type { NodeDesiredState } from '../../../api/nodes'
import { formatBytes } from '../../../utils/format'

defineProps<{
  summary: {
    total: number
    onlineCount: number
    activeCount: number
    errorCount: number
    totalXrayBytes: number
    totalNicBytes: number
  }
  searchQuery: string
  onlineFilter: 'all' | 'online' | 'offline'
  stateFilter: 'all' | NodeDesiredState
}>()

defineEmits<{
  (e: 'update:searchQuery', value: string): void
  (e: 'update:onlineFilter', value: 'all' | 'online' | 'offline'): void
  (e: 'update:stateFilter', value: 'all' | NodeDesiredState): void
}>()
</script>
