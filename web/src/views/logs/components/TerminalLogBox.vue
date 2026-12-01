<template>
  <div class="rounded-lg border border-border overflow-hidden bg-neutral-950">
    <div
      class="flex items-center justify-between px-3.5 py-2 bg-neutral-900 border-b border-border text-xs"
    >
      <div class="flex items-center gap-2">
        <span class="w-2.5 h-2.5 rounded-full bg-rose-500/80 inline-block"></span>
        <span class="w-2.5 h-2.5 rounded-full bg-amber-500/80 inline-block"></span>
        <span class="w-2.5 h-2.5 rounded-full bg-emerald-500/80 inline-block"></span>
        <span class="ml-2 font-mono text-foreground font-semibold">{{ title }}</span>
      </div>
      <div class="text-muted-foreground font-mono text-xs">{{ countLabel }}</div>
    </div>

    <div
      :class="[
        'h-[600px] overflow-y-auto p-4 sm:p-5 font-[\'JetBrains_Mono\',monospace] leading-[1.7] select-text space-y-0.5 bg-neutral-950 text-foreground',
        fontSizeClass,
      ]"
    >
      <div
        v-for="(item, idx) in lines"
        :key="item._rowKey"
        class="py-0.5 px-2 rounded hover:bg-neutral-900 transition-colors flex items-start gap-3"
        :class="item._lineClass"
      >
        <span
          class="text-muted-foreground select-none shrink-0 w-10 text-right font-mono text-xs pt-0.5"
        >
          {{ Number(idx) + 1 }}
        </span>
        <span class="break-all whitespace-pre-wrap flex-1">{{ item.text }}</span>
      </div>

      <div v-if="!lines.length" class="text-center text-muted-foreground py-24 font-sans text-xs">
        <slot name="empty">暂无符合条件的日志记录</slot>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
export interface TerminalLogLine {
  text: string
  _rowKey: string
  _lineClass: string
}

withDefaults(
  defineProps<{
    title: string
    countLabel: string
    lines: TerminalLogLine[]
    fontSizeClass?: string
  }>(),
  {
    fontSizeClass: 'text-[13.5px]',
  }
)
</script>
