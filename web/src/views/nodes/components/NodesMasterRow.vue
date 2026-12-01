<template>
  <tr
    class="border-b border-border/60 bg-muted/15 transition-colors hover:bg-muted/30 cursor-pointer"
    @click="$emit('openWorkbench', 0)"
  >
    <td class="p-3.5 align-middle">
      <div class="flex items-center gap-1.5 flex-wrap">
        <span class="font-mono font-semibold text-foreground text-xs">本机 Master</span>
        <Badge variant="default" class="text-[10px]">主控 Master</Badge>
        <Badge variant="outline" class="text-[10px]">本机</Badge>
      </div>
      <div class="text-[11px] text-muted-foreground mt-0.5 font-mono flex items-center gap-2">
        <span>ID #0</span><span>·</span><span>面板所在主机</span>
      </div>
    </td>
    <td class="p-3.5 align-middle font-mono">
      <div class="text-foreground text-xs">Local (主控本机)</div>
    </td>
    <td class="p-3.5 align-middle">
      <div class="flex flex-col items-start gap-1.5">
        <button
          type="button"
          :class="[
            'inline-flex items-center gap-1 px-2 py-0.5 rounded-md text-[11px] font-mono border font-medium transition-colors',
            masterInboundCount > 0
              ? 'bg-cyan-500/10 text-cyan-300 border-cyan-500/25 hover:bg-cyan-500/20'
              : 'bg-muted/30 text-muted-foreground border-border/50 hover:text-foreground hover:bg-muted/60',
          ]"
          title="点击直达本机 Master 工作台的「入站网关」标签页"
          @click.stop="$emit('openWorkbench', 0, 'inbounds')"
        >
          <Layers class="w-3 h-3 shrink-0" />
          <span>{{ masterInboundCount }} 条入站</span>
        </button>
        <Badge variant="outline" class="text-[10px] px-1.5 py-0 text-muted-foreground">
          本机直接托管
        </Badge>
      </div>
    </td>
    <td class="p-3.5 align-middle">
      <div class="flex items-center gap-1.5 flex-wrap">
        <Badge :variant="masterStatusBadge.variant" :dot="true">{{
          masterStatusBadge.label
        }}</Badge>
        <Badge variant="outline" class="text-[10px]">主控常驻</Badge>
      </div>
    </td>
    <td class="p-3.5 align-middle font-mono text-[11px]">
      <div class="flex items-center gap-2 text-foreground">
        <span>CPU {{ masterCpuPercent.toFixed(1) }}%</span>
        <span class="text-neutral-600">/</span>
        <span>MEM {{ masterMemPercent.toFixed(1) }}%</span>
      </div>
      <div class="text-[10px] text-muted-foreground mt-0.5 truncate max-w-[190px]">
        Xray {{ masterXrayVersion }}
      </div>
    </td>
    <td class="p-3.5 align-middle font-mono text-[11px] min-w-[190px]">
      <div class="text-[10px] text-neutral-300 mb-1">本机主控 · 不限周期配额</div>
      <div class="text-[10px] text-muted-foreground">
        Xray: ↑ {{ formatBytes(masterUpBytes) }} / ↓ {{ formatBytes(masterDownBytes) }}
      </div>
    </td>
    <td class="p-3.5 align-middle max-w-[220px]">
      <div class="space-y-1">
        <Badge variant="success" :dot="true" class="text-[10px]">本地直管</Badge>
        <div class="text-[10px] font-mono text-muted-foreground">本地配置实时生效</div>
      </div>
    </td>
    <td class="p-3.5 align-middle text-right" @click.stop>
      <div class="flex items-center justify-end gap-1.5">
        <Button
          variant="secondary"
          size="sm"
          class="h-7 px-2.5 text-[11px]"
          @click="$emit('openWorkbench', 0)"
        >
          进入工作台
        </Button>
      </div>
    </td>
  </tr>
</template>

<script setup lang="ts">
import { Layers } from 'lucide-vue-next'
import Badge from '../../../components/ui/Badge.vue'
import Button from '../../../components/ui/Button.vue'
import { formatBytes } from '../../../utils/format'

defineProps<{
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
}>()
</script>
