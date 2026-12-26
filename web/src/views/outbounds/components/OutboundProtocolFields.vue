<template>
  <SectionCard title="基本标识与协议">
    <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
      <FormField label="出站标识 (Tag)" required hint="节点唯一英文标识，如 warp-out 或 proxy-jp">
        <input
          :value="modelValue.tag"
          type="text"
          required
          :disabled="isEditing"
          placeholder="例如：warp-out 或 proxy-jp"
          class="w-full bg-neutral-950 border border-border rounded-md px-3 py-2 text-foreground font-mono focus:outline-none focus:ring-1 focus:ring-ring disabled:opacity-50"
          @input="patch({ tag: ($event.target as HTMLInputElement).value })"
        />
      </FormField>

      <FormField label="出站协议 (Protocol)" required>
        <Select
          :model-value="modelValue.protocol"
          class="font-mono"
          @update:model-value="onProtocolChange(String($event))"
        >
          <option value="freedom">freedom (直连访问)</option>
          <option value="blackhole">blackhole (黑洞丢弃/拦截)</option>
          <option value="wireguard">wireguard (Cloudflare WARP 出站)</option>
          <option value="dns">dns (内置 DNS 路由分流)</option>
          <option value="vless">vless (上游链式代理)</option>
          <option value="vmess">vmess (上游链式代理)</option>
          <option value="trojan">trojan (上游链式代理)</option>
          <option value="shadowsocks">shadowsocks (上游链式代理)</option>
          <option value="socks">socks 代理出站</option>
          <option value="http">http 代理出站</option>
        </Select>
      </FormField>
    </div>
  </SectionCard>

  <!-- Freedom 专属配置 -->
  <SectionCard v-if="modelValue.protocol === 'freedom'" title="Freedom 直连策略">
    <FormField
      label="域名解析策略 (sockopt.domainStrategy)"
      :hint="
        isDualStackFallback(modelValue.freedomDomainStrategy)
          ? '已选双栈优先回退策略：请确保 DNS 模块查询策略 (queryStrategy) 开启 UseIP 双栈查询，以同时获取 A 与 AAAA 记录'
          : '写入 streamSettings.sockopt.domainStrategy，控制直连目标域名在本地的解析与连接栈行为'
      "
    >
      <Select
        :model-value="modelValue.freedomDomainStrategy"
        class="font-mono"
        @update:model-value="patch({ freedomDomainStrategy: String($event) })"
      >
        <option v-for="opt in DOMAIN_STRATEGY_OPTIONS" :key="opt.value" :value="opt.value">
          {{ opt.label }}
        </option>
        <option value="AsIs">AsIs (保持原样)</option>
      </Select>
    </FormField>
  </SectionCard>

  <!-- Blackhole 专属配置 -->
  <SectionCard v-else-if="modelValue.protocol === 'blackhole'" title="Blackhole 拦截响应">
    <FormField
      label="响应类型 (Response Type)"
      hint="none 为静默丢弃连接，http 为响应 HTTP 403 阻断"
    >
      <Select
        :model-value="modelValue.blackholeResponse"
        class="font-mono"
        @update:model-value="patch({ blackholeResponse: String($event) })"
      >
        <option value="none">none (直接静默丢弃)</option>
        <option value="http">http (返回 HTTP 403 阻断页面)</option>
      </Select>
    </FormField>
  </SectionCard>

  <!-- WireGuard / WARP 专属配置 -->
  <SectionCard
    v-else-if="modelValue.protocol === 'wireguard'"
    title="WireGuard (Cloudflare WARP) 详情"
  >
    <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
      <FormField label="Secret Key (私钥)" required>
        <input
          :value="modelValue.wgSecretKey"
          type="text"
          placeholder="填写 WireGuard Private Key (Base64)"
          class="w-full bg-neutral-950 border border-border rounded-md px-3 py-2 text-foreground font-mono text-[11px] focus:outline-none focus:ring-1 focus:ring-ring"
          @input="patch({ wgSecretKey: ($event.target as HTMLInputElement).value })"
        />
      </FormField>
      <FormField label="Peer Public Key (对端公钥)" required>
        <input
          :value="modelValue.wgPeerPublicKey"
          type="text"
          placeholder="填写 Cloudflare WARP 对端公钥"
          class="w-full bg-neutral-950 border border-border rounded-md px-3 py-2 text-foreground font-mono text-[11px] focus:outline-none focus:ring-1 focus:ring-ring"
          @input="patch({ wgPeerPublicKey: ($event.target as HTMLInputElement).value })"
        />
      </FormField>
    </div>

    <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
      <FormField label="Endpoint (对端服务器)">
        <input
          :value="modelValue.wgEndpoint"
          type="text"
          placeholder="162.159.192.1:2408"
          class="w-full bg-neutral-950 border border-border rounded-md px-3 py-2 text-foreground font-mono focus:outline-none focus:ring-1 focus:ring-ring"
          @input="patch({ wgEndpoint: ($event.target as HTMLInputElement).value })"
        />
      </FormField>
      <FormField label="本地地址 (Address)">
        <input
          :value="modelValue.wgAddress"
          type="text"
          placeholder="172.16.0.2/32"
          class="w-full bg-neutral-950 border border-border rounded-md px-3 py-2 text-foreground font-mono focus:outline-none focus:ring-1 focus:ring-ring"
          @input="patch({ wgAddress: ($event.target as HTMLInputElement).value })"
        />
      </FormField>
    </div>

    <div class="grid grid-cols-1 sm:grid-cols-2 gap-3 pt-2 border-t border-border/40">
      <FormField label="MTU (最大传输单元)">
        <input
          :value="modelValue.wgMtu"
          type="number"
          placeholder="1280"
          class="w-full bg-neutral-950 border border-border rounded-md px-3 py-2 text-foreground font-mono focus:outline-none focus:ring-1 focus:ring-ring"
          @input="patch({ wgMtu: Number(($event.target as HTMLInputElement).value) })"
        />
      </FormField>
      <div class="flex items-center pt-6">
        <label
          class="flex items-center gap-2 cursor-pointer text-muted-foreground hover:text-foreground"
        >
          <input
            type="checkbox"
            :checked="modelValue.wgNoKernelTun"
            class="rounded bg-neutral-950 border-border text-neutral-200"
            @change="patch({ wgNoKernelTun: ($event.target as HTMLInputElement).checked })"
          />
          <span>禁用系统内核 TUN 模块 (NoKernelTun)</span>
        </label>
      </div>
    </div>
  </SectionCard>

  <!-- DNS 专属配置 -->
  <SectionCard v-else-if="modelValue.protocol === 'dns'" title="DNS 路由出站">
    <div
      class="p-3 rounded bg-neutral-950 border border-border text-muted-foreground text-xs leading-relaxed"
    >
      由 Xray 内置 DNS 模块发起查询出站，无需额外参数。通常与路由规则 (Routing) 配合，将 DNS
      流量定向路由至此 Tag (例如 <code class="text-cyan-400 font-mono">dns-out</code>)。
    </div>
  </SectionCard>

  <!-- Proxy outbounds (VLESS / VMess / Trojan / Shadowsocks / Socks / HTTP) -->
  <SectionCard v-else title="上游代理服务器连接信息">
    <p v-if="modelValue.legacyMultiEntryWarning" class="text-[11px] text-amber-400">
      原配置含多个旧版嵌套节点，保存后仅保留首个扁平端点
    </p>
    <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
      <FormField label="服务器地址 (Host/Address)" required>
        <input
          :value="modelValue.proxyHost"
          type="text"
          required
          placeholder="127.0.0.1 或 proxy.example.com"
          class="w-full bg-neutral-950 border border-border rounded-md px-3 py-2 text-foreground font-mono focus:outline-none focus:ring-1 focus:ring-ring"
          @input="patch({ proxyHost: ($event.target as HTMLInputElement).value })"
        />
      </FormField>
      <FormField label="服务器端口 (Port)" required>
        <input
          :value="modelValue.proxyPort"
          type="number"
          required
          min="1"
          max="65535"
          placeholder="443"
          class="w-full bg-neutral-950 border border-border rounded-md px-3 py-2 text-foreground font-mono focus:outline-none focus:ring-1 focus:ring-ring"
          @input="patch({ proxyPort: Number(($event.target as HTMLInputElement).value) })"
        />
      </FormField>
    </div>

    <div v-if="['vless', 'vmess', 'trojan'].includes(modelValue.protocol)">
      <FormField
        :label="modelValue.protocol === 'trojan' ? 'Trojan 密码 (Password)' : 'UUID (用户标识)'"
        required
      >
        <div class="flex items-center gap-2">
          <input
            :value="modelValue.proxyPassword"
            type="text"
            required
            :placeholder="
              modelValue.protocol === 'trojan'
                ? '输入或随机生成 Trojan 密码'
                : '输入或随机生成 UUID'
            "
            class="flex-1 min-w-0 bg-neutral-950 border border-border rounded-md px-3 py-2 text-foreground font-mono text-[11px] focus:outline-none focus:ring-1 focus:ring-ring"
            @input="patch({ proxyPassword: ($event.target as HTMLInputElement).value })"
          />
          <button
            type="button"
            @click="generateProxyCredential"
            class="px-2.5 py-2 rounded-md bg-neutral-900 hover:bg-neutral-800 border border-border text-foreground text-[11px] font-medium inline-flex items-center gap-1.5 shrink-0 transition-colors"
          >
            <RefreshCw class="w-3.5 h-3.5" />
            <span>随机生成</span>
          </button>
        </div>
      </FormField>
    </div>

    <!-- VMess 专属安全加密 -->
    <div v-if="modelValue.protocol === 'vmess'" class="grid grid-cols-1 sm:grid-cols-2 gap-3">
      <FormField label="VMess 加密 (Security)">
        <Select
          :model-value="modelValue.vmessSecurity"
          class="font-mono"
          @update:model-value="patch({ vmessSecurity: String($event) })"
        >
          <option value="auto">auto (自动匹配)</option>
          <option value="aes-128-gcm">aes-128-gcm</option>
          <option value="chacha20-poly1305">chacha20-poly1305</option>
          <option
            v-if="isDeprecatedVmessSecurity(modelValue.vmessSecurity)"
            :value="modelValue.vmessSecurity"
          >
            {{ modelValue.vmessSecurity }}（已废弃，请更换）
          </option>
        </Select>
        <p
          v-if="isDeprecatedVmessSecurity(modelValue.vmessSecurity)"
          class="text-[11px] text-amber-400 mt-1"
        >
          Xray 26+ 已移除 VMess none / zero 加密，请更换为 auto、aes-128-gcm 或 chacha20-poly1305
        </p>
      </FormField>
    </div>

    <!-- Shadowsocks 专属密码与加密方式 -->
    <div v-if="modelValue.protocol === 'shadowsocks'" class="grid grid-cols-1 sm:grid-cols-2 gap-3">
      <FormField label="SS 密码 (Password)" required>
        <input
          :value="modelValue.proxyPassword"
          type="text"
          required
          placeholder="Shadowsocks 密码"
          class="w-full bg-neutral-950 border border-border rounded-md px-3 py-2 text-foreground font-mono text-[11px] focus:outline-none focus:ring-1 focus:ring-ring"
          @input="patch({ proxyPassword: ($event.target as HTMLInputElement).value })"
        />
      </FormField>
      <FormField label="加密算法 (Method)">
        <Select
          :model-value="modelValue.ssMethod"
          class="font-mono"
          @update:model-value="patch({ ssMethod: String($event) })"
        >
          <option value="2022-blake3-aes-128-gcm">2022-blake3-aes-128-gcm</option>
          <option value="2022-blake3-aes-256-gcm">2022-blake3-aes-256-gcm</option>
          <option value="aes-256-gcm">aes-256-gcm</option>
          <option value="aes-128-gcm">aes-128-gcm</option>
          <option value="chacha20-ietf-poly1305">chacha20-ietf-poly1305</option>
          <option
            v-if="isDeprecatedShadowsocksMethod(modelValue.ssMethod)"
            :value="modelValue.ssMethod"
          >
            {{ modelValue.ssMethod }}（已废弃，请更换）
          </option>
        </Select>
        <p
          v-if="isDeprecatedShadowsocksMethod(modelValue.ssMethod)"
          class="text-[11px] text-amber-400 mt-1"
        >
          Xray 26+ 已移除 Shadowsocks none / plain 加密，请更换为 AEAD 或 SS2022 算法
        </p>
      </FormField>
    </div>

    <!-- Socks / HTTP 专属可选用户名密码 -->
    <div
      v-if="['socks', 'http'].includes(modelValue.protocol)"
      class="grid grid-cols-1 sm:grid-cols-2 gap-3"
    >
      <FormField label="认证用户名 (选填)">
        <input
          :value="modelValue.proxyUsername"
          type="text"
          placeholder="用户名 (如无需认证可留空)"
          class="w-full bg-neutral-950 border border-border rounded-md px-3 py-2 text-foreground font-mono focus:outline-none focus:ring-1 focus:ring-ring"
          @input="patch({ proxyUsername: ($event.target as HTMLInputElement).value })"
        />
      </FormField>
      <FormField label="认证密码 (选填)">
        <input
          :value="modelValue.proxyPassword"
          type="password"
          placeholder="密码 (如无需认证可留空)"
          class="w-full bg-neutral-950 border border-border rounded-md px-3 py-2 text-foreground font-mono focus:outline-none focus:ring-1 focus:ring-ring"
          @input="patch({ proxyPassword: ($event.target as HTMLInputElement).value })"
        />
      </FormField>
      <p
        v-if="modelValue.proxyPassword && !modelValue.proxyUsername?.trim()"
        class="sm:col-span-2 text-[11px] text-amber-400"
      >
        仅填密码时 Xray 会忽略认证，请同时填写用户名
      </p>
    </div>

    <!-- 传输层与安全层联动 -->
    <div
      v-if="isStreamCapableProtocol"
      class="grid grid-cols-1 sm:grid-cols-2 gap-3 pt-2 border-t border-border"
    >
      <FormField label="传输协议 (Network)">
        <Select
          :model-value="modelValue.streamNetwork"
          class="font-mono"
          @update:model-value="onNetworkChange(String($event))"
        >
          <option value="tcp">TCP</option>
          <option value="xhttp">XHTTP</option>
          <option value="grpc">gRPC</option>
          <option value="ws">WebSocket</option>
          <option value="httpupgrade">HTTPUpgrade</option>
        </Select>
      </FormField>
      <FormField
        label="安全协议 (Security)"
        :hint="
          ['vmess', 'shadowsocks'].includes(modelValue.protocol)
            ? '面板策略当前仅开放 VLESS / Trojan 协议搭配 REALITY 伪装出站'
            : undefined
        "
      >
        <Select
          :model-value="modelValue.streamSecurity"
          class="font-mono"
          @update:model-value="onSecurityChange(String($event))"
        >
          <option
            v-if="
              ['tcp', 'xhttp', 'grpc'].includes(modelValue.streamNetwork) &&
              !['vmess', 'shadowsocks'].includes(modelValue.protocol)
            "
            value="reality"
          >
            REALITY
          </option>
          <option value="tls">TLS</option>
          <option value="none">None</option>
        </Select>
      </FormField>
      <p v-if="showUnencryptedPublicWarning" class="sm:col-span-2 text-[11px] text-amber-400">
        {{
          modelValue.protocol === 'vless'
            ? 'Xray 26+ 禁止公网明文 VLESS 出站，请启用 TLS / REALITY（或在原生 JSON 中配置 VLESS encryption）'
            : 'Xray 26+ 禁止公网明文 Trojan 出站，请启用 TLS / REALITY'
        }}
      </p>
    </div>

    <!-- VLESS 出站流控选项 (XTLS Vision) -->
    <div v-if="modelValue.protocol === 'vless'" class="pt-2 border-t border-border">
      <FormField
        label="流控策略 (Flow / XTLS Vision)"
        :hint="
          modelValue.streamNetwork !== 'tcp' ||
          !['reality', 'tls'].includes(modelValue.streamSecurity)
            ? '* Vision 流控仅适用于 TCP + TLS / REALITY 架构。'
            : undefined
        "
      >
        <template #extra>
          <span class="text-[11px] text-brand-400 font-mono">XTLS / REALITY 极速流控</span>
        </template>
        <Select
          :model-value="modelValue.vlessFlow"
          :disabled="
            modelValue.streamNetwork !== 'tcp' ||
            !['reality', 'tls'].includes(modelValue.streamSecurity)
          "
          class="font-mono"
          @update:model-value="patch({ vlessFlow: String($event) })"
        >
          <option v-if="modelValue.vlessFlow === ''" value="" hidden>
            none (无流控 - 适用于 XHTTP / gRPC / WS 等)
          </option>
          <option value="xtls-rprx-vision">xtls-rprx-vision (XTLS Vision 极速流控 - 推荐)</option>
          <option value="xtls-rprx-vision-udp443">xtls-rprx-vision-udp443</option>
          <option value="none">none (无流控 - 适用于 XHTTP / gRPC / WS 等)</option>
        </Select>
      </FormField>
    </div>

    <!-- 共享传输层参数 -->
    <TransportConfigFields
      v-if="isStreamCapableProtocol"
      mode="outbound"
      :network="modelValue.streamNetwork"
      :xhttp-path="modelValue.xhttpPath"
      :xhttp-mode="modelValue.xhttpMode"
      :xhttp-host="modelValue.xhttpHost"
      :ws-path="modelValue.wsPath"
      :ws-host="modelValue.wsHost"
      :grpc-service="modelValue.grpcServiceName"
      :httpupgrade-path="modelValue.httpupgradePath"
      :httpupgrade-host="modelValue.httpupgradeHost"
      @update:xhttp-path="patch({ xhttpPath: $event })"
      @update:xhttp-mode="patch({ xhttpMode: $event })"
      @update:xhttp-host="patch({ xhttpHost: $event })"
      @update:ws-path="patch({ wsPath: $event })"
      @update:ws-host="patch({ wsHost: $event })"
      @update:grpc-service="patch({ grpcServiceName: $event })"
      @update:httpupgrade-path="patch({ httpupgradePath: $event })"
      @update:httpupgrade-host="patch({ httpupgradeHost: $event })"
    />

    <!-- 共享 REALITY / TLS 参数 -->
    <SecurityTlsRealityFields
      mode="outbound"
      :protocol="modelValue.protocol"
      :security="modelValue.streamSecurity"
      :fingerprint="modelValue.realityFingerprint"
      :reality-server-name="modelValue.realityServerName"
      :reality-spider-x="modelValue.realitySpiderX"
      :reality-public-key="modelValue.realityPublicKey"
      :reality-short-id="modelValue.realityShortId"
      :tls-server-name="modelValue.tlsServerName"
      :tls-fingerprint="modelValue.tlsFingerprint"
      :tls-alpn="modelValue.tlsAlpn"
      @update:fingerprint="patch({ realityFingerprint: $event })"
      @update:reality-server-name="patch({ realityServerName: $event })"
      @update:reality-spider-x="patch({ realitySpiderX: $event })"
      @update:reality-public-key="patch({ realityPublicKey: $event })"
      @update:reality-short-id="patch({ realityShortId: $event })"
      @update:tls-server-name="patch({ tlsServerName: $event })"
      @update:tls-fingerprint="patch({ tlsFingerprint: $event })"
      @update:tls-alpn="patch({ tlsAlpn: $event })"
    />
  </SectionCard>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { RefreshCw } from 'lucide-vue-next'
import FormField from '../../../components/ui/FormField.vue'
import SectionCard from '../../../components/ui/SectionCard.vue'
import Select from '../../../components/ui/Select.vue'
import TransportConfigFields from '../../../components/xray/TransportConfigFields.vue'
import SecurityTlsRealityFields from '../../../components/xray/SecurityTlsRealityFields.vue'
import { DOMAIN_STRATEGY_OPTIONS, DUAL_STACK_FALLBACK_STRATEGIES } from '../../../constants/xray'
import { generateSecurePassword, generateSecureUuid } from '../../../utils/crypto'
import {
  isDeprecatedShadowsocksMethod,
  isDeprecatedVmessSecurity,
  isUnencryptedPublicProxyOutbound,
} from '../../../utils/outboundEndpoint'
import { isMultiplexProtocol } from '../schema'
import type { OutboundFormState } from '../types'

const props = defineProps<{
  modelValue: OutboundFormState
  isEditing: boolean
}>()

const emit = defineEmits<{
  (e: 'update:modelValue', val: OutboundFormState): void
}>()

const patch = (partial: Partial<OutboundFormState>) => {
  emit('update:modelValue', { ...props.modelValue, ...partial })
}

const isStreamCapableProtocol = computed(() =>
  ['vless', 'vmess', 'trojan', 'shadowsocks'].includes(props.modelValue.protocol)
)

const showUnencryptedPublicWarning = computed(
  () =>
    !!props.modelValue.proxyHost?.trim() &&
    isUnencryptedPublicProxyOutbound(
      props.modelValue.protocol,
      props.modelValue.proxyHost,
      props.modelValue.streamSecurity,
      props.modelValue.vlessEncryption
    )
)

const isDualStackFallback = (val: string) =>
  (DUAL_STACK_FALLBACK_STRATEGIES as readonly string[]).includes(val)

const generateProxyCredential = () => {
  if (props.modelValue.protocol === 'trojan') {
    patch({ proxyPassword: generateSecurePassword(24) })
    return
  }
  patch({ proxyPassword: generateSecureUuid() })
}

const onProtocolChange = (protocol: string) => {
  const next: Partial<OutboundFormState> = {
    protocol,
    rawSettings: undefined,
    rawSettingsProtocol: undefined,
    legacyMultiEntryWarning: false,
    vlessEncryption: 'none',
  }
  if (!isMultiplexProtocol(protocol)) {
    next.muxEnabled = false
    next.rawMultiplex = undefined
  }
  if (protocol === 'blackhole') {
    next.dialerProxy = ''
    next.sendThrough = ''
    next.targetStrategy = ''
  } else if (protocol === 'freedom') {
    next.targetStrategy = ''
  }

  if (['freedom', 'blackhole', 'wireguard', 'socks', 'http', 'dns'].includes(protocol)) {
    next.streamNetwork = 'tcp'
    next.streamSecurity = 'none'
    next.vlessFlow = ''
  } else if (['vmess', 'shadowsocks'].includes(protocol)) {
    if (props.modelValue.streamSecurity === 'reality') {
      next.streamSecurity = 'none'
    }
    next.vlessFlow = ''
  } else if (protocol === 'trojan') {
    next.vlessFlow = ''
  } else if (protocol === 'vless') {
    if (
      props.modelValue.streamNetwork === 'tcp' &&
      ['reality', 'tls'].includes(props.modelValue.streamSecurity)
    ) {
      if (!props.modelValue.vlessFlow) next.vlessFlow = 'xtls-rprx-vision'
    } else {
      next.vlessFlow = 'none'
    }
  }
  patch(next)
}

const onSecurityChange = (streamSecurity: string) => {
  const next: Partial<OutboundFormState> = { streamSecurity }
  if (props.modelValue.protocol === 'vless') {
    if (props.modelValue.streamNetwork === 'tcp' && ['reality', 'tls'].includes(streamSecurity)) {
      if (!props.modelValue.vlessFlow) next.vlessFlow = 'xtls-rprx-vision'
    } else {
      next.vlessFlow = 'none'
    }
  }
  patch(next)
}

const onNetworkChange = (streamNetwork: string) => {
  const next: Partial<OutboundFormState> = { streamNetwork }
  let streamSecurity = props.modelValue.streamSecurity
  if (['vmess', 'shadowsocks'].includes(props.modelValue.protocol)) {
    if (streamSecurity === 'reality') {
      next.streamSecurity = 'none'
    }
    patch(next)
    return
  }
  if (!['tcp', 'xhttp', 'grpc'].includes(streamNetwork) && streamSecurity === 'reality') {
    streamSecurity = 'tls'
    next.streamSecurity = 'tls'
  }
  if (props.modelValue.protocol === 'vless') {
    if (streamNetwork === 'tcp' && ['reality', 'tls'].includes(streamSecurity)) {
      if (!props.modelValue.vlessFlow) next.vlessFlow = 'xtls-rprx-vision'
    } else {
      next.vlessFlow = 'none'
    }
  }
  patch(next)
}
</script>
