<template>
  <!-- XHTTP options -->
  <div v-if="network === 'xhttp'" :class="containerClass">
    <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
      <FormField label="XHTTP 路径 (Path)">
        <Input
          :model-value="xhttpPath"
          :placeholder="mode === 'outbound' ? '/mbqyfa4grswh5ntz' : '/split'"
          @update:model-value="emit('update:xhttpPath', String($event))"
        />
      </FormField>
      <FormField :label="mode === 'outbound' ? 'XHTTP 模式 (Mode)' : 'XHTTP 模式'">
        <select
          :value="xhttpMode"
          class="w-full bg-neutral-950 border border-border rounded-md px-3 h-9 text-foreground font-mono focus:outline-none focus:ring-1 focus:ring-ring"
          @change="emit('update:xhttpMode', ($event.target as HTMLSelectElement).value)"
        >
          <option value="auto">{{ mode === 'inbound' ? 'auto (自动)' : 'auto' }}</option>
          <option value="stream-up">stream-up</option>
          <option v-if="mode === 'inbound'" value="packet-up">packet-up</option>
          <option v-else value="stream-one">stream-one</option>
        </select>
      </FormField>
    </div>
    <FormField v-if="mode === 'outbound'" label="XHTTP Host 头部 (选填)">
      <Input
        :model-value="xhttpHost || ''"
        placeholder="例如：example.com"
        @update:model-value="emit('update:xhttpHost', String($event))"
      />
    </FormField>
  </div>

  <!-- WS options -->
  <div
    v-else-if="network === 'ws'"
    :class="[containerClass, mode === 'outbound' ? 'grid grid-cols-1 sm:grid-cols-2 gap-3' : '']"
  >
    <FormField :label="mode === 'outbound' ? 'WebSocket 路径 (Path)' : 'WebSocket 路径'">
      <Input
        :model-value="wsPath"
        placeholder="/ws"
        @update:model-value="emit('update:wsPath', String($event))"
      />
    </FormField>
    <FormField v-if="mode === 'outbound'" label="WebSocket Host 头部 (选填)">
      <Input
        :model-value="wsHost || ''"
        placeholder="例如：example.com"
        @update:model-value="emit('update:wsHost', String($event))"
      />
    </FormField>
  </div>

  <!-- gRPC options -->
  <div v-else-if="network === 'grpc'" :class="containerClass">
    <FormField
      :label="mode === 'outbound' ? 'gRPC 服务名称 (serviceName)' : 'gRPC 服务名'"
      :hint="mode === 'outbound' ? '须与对端入站 gRPC serviceName 一致' : undefined"
    >
      <Input
        :model-value="grpcService"
        placeholder="xray-grpc"
        @update:model-value="emit('update:grpcService', String($event))"
      />
    </FormField>
  </div>

  <!-- HTTPUpgrade options -->
  <div
    v-else-if="network === 'httpupgrade'"
    :class="[containerClass, 'grid grid-cols-1 sm:grid-cols-2 gap-3']"
  >
    <FormField label="HTTPUpgrade 路径 (Path)">
      <Input
        :model-value="httpupgradePath"
        placeholder="/httpupgrade"
        @update:model-value="emit('update:httpupgradePath', String($event))"
      />
    </FormField>
    <FormField
      :label="mode === 'outbound' ? 'HTTPUpgrade Host 头部 (选填)' : 'HTTPUpgrade 主机 (Host)'"
    >
      <Input
        :model-value="httpupgradeHost"
        :placeholder="mode === 'outbound' ? '例如：example.com' : '留空或域名'"
        @update:model-value="emit('update:httpupgradeHost', String($event))"
      />
    </FormField>
  </div>

  <!-- mKCP options (inbound only) -->
  <div v-else-if="mode === 'inbound' && network === 'mkcp'" :class="containerClass">
    <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
      <FormField label="头部伪装类型 (Header Type)">
        <select
          :value="kcpHeaderType || 'none'"
          class="w-full bg-neutral-950 border border-border rounded-md px-3 h-9 text-foreground font-mono focus:outline-none focus:ring-1 focus:ring-ring"
          @change="emit('update:kcpHeaderType', ($event.target as HTMLSelectElement).value)"
        >
          <option value="none">none (无伪装)</option>
          <option value="srtp">srtp (伪装视频通话)</option>
          <option value="utp">utp (伪装 BT 下载)</option>
          <option value="wechat-video">wechat-video (伪装微信视频)</option>
          <option value="dtls">dtls (伪装 DTLS 1.2)</option>
          <option value="wireguard">wireguard (伪装 WireGuard)</option>
        </select>
      </FormField>
      <FormField label="混淆密码 (Seed)">
        <Input
          :model-value="kcpSeed || ''"
          placeholder="留空或自定义混淆密钥"
          @update:model-value="emit('update:kcpSeed', String($event))"
        />
      </FormField>
    </div>
    <div class="grid grid-cols-2 sm:grid-cols-4 gap-3">
      <FormField label="MTU (最大传输单元)">
        <Input
          :model-value="kcpMtu ?? 1350"
          type="number"
          placeholder="1350"
          @update:model-value="emit('update:kcpMtu', Number($event))"
        />
      </FormField>
      <FormField label="TTI (传输间隔 ms)">
        <Input
          :model-value="kcpTti ?? 50"
          type="number"
          placeholder="50"
          @update:model-value="emit('update:kcpTti', Number($event))"
        />
      </FormField>
      <FormField label="上行容量 (MB/s)">
        <Input
          :model-value="kcpUplinkCapacity ?? 5"
          type="number"
          placeholder="5"
          @update:model-value="emit('update:kcpUplinkCapacity', Number($event))"
        />
      </FormField>
      <FormField label="下行容量 (MB/s)">
        <Input
          :model-value="kcpDownlinkCapacity ?? 20"
          type="number"
          placeholder="20"
          @update:model-value="emit('update:kcpDownlinkCapacity', Number($event))"
        />
      </FormField>
    </div>
    <div class="flex items-center">
      <label
        class="flex items-center gap-2 cursor-pointer text-muted-foreground hover:text-foreground"
      >
        <input
          type="checkbox"
          :checked="Boolean(kcpCongestion)"
          class="rounded bg-neutral-950 border-border text-neutral-200"
          @change="emit('update:kcpCongestion', ($event.target as HTMLInputElement).checked)"
        />
        <span>启用拥塞控制 (Congestion Control)</span>
      </label>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import FormField from '../ui/FormField.vue'
import Input from '../ui/Input.vue'

const props = defineProps<{
  mode: 'inbound' | 'outbound'
  network: string
  xhttpPath: string
  xhttpMode: string
  xhttpHost?: string
  wsPath: string
  wsHost?: string
  grpcService: string
  httpupgradePath: string
  httpupgradeHost: string
  kcpHeaderType?: string
  kcpSeed?: string
  kcpMtu?: number
  kcpTti?: number
  kcpUplinkCapacity?: number
  kcpDownlinkCapacity?: number
  kcpCongestion?: boolean
}>()

const emit = defineEmits<{
  (e: 'update:xhttpPath', val: string): void
  (e: 'update:xhttpMode', val: string): void
  (e: 'update:xhttpHost', val: string): void
  (e: 'update:wsPath', val: string): void
  (e: 'update:wsHost', val: string): void
  (e: 'update:grpcService', val: string): void
  (e: 'update:httpupgradePath', val: string): void
  (e: 'update:httpupgradeHost', val: string): void
  (e: 'update:kcpHeaderType', val: string): void
  (e: 'update:kcpSeed', val: string): void
  (e: 'update:kcpMtu', val: number): void
  (e: 'update:kcpTti', val: number): void
  (e: 'update:kcpUplinkCapacity', val: number): void
  (e: 'update:kcpDownlinkCapacity', val: number): void
  (e: 'update:kcpCongestion', val: boolean): void
}>()

const containerClass = computed(() => {
  if (props.network === 'xhttp' || (props.mode === 'inbound' && props.network === 'mkcp')) {
    return 'pt-2 border-t border-border/60 space-y-3'
  }
  return 'pt-2 border-t border-border/60'
})
</script>
