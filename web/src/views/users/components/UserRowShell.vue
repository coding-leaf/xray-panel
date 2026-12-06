<template>
  <tr
    v-if="desktop"
    class="border-b border-border/30 transition-colors hover:bg-muted/40 cursor-pointer"
    :class="[{ 'bg-muted/30': active }, cvAuto ? 'cv-auto-row' : '']"
    @click="$emit('select')"
  >
    <td class="p-3.5 align-middle text-center" @click.stop><slot name="checkbox" /></td>
    <td class="p-3.5 align-middle text-xs text-foreground"><slot name="identity" /></td>
    <td class="p-3.5 align-middle text-xs text-foreground"><slot name="tags" /></td>
    <td class="p-3.5 align-middle text-xs text-foreground font-mono"><slot name="quota" /></td>
    <td class="p-3.5 align-middle text-foreground font-mono text-[11px]"><slot name="expiry" /></td>
    <td class="p-3.5 align-middle text-xs text-foreground"><slot name="status" /></td>
    <td class="p-3.5 align-middle text-right" @click.stop><slot name="actions" /></td>
  </tr>

  <div
    v-else
    class="rounded-lg border bg-neutral-950 p-3 space-y-2.5 transition-all cursor-pointer"
    :class="[
      selected
        ? 'border-indigo-500/70 bg-indigo-500/5'
        : active
          ? 'border-border bg-muted/20'
          : 'border-border hover:border-border/80',
      cvAuto ? 'cv-auto-card' : '',
    ]"
    @click="$emit('select')"
  >
    <div class="flex items-start justify-between gap-2 pb-2 border-b border-border/50">
      <div class="flex items-start gap-2 min-w-0 flex-1">
        <div class="mt-0.5 shrink-0" @click.stop><slot name="checkbox" /></div>
        <div class="min-w-0 flex-1"><slot name="identity" /></div>
      </div>
      <div class="shrink-0"><slot name="status" /></div>
    </div>

    <div class="flex items-center justify-between text-xs font-mono">
      <span class="text-muted-foreground text-[11px] shrink-0">授权节点：</span>
      <slot name="tags" />
    </div>

    <div class="font-mono text-xs"><slot name="quota" /></div>

    <div class="flex items-center justify-between text-[11px] font-mono">
      <span class="text-muted-foreground">有效期：</span>
      <slot name="expiry" />
    </div>

    <div
      class="pt-2 border-t border-border/40 flex flex-wrap items-center justify-between gap-1"
      @click.stop
    >
      <slot name="actions" />
    </div>
  </div>
</template>

<script setup lang="ts">
defineProps<{
  desktop: boolean
  selected: boolean
  active: boolean
  cvAuto: boolean
}>()

defineEmits<{ (e: 'select'): void }>()
</script>
