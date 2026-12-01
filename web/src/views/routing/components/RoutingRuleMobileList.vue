<template>
  <div class="space-y-2.5">
    <div
      v-for="(rule, idx) in rules"
      :key="idx"
      :draggable="true"
      @dragstart="$emit('dragstart', $event, Number(idx))"
      @dragover.prevent="$emit('dragover', $event, Number(idx))"
      @drop.prevent="$emit('drop', Number(idx))"
      @dragend="$emit('dragend')"
      class="p-3 rounded-lg border bg-neutral-950 transition-all space-y-2.5"
      :class="[
        draggedIndex === idx
          ? 'opacity-30 border-dashed border-indigo-500/60'
          : dragOverIndex === idx && draggedIndex !== idx
            ? 'ring-2 ring-indigo-500/70 bg-indigo-500/10 border-indigo-500'
            : 'border-border hover:border-border/80',
      ]"
    >
      <div class="flex items-center justify-between gap-2 pb-2 border-b border-border/50">
        <div class="flex items-center gap-1.5 min-w-0">
          <span
            class="cursor-grab active:cursor-grabbing p-1 text-muted-foreground hover:text-foreground shrink-0 touch-none"
            title="按住拖拽排序"
          >
            <GripVertical class="w-4 h-4" />
          </span>
          <button
            type="button"
            @click="$emit('reorder', Number(idx))"
            class="px-1.5 py-0.5 rounded font-mono text-[11px] font-semibold bg-neutral-900 border border-border text-foreground hover:border-indigo-500/60 hover:text-indigo-400 shrink-0"
            title="点击快速修改位次"
          >
            #{{ Number(idx) + 1 }}
          </button>
          <div class="flex items-center gap-1.5 truncate">
            <Badge
              v-if="rule.balancerTag"
              variant="secondary"
              class="bg-cyan-950/50 text-cyan-400 border border-cyan-800/60"
            >
              LB: {{ rule.balancerTag }}
            </Badge>
            <Badge v-else :variant="getOutboundBadgeVariant(rule.outboundTag || '')">
              {{ rule.outboundTag }}
            </Badge>
            <span
              v-if="rule.tag"
              class="px-1.5 py-0.5 rounded bg-neutral-800 text-neutral-300 border border-neutral-700 text-[10px] shrink-0"
            >
              {{ rule.tag }}
            </span>
            <span
              v-if="!rule.balancerTag && rule.outboundTag && !isKnownOutbound(rule.outboundTag)"
              class="text-amber-400 text-[10px] font-semibold shrink-0"
              title="系统中未配置该出站标签"
            >
              ⚠️ 未知
            </span>
          </div>
        </div>

        <div class="flex items-center gap-1.5 shrink-0">
          <button
            type="button"
            class="h-8 w-8 inline-flex items-center justify-center rounded-md bg-neutral-800 border border-neutral-600/80 text-neutral-100 hover:bg-neutral-700 hover:text-white disabled:opacity-25 disabled:cursor-not-allowed transition-colors shrink-0 shadow-sm"
            :disabled="Number(idx) === 0"
            @click="$emit('move', Number(idx), -1)"
            title="上移规则"
          >
            <ArrowUp class="w-4 h-4" />
          </button>
          <button
            type="button"
            class="h-8 w-8 inline-flex items-center justify-center rounded-md bg-neutral-800 border border-neutral-600/80 text-neutral-100 hover:bg-neutral-700 hover:text-white disabled:opacity-25 disabled:cursor-not-allowed transition-colors shrink-0 shadow-sm"
            :disabled="Number(idx) === (rules?.length || 1) - 1"
            @click="$emit('move', Number(idx), 1)"
            title="下移规则"
          >
            <ArrowDown class="w-4 h-4" />
          </button>
          <Button
            variant="ghost"
            size="sm"
            class="h-8 w-8 p-0 text-brand-400 hover:text-brand-300"
            @click="$emit('edit', Number(idx))"
            title="编辑规则"
          >
            <Edit3 class="w-3.5 h-3.5" />
          </Button>
          <Button
            variant="ghost"
            size="sm"
            class="h-8 w-8 p-0 text-rose-400 hover:text-rose-300 hover:bg-rose-950/40"
            @click="$emit('delete', Number(idx))"
            title="删除规则"
          >
            <Trash2 class="w-3.5 h-3.5" />
          </Button>
        </div>
      </div>

      <div class="space-y-1.5 text-xs font-mono">
        <div v-if="rule.inboundTag?.length" class="flex items-start gap-1.5 text-[11px]">
          <span class="text-muted-foreground shrink-0 font-sans">来源入站:</span>
          <span class="text-foreground break-all">{{ rule.inboundTag.join(', ') }}</span>
        </div>
        <RuleCriteriaBadges :rule="rule" mobile />
      </div>
    </div>

    <div
      v-if="!rules?.length"
      class="p-8 text-center text-muted-foreground text-xs rounded-lg border border-border bg-neutral-950"
    >
      暂无路由分流规则，点击上方「添加规则」或使用智能预设
    </div>
  </div>
</template>

<script setup lang="ts">
import { ArrowDown, ArrowUp, Edit3, GripVertical, Trash2 } from 'lucide-vue-next'
import Badge from '../../../components/ui/Badge.vue'
import Button from '../../../components/ui/Button.vue'
import { getOutboundBadgeVariant, type RoutingRule } from '../types'
import RuleCriteriaBadges from './RuleCriteriaBadges.vue'

defineProps<{
  rules: RoutingRule[]
  draggedIndex: number | null
  dragOverIndex: number | null
  isKnownOutbound: (tag: string) => boolean
}>()

defineEmits<{
  (e: 'dragstart', event: DragEvent, idx: number): void
  (e: 'dragover', event: DragEvent, idx: number): void
  (e: 'drop', idx: number): void
  (e: 'dragend'): void
  (e: 'reorder', idx: number): void
  (e: 'move', idx: number, delta: number): void
  (e: 'edit', idx: number): void
  (e: 'delete', idx: number): void
}>()
</script>
