<template>
  <tr
    v-if="desktop"
    class="border-b border-border/30 transition-colors hover:bg-muted/30 cursor-pointer"
    :class="[{ 'bg-muted/20': active }, cvAuto ? 'cv-auto-row' : '']"
    @click="$emit('select')"
  >
    <td class="p-3.5 align-middle"><slot name="name" /></td>
    <td class="p-3.5 align-middle"><slot name="protocol" /></td>
    <td class="p-3.5 align-middle font-mono"><slot name="port" /></td>
    <td class="p-3.5 align-middle"><slot name="security" /></td>
    <td class="p-3.5 align-middle font-mono text-xs"><slot name="users" /></td>
    <td class="p-3.5 align-middle font-mono text-xs"><slot name="traffic" /></td>
    <td class="p-3.5 align-middle font-mono text-xs"><slot name="status" /></td>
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
      <div class="flex items-center gap-1.5 flex-wrap min-w-0">
        <slot name="name" />
        <slot name="protocol" />
      </div>
      <div class="shrink-0 font-mono text-xs"><slot name="status" /></div>
    </div>

    <div class="grid grid-cols-2 gap-2 text-xs font-mono">
      <div>
        <span class="text-muted-foreground text-[11px] block">端口映射 / 网络：</span>
        <div class="mt-0.5"><slot name="port" /></div>
      </div>
      <div>
        <span class="text-muted-foreground text-[11px] block">传输安全：</span>
        <div class="mt-0.5"><slot name="security" /></div>
      </div>
    </div>

    <div class="flex items-center justify-between text-xs font-mono pt-1">
      <slot name="users" />
      <slot name="traffic" />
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
}>()

defineEmits<{ (e: 'select'): void }>()
</script>
