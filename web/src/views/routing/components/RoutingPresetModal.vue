<template>
  <Modal
    :model-value="modelValue"
    @update:model-value="$emit('update:modelValue', $event)"
    :title="presetData.title"
    :description="presetData.description"
    size="sm"
  >
    <div class="space-y-3 text-xs">
      <div>
        <label class="block text-foreground mb-1 font-medium">选择目标出站 (OutboundTag)</label>
        <select
          :value="presetData.selectedOutbound"
          @change="$emit('update:selectedOutbound', ($event.target as HTMLSelectElement).value)"
          class="w-full bg-neutral-950 border border-border rounded-md px-3 py-2 text-foreground font-mono focus:outline-none focus:ring-1 focus:ring-ring"
        >
          <option v-for="tag in availableOutboundTags" :key="tag" :value="tag">{{ tag }}</option>
        </select>
      </div>

      <div
        v-if="!availableOutboundTags.includes(presetData.selectedOutbound)"
        class="p-2.5 rounded-md bg-amber-950/40 border border-amber-800/50 text-amber-300 text-[11px]"
      >
        ⚠️ 当前系统中未检测到
        <code>{{ presetData.selectedOutbound }}</code>
        出站，请选择现有出站或先在「出站代理」页面创建。
      </div>

      <div
        class="p-3 rounded-md bg-neutral-950 border border-border space-y-1 font-mono text-[11px] text-muted-foreground"
      >
        <span class="block text-foreground font-bold">即将注入的匹配条件:</span>
        <div v-for="(rule, i) in presetData.rules" :key="i">- {{ formatRuleSummary(rule) }}</div>
      </div>
    </div>

    <template #footer>
      <Button variant="secondary" size="sm" @click="$emit('update:modelValue', false)">取消</Button>
      <Button variant="default" size="sm" @click="$emit('confirm')">确认注入规则</Button>
    </template>
  </Modal>
</template>

<script setup lang="ts">
import Button from '../../../components/ui/Button.vue'
import Modal from '../../../components/ui/Modal.vue'
import { formatRuleSummary } from '../presets'
import type { RoutingPresetData } from '../types'

defineProps<{
  modelValue: boolean
  presetData: RoutingPresetData
  availableOutboundTags: string[]
}>()

defineEmits<{
  (e: 'update:modelValue', value: boolean): void
  (e: 'update:selectedOutbound', value: string): void
  (e: 'confirm'): void
}>()
</script>
