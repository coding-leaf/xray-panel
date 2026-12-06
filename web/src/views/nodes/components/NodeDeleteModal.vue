<template>
  <Modal
    :model-value="modelValue"
    @update:model-value="handleModelUpdate"
    :title="node ? `删除节点：${node.name}` : '删除节点'"
    :description="
      node ? `${node.host}${node.region ? ` · ${node.region}` : ''} · ID #${node.id}` : ''
    "
    size="lg"
  >
    <template #icon>
      <Trash2 class="w-4 h-4 text-rose-400 shrink-0" />
    </template>

    <div v-if="node" class="space-y-4">
      <!-- Loading State -->
      <div
        v-if="loading"
        class="py-10 flex flex-col items-center justify-center gap-2.5 text-muted-foreground"
      >
        <Loader2 class="w-5 h-5 animate-spin text-foreground" />
        <p class="text-xs font-mono">正在检测节点关联入站、中转出站与独立配置...</p>
      </div>

      <!-- Error State -->
      <div
        v-else-if="loadError"
        class="rounded-lg border border-rose-500/30 bg-rose-500/10 p-4 space-y-3"
      >
        <div class="flex items-start gap-2.5 text-rose-300">
          <AlertTriangle class="w-4 h-4 text-rose-400 shrink-0 mt-0.5" />
          <div class="space-y-1 min-w-0">
            <div class="font-semibold text-xs text-rose-200">依赖预检失败</div>
            <p class="text-[11px] font-mono break-all text-rose-300/90">{{ loadError }}</p>
          </div>
        </div>
        <div class="flex justify-end">
          <Button type="button" variant="secondary" size="sm" @click="loadDependencies">
            <RefreshCw class="w-3.5 h-3.5 mr-1.5" />
            <span>重试预检</span>
          </Button>
        </div>
      </div>

      <!-- Loaded Dependencies Content -->
      <template v-else-if="deps">
        <!-- 1A. Clean Deletion Confirmation (No Bound Inbounds) -->
        <div
          v-if="!hasBoundInbounds"
          class="rounded-lg border border-border bg-card p-4 space-y-1.5"
        >
          <div class="font-semibold text-foreground flex items-center gap-1.5">
            <ShieldAlert class="w-4 h-4 text-rose-400 shrink-0" />
            <span>确认永久删除节点「{{ node.name }}」？</span>
          </div>
          <p class="text-[11px] text-muted-foreground leading-relaxed">
            该节点当前未绑定任何入站规则。删除后，对应 Agent 的认证 Token
            将立即失效，节点历史流量批次与日统计记录也会被一并清理，操作不可撤销。
          </p>
        </div>

        <!-- 1B. Bound Inbounds Section -->
        <div v-else class="rounded-lg border border-rose-500/30 bg-rose-500/5 p-3.5 space-y-3">
          <div class="flex flex-wrap items-start justify-between gap-2">
            <div class="space-y-0.5 min-w-0">
              <div class="font-semibold text-rose-200 flex items-center gap-1.5">
                <Layers class="w-4 h-4 text-rose-400 shrink-0" />
                <span>检测到 {{ boundInbounds.length }} 条关联入站</span>
              </div>
              <p class="text-[11px] text-rose-200/80">
                普通删除将被拒绝。您可以前往该节点工作台入站页手动处理，或在下方二次确认后执行一键级联删除。
              </p>
            </div>
            <Button
              type="button"
              variant="secondary"
              size="sm"
              class="shrink-0"
              @click="goToNodeInbounds"
            >
              <ExternalLink class="w-3.5 h-3.5 mr-1.5" />
              <span>前往处理入站</span>
            </Button>
          </div>

          <div
            class="max-h-52 overflow-y-auto divide-y divide-border/50 rounded-md border border-border bg-neutral-950"
          >
            <div
              v-for="item in boundInbounds"
              :key="item.id"
              class="px-3 py-2 flex items-center justify-between gap-3"
            >
              <div class="min-w-0 flex-1 space-y-0.5">
                <div class="flex items-center gap-1.5 flex-wrap">
                  <span class="font-medium text-foreground truncate">
                    {{ item.remark || item.tag }}
                  </span>
                  <span
                    v-if="item.remark && item.remark !== item.tag"
                    class="text-[11px] font-mono text-muted-foreground truncate"
                  >
                    ({{ item.tag }})
                  </span>
                </div>
                <div class="flex items-center gap-1.5 flex-wrap font-mono text-[10px]">
                  <Badge variant="outline" class="text-[10px] px-1.5 py-0 uppercase">
                    {{ item.protocol }}
                  </Badge>
                  <span class="text-muted-foreground">端口 :{{ item.port }}</span>
                  <Badge
                    :variant="item.subExposed ? 'success' : 'warning'"
                    class="text-[10px] px-1.5 py-0"
                  >
                    {{ item.subExposed ? '公开订阅' : '仅内部中转' }}
                  </Badge>
                  <Badge v-if="!item.enabled" variant="secondary" class="text-[10px] px-1.5 py-0">
                    已停用
                  </Badge>
                </div>
              </div>
            </div>
          </div>
        </div>

        <!-- 2. Referencing Master Outbounds Warning -->
        <div
          v-if="referencingOutbounds.length > 0"
          class="rounded-lg border border-amber-500/35 bg-amber-500/10 p-3.5 space-y-2.5"
        >
          <div class="flex items-start gap-2 text-amber-200">
            <AlertTriangle class="w-4 h-4 text-amber-400 shrink-0 mt-0.5" />
            <div class="space-y-0.5 min-w-0">
              <div class="font-semibold text-amber-200">
                中转断流预警：{{ referencingOutbounds.length }} 条中转出站指向此节点
              </div>
              <p class="text-[11px] text-amber-200/85 leading-relaxed">
                以下节点出站的目标地址匹配该节点 Host（{{
                  node.host
                }}）或入站外部域名。删除节点后相关转发链路可能中断，请及时调整或清理对应出站规则。
              </p>
            </div>
          </div>

          <div class="space-y-1.5 max-h-36 overflow-y-auto">
            <div
              v-for="ob in referencingOutbounds"
              :key="`${ob.sourceNodeId ?? 0}-${ob.tag}-${ob.targetAddress}-${ob.targetPort}`"
              class="px-2.5 py-1.5 rounded-md bg-neutral-950/90 border border-amber-500/20 flex items-center justify-between gap-2 font-mono text-[11px]"
            >
              <div class="flex items-center gap-1.5 min-w-0 flex-wrap">
                <Badge
                  v-if="formatSourceNodeLabel(ob)"
                  variant="outline"
                  class="text-[10px] px-1.5 py-0 shrink-0 text-sky-300 border-sky-500/30 bg-sky-500/10"
                >
                  {{ formatSourceNodeLabel(ob) }}
                </Badge>
                <span class="font-semibold text-amber-200 truncate">{{ ob.tag }}</span>
                <Badge variant="warning" class="text-[10px] px-1.5 py-0 uppercase shrink-0">
                  {{ ob.protocol }}
                </Badge>
              </div>
              <span class="text-muted-foreground truncate shrink-0">
                {{ formatOutboundTarget(ob) }}
              </span>
            </div>
          </div>
        </div>

        <!-- 3. Custom Independent Node Config Notice -->
        <div
          v-if="customConfigLabels.length > 0"
          class="rounded-lg border border-border bg-card p-3.5 space-y-2"
        >
          <div class="flex items-center gap-1.5 flex-wrap">
            <SlidersHorizontal class="w-3.5 h-3.5 text-amber-400 shrink-0" />
            <span class="font-semibold text-foreground">节点独立配置将随节点一并清空</span>
            <Badge
              v-for="label in customConfigLabels"
              :key="label"
              variant="warning"
              class="text-[10px] px-1.5 py-0"
            >
              {{ label }}
            </Badge>
          </div>
          <p class="text-[11px] text-muted-foreground leading-relaxed">
            该节点维护了独立的自定义配置，删除节点后这些配置将被永久清除且不会自动迁移回主控
            Master。
          </p>
        </div>

        <!-- 4. High-Risk Cascade Secondary Confirmation Checkbox -->
        <div
          v-if="hasBoundInbounds"
          class="rounded-lg border border-rose-500/35 bg-rose-500/10 p-3.5"
        >
          <label
            :for="confirmCheckboxId"
            class="flex items-start gap-2.5 cursor-pointer select-none"
          >
            <input
              :id="confirmCheckboxId"
              v-model="confirmCascade"
              type="checkbox"
              :disabled="deleting"
              class="mt-0.5 h-4 w-4 rounded border-rose-500/50 bg-neutral-950 text-rose-600 focus:ring-rose-500 focus:ring-offset-0 shrink-0"
            />
            <span class="text-[11px] text-rose-100 leading-relaxed">
              我已知晓此操作不可撤销，将同时永久删除以上
              <strong class="font-mono text-rose-300">{{ boundInbounds.length }}</strong>
              条关联入站，并自动清理用户表中指向这些入站的授权标签。
            </span>
          </label>
        </div>
      </template>
    </div>

    <template #footer>
      <Button
        type="button"
        variant="outline"
        size="sm"
        :disabled="deleting"
        @click="handleModelUpdate(false)"
      >
        取消
      </Button>

      <Button
        v-if="hasBoundInbounds"
        type="button"
        variant="destructive"
        size="sm"
        :loading="deleting"
        :disabled="loading || Boolean(loadError) || !deps || !confirmCascade || deleting"
        @click="handleConfirmDelete"
      >
        <Trash2 v-if="!deleting" class="w-3.5 h-3.5 mr-1.5" />
        <span>一键级联删除节点与 {{ boundInbounds.length }} 条入站</span>
      </Button>

      <Button
        v-else
        type="button"
        variant="destructive"
        size="sm"
        :loading="deleting"
        :disabled="loading || Boolean(loadError) || !deps || deleting"
        @click="handleConfirmDelete"
      >
        <Trash2 v-if="!deleting" class="w-3.5 h-3.5 mr-1.5" />
        <span>确认删除节点</span>
      </Button>
    </template>
  </Modal>
</template>

<script setup lang="ts">
import { ref, computed, watch } from 'vue'
import { useRouter } from 'vue-router'
import {
  AlertTriangle,
  ExternalLink,
  Layers,
  Loader2,
  RefreshCw,
  ShieldAlert,
  SlidersHorizontal,
  Trash2,
} from 'lucide-vue-next'
import Modal from '../../../components/ui/Modal.vue'
import Badge from '../../../components/ui/Badge.vue'
import Button from '../../../components/ui/Button.vue'
import {
  deleteNode,
  getNodeDependencies,
  type NodeDependencies,
  type NodeItem,
  type NodeReferencingOutboundSummary,
} from '../../../api/nodes'
import { getErrorMessage } from '../../../utils/error'
import { toast } from '../../../utils/toast'
import { nextUid } from '../../../utils/uid'
import { isBoundInboundsError } from '../composables/useNodes'

const props = defineProps<{
  modelValue: boolean
  node: NodeItem | null
}>()

const emit = defineEmits<{
  (e: 'update:modelValue', val: boolean): void
  (e: 'deleted', payload: { node: NodeItem; cascade: boolean; deletedInboundTags: string[] }): void
}>()

const router = useRouter()
const confirmCheckboxId = nextUid('node-delete-cascade')

const loading = ref(false)
const loadError = ref('')
const deps = ref<NodeDependencies | null>(null)
const confirmCascade = ref(false)
const deleting = ref(false)

let reqSeq = 0

const boundInbounds = computed(() =>
  Array.isArray(deps.value?.boundInbounds) ? deps.value.boundInbounds : []
)

const referencingOutbounds = computed(() =>
  Array.isArray(deps.value?.referencingOutbounds) ? deps.value.referencingOutbounds : []
)

const hasBoundInbounds = computed(() => boundInbounds.value.length > 0)

const customConfigLabels = computed<string[]>(() => {
  if (!deps.value) return []
  const labels: string[] = []
  if (deps.value.hasCustomOutbounds) labels.push('独立出站')
  if (deps.value.hasCustomRouting) labels.push('独立路由')
  if (deps.value.hasCustomDNS) labels.push('独立DNS')
  return labels
})

const formatOutboundTarget = (ob: NodeReferencingOutboundSummary): string => {
  const addr = (ob.targetAddress || '').trim()
  if (!addr) return '-'
  return ob.targetPort > 0 ? `${addr}:${ob.targetPort}` : addr
}

const formatSourceNodeLabel = (ob: NodeReferencingOutboundSummary): string => {
  if (ob.sourceNodeName && ob.sourceNodeName.trim()) {
    return ob.sourceNodeName.trim()
  }
  if (ob.sourceNodeId === 0) return '本机 Master'
  if (typeof ob.sourceNodeId === 'number' && ob.sourceNodeId > 0) {
    return `节点 #${ob.sourceNodeId}`
  }
  return ''
}

const handleModelUpdate = (val: boolean) => {
  if (!val && deleting.value) return
  emit('update:modelValue', val)
}

const loadDependencies = async () => {
  const target = props.node
  if (!target) return
  const seq = ++reqSeq
  loading.value = true
  loadError.value = ''
  deps.value = null
  confirmCascade.value = false

  try {
    const res = await getNodeDependencies(target.id)
    if (seq !== reqSeq || !props.modelValue || props.node?.id !== target.id) return
    deps.value = {
      ...res,
      boundInbounds: Array.isArray(res?.boundInbounds) ? res.boundInbounds : [],
      referencingOutbounds: Array.isArray(res?.referencingOutbounds)
        ? res.referencingOutbounds
        : [],
    }
  } catch (err) {
    if (seq !== reqSeq || !props.modelValue || props.node?.id !== target.id) return
    loadError.value = getErrorMessage(err, '无法获取节点依赖信息')
  } finally {
    if (seq === reqSeq) {
      loading.value = false
    }
  }
}

const goToNodeInbounds = () => {
  if (!props.node || deleting.value) return
  const targetId = props.node.id
  emit('update:modelValue', false)
  router.push({ path: `/nodes/${targetId}`, query: { tab: 'inbounds' } })
}

const handleConfirmDelete = async () => {
  const target = props.node
  if (!target || !deps.value || loading.value || loadError.value || deleting.value) return
  const cascade = hasBoundInbounds.value
  if (cascade && !confirmCascade.value) return

  deleting.value = true
  try {
    const res = await deleteNode(target.id, cascade ? 'cascade' : undefined)
    const deletedInboundTags = Array.isArray(res?.deletedInboundTags) ? res.deletedInboundTags : []
    if (cascade) {
      const count = deletedInboundTags.length || boundInbounds.value.length
      toast.success(`节点「${target.name}」及 ${count} 条关联入站已级联删除`)
    } else {
      toast.success(`节点「${target.name}」已删除`)
    }
    emit('deleted', { node: target, cascade, deletedInboundTags })
    emit('update:modelValue', false)
  } catch (err) {
    if (!cascade && isBoundInboundsError(err)) {
      toast.error(`节点「${target.name}」检测到新增关联入站，已刷新依赖清单`)
      deleting.value = false
      void loadDependencies()
      return
    }
    toast.error('删除失败：' + getErrorMessage(err))
  } finally {
    deleting.value = false
  }
}

watch(
  [() => props.modelValue, () => props.node?.id],
  ([open, nodeId]) => {
    if (open && nodeId) {
      void loadDependencies()
    } else {
      reqSeq++
      loading.value = false
      loadError.value = ''
      deps.value = null
      confirmCascade.value = false
    }
  },
  { immediate: true }
)
</script>
