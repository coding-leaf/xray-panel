<template>
  <!-- 2. 入站协议与传输层 -->
  <SectionCard title="② 协议与传输层 (定义节点级流控)">
    <div
      class="grid grid-cols-1 gap-3"
      :class="isNativeAppProtocol ? 'sm:grid-cols-1' : 'sm:grid-cols-3'"
    >
      <FormField label="入站协议 (Protocol)">
        <select
          :value="modelValue.protocol"
          class="w-full bg-neutral-950 border border-border rounded-md px-3 h-9 text-foreground font-mono focus:outline-none focus:ring-1 focus:ring-ring"
          @change="onProtocolChange(($event.target as HTMLSelectElement).value)"
        >
          <option value="vless">VLESS (推荐)</option>
          <option value="vmess">VMess</option>
          <option value="trojan">Trojan</option>
          <option value="shadowsocks">Shadowsocks</option>
          <option value="socks">Socks</option>
          <option value="http">HTTP</option>
          <option value="dokodemo-door">dokodemo-door</option>
        </select>
      </FormField>

      <template v-if="!isNativeAppProtocol">
        <FormField label="传输协议 (Network)">
          <select
            :value="modelValue.network"
            class="w-full bg-neutral-950 border border-border rounded-md px-3 h-9 text-foreground font-mono focus:outline-none focus:ring-1 focus:ring-ring"
            @change="onNetworkChange(($event.target as HTMLSelectElement).value)"
          >
            <option value="tcp">TCP (RAW 推荐)</option>
            <option value="xhttp">XHTTP (SplitHTTP)</option>
            <option value="grpc">gRPC</option>
            <option value="ws">WebSocket</option>
            <option value="httpupgrade">HTTPUpgrade</option>
            <option value="mkcp">mKCP (UDP)</option>
          </select>
        </FormField>

        <FormField label="安全协议 (Security)">
          <select
            :value="modelValue.security"
            class="w-full bg-neutral-950 border border-border rounded-md px-3 h-9 text-foreground font-mono focus:outline-none focus:ring-1 focus:ring-ring"
            @change="onSecurityChange(($event.target as HTMLSelectElement).value)"
          >
            <option
              v-if="isRealitySupported && !['vmess', 'shadowsocks'].includes(modelValue.protocol)"
              value="reality"
            >
              REALITY (推荐)
            </option>
            <option value="tls">TLS</option>
            <option value="none">None (无加密)</option>
          </select>
        </FormField>
      </template>
    </div>

    <!-- 应用层原生协议提示 -->
    <div
      v-if="isNativeAppProtocol"
      class="p-2.5 rounded bg-neutral-950 border border-border text-muted-foreground text-xs font-mono"
    >
      该协议在面板中作为应用层原生代理/端口转发管理，目前面板策略暂未开放传输层流控与 TLS/REALITY
      包装。
    </div>

    <!-- Flow Policy -->
    <div v-if="modelValue.protocol === 'vless'" class="pt-2 border-t border-border/40">
      <div class="flex items-center justify-between mb-1">
        <label class="text-muted-foreground font-mono text-[11px]"
          >默认流控模式 (Flow Policy)</label
        >
        <span class="text-[10px] text-muted-foreground"
          >未单独指定 flow 的用户将继承此策略；用户显式设置优先（仅 TCP + TLS/REALITY 生效）</span
        >
      </div>
      <select
        :value="modelValue.vlessFlow"
        :disabled="
          modelValue.network !== 'tcp' || !['reality', 'tls'].includes(modelValue.security)
        "
        class="w-full bg-neutral-950 border border-border rounded-md px-3 h-9 text-foreground font-mono focus:outline-none focus:ring-1 focus:ring-ring disabled:opacity-40"
        @change="patch({ vlessFlow: ($event.target as HTMLSelectElement).value })"
      >
        <option
          v-if="modelValue.network === 'tcp' && ['reality', 'tls'].includes(modelValue.security)"
          value="xtls-rprx-vision"
        >
          xtls-rprx-vision (XTLS Vision 极速流控 - 推荐)
        </option>
        <option
          v-if="modelValue.network === 'tcp' && ['reality', 'tls'].includes(modelValue.security)"
          value="xtls-rprx-vision-udp443"
        >
          xtls-rprx-vision-udp443
        </option>
        <option value="none">none (无流控 - 节点默认不启用 / 适用 XHTTP、gRPC、WS 等)</option>
      </select>
    </div>

    <!-- 共享传输层配置 -->
    <TransportConfigFields
      v-if="!isNativeAppProtocol"
      mode="inbound"
      :network="modelValue.network"
      :xhttp-path="modelValue.xhttpPath"
      :xhttp-mode="modelValue.xhttpMode"
      :ws-path="modelValue.wsPath"
      :grpc-service="modelValue.grpcService"
      :httpupgrade-path="modelValue.httpupgradePath"
      :httpupgrade-host="modelValue.httpupgradeHost"
      :kcp-header-type="modelValue.kcpHeaderType"
      :kcp-seed="modelValue.kcpSeed"
      :kcp-mtu="modelValue.kcpMtu"
      :kcp-tti="modelValue.kcpTti"
      :kcp-uplink-capacity="modelValue.kcpUplinkCapacity"
      :kcp-downlink-capacity="modelValue.kcpDownlinkCapacity"
      :kcp-congestion="modelValue.kcpCongestion"
      @update:xhttp-path="patch({ xhttpPath: $event })"
      @update:xhttp-mode="patch({ xhttpMode: $event })"
      @update:ws-path="patch({ wsPath: $event })"
      @update:grpc-service="patch({ grpcService: $event })"
      @update:httpupgrade-path="patch({ httpupgradePath: $event })"
      @update:httpupgrade-host="patch({ httpupgradeHost: $event })"
      @update:kcp-header-type="patch({ kcpHeaderType: $event })"
      @update:kcp-seed="patch({ kcpSeed: $event })"
      @update:kcp-mtu="patch({ kcpMtu: $event })"
      @update:kcp-tti="patch({ kcpTti: $event })"
      @update:kcp-uplink-capacity="patch({ kcpUplinkCapacity: $event })"
      @update:kcp-downlink-capacity="patch({ kcpDownlinkCapacity: $event })"
      @update:kcp-congestion="patch({ kcpCongestion: $event })"
    />

    <!-- PROXY Protocol (Sockopt) -->
    <div v-if="!isNativeAppProtocol" class="pt-2 border-t border-border/40">
      <div class="flex items-center justify-between">
        <label
          class="flex items-center gap-2 cursor-pointer text-muted-foreground hover:text-foreground"
        >
          <input
            type="checkbox"
            :checked="modelValue.acceptProxyProtocol"
            class="rounded bg-neutral-950 border-border text-neutral-200"
            @change="patch({ acceptProxyProtocol: ($event.target as HTMLInputElement).checked })"
          />
          <span>接收 PROXY Protocol (反代透传真实 IP)</span>
        </label>
        <span class="text-[10px] text-muted-foreground"
          >streamSettings.sockopt.acceptProxyProtocol</span
        >
      </div>
    </div>
  </SectionCard>

  <!-- Socks 专属参数 -->
  <SectionCard v-if="modelValue.protocol === 'socks'" title="Socks 专属参数">
    <div class="grid grid-cols-1 sm:grid-cols-3 gap-3">
      <FormField label="认证方式 (Auth)">
        <select
          :value="modelValue.socksAuth"
          class="w-full bg-neutral-950 border border-border rounded-md px-3 h-9 text-foreground font-mono focus:outline-none focus:ring-1 focus:ring-ring"
          @change="patch({ socksAuth: ($event.target as HTMLSelectElement).value })"
        >
          <option value="noauth">noauth (无需认证)</option>
          <option value="password">password (用户名密码认证)</option>
        </select>
      </FormField>

      <FormField label="UDP 绑定本地 IP (UDP Local IP)" hint="仅当开启 UDP 转发时生效">
        <Input
          :model-value="modelValue.socksIp"
          placeholder="127.0.0.1"
          @update:model-value="patch({ socksIp: String($event) })"
        />
      </FormField>

      <div class="flex items-center pt-6">
        <label
          class="flex items-center gap-2 cursor-pointer text-muted-foreground hover:text-foreground"
        >
          <input
            type="checkbox"
            :checked="modelValue.socksUdp"
            class="rounded bg-neutral-950 border-border text-neutral-200"
            @change="patch({ socksUdp: ($event.target as HTMLInputElement).checked })"
          />
          <span>开启 UDP 转发支持 (UDP Support)</span>
        </label>
      </div>
    </div>

    <div
      v-if="modelValue.socksAuth === 'password'"
      class="grid grid-cols-1 sm:grid-cols-2 gap-3 pt-2 border-t border-border/40"
    >
      <FormField label="Socks 认证用户名">
        <Input
          :model-value="modelValue.socksUsername"
          placeholder="用户名"
          @update:model-value="patch({ socksUsername: String($event) })"
        />
      </FormField>
      <FormField label="Socks 认证密码">
        <Input
          :model-value="modelValue.socksPassword"
          type="password"
          placeholder="密码"
          @update:model-value="patch({ socksPassword: String($event) })"
        />
      </FormField>
    </div>
  </SectionCard>

  <!-- HTTP 专属参数 -->
  <SectionCard v-if="modelValue.protocol === 'http'" title="HTTP 代理专属参数">
    <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
      <FormField label="HTTP 认证用户名 (选填)">
        <Input
          :model-value="modelValue.httpUsername"
          placeholder="留空为无认证"
          @update:model-value="patch({ httpUsername: String($event) })"
        />
      </FormField>
      <FormField label="HTTP 认证密码 (选填)">
        <Input
          :model-value="modelValue.httpPassword"
          type="password"
          placeholder="留空为无认证"
          @update:model-value="patch({ httpPassword: String($event) })"
        />
      </FormField>
      <FormField label="空闲连接超时 (Timeout 秒)">
        <Input
          :model-value="modelValue.httpTimeout"
          type="number"
          min="0"
          placeholder="300"
          @update:model-value="patch({ httpTimeout: Number($event) })"
        />
      </FormField>
      <div class="flex items-center pt-6">
        <label
          class="flex items-center gap-2 cursor-pointer text-muted-foreground hover:text-foreground"
        >
          <input
            type="checkbox"
            :checked="modelValue.httpAllowTransparent"
            class="rounded bg-neutral-950 border-border text-neutral-200"
            @change="patch({ httpAllowTransparent: ($event.target as HTMLInputElement).checked })"
          />
          <span>允许透明代理 (AllowTransparent)</span>
        </label>
      </div>
    </div>
  </SectionCard>

  <!-- dokodemo-door 专属参数 -->
  <SectionCard v-if="modelValue.protocol === 'dokodemo-door'" title="dokodemo-door 任意门透明代理">
    <div class="grid grid-cols-1 sm:grid-cols-3 gap-3">
      <FormField label="目标转发地址 (address)" required>
        <Input
          :model-value="modelValue.dokoAddress"
          placeholder="127.0.0.1 或 目标IP"
          @update:model-value="patch({ dokoAddress: String($event) })"
        />
      </FormField>
      <FormField label="目标转发端口 (port)" required>
        <Input
          :model-value="modelValue.dokoPort"
          type="number"
          placeholder="53"
          @update:model-value="patch({ dokoPort: Number($event) })"
        />
      </FormField>
      <FormField label="转发网络 (network)">
        <select
          :value="modelValue.dokoNetwork"
          class="w-full bg-neutral-950 border border-border rounded-md px-3 h-9 text-foreground font-mono focus:outline-none focus:ring-1 focus:ring-ring"
          @change="patch({ dokoNetwork: ($event.target as HTMLSelectElement).value })"
        >
          <option value="tcp,udp">tcp,udp</option>
          <option value="tcp">tcp</option>
          <option value="udp">udp</option>
        </select>
      </FormField>
      <FormField label="连接空闲超时 (Timeout 秒)">
        <Input
          :model-value="modelValue.dokoTimeout"
          type="number"
          min="0"
          placeholder="300"
          @update:model-value="patch({ dokoTimeout: Number($event) })"
        />
      </FormField>
      <div class="flex items-center pt-6 sm:col-span-2">
        <label
          class="flex items-center gap-2 cursor-pointer text-muted-foreground hover:text-foreground"
        >
          <input
            type="checkbox"
            :checked="modelValue.dokoFollowRedirect"
            class="rounded bg-neutral-950 border-border text-neutral-200"
            @change="patch({ dokoFollowRedirect: ($event.target as HTMLInputElement).checked })"
          />
          <span>跟随透明代理重定向 (FollowRedirect - TProxy/Redirect 必选)</span>
        </label>
      </div>
    </div>
  </SectionCard>

  <!-- Shadowsocks 专属参数 -->
  <SectionCard v-if="modelValue.protocol === 'shadowsocks'" title="Shadowsocks 服务参数">
    <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
      <FormField label="加密算法 (Method)" required>
        <select
          :value="modelValue.ssMethod"
          class="w-full bg-neutral-950 border border-border rounded-md px-3 h-9 text-foreground font-mono focus:outline-none focus:ring-1 focus:ring-ring"
          @change="patch({ ssMethod: ($event.target as HTMLSelectElement).value })"
        >
          <option value="2022-blake3-aes-128-gcm">2022-blake3-aes-128-gcm (SS2022 推荐)</option>
          <option value="2022-blake3-aes-256-gcm">2022-blake3-aes-256-gcm (SS2022)</option>
          <option value="aes-128-gcm">aes-128-gcm</option>
          <option value="aes-256-gcm">aes-256-gcm</option>
          <option value="chacha20-poly1305">chacha20-poly1305</option>
          <option value="none">none</option>
        </select>
      </FormField>

      <FormField
        label="服务密码 (Password / 单用户模式)"
        hint="若留空且关联下方授权用户，则由用户 Sub-Key 派生"
      >
        <Input
          :model-value="modelValue.ssPassword"
          placeholder="留空则使用下方关联用户的密钥"
          @update:model-value="patch({ ssPassword: String($event) })"
        />
      </FormField>

      <FormField label="转发网络 (Network)">
        <select
          :value="modelValue.ssNetwork"
          class="w-full bg-neutral-950 border border-border rounded-md px-3 h-9 text-foreground font-mono focus:outline-none focus:ring-1 focus:ring-ring"
          @change="
            patch({
              ssNetwork: ($event.target as HTMLSelectElement).value as 'tcp,udp' | 'tcp' | 'udp',
            })
          "
        >
          <option value="tcp,udp">tcp,udp (TCP + UDP 推荐)</option>
          <option value="tcp">tcp (仅 TCP)</option>
          <option value="udp">udp (仅 UDP)</option>
        </select>
      </FormField>

      <div class="flex items-center pt-6">
        <label
          class="flex items-center gap-2 cursor-pointer text-muted-foreground hover:text-foreground"
        >
          <input
            type="checkbox"
            :checked="modelValue.ssIvCheck"
            class="rounded bg-neutral-950 border-border text-neutral-200"
            @change="patch({ ssIvCheck: ($event.target as HTMLInputElement).checked })"
          />
          <span>启用重放攻击防护 (IV Check)</span>
        </label>
      </div>
    </div>
  </SectionCard>

  <!-- VMess 专属参数 -->
  <SectionCard v-if="modelValue.protocol === 'vmess'" title="VMess 协议参数">
    <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
      <FormField label="AlterId (额外ID)" hint="0 为启用 AEAD 认证 (推荐)">
        <Input
          :model-value="modelValue.vmessAlterId"
          type="number"
          min="0"
          max="65535"
          placeholder="0"
          @update:model-value="patch({ vmessAlterId: Number($event) })"
        />
      </FormField>
      <div class="flex items-center pt-6">
        <label
          class="flex items-center gap-2 cursor-pointer text-muted-foreground hover:text-foreground"
        >
          <input
            type="checkbox"
            :checked="modelValue.vmessDisableInsecure"
            class="rounded bg-neutral-950 border-border text-neutral-200"
            @change="patch({ vmessDisableInsecure: ($event.target as HTMLInputElement).checked })"
          />
          <span>禁止不安全加密算法 (DisableInsecureEncryption)</span>
        </label>
      </div>
    </div>
  </SectionCard>

  <!-- Trojan 专属参数 -->
  <SectionCard v-if="modelValue.protocol === 'trojan'" title="Trojan 协议参数">
    <FormField
      label="单用户独立连接密码 (可选)"
      hint="若留空，则自动使用下方关联授权用户的 UUID 作为 Trojan 密码；若填写，则作为该节点的固定连接密码"
    >
      <Input
        :model-value="modelValue.trojanPassword"
        placeholder="留空则使用下方关联用户的 UUID"
        @update:model-value="patch({ trojanPassword: String($event) })"
      />
    </FormField>
  </SectionCard>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import FormField from '../../../components/ui/FormField.vue'
import Input from '../../../components/ui/Input.vue'
import SectionCard from '../../../components/ui/SectionCard.vue'
import TransportConfigFields from '../../../components/xray/TransportConfigFields.vue'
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

const isNativeAppProtocol = computed(() =>
  ['socks', 'http', 'dokodemo-door'].includes(props.modelValue.protocol)
)

const isRealitySupported = computed(() =>
  ['tcp', 'xhttp', 'grpc'].includes(props.modelValue.network)
)

const onNetworkChange = (network: string) => {
  const next: Partial<InboundFormData> = { network }
  let security = props.modelValue.security
  if (!['tcp', 'xhttp', 'grpc'].includes(network) && security === 'reality') {
    security = 'tls'
    next.security = 'tls'
  }
  if (['vmess', 'shadowsocks'].includes(props.modelValue.protocol) && security === 'reality') {
    security = 'tls'
    next.security = 'tls'
  }
  if (network !== 'tcp') {
    next.vlessFlow = 'none'
  } else if (
    props.modelValue.protocol === 'vless' &&
    ['reality', 'tls'].includes(security) &&
    !props.modelValue.vlessFlow
  ) {
    next.vlessFlow = 'xtls-rprx-vision'
  }
  patch(next)
}

const onSecurityChange = (security: string) => {
  const next: Partial<InboundFormData> = { security }
  if (props.modelValue.protocol === 'vless') {
    if (props.modelValue.network === 'tcp' && ['reality', 'tls'].includes(security)) {
      if (!props.modelValue.vlessFlow) next.vlessFlow = 'xtls-rprx-vision'
    } else {
      next.vlessFlow = 'none'
    }
  }
  patch(next)
}

const onProtocolChange = (protocol: string) => {
  const next: Partial<InboundFormData> = { protocol }
  if (['socks', 'http', 'dokodemo-door'].includes(protocol)) {
    next.network = 'tcp'
    next.security = 'none'
    next.vlessFlow = ''
    next.fallbacksEnabled = false
  } else if (protocol === 'shadowsocks') {
    next.security = 'none'
    next.vlessFlow = ''
    next.fallbacksEnabled = false
  } else if (protocol === 'vmess') {
    next.vlessFlow = ''
    next.fallbacksEnabled = false
    if (props.modelValue.security === 'reality') {
      next.security = 'tls'
    }
  } else if (protocol === 'trojan') {
    next.vlessFlow = ''
  } else if (protocol === 'vless') {
    if (
      props.modelValue.network === 'tcp' &&
      ['reality', 'tls'].includes(props.modelValue.security)
    ) {
      if (!props.modelValue.vlessFlow || props.modelValue.vlessFlow === 'none') {
        next.vlessFlow = 'xtls-rprx-vision'
      }
    } else {
      next.vlessFlow = 'none'
    }
  } else {
    next.vlessFlow = ''
  }
  patch(next)
}
</script>
