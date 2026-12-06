<template>
  <tr
    v-if="desktop"
    class="border-b border-border/30 transition-colors hover:bg-muted/30 cursor-pointer"
    :class="[{ 'bg-muted/20': active }, cvAuto ? 'cv-auto-row' : '']"
    @click="$emit('select')"
  >
    <td class="p-3.5 align-middle"><slot name="tag" /></td>
    <td class="p-3.5 align-middle"><slot name="protocol" /></td>
    <td class="p-3.5 align-middle font-mono"><slot name="meta" /></td>
    <td class="p-3.5 align-middle font-mono text-[11px] text-foreground"><slot name="target" /></td>
    <td class="p-3.5 align-middle"><slot name="summary" /></td>
    <td class="p-3.5 align-middle text-right" @click.stop><slot name="actions" /></td>
  </tr>

  <div
    v-else
    class="rounded-lg border bg-neutral-950 p-3 space-y-2.5 transition-all cursor-pointer"
    :class="[
      active ? 'border-indigo-500/70 bg-indigo-500/5' : 'border-border hover:border-border/80',
      cvAuto ? 'cv-auto-card' : '',
    ]"
    @click="$emit('select')"
  >
    <div class="flex items-center justify-between gap-2 pb-2 border-b border-border/50">
      <div class="min-w-0"><slot name="tag" /></div>
      <div class="shrink-0"><slot name="protocol" /></div>
    </div>

    <div class="space-y-1.5 text-xs font-mono">
      <div class="flex items-center justify-between">
        <span class="text-muted-foreground text-[11px] shrink-0">目标端点：</span>
        <slot name="target" />
      </div>
      <div v-if="hasMeta" class="flex items-center justify-between">
        <span class="text-muted-foreground text-[11px]">传输与链路：</span>
        <slot name="meta" />
      </div>
      <slot name="summary" />
    </div>

    <div
      class="pt-2 border-t border-border/40 flex flex-wrap items-center justify-end gap-1.5"
      @click.stop
    >
      <slot name="actions" />
    </div>
  </div>
</template>

<script setup lang="ts">
defineProps<{
  desktop: boolean
  active: boolean
  cvAuto: boolean
  hasMeta: boolean
}>()

defineEmits<{ (e: 'select'): void }>()
</script>
