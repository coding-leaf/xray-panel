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
import { isDeprecatedShadowsocksMethod } from '../../../utils/outboundEndpoint'
import { splitDelimitedList } from '../../../utils/xrayStream'
import { toast } from '../../../utils/toast'
import {
  createInbound,
  generateRealityKeypair,
  getUsers,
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

const dedupeTags = (tags: string[]): string[] => {
  const seen = new Set<string>()
  const result: string[] = []
  for (const tag of tags) {
    if (!tag || seen.has(tag)) continue
    seen.add(tag)
    result.push(tag)
  }
  return result
}

const saveInbound = async () => {
  const trimmedTag = (form.value.tag || '').trim()
  if (!trimmedTag) {
    toast.error('请填写节点唯一标识 (Tag)')
    return
  }
  if (form.value.protocol === 'shadowsocks' && isDeprecatedShadowsocksMethod(form.value.ssMethod)) {
    toast.error('Xray 26+ 已移除 Shadowsocks none / plain 加密，请更换为 AEAD 或 SS2022 算法')
    return
  }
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

  const oldTag = props.isEditing ? (props.initialData?.tag || '').trim() : ''
  const tagRenamed = props.isEditing && Boolean(oldTag) && oldTag !== trimmedTag

  saving.value = true
  let inboundSaved = false
  try {
    const payload = buildInboundPayload({ ...form.value, tag: trimmedTag }, props.usersList)

    if (props.isEditing) {
      await updateInbound(form.value.id, payload)
    } else {
      await createInbound(payload)
    }
    inboundSaved = true

    // 同步更新用户的 InboundTags 关系（仅对外公开订阅的入站允许自动授权用户）
    if (
      form.value.subExposed &&
      ['vless', 'vmess', 'trojan', 'shadowsocks'].includes(form.value.protocol)
    ) {
      // api.put / api.post 已失效 GET 缓存，此处重新拉取最新用户避免回写过期 props.usersList
      const freshUsers = await getUsers()
      for (const u of freshUsers) {
        const currentTags = dedupeTags(splitDelimitedList(u.inboundTags || u.inboundTag))
        const shouldHave = form.value.selectedUserEmails.includes(u.email)
        const has = currentTags.includes(trimmedTag)
        if (shouldHave !== has) {
          const baseTags = tagRenamed ? currentTags.filter((t) => t !== oldTag) : currentTags
          const nextTags = shouldHave
            ? dedupeTags([...baseTags, trimmedTag])
            : baseTags.filter((t) => t !== trimmedTag)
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
    if (inboundSaved) {
      emit('saved')
    }
    toast.error('保存失败：' + getErrorMessage(err))
  } finally {
    saving.value = false
  }
}
</script>
