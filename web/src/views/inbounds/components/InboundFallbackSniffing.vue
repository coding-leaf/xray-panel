<template>
  <SectionCard title="④ 回落伪装与流量探测 (Fallbacks & Sniffing)">
    <div class="flex flex-col sm:flex-row sm:items-center justify-between gap-3 pt-1">
      <label
        v-if="['vless', 'trojan'].includes(modelValue.protocol)"
        class="flex items-center gap-2 cursor-pointer text-muted-foreground hover:text-foreground"
      >
        <input
          type="checkbox"
          :checked="modelValue.fallbacksEnabled"
          class="rounded bg-neutral-950 border-border text-neutral-200"
          @change="patch({ fallbacksEnabled: ($event.target as HTMLInputElement).checked })"
        />
        <span>启用网站回落 (Fallbacks)</span>
      </label>
      <label
        class="flex items-center gap-2 cursor-pointer text-muted-foreground hover:text-foreground"
      >
        <input
          type="checkbox"
          :checked="modelValue.sniffingEnabled"
          class="rounded bg-neutral-950 border-border text-neutral-200"
          @change="patch({ sniffingEnabled: ($event.target as HTMLInputElement).checked })"
        />
        <span>启用域名嗅探 (Sniffing)</span>
      </label>
    </div>

    <div
      v-if="['vless', 'trojan'].includes(modelValue.protocol) && modelValue.fallbacksEnabled"
      class="pt-2 border-t border-border/40 grid grid-cols-1 sm:grid-cols-2 gap-3"
    >
      <FormField label="回落目标地址/端口">
        <Input
          :model-value="modelValue.fallbackDest"
          placeholder="80 或 127.0.0.1:80"
          @update:model-value="patch({ fallbackDest: String($event) })"
        />
      </FormField>
      <FormField label="PROXY Protocol (xver)">
        <select
          :value="modelValue.fallbackXver"
          class="w-full bg-neutral-950 border border-border rounded-md px-3 h-9 text-foreground font-mono focus:outline-none focus:ring-1 focus:ring-ring"
          @change="patch({ fallbackXver: Number(($event.target as HTMLSelectElement).value) })"
        >
          <option :value="0">0 (关闭)</option>
          <option :value="1">1 (v1)</option>
          <option :value="2">2 (v2)</option>
        </select>
      </FormField>
      <FormField label="回落 ALPN 匹配 (可选)" hint="例如：h2">
        <Input
          :model-value="modelValue.fallbackAlpn"
          placeholder="h2"
          @update:model-value="patch({ fallbackAlpn: String($event) })"
        />
      </FormField>
      <FormField label="回落 HTTP 路径匹配 (可选)" hint="例如：/ray">
        <Input
          :model-value="modelValue.fallbackPath"
          placeholder="/ray"
          @update:model-value="patch({ fallbackPath: String($event) })"
        />
      </FormField>
    </div>

    <div v-if="modelValue.sniffingEnabled" class="pt-2 border-t border-border/40 space-y-3">
      <div class="flex items-center justify-between">
        <label
          class="flex items-center gap-2 cursor-pointer text-muted-foreground hover:text-foreground"
        >
          <input
            type="checkbox"
            :checked="modelValue.sniffingRouteOnly"
            class="rounded bg-neutral-950 border-border text-neutral-200"
            @change="patch({ sniffingRouteOnly: ($event.target as HTMLInputElement).checked })"
          />
          <span>仅限路由 (RouteOnly)</span>
        </label>
        <span class="text-[10px] text-muted-foreground"
          >嗅探域名仅用于路由分流决策，不修改目标连接目标地址</span
        >
      </div>
      <div>
        <label class="block text-muted-foreground font-mono text-[11px] mb-1.5"
          >探测目标协议 (DestOverride)</label
        >
        <div class="flex flex-wrap gap-4">
          <label
            v-for="dest in ['http', 'tls', 'quic', 'fakedns']"
            :key="dest"
            class="flex items-center gap-1.5 cursor-pointer text-muted-foreground hover:text-foreground"
          >
            <input
              type="checkbox"
              :checked="modelValue.sniffingDestOverride.includes(dest)"
              class="rounded bg-neutral-950 border-border text-neutral-200"
              @change="toggleDestOverride(dest, ($event.target as HTMLInputElement).checked)"
            />
            <span class="font-mono text-xs uppercase">{{ dest }}</span>
          </label>
        </div>
      </div>

      <div class="flex items-center justify-between">
        <label
          class="flex items-center gap-2 cursor-pointer text-muted-foreground hover:text-foreground"
        >
          <input
            type="checkbox"
            :checked="modelValue.sniffingMetadataOnly"
            class="rounded bg-neutral-950 border-border text-neutral-200"
            @change="patch({ sniffingMetadataOnly: ($event.target as HTMLInputElement).checked })"
          />
          <span>仅嗅探连接元数据 (MetadataOnly, 适用于 FakeDNS)</span>
        </label>
        <span class="text-[10px] text-muted-foreground">仅嗅探元数据，不读取握手数据包</span>
      </div>

      <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
        <FormField label="排除嗅探覆写域名 (DomainsExcluded, 逗号分隔)">
          <Input
            :model-value="modelValue.sniffingDomainsExcluded"
            placeholder="例如：apple.com, example.com"
            @update:model-value="patch({ sniffingDomainsExcluded: String($event) })"
          />
        </FormField>
        <FormField label="排除嗅探覆写 IP/CIDR (IPsExcluded, 逗号分隔)">
          <Input
            :model-value="modelValue.sniffingIpsExcluded"
            placeholder="例如：127.0.0.1, 10.0.0.0/8"
            @update:model-value="patch({ sniffingIpsExcluded: String($event) })"
          />
        </FormField>
      </div>
    </div>
  </SectionCard>
</template>

<script setup lang="ts">
import FormField from '../../../components/ui/FormField.vue'
import Input from '../../../components/ui/Input.vue'
import SectionCard from '../../../components/ui/SectionCard.vue'
import type { InboundFormData } from '../types'

const props = defineProps<{
  modelValue: InboundFormData
}>()

const emit = defineEmits<{
  (e: 'update:modelValue', val: InboundFormData): void
}>()

const patch = (partial: Partial<InboundFormData>) => {
  emit('update:modelValue', { ...props.modelValue, ...partial })
}

const toggleDestOverride = (dest: string, checked: boolean) => {
  const current = new Set(props.modelValue.sniffingDestOverride)
  if (checked) {
    current.add(dest)
  } else {
    current.delete(dest)
  }
  patch({ sniffingDestOverride: Array.from(current) })
}
</script>
