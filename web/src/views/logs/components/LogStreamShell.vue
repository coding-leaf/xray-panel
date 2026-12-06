<template>
  <div v-if="isDesktop" class="rounded-lg border border-border overflow-hidden bg-neutral-950">
    <div
      class="px-4 py-2.5 bg-neutral-900 border-b border-border flex items-center justify-between gap-2 text-xs"
    >
      <div class="flex items-center gap-2 font-mono text-foreground font-semibold">
        <span class="w-2 h-2 rounded-full" :class="dotClass" />
        <span>{{ title }}</span>
      </div>
      <slot name="header-right">
        <div v-if="subtitle" class="text-muted-foreground font-mono text-[11px]">
          {{ subtitle }}
        </div>
      </slot>
    </div>

    <div class="overflow-x-auto max-h-[620px] overflow-y-auto">
      <table class="w-full text-left text-xs border-collapse font-sans">
        <thead
          class="text-muted-foreground bg-neutral-900 border-b border-border sticky top-0 z-10 text-[11px] font-mono font-semibold uppercase tracking-wider"
        >
          <tr>
            <th
              v-for="col in normalizedColumns"
              :key="col.label"
              class="py-3 px-4"
              :class="col.cls"
            >
              {{ col.label }}
            </th>
          </tr>
        </thead>
        <tbody class="divide-y divide-border/50 font-mono text-xs">
          <slot name="desktop-rows" />
          <tr v-if="!rowCount">
            <td
              :colspan="normalizedColumns.length"
              class="text-center py-16 text-muted-foreground font-sans text-xs"
            >
              {{ emptyText }}
            </td>
          </tr>
        </tbody>
      </table>
    </div>
    <slot name="footer" />
  </div>

  <div v-else class="space-y-2">
    <slot name="mobile-cards" />
    <div
      v-if="!rowCount"
      class="text-center py-12 text-muted-foreground font-sans text-xs rounded-lg bg-card border border-border"
    >
      {{ mobileEmptyText || emptyText }}
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'

export type LogColumn = string | { label: string; cls?: string }

const props = defineProps<{
  isDesktop: boolean
  title: string
  subtitle?: string
  dotClass: string
  columns: LogColumn[]
  rowCount: number
  emptyText: string
  mobileEmptyText?: string
}>()

const normalizedColumns = computed(() =>
  props.columns.map((c) => (typeof c === 'string' ? { label: c } : c))
)
</script>
