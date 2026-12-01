<template>
  <!-- Inbound Mode: SectionCards -->
  <template v-if="mode === 'inbound'">
    <SectionCard v-if="showReality" title="③ REALITY 伪装与密钥">
      <template #actions>
        <Button
          type="button"
          variant="outline"
          size="sm"
          class="h-7 text-[11px]"
          @click="emit('generate-reality-key')"
        >
          <Key class="w-3 h-3 mr-1 text-neutral-300" />
          <span>生成 x25519 密钥对</span>
        </Button>
      </template>

      <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
        <FormField label="目标伪装网站 (Target)" required>
          <Input
            :model-value="realityTarget || ''"
            placeholder="example.com:443"
            @update:model-value="emit('update:realityTarget', String($event))"
          />
        </FormField>
        <FormField
          label="SNI 域名列表 (逗号隔开)"
          hint="REALITY 仅支持精确域名匹配，请勿使用 * 通配符"
          required
        >
          <Input
            :model-value="realityServerNames || ''"
            placeholder="example.com"
            @update:model-value="emit('update:realityServerNames', String($event))"
          />
        </FormField>
      </div>

      <div
        class="p-2.5 rounded-md bg-neutral-950 border border-border text-[11px] text-muted-foreground leading-relaxed"
      >
        选站建议：优先选择与 VPS 同地区 / 相近 ASN、非公共 CDN、无 HTTP 重定向，且支持 TLS 1.3 +
        X25519 + H2 的冷门站点；避免使用 Cloudflare 等公共 CDN 及 Apple / iCloud 等大厂域名。
      </div>

      <FormField label="Private Key (私钥)" required>
        <Input
          :model-value="realityPrivateKey || ''"
          placeholder="base64 私钥"
          @update:model-value="emit('update:realityPrivateKey', String($event))"
        />
      </FormField>

      <div
        v-if="realityPublicKey"
        class="p-2.5 rounded bg-neutral-950 border border-border text-[11px] font-mono text-muted-foreground flex items-center justify-between"
      >
        <span class="truncate pr-2">
          <b>Public Key:</b>
          <span class="text-foreground">{{ realityPublicKey }}</span>
        </span>
        <Button
          type="button"
          variant="ghost"
          size="sm"
          class="h-6 px-2 text-[10px]"
          @click="copyText(realityPublicKey)"
        >
          复制公钥
        </Button>
      </div>

      <FormField label="Short IDs (多个逗号隔开)">
        <Input
          :model-value="realityShortIds || ''"
          placeholder="0123456789abcdef"
          @update:model-value="emit('update:realityShortIds', String($event))"
        />
      </FormField>

      <FormField label="客户端 uTLS 指纹 (Client Fingerprint)">
        <select
          :value="fingerprint"
          class="w-full bg-neutral-950 border border-border rounded-md px-3 h-9 text-foreground font-mono focus:outline-none focus:ring-1 focus:ring-ring"
          @change="emit('update:fingerprint', ($event.target as HTMLSelectElement).value)"
        >
          <option v-for="opt in CLIENT_FINGERPRINT_OPTIONS" :key="opt.value" :value="opt.value">
            {{ opt.label }}
          </option>
        </select>
      </FormField>
    </SectionCard>

    <SectionCard v-else-if="showTls" title="③ TLS 证书配置">
      <FormField label="SNI 域名 (ServerName)">
        <Input
          :model-value="tlsServerName || ''"
          placeholder="yourdomain.com"
          @update:model-value="emit('update:tlsServerName', String($event))"
        />
      </FormField>
      <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
        <FormField label="证书文件路径 (Cert File)">
          <Input
            :model-value="tlsCertFile || ''"
            placeholder="/etc/ssl/cert.pem"
            @update:model-value="emit('update:tlsCertFile', String($event))"
          />
        </FormField>
        <FormField label="私钥文件路径 (Key File)">
          <Input
            :model-value="tlsKeyFile || ''"
            placeholder="/etc/ssl/key.pem"
            @update:model-value="emit('update:tlsKeyFile', String($event))"
          />
        </FormField>
      </div>
      <FormField label="ALPN 协商列表 (逗号隔开)" hint="例如：h2,http/1.1">
        <Input
          :model-value="tlsAlpn || ''"
          placeholder="h2,http/1.1"
          @update:model-value="emit('update:tlsAlpn', String($event))"
        />
      </FormField>
      <FormField label="客户端 uTLS 指纹 (Client Fingerprint)">
        <select
          :value="fingerprint"
          class="w-full bg-neutral-950 border border-border rounded-md px-3 h-9 text-foreground font-mono focus:outline-none focus:ring-1 focus:ring-ring"
          @change="emit('update:fingerprint', ($event.target as HTMLSelectElement).value)"
        >
          <option v-for="opt in CLIENT_FINGERPRINT_OPTIONS" :key="opt.value" :value="opt.value">
            {{ opt.label }}
          </option>
        </select>
      </FormField>
    </SectionCard>
  </template>

  <!-- Outbound Mode: Inline Sub-blocks -->
  <template v-else>
    <div
      v-if="showReality"
      class="space-y-3 pt-2 border-t border-border/60 bg-neutral-950/60 p-3 rounded-md"
    >
      <h4 class="text-xs font-bold text-cyan-400 font-mono">REALITY 握手伪装参数</h4>
      <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
        <FormField label="SNI 伪装域名 (ServerName)">
          <Input
            :model-value="realityServerName || ''"
            placeholder="例如：apple.com"
            @update:model-value="emit('update:realityServerName', String($event))"
          />
        </FormField>
        <FormField label="指纹伪装 (Fingerprint)">
          <select
            :value="fingerprint"
            class="w-full bg-neutral-950 border border-border rounded-md px-3 h-9 text-foreground focus:outline-none focus:ring-1 focus:ring-ring font-mono"
            @change="emit('update:fingerprint', ($event.target as HTMLSelectElement).value)"
          >
            <option v-for="opt in UTLS_FINGERPRINT_OPTIONS" :key="opt.value" :value="opt.value">
              {{ opt.label }}
            </option>
          </select>
        </FormField>
      </div>
      <FormField label="SpiderX 爬虫路径匹配 (选填)">
        <Input
          :model-value="realitySpiderX || ''"
          placeholder="例如：/"
          @update:model-value="emit('update:realitySpiderX', String($event))"
        />
      </FormField>
      <FormField label="Public Key (对端公钥 / pbk)">
        <Input
          :model-value="realityPublicKey || ''"
          placeholder="例如：FMdWD0uS9lrXUAoMmTP5e2LLD-mk8vO8JTZmAE9vdww"
          class="text-[11px]"
          @update:model-value="emit('update:realityPublicKey', String($event))"
        />
      </FormField>
      <FormField label="Short ID (短ID / sid)">
        <Input
          :model-value="realityShortId || ''"
          placeholder="0123456789abcdef"
          @update:model-value="emit('update:realityShortId', String($event))"
        />
      </FormField>
    </div>

    <div
      v-else-if="showTls"
      class="pt-2 border-t border-border/60 bg-neutral-950/60 p-3 rounded-md space-y-3"
    >
      <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
        <FormField label="TLS SNI (ServerName)">
          <Input
            :model-value="tlsServerName || ''"
            placeholder="example.com"
            @update:model-value="emit('update:tlsServerName', String($event))"
          />
        </FormField>
        <FormField label="TLS 指纹伪装 (Fingerprint)">
          <select
            :value="tlsFingerprint || 'chrome'"
            class="w-full bg-neutral-950 border border-border rounded-md px-3 h-9 text-foreground focus:outline-none focus:ring-1 focus:ring-ring font-mono"
            @change="emit('update:tlsFingerprint', ($event.target as HTMLSelectElement).value)"
          >
            <option v-for="opt in UTLS_FINGERPRINT_OPTIONS" :key="opt.value" :value="opt.value">
              {{ opt.value }}
            </option>
          </select>
        </FormField>
      </div>
      <FormField label="TLS ALPN (选填，逗号分隔)">
        <Input
          :model-value="tlsAlpn || ''"
          placeholder="例如：h2,http/1.1"
          @update:model-value="emit('update:tlsAlpn', String($event))"
        />
      </FormField>
    </div>
  </template>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { Key } from 'lucide-vue-next'
import Button from '../ui/Button.vue'
import FormField from '../ui/FormField.vue'
import Input from '../ui/Input.vue'
import SectionCard from '../ui/SectionCard.vue'
import { CLIENT_FINGERPRINT_OPTIONS, UTLS_FINGERPRINT_OPTIONS } from '../../constants/xray'
import { copyText } from '../../utils/clipboard'

const props = defineProps<{
  mode: 'inbound' | 'outbound'
  protocol: string
  security: string
  fingerprint: string
  // Inbound REALITY
  realityTarget?: string
  realityServerNames?: string
  realityPrivateKey?: string
  realityShortIds?: string
  // Shared REALITY
  realityPublicKey?: string
  // Outbound REALITY
  realityServerName?: string
  realityShortId?: string
  realitySpiderX?: string
  // TLS
  tlsServerName?: string
  tlsCertFile?: string
  tlsKeyFile?: string
  tlsAlpn?: string
  tlsFingerprint?: string
}>()

const emit = defineEmits<{
  (e: 'generate-reality-key'): void
  (e: 'update:fingerprint', val: string): void
  (e: 'update:realityTarget', val: string): void
  (e: 'update:realityServerNames', val: string): void
  (e: 'update:realityPrivateKey', val: string): void
  (e: 'update:realityPublicKey', val: string): void
  (e: 'update:realityShortIds', val: string): void
  (e: 'update:realityServerName', val: string): void
  (e: 'update:realityShortId', val: string): void
  (e: 'update:realitySpiderX', val: string): void
  (e: 'update:tlsServerName', val: string): void
  (e: 'update:tlsCertFile', val: string): void
  (e: 'update:tlsKeyFile', val: string): void
  (e: 'update:tlsAlpn', val: string): void
  (e: 'update:tlsFingerprint', val: string): void
}>()

const showReality = computed(() => {
  if (props.security !== 'reality') return false
  if (props.mode === 'inbound') {
    return !['socks', 'http', 'dokodemo-door', 'shadowsocks', 'vmess'].includes(props.protocol)
  }
  return ['vless', 'trojan'].includes(props.protocol)
})

const showTls = computed(() => {
  if (props.security !== 'tls') return false
  if (props.mode === 'inbound') {
    return !['socks', 'http', 'dokodemo-door', 'shadowsocks'].includes(props.protocol)
  }
  return ['vless', 'vmess', 'trojan', 'shadowsocks'].includes(props.protocol)
})
</script>
