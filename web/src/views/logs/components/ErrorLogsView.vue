<template>
  <LogStreamShell
    :is-desktop="isDesktop"
    :title="`结构化错误与诊断报告 (共 ${rows.length} 条)`"
    subtitle="后端即时故障诊断"
    dot-class="bg-rose-400"
    :columns="COLUMNS"
    :row-count="rows.length"
    empty-text="暂无匹配的错误诊断日志 (系统运行平稳)"
    mobile-empty-text="暂无匹配的错误诊断日志"
  >
    <template #desktop-rows>
      <tr v-for="row in rows" :key="row._rowKey" class="hover:bg-white/[0.03] transition-colors">
        <td class="py-3 px-4 text-gray-400 whitespace-nowrap">{{ row.time }}</td>
        <td class="py-3 px-4 whitespace-nowrap">
          <span
            class="px-2.5 py-0.5 rounded text-[11px] font-bold border font-mono"
            :class="getErrorLevelBadge(row.level)"
          >
            {{ row.level || 'ERROR' }}
          </span>
        </td>
        <td class="py-3 px-4 whitespace-nowrap">
          <span
            class="px-2 py-0.5 rounded bg-gray-800/80 text-gray-300 border border-gray-700 text-[11px]"
          >
            {{ row.module || 'core' }}
          </span>
        </td>
        <td class="py-3 px-4 text-gray-200 break-all leading-relaxed font-sans text-xs">
          <div class="font-mono text-gray-300">{{ row.message }}</div>
          <div v-if="row.smartTip" class="mt-1 text-[11px] text-amber-300/90 font-mono">
            💡 诊断建议：{{ row.smartTip }}
          </div>
        </td>
      </tr>
    </template>

    <template #mobile-cards>
      <div
        v-for="row in rows"
        :key="row._rowKey"
        class="p-3 rounded-lg bg-card border border-border space-y-2 text-xs"
      >
        <div class="flex items-center justify-between text-[11px] font-mono">
          <span class="text-muted-foreground">{{ row.time }}</span>
          <span
            class="px-2 py-0.5 rounded text-[10px] font-bold border font-mono"
            :class="getErrorLevelBadge(row.level)"
          >
            {{ row.level || 'ERROR' }}
          </span>
        </div>

        <span
          class="inline-block px-1.5 py-0.5 rounded bg-neutral-900 text-neutral-300 border border-border text-[10px] font-mono"
        >
          {{ row.module || 'core' }}
        </span>

        <div class="text-xs font-mono text-foreground break-all leading-relaxed">
          {{ row.message }}
        </div>

        <div
          v-if="row.smartTip"
          class="text-[11px] text-amber-300 bg-amber-950/40 p-2.5 rounded-md border border-amber-800/50 font-mono"
        >
          💡 {{ row.smartTip }}
        </div>
      </div>
    </template>
  </LogStreamShell>
</template>

<script setup lang="ts">
import LogStreamShell from './LogStreamShell.vue'

defineProps<{
  isDesktop: boolean
  rows: any[]
}>()

const COLUMNS = ['时间', '级别', '来源模块', '错误原因与诊断详情']

const getErrorLevelBadge = (level: string) => {
  const l = (level || '').toUpperCase()
  if (l.includes('ERROR')) return 'bg-rose-500/15 text-rose-400 border-rose-500/30'
  if (l.includes('WARN')) return 'bg-amber-500/15 text-amber-400 border-amber-500/30'
  if (l.includes('INFO')) return 'bg-cyan-500/15 text-cyan-400 border-cyan-500/30'
  return 'bg-gray-800 text-gray-300 border-gray-700'
}
</script>
