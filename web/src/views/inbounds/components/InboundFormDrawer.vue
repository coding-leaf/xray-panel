<template>
  <Drawer
    :model-value="modelValue"
    @update:model-value="emit('update:modelValue', $event)"
    :title="isEditing ? `编辑入站：${form.tag}` : '添加新入站节点'"
    :description="
      isEditing
        ? '修改入站端口、传输层安全与关联授权用户'
        : '分层配置 Xray 协议、网络传输层与 REALITY 密钥'
    "
    width="w-full sm:max-w-xl md:max-w-2xl lg:max-w-3xl"
  >
    <form id="inbound-form" @submit.prevent="saveInbound" class="space-y-4 text-xs">
      <!-- 1. 基础网络与端口设置 -->
      <InboundBasicCard
        v-model="form"
        :is-editing="isEditing"
        :users-list="usersList"
        :nodes-list="nodesList"
      />

      <!-- 2. 入站协议与传输层 -->
      <InboundProtocolFields v-model="form" />

      <!-- 3. REALITY / TLS 配置 -->
      <SecurityTlsRealityFields
        mode="inbound"
        :protocol="form.protocol"
        :security="form.security"
        :fingerprint="form.clientFingerprint"
        :reality-target="form.realityTarget"
        :reality-server-names="form.realityServerNames"
        :reality-private-key="form.realityPrivateKey"
        :reality-public-key="form.realityPublicKey"
        :reality-short-ids="form.realityShortIds"
        :tls-server-name="form.tlsServerName"
        :tls-cert-file="form.tlsCertFile"
        :tls-key-file="form.tlsKeyFile"
        :tls-alpn="form.tlsAlpn"
        @generate-reality-key="generateRealityKey"
        @update:fingerprint="form.clientFingerprint = $event"
        @update:reality-target="form.realityTarget = $event"
        @update:reality-server-names="form.realityServerNames = $event"
        @update:reality-private-key="form.realityPrivateKey = $event"
        @update:reality-short-ids="form.realityShortIds = $event"
        @update:tls-server-name="form.tlsServerName = $event"
        @update:tls-cert-file="form.tlsCertFile = $event"
        @update:tls-key-file="form.tlsKeyFile = $event"
        @update:tls-alpn="form.tlsAlpn = $event"
      />

      <!-- 4. 回落与嗅探设置 -->
      <InboundFallbackSniffing v-model="form" />

      <!-- 5. 分流订阅线路 (Sub-Routes) -->
      <InboundSubRoutesEditor
        v-if="form.subExposed && form.protocol === 'vless'"
        v-model="form.subRoutes"
        :available-outbounds="availableOutbounds"
        :users-list="usersList"
        :drawer-open="modelValue"
      />

      <!-- 6. 关联授权用户 -->
      <InboundUserBindCard
        v-if="
          form.subExposed && ['vless', 'vmess', 'trojan', 'shadowsocks'].includes(form.protocol)
        "
        v-model="form.selectedUserEmails"
        :users-list="usersList"
      />
    </form>

    <template #footer>
      <Button type="button" variant="outline" size="sm" @click="emit('update:modelValue', false)">
        取消
      </Button>
      <Button type="submit" form="inbound-form" variant="default" size="sm" :loading="saving">
        <span>{{ saving ? '保存中...' : '保存节点并重载核心' }}</span>
      </Button>
    </template>
  </Drawer>
</template>

<script setup lang="ts">
import { ref, watch } from 'vue'
import Drawer from '../../../components/ui/Drawer.vue'
import Button from '../../../components/ui/Button.vue'
import SecurityTlsRealityFields from '../../../components/xray/SecurityTlsRealityFields.vue'
import InboundBasicCard from './InboundBasicCard.vue'
import InboundProtocolFields from './InboundProtocolFields.vue'
import InboundFallbackSniffing from './InboundFallbackSniffing.vue'
import InboundSubRoutesEditor from './InboundSubRoutesEditor.vue'
import InboundUserBindCard from './InboundUserBindCard.vue'
import { getErrorMessage } from '../../../utils/error'
import { toast } from '../../../utils/toast'
import {
  createInbound,
  generateRealityKeypair,
  updateInbound,
  updateUser,
  type NodeItem,
} from '../../../api'
import {
  type InboundItem,
  type InboundFormData,
  getDefaultInboundFormData,
  populateInboundForm,
  buildInboundPayload,
} from '../types'

const props = defineProps<{
  modelValue: boolean
  isEditing: boolean
  initialData?: InboundItem | null
  defaultNodeId?: number
  usersList: any[]
  availableOutbounds: string[]
  nodesList?: NodeItem[]
}>()

const emit = defineEmits<{
  (e: 'update:modelValue', val: boolean): void
  (e: 'saved'): void
}>()

const saving = ref(false)
const form = ref<InboundFormData>(getDefaultInboundFormData([]))

const generateRealityKey = async () => {
  try {
    const pair = await generateRealityKeypair()
    form.value.realityPrivateKey = pair.privateKey
    form.value.realityPublicKey = pair.publicKey
    if (!form.value.realityShortIds) {
      form.value.realityShortIds = pair.shortId
    }
  } catch (err) {
    console.error(err)
    toast.error('生成 REALITY 密钥对失败：' + getErrorMessage(err))
  }
}

const initFormData = () => {
  if (props.isEditing && props.initialData) {
    form.value = populateInboundForm(props.initialData, props.usersList)
  } else {
    const targetNodeId = props.defaultNodeId !== undefined ? props.defaultNodeId : 0
    const targetNode =
      targetNodeId > 0 ? (props.nodesList || []).find((n) => n.id === targetNodeId) || null : null
    const defaultSubExposed = targetNode ? targetNode.directSubEnabled !== false : true
    form.value = getDefaultInboundFormData(props.usersList, defaultSubExposed)
    form.value.nodeId = targetNodeId
    generateRealityKey()
  }
}

watch(
  () => props.modelValue,
  (open) => {
    if (open) {
      initFormData()
    }
  },
  { immediate: true }
)

const saveInbound = async () => {
  if (
    !['socks', 'http', 'dokodemo-door', 'shadowsocks', 'vmess'].includes(form.value.protocol) &&
    form.value.security === 'reality'
  ) {
    if (!form.value.realityTarget?.trim()) {
      toast.error('请填写 REALITY 目标伪装网站 (Target)')
      return
    }
    if (!form.value.realityServerNames?.trim()) {
      toast.error('请填写 REALITY SNI 域名列表 (ServerNames)')
      return
    }
    if (!form.value.realityPrivateKey?.trim()) {
      toast.error('请填写或生成 REALITY 私钥 (Private Key)')
      return
    }
  }

  saving.value = true
  try {
    const payload = buildInboundPayload(form.value, props.usersList)

    if (props.isEditing) {
      await updateInbound(form.value.id, payload)
    } else {
      await createInbound(payload)
    }

    // 同步更新用户的 InboundTags 关系（仅对外公开订阅的入站允许自动授权用户）
    if (
      form.value.subExposed &&
      ['vless', 'vmess', 'trojan', 'shadowsocks'].includes(form.value.protocol)
    ) {
      for (const u of props.usersList) {
        const currentTags = (u.inboundTags || u.inboundTag || '')
          .split(',')
          .map((s: string) => s.trim())
          .filter((s: string) => s)
        const shouldHave = form.value.selectedUserEmails.includes(u.email)
        const has = currentTags.includes(form.value.tag)
        if (shouldHave && !has) {
          currentTags.push(form.value.tag)
          await updateUser(u.id, {
            ...u,
            inboundTags: currentTags.join(','),
            inboundTag: currentTags[0],
          })
        } else if (!shouldHave && has) {
          const nextTags = currentTags.filter((t: string) => t !== form.value.tag)
          await updateUser(u.id, {
            ...u,
            inboundTags: nextTags.join(','),
            inboundTag: nextTags[0] || '',
          })
        }
      }
    }

    emit('update:modelValue', false)
    emit('saved')
  } catch (err) {
    toast.error('保存失败：' + getErrorMessage(err))
  } finally {
    saving.value = false
  }
}
</script>
