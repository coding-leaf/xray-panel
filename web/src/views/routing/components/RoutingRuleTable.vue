<template>
  <component
    :is="mobile ? 'div' : 'div'"
    :class="
      mobile
        ? 'space-y-2.5'
        : 'relative w-full overflow-hidden rounded-lg border border-border bg-neutral-950'
    "
  >
    <component
      :is="mobile ? 'div' : 'table'"
      :class="mobile ? 'space-y-2.5' : 'w-full caption-bottom text-xs border-collapse'"
    >
      <thead v-if="!mobile" class="border-b border-border bg-neutral-900 font-mono text-[11px]">
        <tr>
          <th
            v-for="col in TABLE_COLS"
            :key="col[0]"
            class="h-9 px-3 align-middle font-medium text-muted-foreground uppercase tracking-wider"
            :class="col[1] || 'text-left'"
          >
            {{ col[0] }}
          </th>
        </tr>
      </thead>

      <component
        :is="mobile ? 'div' : 'tbody'"
        :class="mobile ? 'space-y-2.5' : 'divide-y divide-border/40'"
      >
        <RoutingRuleRowShell
          v-for="(rule, idx) in rules"
          :key="idx"
          :mobile="mobile"
          :is-dragged="draggedIndex === idx"
          :is-drag-over="dragOverIndex === idx && draggedIndex !== idx"
          @dragstart="$emit('dragstart', $event, Number(idx))"
          @dragover="$emit('dragover', $event, Number(idx))"
          @drop="$emit('drop', Number(idx))"
          @dragend="$emit('dragend')"
        >
          <template #order>
            <div class="flex items-center gap-1.5" :class="mobile ? 'shrink-0' : 'justify-center'">
              <span
                class="cursor-grab active:cursor-grabbing p-1 text-muted-foreground hover:text-foreground transition-colors shrink-0"
                :class="mobile ? 'touch-none' : ''"
                :title="mobile ? '按住拖拽排序' : '按住拖拽调整顺序'"
              >
                <GripVertical class="w-4 h-4" />
              </span>
              <button
                type="button"
                class="px-1.5 py-0.5 rounded font-mono text-[11px] font-semibold bg-neutral-900 border border-border/80 text-foreground hover:border-indigo-500/60 hover:text-indigo-400 hover:bg-neutral-800 transition-all shadow-sm shrink-0"
                title="点击快速修改位次"
                @click="$emit('reorder', Number(idx))"
              >
                #{{ Number(idx) + 1 }}
              </button>
            </div>
          </template>

          <template #target>
            <div class="flex items-center gap-1.5" :class="mobile ? 'truncate' : 'flex-wrap'">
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
                {{ mobile ? '⚠️ 未知' : '⚠️ 未知出站' }}
              </span>
            </div>
          </template>

          <template #inbounds>
            <template v-if="!mobile">
              <span v-if="rule.inboundTag?.length" class="text-foreground">
                {{ rule.inboundTag.join(', ') }}
              </span>
              <span v-else class="text-muted-foreground">全部入站</span>
            </template>
            <div v-else-if="rule.inboundTag?.length" class="flex items-start gap-1.5 text-[11px]">
              <span class="text-muted-foreground shrink-0 font-sans">来源入站：</span>
              <span class="text-foreground break-all">{{ rule.inboundTag.join(', ') }}</span>
            </div>
          </template>

          <template #criteria>
            <RuleCriteriaBadges :rule="rule" :mobile="mobile" />
          </template>

          <template #actions>
            <div class="flex items-center justify-end gap-1.5 shrink-0">
              <button
                type="button"
                class="h-8 w-8 inline-flex items-center justify-center rounded-md bg-neutral-800 border border-neutral-600/80 text-neutral-100 hover:bg-neutral-700 hover:text-white disabled:opacity-25 disabled:cursor-not-allowed transition-colors shrink-0 shadow-sm"
                :disabled="Number(idx) === 0"
                title="上移规则"
                @click="$emit('move', Number(idx), -1)"
              >
                <ArrowUp class="w-4 h-4" />
              </button>
              <button
                type="button"
                class="h-8 w-8 inline-flex items-center justify-center rounded-md bg-neutral-800 border border-neutral-600/80 text-neutral-100 hover:bg-neutral-700 hover:text-white disabled:opacity-25 disabled:cursor-not-allowed transition-colors shrink-0 shadow-sm"
                :disabled="Number(idx) === (rules?.length || 1) - 1"
                title="下移规则"
                @click="$emit('move', Number(idx), 1)"
              >
                <ArrowDown class="w-4 h-4" />
              </button>
              <Button
                variant="ghost"
                size="sm"
                class="h-8 w-8 p-0 text-brand-400 hover:text-brand-300"
                title="编辑规则"
                @click="$emit('edit', Number(idx))"
              >
                <Edit3 class="w-3.5 h-3.5" />
              </Button>
              <Button
                variant="ghost"
                size="sm"
                class="h-8 w-8 p-0 text-rose-400 hover:text-rose-300 hover:bg-rose-950/40"
                title="删除规则"
                @click="$emit('delete', Number(idx))"
              >
                <Trash2 class="w-3.5 h-3.5" />
              </Button>
            </div>
          </template>
        </RoutingRuleRowShell>

        <tr v-if="!rules?.length && !mobile">
          <td colspan="5" class="p-8 text-center text-muted-foreground text-xs">
            暂无路由分流规则，点击上方「添加规则」或使用智能预设
          </td>
        </tr>
        <div
          v-if="!rules?.length && mobile"
          class="p-8 text-center text-muted-foreground text-xs rounded-lg border border-border bg-neutral-950"
        >
          暂无路由分流规则，点击上方「添加规则」或使用智能预设
        </div>
      </component>
    </component>
  </component>
</template>

<script setup lang="ts">
import { ArrowDown, ArrowUp, Edit3, GripVertical, Trash2 } from 'lucide-vue-next'
import Badge from '../../../components/ui/Badge.vue'
import Button from '../../../components/ui/Button.vue'
import { getOutboundBadgeVariant, type RoutingRule } from '../types'
import RoutingRuleRowShell from './RoutingRuleRowShell.vue'
import RuleCriteriaBadges from './RuleCriteriaBadges.vue'

const TABLE_COLS: Array<[string, string?]> = [
  ['次序', 'text-center w-24'],
  ['路由目标 (Target)'],
  ['来源入站 (Inbounds)'],
  ['匹配条件矩阵'],
  ['操作', 'text-right w-44 whitespace-nowrap'],
]

export interface RoutingRuleTableProps {
  rules: RoutingRule[]
  draggedIndex: number | null
  dragOverIndex: number | null
  isKnownOutbound: (tag: string) => boolean
  mobile?: boolean
}

withDefaults(defineProps<RoutingRuleTableProps>(), { mobile: false })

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
