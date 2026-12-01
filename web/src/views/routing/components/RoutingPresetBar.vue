<template>
  <div class="space-y-4">
    <div
      v-if="isEffectiveRemoteNode"
      class="px-3 py-2 rounded-lg bg-sky-500/10 border border-sky-500/30 text-sky-200 text-xs flex flex-col sm:flex-row sm:items-center justify-between gap-1.5"
    >
      <div class="flex items-center gap-2 font-mono">
        <Server class="w-3.5 h-3.5 text-sky-400 shrink-0" />
        <span>
          当前托管远端节点：<strong>{{ effectiveNode?.name || `#${effectiveNodeId}` }}</strong>
          <span v-if="effectiveNode?.region" class="text-sky-300/80">
            ({{ effectiveNode.region }})
          </span>
        </span>
      </div>
      <span class="text-[11px] text-amber-300/90 font-sans">
        当前为远端节点独立配置，<strong>不继承主控 Master</strong>（留空将使用 Xray 默认回退行为）
      </span>
    </div>

    <div
      v-if="dependenciesLoaded && isEffectiveRemoteNode && availableInboundTags.length === 0"
      class="px-3 py-2 rounded-lg bg-amber-500/10 border border-amber-500/25 text-amber-200 text-xs flex items-center gap-2"
    >
      <Info class="w-3.5 h-3.5 text-amber-400 shrink-0" />
      <span>
        当前节点暂无入站，可先预配全局/出站分流规则；如需按来源入站分流请先在「入站网关」创建入站
      </span>
    </div>

    <div class="grid grid-cols-1 lg:grid-cols-3 gap-3">
      <div class="p-3.5 rounded-lg bg-card border border-border space-y-2">
        <label
          class="block text-xs font-semibold text-foreground uppercase tracking-wider font-mono"
        >
          域名解析策略 (domainStrategy)
        </label>
        <select
          :value="domainStrategy"
          @change="$emit('update:domainStrategy', ($event.target as HTMLSelectElement).value)"
          class="w-full bg-neutral-950 border border-border rounded-md px-2.5 py-1.5 text-xs text-foreground focus:outline-none focus:ring-1 focus:ring-ring font-mono"
        >
          <option value="IPIfNonMatch">IPIfNonMatch (推荐：未命中则解析为 IP 再次匹配)</option>
          <option value="AsIs">AsIs (保持原样：仅匹配客户端直发域名)</option>
          <option value="IPOnDemand">IPOnDemand (强制实时解析IP匹配)</option>
        </select>
        <p class="text-[11px] text-muted-foreground leading-relaxed">
          配合 Inbound 域名嗅探 (Sniffing)，精准识别 TLS/HTTP 连接真实域名。
        </p>
      </div>

      <div class="p-3.5 rounded-lg bg-card border border-border lg:col-span-2 space-y-2">
        <div class="flex items-center justify-between">
          <span class="text-xs font-semibold text-foreground uppercase tracking-wider font-mono">
            智能预设向导 (快速注入常用分流规则)
          </span>
          <span class="text-[11px] text-muted-foreground font-mono">点击唤起配置向导</span>
        </div>

        <div class="flex flex-wrap gap-2 pt-1">
          <button
            v-for="preset in ROUTING_PRESET_BUTTONS"
            :key="preset.type"
            type="button"
            @click="$emit('openPreset', preset.type)"
            class="px-2.5 py-1.5 rounded-md bg-neutral-950 hover:bg-neutral-900 border border-border text-xs text-muted-foreground hover:text-foreground transition-all flex items-center gap-1.5 font-mono"
          >
            <span>{{ preset.label }}</span>
          </button>
        </div>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { Info, Server } from 'lucide-vue-next'
import type { NodeItem } from '../../../api/nodes'
import { ROUTING_PRESET_BUTTONS } from '../presets'
import type { RoutingPresetType } from '../types'

defineProps<{
  isEffectiveRemoteNode: boolean
  effectiveNode: NodeItem | null
  effectiveNodeId: number
  dependenciesLoaded: boolean
  availableInboundTags: string[]
  domainStrategy: string
}>()

defineEmits<{
  (e: 'update:domainStrategy', value: string): void
  (e: 'openPreset', type: RoutingPresetType): void
}>()
</script>
