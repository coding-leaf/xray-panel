<template>
  <SectionCard title="连接多路复用 (Mux & XUDP)">
    <!-- 互斥提示：XTLS Vision 与 Mux 互斥 -->
    <div
      v-if="isVisionFlow"
      class="p-3 rounded-md bg-amber-500/10 border border-amber-500/30 text-amber-300 text-xs flex flex-col sm:flex-row items-start sm:items-center justify-between gap-3 mb-3"
    >
      <div class="flex items-center gap-2">
        <AlertTriangle class="w-4 h-4 text-amber-400 shrink-0" />
        <span
          >当前启用了 <strong>XTLS Vision 流控</strong>，与 Mux 连接复用互斥。开启 Mux 需关闭 Vision
          流控。</span
        >
      </div>
      <button
        type="button"
        @click="emit('clear-vision-for-mux')"
        class="px-2.5 py-1 text-[11px] rounded bg-amber-500/20 hover:bg-amber-500/30 text-amber-200 border border-amber-500/40 shrink-0 font-medium transition-colors"
      >
        关闭 Vision 并启用 Mux
      </button>
    </div>

    <div class="flex items-center justify-between">
      <div class="space-y-0.5">
        <span class="font-medium text-foreground text-xs block"
          >启用 Mux 多路复用 (Mux & XUDP)</span
        >
        <span class="text-[11px] text-muted-foreground block"
          >聚合 TCP 与 UDP 连接至单条物理通道，大幅降低高延迟网络握手开销</span
        >
      </div>
      <label class="relative inline-flex items-center cursor-pointer">
        <input
          type="checkbox"
          :checked="modelValue.muxEnabled"
          @change="emit('toggle-mux', ($event.target as HTMLInputElement).checked)"
          class="sr-only peer"
        />
        <div
          class="w-9 h-5 bg-neutral-800 peer-focus:outline-none rounded-full peer peer-checked:after:translate-x-full peer-checked:after:border-white after:content-[''] after:absolute after:top-[2px] after:left-[2px] after:bg-white after:border-gray-300 after:border after:rounded-full after:h-4 after:w-4 after:transition-all peer-checked:bg-purple-600"
        ></div>
      </label>
    </div>

    <div
      v-if="modelValue.muxEnabled && !isVisionFlow"
      class="space-y-3 pt-3 border-t border-border/50 mt-3"
    >
      <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
        <FormField
          label="TCP 最大并发连接 (concurrency)"
          hint="默认 8 (范围 1~128)。填写 -1 仅关闭 TCP 复用"
        >
          <input
            :value="modelValue.muxConcurrency"
            type="number"
            min="-1"
            max="128"
            placeholder="8"
            class="w-full bg-neutral-950 border border-border rounded-md px-3 py-2 text-foreground font-mono focus:outline-none focus:ring-1 focus:ring-ring"
            @input="patch({ muxConcurrency: Number(($event.target as HTMLInputElement).value) })"
          />
        </FormField>

        <FormField
          label="XUDP 最大并发连接 (xudpConcurrency)"
          hint="默认 16 (范围 1~1024)。填写 -1 关闭 UDP 复用"
        >
          <input
            :value="modelValue.muxXudpConcurrency"
            type="number"
            min="-1"
            max="1024"
            placeholder="16"
            class="w-full bg-neutral-950 border border-border rounded-md px-3 py-2 text-foreground font-mono focus:outline-none focus:ring-1 focus:ring-ring"
            @input="
              patch({ muxXudpConcurrency: Number(($event.target as HTMLInputElement).value) })
            "
          />
        </FormField>
      </div>

      <FormField
        label="QUIC / UDP 443 转发策略 (xudpProxyUDP443)"
        hint="处理对端 443 端口 UDP 流量（主要为 QUIC）的行为"
      >
        <select
          :value="modelValue.muxXudpProxyUDP443"
          class="w-full bg-neutral-950 border border-border rounded-md px-3 py-2 text-foreground focus:outline-none focus:ring-1 focus:ring-ring font-mono"
          @change="
            patch({
              muxXudpProxyUDP443: ($event.target as HTMLSelectElement).value as
                'reject' | 'allow' | 'skip',
            })
          "
        >
          <option value="reject">reject (默认拦截 QUIC 回退至 HTTP/2 - 推荐)</option>
          <option value="allow">allow (允许复用 UDP 443 / QUIC)</option>
          <option value="skip">skip (绕过 Mux 直传 UDP 443)</option>
        </select>
      </FormField>
    </div>
  </SectionCard>
</template>

<script setup lang="ts">
import { AlertTriangle } from 'lucide-vue-next'
import FormField from '../../../components/ui/FormField.vue'
import SectionCard from '../../../components/ui/SectionCard.vue'
import type { OutboundFormState } from '../types'

const props = defineProps<{
  modelValue: OutboundFormState
  isVisionFlow: boolean
}>()

const emit = defineEmits<{
  (e: 'update:modelValue', val: OutboundFormState): void
  (e: 'toggle-mux', val: boolean): void
  (e: 'clear-vision-for-mux'): void
}>()

const patch = (partial: Partial<OutboundFormState>) => {
  emit('update:modelValue', { ...props.modelValue, ...partial })
}
</script>
