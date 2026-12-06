<template>
  <tr
    v-if="!mobile"
    :draggable="true"
    class="transition-colors group"
    :class="[
      isDragged
        ? 'opacity-30 bg-muted/30 border-dashed border-indigo-500/50'
        : isDragOver
          ? 'bg-indigo-500/10 border-t-2 border-indigo-500'
          : 'hover:bg-muted/20',
    ]"
    @dragstart="$emit('dragstart', $event)"
    @dragover.prevent="$emit('dragover', $event)"
    @drop.prevent="$emit('drop')"
    @dragend="$emit('dragend')"
  >
    <td class="p-2.5 text-center align-middle font-mono"><slot name="order" /></td>
    <td class="p-3 align-middle font-mono"><slot name="target" /></td>
    <td class="p-3 align-middle font-mono text-[11px]"><slot name="inbounds" /></td>
    <td class="p-3 align-middle"><slot name="criteria" /></td>
    <td class="p-3 align-middle text-right whitespace-nowrap"><slot name="actions" /></td>
  </tr>

  <div
    v-else
    :draggable="true"
    class="p-3 rounded-lg border bg-neutral-950 transition-all space-y-2.5"
    :class="[
      isDragged
        ? 'opacity-30 border-dashed border-indigo-500/60'
        : isDragOver
          ? 'ring-2 ring-indigo-500/70 bg-indigo-500/10 border-indigo-500'
          : 'border-border hover:border-border/80',
    ]"
    @dragstart="$emit('dragstart', $event)"
    @dragover.prevent="$emit('dragover', $event)"
    @drop.prevent="$emit('drop')"
    @dragend="$emit('dragend')"
  >
    <div class="flex items-center justify-between gap-2 pb-2 border-b border-border/50">
      <div class="flex items-center gap-1.5 min-w-0">
        <slot name="order" />
        <slot name="target" />
      </div>
      <slot name="actions" />
    </div>

    <div class="space-y-1.5 text-xs font-mono">
      <slot name="inbounds" />
      <slot name="criteria" />
    </div>
  </div>
</template>

<script setup lang="ts">
defineProps<{
  mobile: boolean
  isDragged: boolean
  isDragOver: boolean
}>()

defineEmits<{
  (e: 'dragstart', event: DragEvent): void
  (e: 'dragover', event: DragEvent): void
  (e: 'drop'): void
  (e: 'dragend'): void
}>()
</script>
