<template>
  <div class="space-y-4">
    <div
      class="flex flex-col sm:flex-row items-start sm:items-center justify-between gap-3 pb-2 border-b border-border/60"
    >
      <div>
        <div class="flex items-center gap-2 flex-wrap">
          <h1 v-if="!props.embedded" class="text-lg font-semibold text-foreground tracking-tight">
            路由与分流策略 (Routing)
          </h1>
          <Badge variant="outline" class="text-[10px]">
            {{ routingConfig.rules?.length || 0 }} 条规则
          </Badge>
          <span
            v-if="isEffectiveRemoteNode && !props.embedded"
            class="px-2 py-0.5 rounded text-[10px] font-mono bg-sky-500/10 text-sky-300 border border-sky-500/30"
          >
            远程节点：{{ effectiveNode?.name || `#${effectiveNodeId}` }}
          </span>
          <span
            class="px-2 py-0.5 rounded text-[10px] font-mono bg-amber-500/10 text-amber-400 border border-amber-500/20"
          >
            {{ isEffectiveRemoteNode ? '保存后同步至远端节点' : '修改自动重启核心生效' }}
          </span>
        </div>
        <p v-if="!props.embedded" class="text-xs text-muted-foreground mt-0.5">
          {{
            isEffectiveRemoteNode
              ? '管理远端节点路由规则与目标出站，保存校验通过后将在下次心跳同步生效'
              : '自上而下优先匹配分流规则，出站与入站标签动态绑定，保存落盘后自动全量重启核心生效'
          }}
        </p>
      </div>

      <div class="flex items-center gap-2">
        <Button variant="secondary" size="sm" @click="openAddRuleDrawer">
          <Plus class="w-3.5 h-3.5 mr-1" />
          <span>添加规则</span>
        </Button>
        <Button variant="default" size="sm" :loading="saving" @click="saveAllRouting">
          <Check class="w-3.5 h-3.5 mr-1" />
          <span>{{ saving ? '保存中...' : '保存并应用' }}</span>
        </Button>
      </div>
    </div>

    <RoutingPresetBar
      :is-effective-remote-node="isEffectiveRemoteNode"
      :effective-node="effectiveNode"
      :effective-node-id="effectiveNodeId"
      :dependencies-loaded="dependenciesLoaded"
      :available-inbound-tags="availableInboundTags"
      v-model:domain-strategy="routingConfig.domainStrategy"
      @open-preset="openPresetWizard"
    />

    <component
      :is="isDesktop ? RoutingRuleTable : RoutingRuleMobileList"
      :rules="routingConfig.rules"
      :dragged-index="draggedIndex"
      :drag-over-index="dragOverIndex"
      :is-known-outbound="isKnownOutbound"
      @dragstart="onDragStart"
      @dragover="onDragOver"
      @drop="onDrop"
      @dragend="onDragEnd"
      @reorder="openQuickReorder"
      @move="moveRule"
      @edit="editRule"
      @delete="deleteRule"
    />

    <RoutingRuleDrawer
      v-model="showRuleDrawer"
      :is-editing="isEditingRule"
      :editing-index="editingIndex"
      :form="ruleForm"
      :available-outbound-tags="availableOutboundTags"
      :available-inbound-tags="availableInboundTags"
      @save="saveRuleInDrawer($event)"
    />

    <RoutingPresetModal
      v-model="showPresetModal"
      :preset-data="presetData"
      :available-outbound-tags="availableOutboundTags"
      @update:selected-outbound="presetData.selectedOutbound = $event"
      @confirm="confirmInjectPreset"
    />

    <RoutingReorderModal
      v-model="showReorderModal"
      :source-index="reorderSourceIndex"
      :target-position="reorderTargetPosition"
      :total-rules="routingConfig.rules?.length || 1"
      :current-rule="currentReorderRule"
      @confirm="confirmQuickReorder"
    />
  </div>
</template>

<script setup lang="ts">
import { computed, defineAsyncComponent, onActivated, onDeactivated, onMounted, watch } from 'vue'

defineOptions({ name: 'RoutingView' })
import { Check, Plus } from 'lucide-vue-next'
import Badge from '../components/ui/Badge.vue'
import Button from '../components/ui/Button.vue'
import { useActiveNode } from '../composables/useActiveNode'
import { useDesktopMedia } from '../composables/useDesktopMedia'
import RoutingPresetBar from './routing/components/RoutingPresetBar.vue'
import RoutingRuleMobileList from './routing/components/RoutingRuleMobileList.vue'
import RoutingRuleTable from './routing/components/RoutingRuleTable.vue'
import { useRoutingRules } from './routing/composables/useRoutingRules'
import { useRuleReorder } from './routing/composables/useRuleReorder'

const RoutingRuleDrawer = defineAsyncComponent(
  () => import('./routing/components/RoutingRuleDrawer.vue')
)
const RoutingPresetModal = defineAsyncComponent(
  () => import('./routing/components/RoutingPresetModal.vue')
)
const RoutingReorderModal = defineAsyncComponent(
  () => import('./routing/components/RoutingReorderModal.vue')
)

const props = defineProps<{ nodeId?: number; embedded?: boolean }>()
const { nodesList, refreshNodesNow } = useActiveNode()
const { isDesktop } = useDesktopMedia('(min-width: 640px)')

const effectiveNodeId = computed(() => (props.nodeId !== undefined ? props.nodeId : 0))
const effectiveNode = computed(() =>
  effectiveNodeId.value > 0
    ? (nodesList.value.find((n) => n.id === effectiveNodeId.value) ?? null)
    : null
)
const isEffectiveRemoteNode = computed(() => effectiveNodeId.value > 0)

const {
  routingConfig,
  dependenciesLoaded,
  saving,
  availableOutboundTags,
  availableInboundTags,
  isKnownOutbound,
  showRuleDrawer,
  isEditingRule,
  editingIndex,
  ruleForm,
  showPresetModal,
  presetData,
  fetchAllDependencies,
  openAddRuleDrawer,
  editRule,
  saveRuleInDrawer,
  deleteRule,
  openPresetWizard,
  confirmInjectPreset,
  saveAllRouting,
} = useRoutingRules({ effectiveNodeId, isEffectiveRemoteNode, refreshNodesNow })

const {
  draggedIndex,
  dragOverIndex,
  showReorderModal,
  reorderSourceIndex,
  reorderTargetPosition,
  currentReorderRule,
  moveRule,
  onDragStart,
  onDragOver,
  onDrop,
  onDragEnd,
  openQuickReorder,
  confirmQuickReorder,
} = useRuleReorder(routingConfig)

watch(effectiveNodeId, () => {
  showRuleDrawer.value = false
  showPresetModal.value = false
  showReorderModal.value = false
  void fetchAllDependencies()
})

let isDeactivated = false

onMounted(() => void fetchAllDependencies())

onActivated(() => {
  if (!isDeactivated) return
  isDeactivated = false
  void fetchAllDependencies()
})

onDeactivated(() => {
  isDeactivated = true
})
</script>
