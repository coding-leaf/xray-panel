<template>
  <div class="flex flex-wrap items-center justify-between gap-2 pb-1 border-b border-border/40">
    <div class="bg-neutral-900 p-0.5 rounded-md border border-border inline-flex">
      <button
        type="button"
        @click="$emit('switchType', 'access')"
        class="px-3 py-1 rounded text-xs font-semibold transition-all"
        :class="
          logType !== 'audit'
            ? 'bg-sky-500/15 text-sky-300 border border-sky-500/30'
            : 'text-muted-foreground hover:text-foreground'
        "
      >
        节点运行日志
      </button>
      <button
        type="button"
        @click="$emit('switchType', 'audit')"
        class="px-3 py-1 rounded text-xs font-semibold transition-all"
        :class="
          logType === 'audit'
            ? 'bg-purple-950/60 text-purple-300 border border-purple-800/50'
            : 'text-muted-foreground hover:text-foreground'
        "
      >
        面板审计日志
      </button>
    </div>
    <span class="text-[11px] font-mono text-muted-foreground">
      {{
        logType === 'audit'
          ? '全局面板运维审计（不随节点隔离）'
          : `查看节点：${nodeName || `#${nodeId}`}`
      }}
    </span>
  </div>
</template>

<script setup lang="ts">
import type { LogType } from '../composables/useMasterLogs'

defineProps<{
  logType: LogType
  nodeId: number
  nodeName?: string
}>()

defineEmits<{
  (e: 'switchType', type: LogType): void
}>()
</script>
