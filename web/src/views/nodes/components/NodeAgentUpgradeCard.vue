<template>
  <div class="rounded-lg border border-border bg-card p-4 space-y-3">
    <div class="flex flex-col sm:flex-row sm:items-center justify-between gap-2.5">
      <div class="space-y-0.5 min-w-0">
        <div class="font-semibold text-xs text-foreground flex items-center gap-1.5 flex-wrap">
          <ArrowUpCircle class="w-3.5 h-3.5 text-emerald-400 shrink-0" aria-hidden="true" />
          <span>xray-agent 远程安全升级 (OTA)</span>
          <Badge variant="outline" class="text-[10px] font-mono">
            当前：{{ node.agentVersion || '未知' }}
          </Badge>
        </div>
        <p class="text-[11px] text-muted-foreground font-mono">
          默认从官方 Release HTTPS 下载，强制校验 SHA-256、ELF64 架构与 <code>-version</code>
          烟测；仅升级 Agent 本身，不中断 Xray 代理数据面。
        </p>
      </div>

      <Button
        type="button"
        variant="default"
        size="sm"
        :loading="upgrading"
        :disabled="upgrading"
        class="shrink-0"
        @click="handleTriggerUpgrade"
      >
        <ArrowUpCircle class="w-3.5 h-3.5 mr-1.5" aria-hidden="true" />
        <span>{{ upgrading ? '升级执行中...' : '一键升级 Agent' }}</span>
      </Button>
    </div>

    <!-- 进行中状态 -->
    <div
      v-if="upgrading"
      role="status"
      aria-live="polite"
      class="p-2.5 bg-neutral-950 rounded-md border border-sky-500/30 text-sky-300 text-[11px] font-mono flex items-center gap-2"
    >
      <span class="w-1.5 h-1.5 rounded-full bg-sky-400 animate-ping shrink-0" />
      <span>
        <template v-if="upgradeState?.status === 'dispatched'">
          远端节点「{{ node.name }}」正在下载二进制并执行 SHA-256 / ELF64 / 烟测校验...
        </template>
        <template v-else-if="upgradeState?.status === 'queued'">
          OTA 升级指令已入队，等待节点下一次心跳领取（最多约 60s）...
        </template>
        <template v-else>正在向节点下发 Agent OTA 升级指令...</template>
        <template v-if="upgradeState?.commandId">（{{ upgradeState.commandId }}）</template>
      </span>
    </div>

    <!-- 结果回执 -->
    <div
      v-else-if="upgradeState && upgradeState.nodeId === node.id"
      :role="upgradeState.error ? 'alert' : 'status'"
      aria-live="polite"
      class="p-2.5 rounded-md border text-[11px] font-mono space-y-1"
      :class="
        upgradeState.error || upgradeState.status === 'failed' || upgradeState.status === 'expired'
          ? 'bg-rose-500/10 border-rose-500/30 text-rose-300'
          : 'bg-emerald-500/10 border-emerald-500/30 text-emerald-300'
      "
    >
      <div
        v-if="
          upgradeState.error ||
          upgradeState.status === 'failed' ||
          upgradeState.status === 'expired'
        "
        class="break-all"
      >
        升级失败：{{ upgradeState.error || '远端执行失败' }}
      </div>
      <template v-else>
        <div class="flex flex-wrap items-center justify-between gap-2">
          <span>
            升级成功：{{ upgradeState.previousVersion || '-' }} →
            <strong class="text-emerald-200">{{ upgradeState.newVersion || '-' }}</strong>
            <span
              v-if="upgradeState.appliedSha256"
              class="text-emerald-200/80 ml-1.5"
              :title="upgradeState.appliedSha256"
            >
              (SHA-256: {{ upgradeState.appliedSha256.slice(0, 12) }}...)
            </span>
          </span>
          <span v-if="upgradeState.updatedAt" class="text-emerald-200/80">
            {{ formatDateTime(upgradeState.updatedAt) }}
          </span>
        </div>
        <p v-if="upgradeState.restartScheduled" class="text-[10px] text-emerald-200/85">
          节点已回报成功回执并计划延迟 1s 平滑重启（systemd 自动拉起新进程），稍后自动刷新版本号。
        </p>
      </template>
    </div>

    <!-- 高级自定义镜像源 / SHA-256（折叠） -->
    <details class="group pt-2 border-t border-border/50">
      <summary
        class="list-none cursor-pointer select-none flex items-center gap-1.5 text-[11px] font-medium text-muted-foreground hover:text-foreground transition-colors"
      >
        <ChevronRight
          class="w-3.5 h-3.5 transition-transform group-open:rotate-90 shrink-0"
          aria-hidden="true"
        />
        <span>自定义镜像源 / SHA-256（高级，留空则使用官方最新 Release）</span>
      </summary>

      <div class="mt-2.5 grid grid-cols-1 gap-2.5 text-xs">
        <div>
          <label :for="downloadUrlId" class="block text-[11px] text-muted-foreground mb-1">
            自定义二进制下载地址（仅允许 HTTPS）
          </label>
          <input
            :id="downloadUrlId"
            v-model="downloadUrl"
            type="url"
            autocorrect="off"
            autocapitalize="none"
            spellcheck="false"
            placeholder="https://mirror.example.com/xray-agent-linux-amd64"
            class="w-full bg-neutral-950 border border-border rounded-md px-2.5 py-1.5 text-foreground font-mono text-[11px] focus:outline-none focus:ring-1 focus:ring-ring"
          />
        </div>

        <div class="grid grid-cols-1 sm:grid-cols-2 gap-2.5">
          <div>
            <label :for="checksumsUrlId" class="block text-[11px] text-muted-foreground mb-1">
              checksums.txt 地址（可选，仅 HTTPS）
            </label>
            <input
              :id="checksumsUrlId"
              v-model="checksumsUrl"
              type="url"
              autocorrect="off"
              autocapitalize="none"
              spellcheck="false"
              placeholder="留空则默认取同目录 checksums.txt"
              class="w-full bg-neutral-950 border border-border rounded-md px-2.5 py-1.5 text-foreground font-mono text-[11px] focus:outline-none focus:ring-1 focus:ring-ring"
            />
          </div>

          <div>
            <label :for="sha256Id" class="block text-[11px] text-muted-foreground mb-1">
              期望 SHA-256（64 位十六进制，可选）
            </label>
            <input
              :id="sha256Id"
              v-model="expectedSha256"
              type="text"
              maxlength="64"
              autocorrect="off"
              autocapitalize="none"
              spellcheck="false"
              placeholder="填写后将跳过 checksums.txt 严格比对此哈希"
              class="w-full bg-neutral-950 border border-border rounded-md px-2.5 py-1.5 text-foreground font-mono text-[11px] focus:outline-none focus:ring-1 focus:ring-ring"
            />
          </div>
        </div>
      </div>
    </details>
  </div>
</template>

<script setup lang="ts">
import { ref, watch } from 'vue'
import { ArrowUpCircle, ChevronRight } from 'lucide-vue-next'
import type { AgentUpgradePayload, NodeItem } from '../../../api/nodes'
import Badge from '../../../components/ui/Badge.vue'
import Button from '../../../components/ui/Button.vue'
import { formatDateTime } from '../../../utils/format'
import { nextUid } from '../../../utils/uid'
import type { AgentUpgradeViewState } from '../types'

const props = defineProps<{
  node: NodeItem
  upgrading: boolean
  upgradeState: AgentUpgradeViewState | null
}>()

const emit = defineEmits<{
  (e: 'trigger', payload?: AgentUpgradePayload): void
}>()

const downloadUrlId = nextUid('agent-ota-url')
const checksumsUrlId = nextUid('agent-ota-checksums')
const sha256Id = nextUid('agent-ota-sha256')

const downloadUrl = ref('')
const checksumsUrl = ref('')
const expectedSha256 = ref('')

watch(
  () => props.node.id,
  () => {
    downloadUrl.value = ''
    checksumsUrl.value = ''
    expectedSha256.value = ''
  }
)

const handleTriggerUpgrade = () => {
  emit('trigger', {
    downloadUrl: downloadUrl.value.trim() || undefined,
    checksumsUrl: checksumsUrl.value.trim() || undefined,
    expectedSha256: expectedSha256.value.trim() || undefined,
  })
}
</script>
