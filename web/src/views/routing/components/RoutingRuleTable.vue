<template>
  <div class="relative w-full overflow-hidden rounded-lg border border-border bg-neutral-950">
    <table class="w-full caption-bottom text-xs border-collapse">
      <thead class="border-b border-border bg-neutral-900 font-mono text-[11px]">
        <tr>
          <th
            class="h-9 px-3 text-center align-middle font-medium text-muted-foreground uppercase tracking-wider w-24"
          >
            次序
          </th>
          <th
            class="h-9 px-3 text-left align-middle font-medium text-muted-foreground uppercase tracking-wider"
          >
            路由目标 (Target)
          </th>
          <th
            class="h-9 px-3 text-left align-middle font-medium text-muted-foreground uppercase tracking-wider"
          >
            来源入站 (Inbounds)
          </th>
          <th
            class="h-9 px-3 text-left align-middle font-medium text-muted-foreground uppercase tracking-wider"
          >
            匹配条件矩阵
          </th>
          <th
            class="h-9 px-3 text-right align-middle font-medium text-muted-foreground uppercase tracking-wider w-44 whitespace-nowrap"
          >
            操作
          </th>
        </tr>
      </thead>
      <tbody class="divide-y divide-border/40">
        <tr
          v-for="(rule, idx) in rules"
          :key="idx"
          :draggable="true"
          @dragstart="$emit('dragstart', $event, Number(idx))"
          @dragover.prevent="$emit('dragover', $event, Number(idx))"
          @drop.prevent="$emit('drop', Number(idx))"
          @dragend="$emit('dragend')"
          class="transition-colors group"
          :class="[
            draggedIndex === idx
              ? 'opacity-30 bg-muted/30 border-dashed border-indigo-500/50'
              : dragOverIndex === idx && draggedIndex !== idx
                ? 'bg-indigo-500/10 border-t-2 border-indigo-500'
                : 'hover:bg-muted/20',
          ]"
        >
          <td class="p-2.5 text-center align-middle font-mono">
            <div class="flex items-center justify-center gap-1.5">
              <span
                class="cursor-grab active:cursor-grabbing p-1 text-muted-foreground hover:text-foreground transition-colors shrink-0"
                title="按住拖拽调整顺序"
              >
                <GripVertical class="w-4 h-4" />
              </span>
              <button
                type="button"
                @click="$emit('reorder', Number(idx))"
                class="px-1.5 py-0.5 rounded font-mono text-[11px] font-semibold bg-neutral-900 border border-border/80 text-foreground hover:border-indigo-500/60 hover:text-indigo-400 hover:bg-neutral-800 transition-all shadow-sm shrink-0"
                title="点击快速修改位次"
              >
                #{{ Number(idx) + 1 }}
              </button>
            </div>
          </td>

          <td class="p-3 align-middle font-mono">
            <div class="flex items-center gap-1.5 flex-wrap">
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
                class="px-1.5 py-0.5 rounded bg-neutral-800 text-neutral-300 border border-neutral-700 text-[10px]"
              >
                {{ rule.tag }}
              </span>
              <span
                v-if="!rule.balancerTag && rule.outboundTag && !isKnownOutbound(rule.outboundTag)"
                class="text-amber-400 text-[10px] font-semibold"
                title="系统中未配置该出站标签"
              >
                ⚠️ 未知出站
              </span>
            </div>
          </td>

          <td class="p-3 align-middle font-mono text-[11px]">
            <span v-if="rule.inboundTag?.length" class="text-foreground">
              {{ rule.inboundTag.join(', ') }}
            </span>
            <span v-else class="text-muted-foreground">全部入站</span>
          </td>

          <td class="p-3 align-middle">
            <RuleCriteriaBadges :rule="rule" />
          </td>

          <td class="p-3 align-middle text-right whitespace-nowrap">
            <div class="flex items-center justify-end gap-1.5 shrink-0">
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
          </td>
        </tr>

        <tr v-if="!rules?.length">
          <td colspan="5" class="p-8 text-center text-muted-foreground text-xs">
            暂无路由分流规则，点击上方「添加规则」或使用智能预设
          </td>
        </tr>
      </tbody>
    </table>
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
