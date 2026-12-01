<template>
  <Drawer
    v-model="isOpen"
    :title="isEditing ? `编辑出站节点：${form.tag}` : '添加新出站节点'"
    :description="drawerDescription"
    width="w-full sm:max-w-xl md:max-w-2xl"
  >
    <form id="outbound-form" @submit.prevent="handleSubmit" class="space-y-4 text-xs">
      <!-- 从托管节点入站快捷导入（中转互联，仅新建态展示） -->
      <OutboundRelayImportCard
        v-if="!isEditing"
        :open="modelValue"
        :current-node-id="currentNodeId"
        :outbounds="outbounds"
        @imported="form = $event"
      />

      <!-- 基本标识、协议、传输层与安全配置 -->
      <OutboundProtocolFields v-model="form" :is-editing="isEditing" />

      <!-- 连接多路复用 (Mux & XUDP) -->
      <OutboundMuxSection
        v-if="isProxyProtocol"
        v-model="form"
        :is-vision-flow="isVisionFlow"
        @toggle-mux="handleMuxToggle"
        @clear-vision-for-mux="clearVisionForMux"
      />

      <!-- 高级路由与链式代理 (Relay & Sockopt) -->
      <OutboundAdvancedSection
        v-if="form.protocol !== 'blackhole'"
        v-model="form"
        :available-dialer-tags="availableDialerTags"
      />
    </form>

    <template #footer>
      <Button type="button" variant="secondary" size="sm" @click="isOpen = false"> 取消 </Button>
      <Button type="submit" form="outbound-form" variant="default" size="sm" :loading="saving">
        <span>{{ saving ? '保存中...' : '保存出站配置' }}</span>
      </Button>
    </template>
  </Drawer>
</template>

<script setup lang="ts">
import { ref, computed, watch } from 'vue'
import { toast } from '../../../utils/toast'
import Drawer from '../../../components/ui/Drawer.vue'
import Button from '../../../components/ui/Button.vue'
import OutboundRelayImportCard from './OutboundRelayImportCard.vue'
import OutboundProtocolFields from './OutboundProtocolFields.vue'
import OutboundMuxSection from './OutboundMuxSection.vue'
import OutboundAdvancedSection from './OutboundAdvancedSection.vue'
import type { OutboundItem, OutboundFormState, OutboundPayload } from '../types'
import { createDefaultOutboundForm, populateOutboundForm, sanitizeOutboundPayload } from '../types'

const props = defineProps<{
  modelValue: boolean
  editingOutbound: OutboundItem | null
  outbounds?: OutboundItem[]
  currentNodeId?: number
  saving: boolean
}>()

const emit = defineEmits<{
  (e: 'update:modelValue', val: boolean): void
  (e: 'save', payload: OutboundPayload): void
}>()

const form = ref<OutboundFormState>(createDefaultOutboundForm())

const isOpen = computed({
  get: () => props.modelValue,
  set: (val: boolean) => emit('update:modelValue', val),
})

const isEditing = computed(() => !!props.editingOutbound)
const isRemoteNode = computed(() => (props.currentNodeId || 0) > 0)

const drawerDescription = computed(() =>
  isRemoteNode.value
    ? '保存后将通过 Agent 同步至对应远端托管节点并自动触发中转凭据关联'
    : '配置将同步回写磁盘 config.json 并平滑重启核心应用'
)

const isProxyProtocol = computed(() =>
  ['vless', 'vmess', 'trojan', 'shadowsocks', 'socks', 'http'].includes(form.value.protocol)
)

const isVisionFlow = computed(
  () =>
    form.value.protocol === 'vless' &&
    form.value.streamNetwork === 'tcp' &&
    ['reality', 'tls'].includes(form.value.streamSecurity) &&
    (form.value.vlessFlow === 'xtls-rprx-vision' ||
      form.value.vlessFlow === 'xtls-rprx-vision-udp443')
)

const availableDialerTags = computed(() => {
  if (!props.outbounds) return []
  return props.outbounds
    .filter((o) => o.tag !== form.value.tag && o.protocol !== 'blackhole')
    .map((o) => o.tag)
})

const handleMuxToggle = (val: boolean) => {
  if (val && isVisionFlow.value) {
    form.value.vlessFlow = 'none'
    form.value.muxEnabled = true
    toast.info('已将 VLESS 流控切换为 none 并启用 Mux')
    return
  }
  form.value.muxEnabled = val
}

const clearVisionForMux = () => {
  form.value.vlessFlow = 'none'
  form.value.muxEnabled = true
  toast.info('已切换为无流控并启用 Mux')
}

// 当用户选择 XTLS Vision 流控时，自动互斥关闭 Mux
watch(
  () => form.value.vlessFlow,
  (newFlow) => {
    if (
      form.value.protocol === 'vless' &&
      (newFlow === 'xtls-rprx-vision' || newFlow === 'xtls-rprx-vision-udp443') &&
      form.value.muxEnabled
    ) {
      form.value.muxEnabled = false
      toast.info('已自动关闭 Mux（与 XTLS Vision 流控互斥）')
    }
  }
)

watch(
  () => [props.modelValue, props.editingOutbound] as const,
  ([open, ob]) => {
    if (open) {
      form.value = ob ? populateOutboundForm(ob) : createDefaultOutboundForm()
    }
  },
  { immediate: true }
)

const handleSubmit = () => {
  if (
    ['vless', 'trojan'].includes(form.value.protocol) &&
    form.value.streamSecurity === 'reality'
  ) {
    if (!form.value.realityServerName?.trim()) {
      toast.error('请填写 REALITY SNI 伪装域名 (ServerName)')
      return
    }
  }
  const payload = sanitizeOutboundPayload(form.value)
  emit('save', payload)
}
</script>
