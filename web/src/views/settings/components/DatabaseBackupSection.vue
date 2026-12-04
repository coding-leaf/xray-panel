<template>
  <div class="p-4 rounded-lg bg-card border border-border space-y-4">
    <!-- 标题与状态刷新 -->
    <div class="flex flex-col sm:flex-row sm:items-center justify-between gap-2">
      <h2
        class="text-xs font-semibold text-foreground uppercase tracking-wider font-mono flex items-center gap-1.5"
      >
        <Database class="w-3.5 h-3.5 text-emerald-400" aria-hidden="true" />
        <span>SQLite 数据库热备与恢复校验</span>
      </h2>
      <div class="flex items-center gap-2">
        <Badge variant="outline" class="text-[10px] font-mono">VACUUM INTO 一致快照</Badge>
        <button
          type="button"
          :disabled="loadingStatus"
          aria-label="刷新数据库备份状态"
          class="inline-flex items-center gap-1 px-2 py-1 rounded-md text-[11px] text-muted-foreground hover:text-foreground hover:bg-muted/50 border border-border/70 transition-colors disabled:opacity-50"
          @click="$emit('refresh')"
        >
          <RefreshCw
            class="w-3 h-3"
            :class="{ 'animate-spin': loadingStatus }"
            aria-hidden="true"
          />
          <span>刷新</span>
        </button>
      </div>
    </div>

    <p class="text-xs text-muted-foreground">
      通过 SQLite 原生 <code>VACUUM INTO</code> 生成事务一致的完整热备快照，避免直接拷贝运行中 WAL
      数据库导致的损坏；支持一键下载、定时推送至 Telegram 以及上传只读完整性校验。
    </p>

    <!-- 1. 当前数据库状态栏 -->
    <div class="p-3 rounded-md bg-neutral-950 border border-border space-y-2.5">
      <div class="grid grid-cols-1 sm:grid-cols-3 gap-3 text-xs">
        <div class="space-y-1 min-w-0">
          <div class="flex items-center gap-1.5 text-[11px] text-muted-foreground">
            <HardDrive class="w-3 h-3 text-neutral-400 shrink-0" aria-hidden="true" />
            <span>现役数据库路径</span>
            <Badge v-if="status?.isMemory" variant="warning" class="text-[10px]">
              内存库 :memory:
            </Badge>
          </div>
          <p class="font-mono text-[11px] text-foreground break-all">
            {{ status?.dbPath || (loadingStatus ? '加载中...' : '-') }}
          </p>
        </div>

        <div class="space-y-1">
          <div class="text-[11px] text-muted-foreground">当前库体积</div>
          <p class="font-mono text-xs text-foreground font-medium">
            {{ status ? formatBytes(status.dbSizeBytes) : '-' }}
          </p>
        </div>

        <div class="space-y-1">
          <div class="flex items-center justify-between gap-2 text-[11px] text-muted-foreground">
            <span>最近一次 TG 备份</span>
            <Badge
              :variant="status?.telegramConfigured ? 'success' : 'secondary'"
              dot
              class="text-[10px]"
            >
              {{ status?.telegramConfigured ? 'TG 已就绪' : 'TG 未配置' }}
            </Badge>
          </div>
          <p class="font-mono text-[11px] text-foreground">
            <template v-if="status?.lastSentAt">
              {{ formatDateTime(status.lastSentAt) }}
              <span v-if="status.lastSizeBytes > 0" class="text-muted-foreground">
                ({{ formatBytes(status.lastSizeBytes) }})
              </span>
            </template>
            <span v-else class="text-muted-foreground">尚未推送</span>
          </p>
        </div>
      </div>

      <!-- 最近一次推送错误提示 -->
      <div
        v-if="status?.lastError"
        role="alert"
        class="p-2.5 rounded-md bg-rose-500/10 border border-rose-500/25 text-rose-200/90 text-[11px] flex items-start gap-2"
      >
        <AlertTriangle class="w-3.5 h-3.5 text-rose-400 shrink-0 mt-0.5" aria-hidden="true" />
        <div class="space-y-0.5 min-w-0">
          <p class="font-medium text-rose-200">最近一次 Telegram 备份推送失败</p>
          <p class="font-mono break-all text-rose-200/80">{{ status.lastError }}</p>
        </div>
      </div>

      <!-- 2. 快捷热备操作按钮 -->
      <div class="pt-2.5 border-t border-border/60 space-y-2">
        <div class="flex flex-wrap items-center gap-2">
          <Button
            type="button"
            variant="default"
            size="sm"
            :loading="downloadingFormat === 'gz'"
            :disabled="Boolean(downloadingFormat)"
            @click="$emit('download', 'gz')"
          >
            <Download class="w-3.5 h-3.5 mr-1.5" aria-hidden="true" />
            <span>{{ downloadingFormat === 'gz' ? '导出中...' : '下载热备 (.db.gz)' }}</span>
          </Button>

          <Button
            type="button"
            variant="secondary"
            size="sm"
            :loading="downloadingFormat === 'db'"
            :disabled="Boolean(downloadingFormat)"
            @click="$emit('download', 'db')"
          >
            <Download class="w-3.5 h-3.5 mr-1.5" aria-hidden="true" />
            <span>{{ downloadingFormat === 'db' ? '导出中...' : '下载原库 (.db)' }}</span>
          </Button>

          <Button
            type="button"
            variant="secondary"
            size="sm"
            :loading="sendingTelegram"
            :disabled="!status?.telegramConfigured || sendingTelegram"
            @click="$emit('sendTelegram')"
          >
            <Send class="w-3.5 h-3.5 mr-1.5" aria-hidden="true" />
            <span>{{ sendingTelegram ? '推送中...' : '立即推送到 Telegram' }}</span>
          </Button>
        </div>

        <p v-if="status && !status.telegramConfigured" class="text-[11px] text-amber-300/90">
          未检测到已保存的 Telegram Bot 配置，请先在上方填写 Bot Token 与管理员 Chat
          ID，并点击“保存全部设置”后再推送。
        </p>
      </div>
    </div>

    <!-- 3. 定时 Telegram 备份配置（随顶部“保存全部设置”统一提交） -->
    <div class="p-3 rounded-md bg-neutral-950 border border-border/80 space-y-3">
      <div class="flex items-start justify-between gap-3">
        <div class="space-y-0.5">
          <div class="flex items-center gap-2">
            <input
              :id="enabledInputId"
              type="checkbox"
              name="backup_tg_enabled"
              :checked="Boolean(settings.backup_tg_enabled)"
              class="rounded bg-neutral-900 border-border text-foreground focus:ring-1 focus:ring-ring cursor-pointer h-4 w-4 accent-emerald-500"
              @change="
                $emit('patch', 'backup_tg_enabled', ($event.target as HTMLInputElement).checked)
              "
            />
            <label :for="enabledInputId" class="text-xs font-medium text-foreground cursor-pointer">
              启用定时 Telegram 异地热备
            </label>
          </div>
          <p class="text-[10px] text-muted-foreground pl-6">
            后台每 10 分钟轻量巡检一次，距离上次成功推送超过设定间隔后自动发送
            <code>.db.gz</code> 快照至管理员 Telegram 会话。
          </p>
        </div>
        <Badge
          :variant="status?.scheduleEnabled ? 'success' : 'secondary'"
          class="text-[10px] shrink-0"
        >
          {{ status?.scheduleEnabled ? `已生效 · 每 ${status.intervalHours}h` : '当前未启用' }}
        </Badge>
      </div>

      <div class="grid grid-cols-1 sm:grid-cols-2 gap-3 text-xs pt-2 border-t border-border/40">
        <div>
          <label :for="intervalInputId" class="block text-muted-foreground font-medium mb-1">
            定时备份周期（小时）
          </label>
          <input
            :id="intervalInputId"
            name="backup_tg_interval_hours"
            type="number"
            inputmode="numeric"
            min="1"
            max="720"
            step="1"
            :value="settings.backup_tg_interval_hours"
            :aria-describedby="intervalInvalid ? intervalErrorId : intervalHelpId"
            :aria-invalid="intervalInvalid ? 'true' : undefined"
            placeholder="24"
            class="w-full bg-neutral-900 border rounded-md px-2.5 py-1.5 text-foreground font-mono focus:outline-none focus:ring-1 focus:ring-ring"
            :class="intervalInvalid ? 'border-rose-500/70' : 'border-border'"
            @input="handleIntervalInput"
            @blur="handleIntervalBlur"
          />
          <p
            v-if="intervalInvalid"
            :id="intervalErrorId"
            role="alert"
            class="text-[10px] text-rose-400 mt-1"
          >
            请输入 1~720 之间的整数小时。
          </p>
          <p v-else :id="intervalHelpId" class="text-[10px] text-muted-foreground mt-1">
            合法范围 1~720 小时（默认 24 小时），修改后点击页面顶部“保存全部设置”生效。
          </p>
        </div>
      </div>
    </div>

    <!-- 4. 备份完整性校验与安全停服恢复指引 -->
    <div class="p-3 rounded-md bg-neutral-950 border border-border/80 space-y-3">
      <div class="flex flex-col sm:flex-row sm:items-center justify-between gap-2">
        <div class="space-y-0.5">
          <h3 class="text-xs font-semibold text-foreground flex items-center gap-1.5">
            <FileCheck2 class="w-3.5 h-3.5 text-cyan-400" aria-hidden="true" />
            <span>备份文件完整性只读校验</span>
          </h3>
          <p class="text-[10px] text-muted-foreground">
            支持 <code>.db</code> / <code>.db.gz</code>（最大 10 MB），服务端将在临时目录执行
            <code>PRAGMA integrity_check(1)</code> 与核心表计数，不会改动现役数据库。
          </p>
        </div>

        <div class="flex items-center gap-2 shrink-0">
          <input
            :id="verifyFileInputId"
            ref="fileInputRef"
            type="file"
            accept=".db,.gz,.db.gz,application/gzip,application/octet-stream"
            class="sr-only"
            @change="handleFileSelected"
          />
          <Button
            type="button"
            variant="secondary"
            size="sm"
            :loading="verifying"
            :disabled="verifying"
            @click="triggerFilePicker"
          >
            <Upload class="w-3.5 h-3.5 mr-1.5" aria-hidden="true" />
            <span>{{ verifying ? '校验中...' : '选择备份文件校验' }}</span>
          </Button>
        </div>
      </div>

      <!-- 校验失败错误提示 -->
      <div
        v-if="verifyError"
        role="alert"
        class="p-2.5 rounded-md bg-rose-500/10 border border-rose-500/25 text-rose-200/90 text-[11px] flex items-start justify-between gap-2"
      >
        <div class="flex items-start gap-2 min-w-0">
          <XCircle class="w-3.5 h-3.5 text-rose-400 shrink-0 mt-0.5" aria-hidden="true" />
          <div class="space-y-0.5 min-w-0">
            <p class="font-medium text-rose-200">
              校验未通过<span v-if="verifiedFileName" class="font-mono">
                （{{ verifiedFileName }}）
              </span>
            </p>
            <p class="break-all text-rose-200/80">{{ verifyError }}</p>
          </div>
        </div>
        <button
          type="button"
          aria-label="清除校验错误"
          class="text-rose-300/80 hover:text-rose-100 p-0.5 rounded"
          @click="$emit('clearVerify')"
        >
          <X class="w-3.5 h-3.5" aria-hidden="true" />
        </button>
      </div>

      <!-- 校验结果报告 -->
      <div
        v-if="verifyResult"
        role="status"
        aria-live="polite"
        class="p-3 rounded-md bg-card border space-y-3"
        :class="verifyResult.valid ? 'border-emerald-500/30' : 'border-rose-500/30'"
      >
        <div class="flex flex-wrap items-center justify-between gap-2">
          <div class="flex flex-wrap items-center gap-2 min-w-0">
            <Badge :variant="verifyResult.valid ? 'success' : 'destructive'" dot>
              {{ verifyResult.valid ? '校验通过' : '校验异常' }} · integrity_check:
              {{ verifyResult.integrityCheck }}
            </Badge>
            <span class="text-[11px] font-mono text-muted-foreground truncate">
              {{ verifiedFileName }}
            </span>
            <span class="text-[10px] font-mono text-muted-foreground">
              {{ verifyResult.compressed ? 'Gzip 压缩' : '原始 SQLite' }} · 解压体积
              {{ formatBytes(verifyResult.rawSizeBytes) }}
            </span>
          </div>

          <button
            type="button"
            aria-label="清除校验报告"
            class="text-muted-foreground hover:text-foreground p-0.5 rounded"
            @click="$emit('clearVerify')"
          >
            <X class="w-3.5 h-3.5" aria-hidden="true" />
          </button>
        </div>

        <div
          v-if="verifyResult.missingTables.length > 0"
          class="p-2 rounded bg-amber-500/10 border border-amber-500/25 text-amber-200 text-[11px]"
        >
          缺少核心数据表：
          <code class="font-mono text-amber-100">{{ verifyResult.missingTables.join(', ') }}</code>
        </div>

        <div class="grid grid-cols-2 sm:grid-cols-3 lg:grid-cols-6 gap-2 text-xs">
          <div
            v-for="item in tableCountItems"
            :key="item.key"
            class="p-2 rounded bg-neutral-950 border border-border/70 flex flex-col gap-0.5"
          >
            <span class="text-[10px] text-muted-foreground">{{ item.label }}</span>
            <span class="font-mono text-sm font-semibold text-foreground">{{ item.count }}</span>
          </div>
        </div>

        <div
          v-if="verifyResult.restoreSteps.length > 0"
          class="pt-2 border-t border-border/50 space-y-1"
        >
          <p class="text-[11px] font-medium text-muted-foreground">推荐离线恢复步骤</p>
          <ol class="list-decimal list-inside space-y-1 text-[11px] text-foreground/90 font-mono">
            <li v-for="(step, idx) in verifyResult.restoreSteps" :key="idx" class="break-all">
              {{ step }}
            </li>
          </ol>
        </div>
      </div>

      <!-- 安全离线恢复命令折叠块 -->
      <details class="group pt-2 border-t border-border/50">
        <summary
          class="list-none cursor-pointer select-none flex items-center gap-1.5 text-xs font-medium text-muted-foreground hover:text-foreground transition-colors"
        >
          <ChevronRight
            class="w-3.5 h-3.5 transition-transform group-open:rotate-90 shrink-0"
            aria-hidden="true"
          />
          <Terminal class="w-3.5 h-3.5 text-amber-400 shrink-0" aria-hidden="true" />
          <span>查看安全停服恢复命令指引（离线替换）</span>
        </summary>

        <div class="mt-2.5 space-y-2">
          <p class="text-[11px] text-amber-200/85">
            为避免运行期连接池竞态与 WAL
            事务撕裂，面板不支持在线覆盖现役数据库。恢复时请先停服备份原库并清理
            <code>-wal</code> / <code>-shm</code> 后再替换启动。
          </p>

          <div class="flex items-center justify-between gap-2">
            <span :id="restoreCodeTitleId" class="text-[11px] font-mono text-muted-foreground">
              安全停服恢复命令
            </span>
            <Button
              type="button"
              variant="secondary"
              size="sm"
              :disabled="!restoreCommandText"
              @click="handleCopyRestoreCommand"
            >
              <Copy class="w-3 h-3 mr-1" aria-hidden="true" />
              <span>一键复制命令</span>
            </Button>
          </div>

          <pre
            role="region"
            :aria-labelledby="restoreCodeTitleId"
            tabindex="0"
            class="p-3 rounded-md bg-neutral-900 border border-border/80 text-[11px] font-mono text-foreground overflow-x-auto leading-relaxed"
          ><code>{{ restoreCommandText || '加载恢复命令中...' }}</code></pre>
        </div>
      </details>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import {
  AlertTriangle,
  ChevronRight,
  Copy,
  Database,
  Download,
  FileCheck2,
  HardDrive,
  RefreshCw,
  Send,
  Terminal,
  Upload,
  X,
  XCircle,
} from 'lucide-vue-next'
import type { BackupDownloadFormat, BackupStatus, BackupVerifyResult } from '../../../api/backup'
import Badge from '../../../components/ui/Badge.vue'
import Button from '../../../components/ui/Button.vue'
import { copyText } from '../../../utils/clipboard'
import { formatBytes, formatDateTime } from '../../../utils/format'
import { nextUid } from '../../../utils/uid'

const props = defineProps<{
  settings: any
  status: BackupStatus | null
  loadingStatus: boolean
  downloadingFormat: BackupDownloadFormat | null
  sendingTelegram: boolean
  verifying: boolean
  verifyResult: BackupVerifyResult | null
  verifyError: string
  verifiedFileName: string
}>()

const emit = defineEmits<{
  (e: 'patch', key: string, value: unknown): void
  (e: 'refresh'): void
  (e: 'download', format: BackupDownloadFormat): void
  (e: 'sendTelegram'): void
  (e: 'verifyFile', file: File): void
  (e: 'clearVerify'): void
}>()

const enabledInputId = nextUid('backup-tg-enabled')
const intervalInputId = nextUid('backup-tg-interval')
const intervalHelpId = nextUid('backup-tg-interval-help')
const intervalErrorId = nextUid('backup-tg-interval-err')
const verifyFileInputId = nextUid('backup-verify-file')
const restoreCodeTitleId = nextUid('backup-restore-cmd')

const fileInputRef = ref<HTMLInputElement | null>(null)
const intervalTouched = ref(false)

const isIntervalValid = (raw: unknown): boolean => {
  if (raw === '' || raw === null || raw === undefined) return false
  const num = Number(raw)
  return Number.isInteger(num) && num >= 1 && num <= 720
}

const intervalInvalid = computed(
  () => intervalTouched.value && !isIntervalValid(props.settings.backup_tg_interval_hours)
)

const handleIntervalInput = (event: Event) => {
  const raw = (event.target as HTMLInputElement).value
  const parsed = raw.trim() === '' ? '' : Number(raw)
  emit('patch', 'backup_tg_interval_hours', parsed)
  if (intervalTouched.value && isIntervalValid(parsed)) {
    intervalTouched.value = false
  }
}

const handleIntervalBlur = () => {
  intervalTouched.value = !isIntervalValid(props.settings.backup_tg_interval_hours)
}

const triggerFilePicker = () => {
  fileInputRef.value?.click()
}

const handleFileSelected = (event: Event) => {
  const input = event.target as HTMLInputElement
  const file = input.files?.[0]
  if (file) {
    emit('verifyFile', file)
  }
  input.value = ''
}

const tableCountItems = computed(() => {
  const counts = props.verifyResult?.tables
  return [
    { key: 'users', label: '用户 (users)', count: counts?.users ?? 0 },
    { key: 'inbounds', label: '入站 (inbounds)', count: counts?.inbounds ?? 0 },
    { key: 'nodes', label: '节点 (nodes)', count: counts?.nodes ?? 0 },
    { key: 'settings', label: '设置 (settings)', count: counts?.settings ?? 0 },
    { key: 'adminUsers', label: '管理员 (admin)', count: counts?.adminUsers ?? 0 },
    { key: 'auditLogs', label: '审计日志 (audit)', count: counts?.auditLogs ?? 0 },
  ]
})

const restoreCommandText = computed(() => {
  if (props.status?.restoreCommand) {
    return props.status.restoreCommand
  }
  const dbPath = props.status?.dbPath || 'panel.db'
  return [
    'systemctl stop xray-panel',
    `cp ${dbPath} ${dbPath}.bak.$(date +%Y%m%d%H%M%S)`,
    `gzip -dc /path/to/xray-panel-backup.db.gz > ${dbPath}`,
    `rm -f ${dbPath}-wal ${dbPath}-shm`,
    `chmod 600 ${dbPath}`,
    'systemctl start xray-panel',
  ].join('\n')
})

const handleCopyRestoreCommand = () => {
  void copyText(restoreCommandText.value, '恢复命令已复制到剪贴板')
}
</script>
