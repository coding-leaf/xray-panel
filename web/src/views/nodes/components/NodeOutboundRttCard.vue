<template>
  <div class="rounded-lg border border-border bg-card p-4 space-y-3">
    <div class="flex flex-col sm:flex-row sm:items-center justify-between gap-2.5">
      <div class="space-y-0.5 min-w-0">
        <div class="font-semibold text-xs text-foreground flex items-center gap-1.5 flex-wrap">
          <Gauge class="w-3.5 h-3.5 text-cyan-400 shrink-0" aria-hidden="true" />
          <span>出站与中转链路延迟 (TCP / TLS RTT)</span>
          <Badge v-if="probedAt" variant="outline" class="text-[10px] font-mono">
            {{ formatDateTime(probedAt) }}
          </Badge>
        </div>
        <p class="text-[11px] text-muted-foreground font-mono">
          {{
            nodeId === 0
              ? '由本机 Master 直接拨号测量外部与中转代理出站的 TCP 建连及 TLS 握手延迟。'
              : '由该远端节点在本地执行 TCP 建连与 TLS 握手探测，实测中转落地链路延迟。'
          }}
        </p>
      </div>

      <Button
        type="button"
        variant="secondary"
        size="sm"
        :loading="probing"
        :disabled="probing"
        class="shrink-0"
        @click="$emit('probe')"
      >
        <Gauge class="w-3.5 h-3.5 mr-1.5 text-cyan-400" aria-hidden="true" />
        <span>{{ probing ? '探测中...' : '测试出站延迟' }}</span>
      </Button>
    </div>

    <div
      v-if="probing"
      role="status"
      aria-live="polite"
      class="p-2.5 bg-neutral-950 rounded-md border border-sky-500/30 text-sky-300 text-[11px] font-mono flex items-center gap-2"
    >
      <span class="w-1.5 h-1.5 rounded-full bg-sky-400 animate-ping shrink-0" />
      <span>
        <template v-if="nodeId === 0">正在并发探测本机 Master 各外部代理出站延迟...</template>
        <template v-else-if="status === 'dispatched'">
          远端节点正在拨号测量各代理出站 TCP / TLS 延迟...
        </template>
        <template v-else>已下发延迟探测指令，等待远端节点领取执行...</template>
        <template v-if="commandId">（{{ commandId }}）</template>
      </span>
    </div>

    <div
      v-if="error"
      role="alert"
      class="p-2.5 rounded-md bg-rose-500/10 border border-rose-500/30 text-rose-300 text-[11px] font-mono break-all"
    >
      探测失败：{{ error }}
    </div>

    <div v-if="results.length > 0" class="space-y-1.5">
      <div
        v-for="item in results"
        :key="item.tag"
        class="p-2.5 rounded-md bg-neutral-950 border border-border/70 flex flex-col sm:flex-row sm:items-center justify-between gap-2 text-[11px] font-mono"
      >
        <div class="min-w-0 space-y-0.5">
          <div class="flex items-center gap-1.5 flex-wrap">
            <span class="font-semibold text-foreground truncate">{{ item.tag }}</span>
            <Badge variant="outline" class="text-[10px] px-1.5 py-0 uppercase">
              {{ item.protocol || 'proxy' }}
            </Badge>
            <Badge
              v-if="item.security && item.security !== 'none'"
              variant="secondary"
              class="text-[10px] px-1.5 py-0 uppercase"
            >
              {{ item.security }}
            </Badge>
          </div>
          <div
            class="text-[10px] text-muted-foreground truncate"
            :title="`${item.address}:${item.port}`"
          >
            {{ item.address }}:{{ item.port }}
          </div>
        </div>

        <div class="flex flex-wrap items-center gap-1.5 shrink-0">
          <template v-if="item.ok">
            <Badge :variant="getRttBadgeVariant(item.tcpRttMs)" class="text-[10px] font-mono">
              TCP {{ item.tcpRttMs }}ms
            </Badge>
            <Badge
              v-if="item.tlsRttMs > 0 || item.security === 'tls' || item.security === 'reality'"
              :variant="getRttBadgeVariant(item.tlsRttMs)"
              class="text-[10px] font-mono"
            >
              TLS {{ item.tlsRttMs }}ms
            </Badge>
          </template>
          <Badge
            v-else
            variant="destructive"
            class="text-[10px] font-mono"
            :title="item.error || '拨号失败'"
          >
            失败 · {{ truncateError(item.error) }}
          </Badge>
        </div>
      </div>
    </div>

    <div
      v-else-if="!loading && !probing"
      class="p-3 rounded-md bg-neutral-950 border border-border/60 text-[11px] text-muted-foreground font-mono"
    >
      {{
        probedAt
          ? '该节点暂无外部或中转代理出站（direct / blackhole / wireguard 不参与 TCP 拨号探测）。'
          : '尚未采集出站延迟数据，点击右上角「测试出站延迟」立即发起探测。'
      }}
    </div>
  </div>
</template>

<script setup lang="ts">
import { Gauge } from 'lucide-vue-next'
import type { OutboundProbeResult } from '../../../api/nodes'
import Badge from '../../../components/ui/Badge.vue'
import Button from '../../../components/ui/Button.vue'
import { formatDateTime } from '../../../utils/format'

defineProps<{
  nodeId: number
  loading: boolean
  probing: boolean
  results: OutboundProbeResult[]
  probedAt?: string
  status?: string
  commandId?: string
  error?: string
}>()

defineEmits<{
  (e: 'probe'): void
}>()

const getRttBadgeVariant = (ms: number): 'success' | 'warning' | 'destructive' => {
  if (ms < 80) return 'success'
  if (ms < 200) return 'warning'
  return 'destructive'
}

const truncateError = (err?: string): string => {
  const trimmed = (err || '').trim()
  if (!trimmed) return '连接超时'
  return trimmed.length > 28 ? `${trimmed.slice(0, 28)}...` : trimmed
}
</script>
