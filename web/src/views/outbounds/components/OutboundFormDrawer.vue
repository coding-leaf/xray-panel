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

      <!-- 连接多路复用 (Multiplex & XUDP) -->
      <OutboundMuxSection
        v-if="isMuxSupported"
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
import {
  isDeprecatedShadowsocksMethod,
  isDeprecatedVmessSecurity,
  isUnencryptedPublicProxyOutbound,
} from '../../../utils/outboundEndpoint'
import Drawer from '../../../components/ui/Drawer.vue'
import Button from '../../../components/ui/Button.vue'
import OutboundRelayImportCard from './OutboundRelayImportCard.vue'
import OutboundProtocolFields from './OutboundProtocolFields.vue'
import OutboundMuxSection from './OutboundMuxSection.vue'
import OutboundAdvancedSection from './OutboundAdvancedSection.vue'
import type { OutboundItem, OutboundFormState, OutboundPayload } from '../types'
import {
  createDefaultOutboundForm,
  isMultiplexProtocol,
  isVisionFlowOutbound,
  populateOutboundForm,
  sanitizeOutboundPayload,
} from '../types'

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

const isMuxSupported = computed(() => isMultiplexProtocol(form.value.protocol))

const isVisionFlow = computed(() => isVisionFlowOutbound(form.value))

const availableDialerTags = computed(() => {
  if (!props.outbounds) return []
  return props.outbounds
    .filter((o) => o.tag !== form.value.tag && o.protocol !== 'blackhole')
    .map((o) => o.tag)
})

const ensureNonZeroMultiplexPool = () => {
  if (form.value.muxMaxInnerConns <= 0 && form.value.muxXudpMaxInnerConns <= 0) {
    form.value.muxMaxInnerConns = 8
  }
}

const handleMuxToggle = (val: boolean) => {
  if (val) {
    ensureNonZeroMultiplexPool()
    if (isVisionFlow.value) {
      form.value.vlessFlow = 'none'
      form.value.muxEnabled = true
      toast.info('已将 VLESS 流控切换为 none 并启用 Multiplex')
      return
    }
  }
  form.value.muxEnabled = val
}

const clearVisionForMux = () => {
  ensureNonZeroMultiplexPool()
  form.value.vlessFlow = 'none'
  form.value.muxEnabled = true
  toast.info('已切换为无流控并启用 Multiplex')
}

// 覆盖协议/传输/安全/流控任意切换进入 Vision 时自动关闭 Multiplex
watch(isVisionFlow, (active) => {
  if (active && form.value.muxEnabled) {
    form.value.muxEnabled = false
    toast.info('已自动关闭 Multiplex（与 XTLS Vision 流控互斥）')
  }
})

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
  if (form.value.protocol === 'shadowsocks' && isDeprecatedShadowsocksMethod(form.value.ssMethod)) {
    toast.error('Xray 26+ 已移除 Shadowsocks none / plain 加密，请更换为 AEAD 或 SS2022 算法')
    return
  }
  if (form.value.protocol === 'vmess' && isDeprecatedVmessSecurity(form.value.vmessSecurity)) {
    toast.error(
      'Xray 26+ 已移除 VMess none / zero 加密，请更换为 auto、aes-128-gcm 或 chacha20-poly1305'
    )
    return
  }
  if (
    isUnencryptedPublicProxyOutbound(
      form.value.protocol,
      form.value.proxyHost,
      form.value.streamSecurity,
      form.value.vlessEncryption
    )
  ) {
    toast.error(
      form.value.protocol === 'vless'
        ? 'Xray 26+ 禁止公网明文 VLESS 出站，请启用 TLS / REALITY（或在原生 JSON 中配置 VLESS encryption）'
        : 'Xray 26+ 禁止公网明文 Trojan 出站，请启用 TLS / REALITY'
    )
    return
  }
  if (isMuxSupported.value && form.value.muxEnabled && !isVisionFlow.value) {
    const inner = form.value.muxMaxInnerConns
    const xudp = form.value.muxXudpMaxInnerConns
    const reuse = form.value.muxMaxReuseTimes
    const xudpReuse = form.value.muxXudpMaxReuseTimes
    if (
      !Number.isInteger(inner) ||
      inner < 0 ||
      inner > 32767 ||
      !Number.isInteger(xudp) ||
      xudp < 0 ||
      xudp > 32767
    ) {
      toast.error('Multiplex 子连接数必须为 0~32767 之间的整数')
      return
    }
    if (
      !Number.isInteger(reuse) ||
      reuse < 0 ||
      reuse > 2147483647 ||
      !Number.isInteger(xudpReuse) ||
      xudpReuse < 0 ||
      xudpReuse > 2147483647
    ) {
      toast.error('Multiplex 最大复用次数必须为 0~2147483647 之间的整数')
      return
    }
    if (inner === 0 && xudp === 0) {
      toast.error('主池与独立 XUDP 池不能同时为 0')
      return
    }
  }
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
