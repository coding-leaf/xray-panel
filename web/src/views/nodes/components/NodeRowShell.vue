<template>
  <tr
    v-if="!mobile"
    class="border-b border-border/30 transition-colors hover:bg-muted/25 cursor-pointer"
    @click="$emit('select')"
  >
    <td class="p-3.5 align-middle"><slot name="identity" /></td>
    <td class="p-3.5 align-middle font-mono"><slot name="host" /></td>
    <td class="p-3.5 align-middle"><slot name="config" /></td>
    <td class="p-3.5 align-middle"><slot name="status" /></td>
    <td class="p-3.5 align-middle font-mono text-[11px]"><slot name="load" /></td>
    <td class="p-3.5 align-middle font-mono text-[11px] min-w-[190px]"><slot name="quota" /></td>
    <td class="p-3.5 align-middle max-w-[220px]"><slot name="sync" /></td>
    <td class="p-3.5 align-middle text-right" @click.stop><slot name="actions" /></td>
  </tr>

  <div
    v-else
    class="rounded-lg border border-border bg-neutral-950 p-3 space-y-2.5 cursor-pointer"
    @click="$emit('select')"
  >
    <div class="flex items-start justify-between gap-2 pb-2 border-b border-border/50">
      <div class="min-w-0 flex-1 space-y-1"><slot name="identity" /></div>
      <div class="flex flex-col items-end gap-1 shrink-0"><slot name="status" /></div>
    </div>

    <div><slot name="config" /></div>
    <div class="text-[11px] font-mono"><slot name="quota" /></div>
    <div class="grid grid-cols-2 gap-2 text-[11px] font-mono"><slot name="load" /></div>
    <slot name="sync" />

    <div
      class="pt-2 border-t border-border/40 flex flex-wrap items-center justify-end gap-1.5"
      @click.stop
    >
      <slot name="actions" />
    </div>
  </div>
</template>

<script setup lang="ts">
defineProps<{ mobile: boolean }>()
defineEmits<{ (e: 'select'): void }>()
</script>
