<template>
  <SectionCard title="连接多路复用 (Multiplex & XUDP)">
    <!-- 互斥提示：XTLS Vision 与 Multiplex 互斥 -->
    <div
      v-if="isVisionFlow"
      class="p-3 rounded-md bg-amber-500/10 border border-amber-500/30 text-amber-300 text-xs flex flex-col sm:flex-row items-start sm:items-center justify-between gap-3 mb-3"
    >
      <div class="flex items-center gap-2">
        <AlertTriangle class="w-4 h-4 text-amber-400 shrink-0" />
        <span
          >当前启用了 <strong>XTLS Vision 流控</strong>，与 Multiplex 连接复用互斥。开启需关闭
          Vision 流控。</span
        >
      </div>
      <button
        type="button"
        @click="emit('clear-vision-for-mux')"
        class="px-2.5 py-1 text-[11px] rounded bg-amber-500/20 hover:bg-amber-500/30 text-amber-200 border border-amber-500/40 shrink-0 font-medium transition-colors"
      >
        关闭 Vision 并启用 Multiplex
      </button>
    </div>

    <div class="flex items-center justify-between">
      <div class="space-y-0.5">
        <span class="font-medium text-foreground text-xs block"
          >启用 Multiplex 多路复用 (settings.multiplex)</span
        >
        <span class="text-[11px] text-muted-foreground block"
          >仅 VLESS / VMess 支持，聚合 TCP 与 UDP 连接降低握手开销</span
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
      <p
        v-if="modelValue.muxMaxInnerConns === 0 && modelValue.muxXudpMaxInnerConns === 0"
        class="text-[11px] text-amber-400"
      >
        主池与独立 XUDP 池不能同时为 0
      </p>
      <p v-if="modelValue.streamNetwork === 'xhttp'" class="text-[11px] text-amber-400">
        XHTTP 已内置 XMUX，同时开启 Multiplex 可能产生双重复用开销
      </p>

      <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
        <FormField label="共享主池最大子连接 (maxInnerConns)" hint="推荐 1~1024，0 关闭 TCP 复用">
          <input
            :value="modelValue.muxMaxInnerConns"
            type="number"
            min="0"
            max="32767"
            placeholder="8"
            class="w-full bg-neutral-950 border border-border rounded-md px-3 py-2 text-foreground font-mono focus:outline-none focus:ring-1 focus:ring-ring"
            @input="patch({ muxMaxInnerConns: Number(($event.target as HTMLInputElement).value) })"
          />
        </FormField>

        <FormField
          label="独立 XUDP 池最大子连接 (xudpMaxInnerConns)"
          hint="推荐 0~1024，0 时由主池承接 UDP"
        >
          <input
            :value="modelValue.muxXudpMaxInnerConns"
            type="number"
            min="0"
            max="32767"
            placeholder="0"
            class="w-full bg-neutral-950 border border-border rounded-md px-3 py-2 text-foreground font-mono focus:outline-none focus:ring-1 focus:ring-ring"
            @input="
              patch({ muxXudpMaxInnerConns: Number(($event.target as HTMLInputElement).value) })
            "
          />
        </FormField>

        <FormField label="主池最大复用次数 (maxReuseTimes)" hint="0 为默认 1024，单连接上限 65535">
          <input
            :value="modelValue.muxMaxReuseTimes"
            type="number"
            min="0"
            max="2147483647"
            placeholder="0"
            class="w-full bg-neutral-950 border border-border rounded-md px-3 py-2 text-foreground font-mono focus:outline-none focus:ring-1 focus:ring-ring"
            @input="patch({ muxMaxReuseTimes: Number(($event.target as HTMLInputElement).value) })"
          />
        </FormField>

        <FormField
          label="XUDP 最大复用次数 (xudpMaxReuseTimes)"
          hint="0 为默认 1024，单连接上限 65535"
        >
          <input
            :value="modelValue.muxXudpMaxReuseTimes"
            type="number"
            min="0"
            max="2147483647"
            placeholder="0"
            class="w-full bg-neutral-950 border border-border rounded-md px-3 py-2 text-foreground font-mono focus:outline-none focus:ring-1 focus:ring-ring"
            @input="
              patch({ muxXudpMaxReuseTimes: Number(($event.target as HTMLInputElement).value) })
            "
          />
        </FormField>
      </div>

      <FormField
        label="QUIC / UDP 443 转发策略 (xudpProxyUDP443)"
        hint="主池开启且 XUDP 池为 0 时，UDP 443 仍受此策略约束"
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
          <option value="skip">skip (绕过 Multiplex 直传 UDP 443)</option>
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
