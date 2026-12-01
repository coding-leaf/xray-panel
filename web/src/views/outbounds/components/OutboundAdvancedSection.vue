<template>
  <SectionCard title="高级路由与链式代理 (Relay & Sockopt)">
    <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
      <FormField
        label="前置代理出站 Tag (dialerProxy)"
        hint="经由此出站节点建立前置连接（用于 WARP 落地、前置中转或双重代理链路）"
      >
        <input
          :value="modelValue.dialerProxy"
          type="text"
          :list="dialerDatalistId"
          placeholder="例如：warp-out 或 proxy-pre"
          class="w-full bg-neutral-950 border border-border rounded-md px-3 py-2 text-foreground font-mono focus:outline-none focus:ring-1 focus:ring-ring"
          @input="patch({ dialerProxy: ($event.target as HTMLInputElement).value })"
        />
        <datalist :id="dialerDatalistId">
          <option v-for="tag in availableDialerTags" :key="tag" :value="tag" />
        </datalist>
      </FormField>

      <FormField
        label="出口绑定源 IP (sendThrough)"
        hint="多 IP 主机出口绑定特定网卡源 IP 或 origin"
      >
        <input
          :value="modelValue.sendThrough"
          type="text"
          placeholder="例如：1.2.3.4 或 origin"
          class="w-full bg-neutral-950 border border-border rounded-md px-3 py-2 text-foreground font-mono focus:outline-none focus:ring-1 focus:ring-ring"
          @input="patch({ sendThrough: ($event.target as HTMLInputElement).value })"
        />
      </FormField>
    </div>

    <div v-if="modelValue.protocol !== 'freedom'" class="pt-2">
      <FormField
        label="目标域名解析策略 (targetStrategy)"
        :hint="
          isDualStackFallback(modelValue.targetStrategy)
            ? '已选双栈优先回退策略：请确保 DNS 模块查询策略 (queryStrategy) 开启 UseIP 双栈查询，以同时获取 A 与 AAAA 记录'
            : '控制此出站节点连接目标域名时的 DNS 解析行为'
        "
      >
        <select
          :value="modelValue.targetStrategy"
          class="w-full bg-neutral-950 border border-border rounded-md px-3 py-2 text-foreground focus:outline-none focus:ring-1 focus:ring-ring font-mono"
          @change="patch({ targetStrategy: ($event.target as HTMLSelectElement).value })"
        >
          <option value="">默认 (AsIs 保持原样)</option>
          <option v-for="opt in DOMAIN_STRATEGY_OPTIONS" :key="opt.value" :value="opt.value">
            {{ 'shortLabel' in opt ? opt.shortLabel : opt.label }}
          </option>
        </select>
      </FormField>
    </div>
  </SectionCard>
</template>

<script setup lang="ts">
import FormField from '../../../components/ui/FormField.vue'
import SectionCard from '../../../components/ui/SectionCard.vue'
import { DOMAIN_STRATEGY_OPTIONS, DUAL_STACK_FALLBACK_STRATEGIES } from '../../../constants/xray'
import { nextUid } from '../../../utils/uid'
import type { OutboundFormState } from '../types'

const props = defineProps<{
  modelValue: OutboundFormState
  availableDialerTags: string[]
}>()

const emit = defineEmits<{
  (e: 'update:modelValue', val: OutboundFormState): void
}>()

const dialerDatalistId = nextUid('dialer-proxy-options')

const patch = (partial: Partial<OutboundFormState>) => {
  emit('update:modelValue', { ...props.modelValue, ...partial })
}

const isDualStackFallback = (val: string) =>
  (DUAL_STACK_FALLBACK_STRATEGIES as readonly string[]).includes(val)
</script>
