<template>
  <div class="space-y-4">
    <!-- Header -->
    <div
      class="flex flex-col sm:flex-row items-start sm:items-center justify-between gap-3 pb-2 border-b border-border/60"
    >
      <div>
        <div class="flex items-center gap-2 flex-wrap">
          <h1 v-if="!props.embedded" class="text-lg font-semibold text-foreground tracking-tight">
            Xray 原始配置管理
          </h1>
          <span
            class="px-2 py-0.5 rounded text-[10px] font-mono bg-neutral-900 border border-border text-cyan-400"
          >
            config.json
          </span>
          <span
            v-if="isReadOnly"
            class="px-2 py-0.5 rounded text-[10px] font-mono bg-sky-500/10 border border-sky-500/30 text-sky-300"
          >
            {{
              props.embedded
                ? '只读编译预览'
                : `只读编译预览 · ${effectiveNode?.name || `#${effectiveNodeId}`}`
            }}
          </span>
        </div>
        <p v-if="!props.embedded" class="text-xs text-muted-foreground mt-0.5">
          {{
            isReadOnly
              ? '展示远端节点动态编译生成的 config.json 预览；如需调整配置，请前往入站网关、出站出口、路由分流或 DNS 设置'
              : '完整的 config.json 在线编辑器，支持 JSON 格式化、官方 xray -test 严格校验与快照一键回滚'
          }}
        </p>
      </div>

      <div class="flex flex-wrap items-center gap-2">
        <Button v-if="!isReadOnly" variant="secondary" size="sm" @click="openSnapshotsModal">
          <History class="w-3.5 h-3.5 mr-1" />
          <span>版本历史</span>
        </Button>
        <Button v-if="isReadOnly" variant="secondary" size="sm" @click="fetchRawConfig">
          <RefreshCw class="w-3.5 h-3.5 mr-1" />
          <span>刷新预览</span>
        </Button>
        <Button v-if="isReadOnly" variant="secondary" size="sm" @click="copyRawConfig">
          <Copy class="w-3.5 h-3.5 mr-1" />
          <span>复制配置</span>
        </Button>
        <Button v-if="!isReadOnly" variant="secondary" size="sm" @click="formatJSON">
          美化 JSON
        </Button>
        <Button
          v-if="!isReadOnly"
          variant="secondary"
          size="sm"
          :loading="validating"
          @click="validateConfig"
        >
          <CheckCircle2 class="w-3.5 h-3.5 mr-1 text-cyan-400" />
          <span>{{ validating ? '校验中...' : '测试有效性' }}</span>
        </Button>
        <Button
          v-if="!isReadOnly"
          variant="default"
          size="sm"
          :loading="saving"
          @click="saveConfig"
        >
          <Save class="w-3.5 h-3.5 mr-1" />
          <span>{{ saving ? '保存并重载中...' : '保存并重载 Xray' }}</span>
        </Button>
      </div>
    </div>

    <!-- Remote Read-Only Compiled Preview Banner -->
    <div
      v-if="isReadOnly"
      class="p-3 rounded-lg border bg-sky-500/10 border-sky-500/30 text-sky-200 text-xs flex items-start gap-2.5"
    >
      <Lock class="w-4 h-4 text-sky-400 mt-0.5 shrink-0" />
      <div class="space-y-0.5">
        <p class="font-semibold">
          远端节点只读编译预览（{{ effectiveNode?.name || `节点 #${effectiveNodeId}` }}）
        </p>
        <p class="text-[11px] text-sky-200/80">
          该配置由 Master 根据该节点的入站、出站、路由、DNS 与自动中转凭据实时编译生成，并通过 Agent
          心跳自动下发；为防止配置漂移，远端节点不支持直接手改覆写或快照回滚。
        </p>
      </div>
    </div>

    <!-- Alert / Validation Output Banner -->
    <div
      v-if="testResult && !isReadOnly"
      class="p-3 rounded-lg border text-xs flex items-start gap-2.5 font-mono"
      :class="
        testResult.valid
          ? 'bg-emerald-950/20 border-emerald-800/40 text-emerald-300'
          : 'bg-rose-950/20 border-rose-800/40 text-rose-300'
      "
    >
      <component
        :is="testResult.valid ? CheckCircle2 : AlertCircle"
        class="w-4 h-4 mt-0.5 shrink-0"
      />
      <div class="space-y-0.5">
        <p class="font-bold font-sans">
          {{ testResult.valid ? '✅ 配置校验通过' : '❌ 配置存在错误' }}
        </p>
        <p class="text-[11px] opacity-90">{{ testResult.message }}</p>
      </div>
    </div>

    <!-- Code Editor Area -->
    <div class="rounded-lg border border-border bg-neutral-950 overflow-hidden relative">
      <div
        class="flex items-center justify-between px-3.5 py-2 bg-neutral-900 border-b border-border text-xs text-muted-foreground font-mono"
      >
        <span>config.json{{ isReadOnly ? ' (Read-Only Preview)' : '' }}</span>
        <span class="text-[11px]">UTF-8 / JSON</span>
      </div>
      <textarea
        v-model="rawContent"
        :readonly="isReadOnly"
        spellcheck="false"
        class="w-full h-[600px] bg-neutral-950 text-foreground font-mono text-xs p-4 focus:outline-none leading-relaxed resize-none selection:bg-neutral-700 selection:text-foreground"
        :class="isReadOnly ? 'text-neutral-300 cursor-default' : ''"
        placeholder="正在加载配置文件..."
      ></textarea>
    </div>

    <!-- History Snapshots Modal -->
    <div
      v-if="showSnapshots"
      class="fixed inset-0 z-50 flex items-center justify-center p-4 bg-black/75"
    >
      <div class="w-full max-w-lg p-5 rounded-lg border border-border bg-card shadow-2xl space-y-4">
        <div class="flex items-center justify-between pb-2 border-b border-border">
          <div>
            <h2 class="text-sm font-bold text-foreground flex items-center gap-1.5">
              <History class="w-4 h-4 text-cyan-400" />
              <span>配置文件历史快照</span>
            </h2>
            <p class="text-xs text-muted-foreground mt-0.5">
              保存前自动备份的快照版本，支持一键安全回滚
            </p>
          </div>
          <button
            type="button"
            aria-label="关闭"
            @click="showSnapshots = false"
            class="text-muted-foreground hover:text-foreground text-base"
          >
            ✕
          </button>
        </div>

        <div class="space-y-2 max-h-80 overflow-y-auto">
          <div
            v-for="snap in snapshots"
            :key="snap.id"
            class="p-2.5 bg-neutral-950 rounded-md border border-border flex items-center justify-between gap-3 hover:border-neutral-700 transition-colors"
          >
            <div class="space-y-0.5 text-xs font-mono">
              <span class="font-bold text-foreground text-[11px]">{{
                snap.remark || '系统自动快照'
              }}</span>
              <p class="text-[10px] text-muted-foreground">{{ formatDate(snap.createdAt) }}</p>
            </div>

            <Button
              variant="secondary"
              size="sm"
              class="h-7 text-xs text-brand-400 hover:text-brand-300"
              :disabled="rollingBack"
              @click="rollbackToSnapshot(snap.id)"
            >
              回滚至此版本
            </Button>
          </div>

          <div v-if="!snapshots.length" class="text-center py-8 text-xs text-muted-foreground">
            暂无历史快照记录，在修改保存配置后将自动生成
          </div>
        </div>

        <div class="flex justify-end pt-2 border-t border-border">
          <Button variant="secondary" size="sm" @click="showSnapshots = false"> 关闭 </Button>
        </div>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { ref, computed, watch, onMounted, onActivated, onDeactivated } from 'vue'

defineOptions({ name: 'ConfigView' })
import { CheckCircle2, AlertCircle, Save, History, Lock, RefreshCw, Copy } from 'lucide-vue-next'
import Button from '../components/ui/Button.vue'
import { toast } from '../utils/toast'
import { confirmDialog } from '../utils/confirm'
import { copyText } from '../utils/clipboard'
import { formatDateTime as formatDate } from '../utils/format'
import api from '../api'
import { useActiveNode } from '../composables/useActiveNode'

const props = defineProps<{
  nodeId?: number
  embedded?: boolean
}>()

const { nodesList } = useActiveNode()
const effectiveNodeId = computed(() => (props.nodeId !== undefined ? props.nodeId : 0))
const effectiveNode = computed(() =>
  effectiveNodeId.value > 0
    ? (nodesList.value.find((n) => n.id === effectiveNodeId.value) ?? null)
    : null
)
const isEffectiveRemoteNode = computed(() => effectiveNodeId.value > 0)

const rawContent = ref('')
const validating = ref(false)
const saving = ref(false)
const rollingBack = ref(false)
const testResult = ref<any>(null)
const remoteReadOnlyFlag = ref(false)
let fetchConfigSeq = 0

const isReadOnly = computed(() => isEffectiveRemoteNode.value || remoteReadOnlyFlag.value)

const showSnapshots = ref(false)
const snapshots = ref<any[]>([])

const fetchRawConfig = async () => {
  const seq = ++fetchConfigSeq
  const nodeId = effectiveNodeId.value
  try {
    const res: any = await api.get(`/config/raw?nodeId=${nodeId}`)
    if (seq !== fetchConfigSeq) return
    if (res && typeof res === 'object' && typeof res.raw === 'string' && 'readOnly' in res) {
      remoteReadOnlyFlag.value = Boolean(res.readOnly)
      try {
        const parsed = JSON.parse(res.raw)
        rawContent.value = JSON.stringify(parsed, null, 4)
      } catch {
        rawContent.value = res.raw
      }
    } else {
      remoteReadOnlyFlag.value = false
      rawContent.value = typeof res === 'string' ? res : JSON.stringify(res, null, 4)
    }
  } catch (err: any) {
    if (seq !== fetchConfigSeq) return
    toast.error('加载配置失败：' + err)
  }
}

const copyRawConfig = () => {
  if (!rawContent.value) return
  copyText(rawContent.value, '配置 JSON 已复制')
}

const openSnapshotsModal = async () => {
  try {
    const res: any = await api.get('/config/snapshots')
    snapshots.value = res || []
    showSnapshots.value = true
  } catch (err: any) {
    toast.error('获取快照列表失败：' + err)
  }
}

const rollbackToSnapshot = async (id: number) => {
  const confirmed = await confirmDialog({
    title: '回滚历史快照',
    message: '确定回滚至该历史快照版本吗？当前配置将被替换并自动重载。',
    confirmText: '确认回滚',
    variant: 'warning',
  })
  if (!confirmed) return
  rollingBack.value = true
  try {
    await api.post(`/config/snapshots/${id}/rollback`)
    toast.success('已回滚至历史版本并重载 Xray 核心')
    showSnapshots.value = false
    await fetchRawConfig()
  } catch (err: any) {
    toast.error('回滚失败：' + err)
  } finally {
    rollingBack.value = false
  }
}

const formatJSON = () => {
  try {
    const obj = JSON.parse(rawContent.value)
    rawContent.value = JSON.stringify(obj, null, 4)
    toast.info('JSON 配置已格式化排版')
  } catch (err: any) {
    toast.error('无法美化，JSON 语法存在错误：' + err.message)
  }
}

const validateConfig = async () => {
  validating.value = true
  testResult.value = null
  try {
    const res: any = await api.post('/config/validate', rawContent.value, {
      headers: { 'Content-Type': 'application/json' },
    })
    testResult.value = {
      valid: true,
      message: res.message || 'Xray 核心已解析并确认此配置有效',
    }
  } catch (err: any) {
    testResult.value = { valid: false, message: typeof err === 'string' ? err : '校验未通过' }
  } finally {
    validating.value = false
  }
}

const saveConfig = async () => {
  const confirmed = await confirmDialog({
    title: '覆盖核心配置',
    message: '确定保存并覆盖当前的 Xray 核心配置吗？',
    confirmText: '保存并覆盖',
    variant: 'warning',
  })
  if (!confirmed) return
  saving.value = true
  testResult.value = null
  try {
    await api.post('/config/save', rawContent.value, {
      headers: { 'Content-Type': 'application/json' },
    })
    testResult.value = { valid: true, message: '配置已保存落盘并完成重载' }
    await fetchRawConfig()
  } catch (err: any) {
    testResult.value = { valid: false, message: '保存失败：' + err }
  } finally {
    saving.value = false
  }
}

watch(effectiveNodeId, () => {
  testResult.value = null
  showSnapshots.value = false
  remoteReadOnlyFlag.value = false
  fetchRawConfig()
})

let isDeactivated = false

onMounted(() => {
  fetchRawConfig()
})

onActivated(() => {
  if (!isDeactivated) return
  isDeactivated = false
  fetchRawConfig()
})

onDeactivated(() => {
  isDeactivated = true
})
</script>
