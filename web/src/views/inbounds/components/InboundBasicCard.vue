<template>
  <SectionCard title="① 基础网络与端口设置">
    <div class="grid grid-cols-1 sm:grid-cols-3 gap-3">
      <FormField label="入站标识 (Tag)" required>
        <Input
          :model-value="modelValue.tag"
          type="text"
          required
          placeholder="vless-reality"
          @update:model-value="patch({ tag: String($event) })"
        />
      </FormField>

      <FormField label="订阅显示名称 (Remark)" hint="客户端看到的节点名，留空回退 Tag">
        <Input
          :model-value="modelValue.remark"
          type="text"
          placeholder="例如：🇭🇰 香港 01 BGP"
          @update:model-value="patch({ remark: String($event) })"
        />
      </FormField>

      <FormField label="监听 IP">
        <Input
          :model-value="modelValue.listen"
          type="text"
          placeholder="0.0.0.0"
          @update:model-value="patch({ listen: String($event) })"
        />
      </FormField>

      <FormField label="内部监听端口 (Port)" required>
        <Input
          :model-value="modelValue.port"
          type="number"
          required
          placeholder="443"
          @update:model-value="patch({ port: Number($event) })"
        />
      </FormField>

      <FormField label="归属节点 (Node)" hint="选择本机 Master 或已注册托管节点">
        <select
          :value="modelValue.nodeId"
          class="w-full bg-neutral-950 border border-border rounded-md px-3 h-9 text-foreground font-mono focus:outline-none focus:ring-1 focus:ring-ring"
          @change="onNodeIdChange(Number(($event.target as HTMLSelectElement).value))"
        >
          <option :value="0">0 — 本机 Master (默认)</option>
          <option v-for="n in nodesList || []" :key="n.id" :value="n.id">
            {{ n.name }} ({{ n.host }}{{ n.region ? ` · ${n.region}` : '' }})
          </option>
        </select>
      </FormField>

      <FormField
        v-if="modelValue.subExposed"
        label="显示排序权重 (Sort Order)"
        hint="数值越小越靠前 (默认 0)"
      >
        <Input
          :model-value="modelValue.sortOrder"
          type="number"
          placeholder="0"
          @update:model-value="patch({ sortOrder: Number($event) })"
        />
      </FormField>

      <FormField
        v-if="modelValue.subExposed"
        label="外部公网端口 (External Port)"
        hint="前置 Nginx 反代或映射端口"
      >
        <Input
          :model-value="modelValue.externalPort"
          type="number"
          placeholder="443 (默认443)"
          @update:model-value="patch({ externalPort: Number($event) })"
        />
      </FormField>

      <div v-if="modelValue.subExposed" class="sm:col-span-2">
        <FormField label="外部域名/IP (External Host)" hint="客户端订阅下发的主机地址">
          <Input
            :model-value="modelValue.externalHost"
            type="text"
            placeholder="留空则继承归属节点 Host 或全局域名"
            @update:model-value="patch({ externalHost: String($event) })"
          />
        </FormField>
      </div>
    </div>

    <!-- 对外提供订阅开关 (subExposed) -->
    <div class="pt-2 space-y-2">
      <label
        class="flex items-start justify-between gap-3 p-3 rounded-md border cursor-pointer transition-colors"
        :class="
          modelValue.subExposed
            ? 'border-emerald-500/35 bg-emerald-500/5 hover:border-emerald-500/50'
            : 'border-amber-500/35 bg-amber-500/5 hover:border-amber-500/50'
        "
      >
        <div class="space-y-1">
          <div class="flex items-center gap-2 flex-wrap">
            <span class="text-xs font-semibold text-foreground"> 对外提供订阅 (subExposed) </span>
            <Badge :variant="modelValue.subExposed ? 'success' : 'secondary'" class="text-[10px]">
              {{ modelValue.subExposed ? '公开订阅' : '仅内部中转' }}
            </Badge>
          </div>
          <p class="text-[10px] text-muted-foreground leading-relaxed font-mono">
            {{
              modelValue.subExposed
                ? '开启：授权用户可通过聚合订阅与单节点分享连接此入站。'
                : '关闭：仅作内部中转落地或本地监听，已收起外网订阅/分流/用户授权项，保存时不向任何用户下发。'
            }}
          </p>
        </div>
        <input
          type="checkbox"
          :checked="modelValue.subExposed"
          class="rounded bg-neutral-900 border-border text-neutral-200 mt-0.5 shrink-0"
          @change="onSubExposedChange(($event.target as HTMLInputElement).checked)"
        />
      </label>

      <div
        v-if="isSelectedNodeDirectDisabled"
        class="p-2.5 rounded-md bg-amber-500/10 border border-amber-500/25 text-amber-300 text-[11px] flex items-start gap-2"
      >
        <AlertTriangle class="w-3.5 h-3.5 text-amber-400 shrink-0 mt-0.5" />
        <span>所属节点已锁死为仅中转落地，不对外提供直连订阅</span>
      </div>
    </div>

    <!-- Non-443 Port Alert -->
    <div
      v-if="
        modelValue.subExposed &&
        (modelValue.externalPort || modelValue.port) !== 443 &&
        modelValue.security === 'reality'
      "
      class="p-2.5 rounded-md bg-amber-500/10 border border-amber-500/20 text-amber-300 text-[11px] flex items-start gap-2"
    >
      <AlertTriangle class="w-3.5 h-3.5 text-amber-400 shrink-0 mt-0.5" />
      <span
        >当前配置了 REALITY 伪装，但公网端口为
        <b>{{ modelValue.externalPort || modelValue.port }}</b>（非 443）。监听非 443 端口可能存在
        GFW 嗅探阻断风险，建议映射为 443 端口。</span
      >
    </div>
  </SectionCard>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { AlertTriangle } from 'lucide-vue-next'
import Badge from '../../../components/ui/Badge.vue'
import Input from '../../../components/ui/Input.vue'
import FormField from '../../../components/ui/FormField.vue'
import SectionCard from '../../../components/ui/SectionCard.vue'
import type { NodeItem } from '../../../api/nodes'
import type { InboundFormData } from '../types'

const props = defineProps<{
  modelValue: InboundFormData
  isEditing: boolean
  usersList: any[]
  nodesList?: NodeItem[]
}>()

const emit = defineEmits<{
  (e: 'update:modelValue', val: InboundFormData): void
}>()

const patch = (partial: Partial<InboundFormData>) => {
  emit('update:modelValue', { ...props.modelValue, ...partial })
}

const getSelectedNode = (nodeId: number): NodeItem | null => {
  const nid = Number(nodeId || 0)
  if (nid <= 0) return null
  return (props.nodesList || []).find((n) => n.id === nid) || null
}

const isSelectedNodeDirectDisabled = computed<boolean>(() => {
  const node = getSelectedNode(props.modelValue.nodeId)
  return Boolean(node && node.directSubEnabled === false)
})

const onNodeIdChange = (nodeId: number) => {
  if (props.isEditing) {
    patch({ nodeId })
    return
  }
  const node = getSelectedNode(nodeId)
  const nextSubExposed = !(node && node.directSubEnabled === false)
  patch({
    nodeId,
    subExposed: nextSubExposed,
    selectedUserEmails: nextSubExposed ? props.usersList.map((u) => u.email) : [],
  })
}

const onSubExposedChange = (subExposed: boolean) => {
  if (props.isEditing) {
    patch({ subExposed })
    return
  }
  const next: Partial<InboundFormData> = { subExposed }
  if (!subExposed) {
    next.selectedUserEmails = []
  } else if (props.modelValue.selectedUserEmails.length === 0) {
    next.selectedUserEmails = props.usersList.map((u) => u.email)
  }
  patch(next)
}
</script>
