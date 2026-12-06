<template>
  <div class="rounded-lg border border-border bg-card overflow-hidden">
    <button
      type="button"
      @click="importExpanded = !importExpanded"
      class="w-full px-3.5 py-2.5 flex items-center justify-between gap-2 text-left hover:bg-neutral-900/60 transition-colors"
    >
      <div class="flex items-center gap-2 min-w-0">
        <ArrowDownToLine class="w-3.5 h-3.5 text-sky-400 shrink-0" />
        <span class="font-medium text-foreground truncate">
          从托管节点入站快捷导入（中转互联）
        </span>
        <span
          class="px-1.5 py-0.5 rounded bg-neutral-900 border border-border text-[10px] font-mono text-muted-foreground shrink-0"
        >
          {{ importLoading ? '加载中...' : `${relayCandidateCount} 可选` }}
        </span>
      </div>
      <component
        :is="importExpanded ? ChevronUp : ChevronDown"
        class="w-3.5 h-3.5 text-muted-foreground shrink-0"
      />
    </button>

    <div v-if="importExpanded" class="px-3.5 pb-3 pt-2 border-t border-border/60 space-y-2">
      <div class="flex flex-col sm:flex-row items-stretch sm:items-center gap-2">
        <Select
          :model-value="selectedImportInboundId"
          :disabled="importLoading || relayInboundGroups.length === 0"
          aria-label="选择目标托管节点入站"
          class="flex-1 min-w-0 font-mono"
          @update:model-value="selectedImportInboundId = String($event)"
        >
          <option value="">
            {{
              importLoading
                ? '正在加载全站节点入站列表...'
                : relayInboundGroups.length === 0
                  ? '暂无可中转的其他节点入站（已排除当前节点）'
                  : '选择目标节点入站以自动填充中转参数...'
            }}
          </option>
          <optgroup v-for="group in relayInboundGroups" :key="group.nodeId" :label="group.label">
            <option v-for="inb in group.inbounds" :key="inb.id" :value="String(inb.id)">
              {{ formatInboundOptionLabel(inb) }}
            </option>
          </optgroup>
        </Select>

        <button
          type="button"
          :disabled="!selectedImportInboundId || importLoading"
          @click="applySelectedInbound"
          class="px-3 py-2 rounded-md bg-sky-600 hover:bg-sky-500 disabled:opacity-40 disabled:cursor-not-allowed text-white font-medium inline-flex items-center justify-center gap-1.5 shrink-0 transition-colors"
        >
          <ArrowDownToLine class="w-3.5 h-3.5" />
          <span>一键填充</span>
        </button>
      </div>

      <p
        v-if="lastImportedNotice"
        :class="[
          'text-[11px] leading-relaxed',
          lastImportedNotice.tone === 'warning'
            ? 'text-amber-300'
            : lastImportedNotice.tone === 'info'
              ? 'text-sky-300'
              : 'text-emerald-400',
        ]"
      >
        {{ lastImportedNotice.text }}
      </p>
      <p v-else class="text-[11px] text-muted-foreground leading-relaxed">
        仅展示其他节点的可中转代理入站（VLESS / VMess / Trojan /
        Shadowsocks），自动填充连接、传输、REALITY/TLS 与随机凭据。
      </p>
    </div>
  </div>
</template>

<script setup lang="ts">
import { ref, computed, watch } from 'vue'
import { ArrowDownToLine, ChevronDown, ChevronUp } from 'lucide-vue-next'
import Select from '../../../components/ui/Select.vue'
import { getInbounds } from '../../../api'
import { useActiveNode } from '../../../composables/useActiveNode'
import { getErrorMessage } from '../../../utils/error'
import { toast } from '../../../utils/toast'
import {
  buildOutboundFormFromInbound,
  isRelaySupportedProtocol,
  type OutboundFormState,
  type OutboundItem,
  type RelayInboundCandidate,
} from '../types'

interface RelayInboundGroup {
  nodeId: number
  label: string
  inbounds: RelayInboundCandidate[]
}

const props = defineProps<{
  open: boolean
  currentNodeId?: number
  outbounds?: OutboundItem[]
}>()

const emit = defineEmits<{
  (e: 'imported', form: OutboundFormState): void
}>()

const { nodesList, loadNodes } = useActiveNode()

const importExpanded = ref(true)
const importLoading = ref(false)
const allInbounds = ref<RelayInboundCandidate[]>([])
const selectedImportInboundId = ref('')
const lastImportedNotice = ref<{ tone: 'success' | 'warning' | 'info'; text: string } | null>(null)
let importFetchSeq = 0

const effectiveCurrentNodeId = computed(() => props.currentNodeId || 0)

const relayInboundGroups = computed<RelayInboundGroup[]>(() => {
  const currentId = effectiveCurrentNodeId.value
  const nodeMap = new Map(nodesList.value.map((n) => [n.id, n]))
  const grouped = new Map<number, RelayInboundCandidate[]>()

  for (const inb of allInbounds.value) {
    const inbNodeId = inb.nodeId || 0
    if (inbNodeId === currentId) continue
    if (!isRelaySupportedProtocol(inb.protocol)) continue
    const list = grouped.get(inbNodeId) || []
    list.push(inb)
    grouped.set(inbNodeId, list)
  }

  const result: RelayInboundGroup[] = []
  const sortedNodeIds = Array.from(grouped.keys()).sort((a, b) => a - b)
  for (const nodeId of sortedNodeIds) {
    const list = grouped.get(nodeId) || []
    let label = '本机 Master (#0)'
    if (nodeId > 0) {
      const node = nodeMap.get(nodeId)
      if (node) {
        const regionPart = node.region ? ` (${node.region})` : ''
        const hostPart = node.host ? ` · ${node.host}` : ''
        label = `${node.name}${regionPart}${hostPart}`
      } else {
        label = `托管节点 #${nodeId}`
      }
    }
    result.push({ nodeId, label, inbounds: list })
  }
  return result
})

const relayCandidateCount = computed(() =>
  relayInboundGroups.value.reduce((acc, g) => acc + g.inbounds.length, 0)
)

const formatInboundOptionLabel = (inb: RelayInboundCandidate): string => {
  const proto = (inb.protocol || '').toUpperCase()
  const port = inb.externalPort && inb.externalPort > 0 ? inb.externalPort : inb.port
  const remark = inb.remark ? ` (${inb.remark})` : ''
  const disabledSuffix = inb.enabled === false ? ' [已停用]' : ''
  return `[${proto}] ${inb.tag} · :${port}${remark}${disabledSuffix}`
}

const fetchRelayCandidates = async () => {
  const seq = ++importFetchSeq
  importLoading.value = true
  try {
    const [inboundsRes] = await Promise.all([getInbounds(), loadNodes()])
    if (seq !== importFetchSeq) return
    allInbounds.value = Array.isArray(inboundsRes) ? inboundsRes : []
  } catch (err) {
    if (seq !== importFetchSeq) return
    console.error('Failed to load relay inbound candidates:', err)
    allInbounds.value = []
    toast.error('加载中转候选入站失败：' + getErrorMessage(err))
  } finally {
    if (seq === importFetchSeq) {
      importLoading.value = false
    }
  }
}

const resolveUniqueTag = (baseTag: string): string => {
  const existing = new Set((props.outbounds || []).map((o) => o.tag))
  if (!existing.has(baseTag)) return baseTag
  let suffix = 2
  while (existing.has(`${baseTag}-${suffix}`)) {
    suffix += 1
  }
  return `${baseTag}-${suffix}`
}

const applySelectedInbound = () => {
  const targetId = Number(selectedImportInboundId.value)
  if (!targetId) return
  const targetInbound = allInbounds.value.find((inb) => inb.id === targetId)
  if (!targetInbound) {
    toast.warning('未找到所选目标入站')
    return
  }

  const targetNodeId = targetInbound.nodeId || 0
  const node = targetNodeId > 0 ? nodesList.value.find((n) => n.id === targetNodeId) || null : null
  const result = buildOutboundFormFromInbound(
    targetInbound,
    node ? { id: node.id, name: node.name, host: node.host } : null
  )
  result.form.tag = resolveUniqueTag(result.form.tag)
  emit('imported', result.form)

  if (result.missingAddress) {
    const msg = result.isMasterTarget
      ? '已填充目标入站参数，但本机 Master 未配置外部地址，请手动补填公网域名/IP，并确认对应用户凭据已在用户管理中授权'
      : '已填充目标入站参数，但目标节点未配置公网地址，请手动补填服务器地址；保存后落地节点将自动注入该中转凭据'
    lastImportedNotice.value = { tone: 'warning', text: msg }
    toast.warning(msg)
  } else if (result.isMasterTarget) {
    const msg =
      '已填充本机 Master 入站参数，请确认对应中转凭据已在用户管理中授权（或替换为已授权用户的 UUID / 密码）'
    lastImportedNotice.value = { tone: 'info', text: msg }
    toast.info(msg)
  } else if (result.missingRealityPublicKey) {
    const msg =
      '已填充目标入站参数，但未获取到 REALITY 公钥 (pbk)，请手动核对 Public Key；保存后落地节点将自动注入该中转凭据'
    lastImportedNotice.value = { tone: 'warning', text: msg }
    toast.warning(msg)
  } else {
    const msg = '已填充目标入站参数，保存后落地节点将自动注入该中转凭据'
    lastImportedNotice.value = { tone: 'success', text: msg }
    toast.success(msg)
  }
}

watch(
  () => props.open,
  (isOpen) => {
    if (isOpen) {
      selectedImportInboundId.value = ''
      lastImportedNotice.value = null
      fetchRelayCandidates()
    }
  },
  { immediate: true }
)
</script>
