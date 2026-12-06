<template>
  <div class="space-y-4">
    <!-- Remote Node Context Banner -->
    <div
      v-if="isEffectiveRemoteNode"
      class="px-3 py-2 rounded-lg bg-sky-500/10 border border-sky-500/30 text-sky-200 text-xs flex flex-col sm:flex-row sm:items-center justify-between gap-1.5"
    >
      <div class="flex items-center gap-2 font-mono">
        <Server class="w-3.5 h-3.5 text-sky-400 shrink-0" />
        <span>
          当前托管远端节点：<strong>{{ effectiveNode?.name || `#${effectiveNodeId}` }}</strong>
          <span v-if="effectiveNode?.region" class="text-sky-300/80">
            ({{ effectiveNode.region }})</span
          >
        </span>
      </div>
      <span class="text-[11px] text-amber-300/90 font-sans">
        当前为远端节点独立配置，<strong>不继承主控 Master</strong>（留空将使用 Xray 默认回退行为）
      </span>
    </div>

    <!-- Main Outbound Table -->
    <OutboundTable
      :outbounds="outbounds"
      :selected-tag="selectedOutbound?.tag"
      @inspect="openInspectDrawer"
      @edit="openEditDrawer"
      @delete="deleteOutbound"
      @create="openCreateDrawer"
    />

    <!-- Outbound Detail Drawer (Inspector) -->
    <OutboundDetailDrawer
      v-model="showInspectorDrawer"
      :outbound="selectedOutbound"
      @edit="openEditDrawer"
      @delete="deleteOutbound"
    />

    <!-- Outbound Form Drawer (Async Lazy Loaded) -->
    <OutboundFormDrawer
      v-if="showFormDrawer"
      v-model="showFormDrawer"
      :editing-outbound="editingOutbound"
      :outbounds="outbounds"
      :current-node-id="effectiveNodeId"
      :saving="saving"
      @save="saveOutbound"
    />
  </div>
</template>

<script setup lang="ts">
import { ref, computed, onMounted, watch } from 'vue'

defineOptions({ name: 'OutboundsView' })
import { useRoute } from 'vue-router'
import { Server } from 'lucide-vue-next'
import { createAsyncComponent } from '../utils/asyncComponent'
import { getErrorMessage } from '../utils/error'
import { toast } from '../utils/toast'
import { deleteOutbound as deleteOutboundApi, getOutbounds, saveOutbounds } from '../api'
import { useActiveNode } from '../composables/useActiveNode'
import { runConfirmedAction } from '../composables/useConfirmedAction'
import { useKeepAliveRefresh } from '../composables/useKeepAliveRefresh'
import type { OutboundItem, OutboundPayload } from './outbounds/types'
import OutboundTable from './outbounds/components/OutboundTable.vue'
import OutboundDetailDrawer from './outbounds/components/OutboundDetailDrawer.vue'

const OutboundFormDrawer = createAsyncComponent(
  () => import('./outbounds/components/OutboundFormDrawer.vue')
)

const props = defineProps<{
  nodeId?: number
  embedded?: boolean
}>()

const route = useRoute()
const { nodesList } = useActiveNode()
const effectiveNodeId = computed(() => (props.nodeId !== undefined ? props.nodeId : 0))
const effectiveNode = computed(() =>
  effectiveNodeId.value > 0
    ? (nodesList.value.find((n) => n.id === effectiveNodeId.value) ?? null)
    : null
)
const isEffectiveRemoteNode = computed(() => effectiveNodeId.value > 0)

const outbounds = ref<OutboundItem[]>([])
const showInspectorDrawer = ref(false)
const showFormDrawer = ref(false)
const selectedOutbound = ref<OutboundItem | null>(null)
const editingOutbound = ref<OutboundItem | null>(null)
const saving = ref(false)
let fetchSeq = 0

const fetchOutbounds = async () => {
  const seq = ++fetchSeq
  const nodeId = effectiveNodeId.value
  try {
    const res = await getOutbounds(nodeId)
    if (seq !== fetchSeq) return
    outbounds.value = Array.isArray(res) ? res : []
    if (selectedOutbound.value) {
      const updated = outbounds.value.find((o) => o.tag === selectedOutbound.value?.tag)
      if (updated) selectedOutbound.value = updated
    }
  } catch (err) {
    if (seq !== fetchSeq) return
    console.error(err)
    toast.error('加载出站列表失败：' + getErrorMessage(err))
  }
}

const openInspectDrawer = (ob: OutboundItem) => {
  selectedOutbound.value = ob
  showInspectorDrawer.value = true
}

const openCreateDrawer = () => {
  editingOutbound.value = null
  showFormDrawer.value = true
}

const openEditDrawer = (ob: OutboundItem) => {
  editingOutbound.value = ob
  showInspectorDrawer.value = false
  showFormDrawer.value = true
}

const saveOutbound = async (payload: OutboundPayload) => {
  saving.value = true
  try {
    await saveOutbounds(payload, effectiveNodeId.value)
    showFormDrawer.value = false
    toast.success(isEffectiveRemoteNode.value ? '远端节点出站配置已保存' : '出站配置已保存')
    await fetchOutbounds()
  } catch (err) {
    toast.error('保存失败：' + getErrorMessage(err))
  } finally {
    saving.value = false
  }
}

const deleteOutbound = (tag: string) =>
  runConfirmedAction({
    title: '删除出站节点',
    message: `确定删除出站节点 ${tag} 吗？`,
    confirmText: '确认删除',
    variant: 'destructive',
    action: () => deleteOutboundApi(tag, effectiveNodeId.value),
    successMessage: '出站节点已删除',
    errorPrefix: '删除失败',
    onSuccess: async () => {
      if (selectedOutbound.value?.tag === tag) {
        showInspectorDrawer.value = false
        selectedOutbound.value = null
      }
      await fetchOutbounds()
    },
  })

const checkRouteQuery = () => {
  const editQuery = route.query.edit as string
  if (editQuery && outbounds.value.length > 0) {
    const target = outbounds.value.find((ob) => ob.tag === editQuery)
    if (target) {
      openEditDrawer(target)
    } else {
      toast.warning('未找到指定的出站节点：' + editQuery)
    }
  } else if (route.query.action === 'create' || route.query.create) {
    openCreateDrawer()
  }
}

onMounted(async () => {
  await fetchOutbounds()
  checkRouteQuery()
})

useKeepAliveRefresh(async () => {
  await fetchOutbounds()
  checkRouteQuery()
})

watch(
  () => [route.query.edit, route.query.action, route.query.create],
  () => {
    checkRouteQuery()
  }
)

watch(effectiveNodeId, () => {
  showInspectorDrawer.value = false
  showFormDrawer.value = false
  selectedOutbound.value = null
  editingOutbound.value = null
  fetchOutbounds()
})
</script>
