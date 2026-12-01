<template>
  <Modal
    :model-value="modelValue"
    @update:model-value="$emit('update:modelValue', $event)"
    title="调整规则优先级位次"
    description="长列表快速直达，无需重复长距离拖拽"
    size="sm"
  >
    <form @submit.prevent="$emit('confirm', localTarget)" class="space-y-4 text-xs">
      <div class="space-y-3">
        <div
          class="p-3 rounded-md bg-neutral-900 border border-border flex items-center justify-between font-mono"
        >
          <span class="text-muted-foreground">当前规则与次序:</span>
          <div class="flex items-center gap-1.5">
            <span class="text-foreground font-bold">#{{ sourceIndex + 1 }}</span>
            <Badge
              v-if="currentRule"
              :variant="getOutboundBadgeVariant(currentRule.outboundTag || '')"
            >
              {{ currentRule.outboundTag }}
            </Badge>
          </div>
        </div>

        <div class="space-y-1.5">
          <label class="block text-foreground font-medium">
            目标新位次 (范围：1 ~ {{ totalRules || 1 }})
          </label>
          <input
            ref="inputRef"
            v-model.number="localTarget"
            type="number"
            :min="1"
            :max="totalRules || 1"
            class="w-full bg-neutral-950 border border-border rounded-md px-3 py-2 text-foreground font-mono text-sm focus:outline-none focus:ring-1 focus:ring-ring"
            placeholder="输入目标序号，如 1"
            required
          />
          <p class="text-[11px] text-muted-foreground leading-relaxed">
            确认后该规则将直接移动至目标位次，其它规则将依次平移顺延。
          </p>
        </div>
      </div>

      <div class="flex justify-end gap-2.5 pt-2 border-t border-border">
        <Button
          variant="secondary"
          size="sm"
          type="button"
          @click="$emit('update:modelValue', false)"
        >
          取消
        </Button>
        <Button variant="default" size="sm" type="submit">确认调整</Button>
      </div>
    </form>
  </Modal>
</template>

<script setup lang="ts">
import { nextTick, ref, watch } from 'vue'
import Badge from '../../../components/ui/Badge.vue'
import Button from '../../../components/ui/Button.vue'
import Modal from '../../../components/ui/Modal.vue'
import { getOutboundBadgeVariant, type RoutingRule } from '../types'

const props = defineProps<{
  modelValue: boolean
  sourceIndex: number
  targetPosition: number
  totalRules: number
  currentRule: RoutingRule | null
}>()

defineEmits<{
  (e: 'update:modelValue', value: boolean): void
  (e: 'confirm', targetPosition: number): void
}>()

const localTarget = ref(1)
const inputRef = ref<HTMLInputElement | null>(null)

watch(
  () => props.modelValue,
  (open) => {
    if (open) {
      localTarget.value = props.targetPosition
      void nextTick(() => {
        setTimeout(() => {
          inputRef.value?.focus()
          inputRef.value?.select()
        }, 100)
      })
    }
  }
)
</script>
