<template>
  <div class="rounded-lg border border-border bg-card p-4 space-y-3">
    <div class="flex flex-col sm:flex-row sm:items-center justify-between gap-2.5">
      <div class="space-y-0.5">
        <div class="font-semibold text-xs text-foreground flex items-center gap-1.5">
          <Database class="w-3.5 h-3.5 text-cyan-400" />
          <span>远端 GeoData 规则库更新</span>
        </div>
        <p class="text-[11px] text-muted-foreground font-mono">
          向该节点按需下发最新 geoip.dat / geosite.dat，校验体积并在重载失败时自动回滚。
        </p>
      </div>
      <Button
        variant="default"
        size="sm"
        :loading="geoUpdating"
        :disabled="geoUpdating"
        class="shrink-0"
        @click="$emit('trigger')"
      >
        <RotateCw class="w-3.5 h-3.5 mr-1.5" :class="{ 'animate-spin': geoUpdating }" />
        <span>{{ geoUpdating ? '节点更新中...' : '下发 GeoData 更新' }}</span>
      </Button>
    </div>

    <div
      v-if="geoUpdating"
      class="p-2.5 bg-neutral-950 rounded-md border border-sky-500/30 text-sky-300 text-[11px] font-mono flex items-center gap-2"
    >
      <span class="w-1.5 h-1.5 rounded-full bg-sky-400 animate-ping shrink-0" />
      <span>
        <template v-if="geoResult?.status === 'dispatched'">
          远端节点「{{ node.name }}」正在下载并校验 GeoData（含重载与回滚保护）...
        </template>
        <template v-else-if="geoResult?.status === 'queued'">
          已入队 GeoData 更新指令，等待节点下一次心跳领取（最多约 60s）...
        </template>
        <template v-else>正在向节点下发 GeoData 更新指令...</template>
        <template v-if="geoResult?.commandId">（{{ geoResult.commandId }}）</template>
      </span>
    </div>

    <div
      v-else-if="geoResult && geoResult.nodeId === node.id"
      class="p-2.5 rounded-md border text-[11px] font-mono space-y-1"
      :class="
        geoResult.error
          ? 'bg-rose-500/10 border-rose-500/30 text-rose-300'
          : geoResult.pending
            ? 'bg-amber-500/10 border-amber-500/30 text-amber-300'
            : 'bg-emerald-500/10 border-emerald-500/30 text-emerald-300'
      "
    >
      <div v-if="geoResult.error" class="break-all">更新失败：{{ geoResult.error }}</div>
      <div v-else-if="geoResult.pending">
        节点正在后台执行 GeoData 更新，请稍后关注节点同步状态或运行日志。
      </div>
      <div v-else class="flex flex-wrap items-center justify-between gap-2">
        <span>
          更新完成 · GeoIP {{ ((geoResult.geoipSize || 0) / 1048576).toFixed(2) }} MB | GeoSite
          {{ ((geoResult.geositeSize || 0) / 1048576).toFixed(2) }} MB | 耗时
          {{ ((geoResult.durationMs || 0) / 1000).toFixed(1) }} s
        </span>
        <span v-if="geoResult.updatedAt" class="text-emerald-200/80">
          {{ formatDateTime(geoResult.updatedAt) }}
        </span>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { Database, RotateCw } from 'lucide-vue-next'
import Button from '../../../components/ui/Button.vue'
import type { NodeItem, RemoteGeoUpdateResult } from '../../../api/nodes'
import { formatDateTime } from '../../../utils/format'

defineProps<{
  node: NodeItem
  geoUpdating: boolean
  geoResult: RemoteGeoUpdateResult | null
}>()

defineEmits<{
  (e: 'trigger'): void
}>()
</script>
