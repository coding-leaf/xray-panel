<template>
  <div class="space-y-3">
    <!-- Desktop Error Table -->
    <div v-if="isDesktop" class="rounded-lg border border-border overflow-hidden bg-neutral-950">
      <div
        class="px-4 py-2.5 bg-neutral-900 border-b border-border flex items-center justify-between text-xs"
      >
        <div class="flex items-center gap-2 font-mono text-foreground font-semibold">
          <span class="w-2 h-2 rounded-full bg-rose-400"></span>
          <span>结构化错误与诊断报告 (共 {{ rows.length }} 条)</span>
        </div>
        <div class="text-muted-foreground font-mono text-[11px]">后端即时故障诊断</div>
      </div>

      <div class="overflow-x-auto max-h-[620px] overflow-y-auto">
        <table class="w-full text-left text-[13px] border-collapse font-sans">
          <thead
            class="text-muted-foreground bg-neutral-900 border-b border-border sticky top-0 z-10 text-xs font-semibold uppercase tracking-wider"
          >
            <tr>
              <th class="py-3 px-4">时间</th>
              <th class="py-3 px-4">级别</th>
              <th class="py-3 px-4">来源模块</th>
              <th class="py-3 px-4">错误原因与诊断详情</th>
            </tr>
          </thead>
          <tbody class="divide-y divide-gray-800/50 font-mono text-xs">
            <tr
              v-for="row in rows"
              :key="row._rowKey"
              class="hover:bg-white/[0.03] transition-colors"
            >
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
                <div class="flex items-start gap-2">
                  <span class="font-mono text-gray-300">{{ row.message }}</span>
                </div>
                <div
                  v-if="row.smartTip"
                  class="mt-1 text-[11px] text-amber-300/90 flex items-center gap-1 font-mono"
                >
                  <span>💡 诊断建议：{{ row.smartTip }}</span>
                </div>
              </td>
            </tr>
            <tr v-if="!rows.length">
              <td colspan="4" class="text-center py-16 text-gray-500 font-sans text-xs">
                暂无匹配的错误诊断日志 (系统运行平稳)
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </div>

    <!-- Mobile Error Log Stream -->
    <div v-else class="space-y-2">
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

        <div class="text-[11px] font-mono text-muted-foreground flex items-center gap-1.5">
          <span
            class="px-1.5 py-0.5 rounded bg-neutral-900 text-neutral-300 border border-border text-[10px]"
          >
            {{ row.module || 'core' }}
          </span>
        </div>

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

      <div
        v-if="!rows.length"
        class="text-center py-12 text-muted-foreground font-sans text-xs rounded-lg bg-card border border-border"
      >
        暂无匹配的错误诊断日志
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
defineProps<{
  isDesktop: boolean
  rows: any[]
}>()

const getErrorLevelBadge = (level: string) => {
  const l = (level || '').toUpperCase()
  if (l.includes('ERROR')) return 'bg-rose-500/15 text-rose-400 border-rose-500/30'
  if (l.includes('WARN')) return 'bg-amber-500/15 text-amber-400 border-amber-500/30'
  if (l.includes('INFO')) return 'bg-cyan-500/15 text-cyan-400 border-cyan-500/30'
  return 'bg-gray-800 text-gray-300 border-gray-700'
}
</script>
