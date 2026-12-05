<template>
  <div class="space-y-4">
    <LogsRemoteTabs
      v-if="isEffectiveRemoteNode && !props.embedded"
      :log-type="logType"
      :node-id="effectiveNodeId"
      :node-name="effectiveNode?.name"
      @switch-type="switchType"
    />

    <RemoteLogsPanel
      v-if="isEffectiveRemoteNode && logType !== 'audit'"
      :node-id="effectiveNodeId"
      :node="effectiveNode"
      :embedded="props.embedded"
      v-model:service="remote.remoteService.value"
      v-model:lines="remote.remoteLines.value"
      v-model:keyword="remote.remoteKeyword.value"
      v-model:sort-order="remote.remoteSortOrder.value"
      :loading="remote.remoteLoading.value"
      :error="remote.remoteError.value"
      :log-result="remote.remoteLogResult.value"
      :collected-time-text="remote.remoteCollectedTimeText.value"
      :filtered-lines="remote.filteredRemoteLines.value"
      @fetch="remote.fetchRemoteLogs"
      @copy="remote.copyRemoteLogs"
    />

    <div v-else class="space-y-4">
      <MasterLogsControls
        :embedded="props.embedded"
        :is-effective-remote-node="isEffectiveRemoteNode"
        v-model:view-mode="viewMode"
        v-model:search-keyword="searchKeyword"
        v-model:selected-user-email="selectedUserEmail"
        :log-type="logType"
        :auto-refresh="autoRefresh"
        :loading="loading"
        :sort-order="sortOrder"
        :search-placeholder="searchPlaceholder"
        :selected-inbound="selectedInbound"
        :selected-outbound="selectedOutbound"
        :selected-level="selectedLevel"
        :max-lines="maxLines"
        :inbound-options="inboundOptions"
        :outbound-options="outboundOptions"
        :user-options="userOptions"
        @switch-type="switchType"
        @toggle-auto-refresh="toggleAutoRefresh"
        @fetch-logs="fetchLogs"
        @open-clear="showClearModal = true"
        @clear-keyword="clearKeyword"
        @inbound-change="onInboundSelectChange"
        @outbound-change="onOutboundSelectChange"
        @level-change="onLevelChange"
        @max-lines-change="onMaxLinesChange"
        @toggle-sort-order="sortOrder = sortOrder === 'desc' ? 'asc' : 'desc'"
      />

      <AuditLogsPanel v-if="logType === 'audit' && !props.embedded" />

      <template v-else>
        <AccessLogsView
          v-if="logType === 'access' && viewMode === 'table'"
          :is-desktop="isDesktop"
          :rows="filteredAccessLogs"
          :selected-inbound="selectedInbound"
          :selected-outbound="selectedOutbound"
          :selected-user-email="selectedUserEmail"
          @clear-inbound="clearInboundFilter"
          @clear-outbound="clearOutboundFilter"
          @clear-user="selectedUserEmail = ''"
          @select-user="selectedUserEmail = $event"
          @select-inbound="syncRouteQuery('access', $event)"
          @select-outbound="setFilterOutbound"
        />
        <ErrorLogsView
          v-else-if="logType === 'error' && viewMode === 'table'"
          :is-desktop="isDesktop"
          :rows="filteredErrorLogs"
        />
        <TerminalLogBox
          v-else
          :title="logType === 'access' ? 'xray-access.log' : 'xray-error.log'"
          :count-label="`展示最近 ${filteredRawLines.length} 行`"
          :lines="filteredRawLines"
        />

        <LogClearModal
          v-model="showClearModal"
          :log-type="logType"
          :clearing="clearing"
          @confirm="handleClearConfirm"
        />
      </template>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, defineAsyncComponent, onMounted, onUnmounted, watch } from 'vue'

defineOptions({ name: 'LogsView' })
import { useRoute, useRouter } from 'vue-router'
import { useActiveNode } from '../composables/useActiveNode'
import { useDesktopMedia } from '../composables/useDesktopMedia'
import { useMasterLogs, type LogType } from './logs/composables/useMasterLogs'
import { parseQueryNodeId, useRemoteLogs } from './logs/composables/useRemoteLogs'
import RemoteLogsPanel from './logs/components/RemoteLogsPanel.vue'
import MasterLogsControls from './logs/components/MasterLogsControls.vue'
import AccessLogsView from './logs/components/AccessLogsView.vue'
import ErrorLogsView from './logs/components/ErrorLogsView.vue'
import TerminalLogBox from './logs/components/TerminalLogBox.vue'
import LogClearModal from './logs/components/LogClearModal.vue'
import LogsRemoteTabs from './logs/components/LogsRemoteTabs.vue'

const AuditLogsPanel = defineAsyncComponent(() => import('./logs/components/AuditLogsPanel.vue'))
const props = defineProps<{ nodeId?: number; embedded?: boolean }>()
const route = useRoute()
const router = useRouter()
const { nodesList, loadNodes } = useActiveNode()
const { isDesktop } = useDesktopMedia()

const routeNodeId = computed<number | null>(() => parseQueryNodeId(route.query.nodeId))
const effectiveNodeId = computed<number>(() =>
  props.nodeId !== undefined ? props.nodeId : (routeNodeId.value ?? 0)
)
const isEffectiveRemoteNode = computed<boolean>(() => effectiveNodeId.value > 0)
const effectiveNode = computed(() =>
  effectiveNodeId.value > 0
    ? nodesList.value.find((n) => n.id === effectiveNodeId.value) || null
    : null
)

const remote = useRemoteLogs(effectiveNodeId)

const {
  viewMode,
  logType,
  autoRefresh,
  loading,
  clearing,
  sortOrder,
  searchKeyword,
  selectedUserEmail,
  selectedInbound,
  selectedOutbound,
  selectedLevel,
  maxLines,
  showClearModal,
  searchPlaceholder,
  userOptions,
  inboundOptions,
  outboundOptions,
  filteredAccessLogs,
  filteredErrorLogs,
  filteredRawLines,
  applyLogContext,
  syncRouteQuery,
  switchType,
  clearKeyword,
  onInboundSelectChange,
  onOutboundSelectChange,
  onLevelChange,
  onMaxLinesChange,
  clearInboundFilter,
  clearOutboundFilter,
  setFilterOutbound,
  fetchLogs,
  fetchMasterOptions,
  toggleAutoRefresh,
  handleVisibilityChange,
  handleClearConfirm,
  resetForNodeSwitch,
} = useMasterLogs({
  embedded: props.embedded,
  route,
  router,
  routeNodeId,
  effectiveNodeId,
  isEffectiveRemoteNode,
  remoteKeyword: remote.remoteKeyword,
})

watch(
  () => [route.query.type, route.query.inbound, route.query.nodeId],
  ([rawType, rawInbound], oldVal) => {
    const oldType = oldVal && typeof oldVal[0] === 'string' ? oldVal[0] : undefined
    const strType = typeof rawType === 'string' ? rawType : ''
    const validType: LogType =
      strType === 'error' || (!props.embedded && strType === 'audit') ? strType : 'access'
    applyLogContext(validType, typeof rawInbound === 'string' ? rawInbound.trim() : '', oldType)
  },
  { immediate: true }
)

watch(effectiveNodeId, (newId, oldId) => {
  remote.resetRemoteState()
  resetForNodeSwitch(newId > 0)
  const queryInbound = typeof route.query.inbound === 'string' ? route.query.inbound.trim() : ''
  remote.remoteKeyword.value = newId > 0 && queryInbound ? queryInbound : ''
  if (newId > 0 && nodesList.value.length === 0) void loadNodes(false, { silent: true })
  else if (oldId !== undefined && oldId > 0 && logType.value !== 'audit') void fetchLogs()
})

onMounted(() => {
  if (isEffectiveRemoteNode.value) {
    if (nodesList.value.length === 0) void loadNodes(false, { silent: true })
  } else void fetchMasterOptions()
  document.addEventListener('visibilitychange', handleVisibilityChange)
})
onUnmounted(() => document.removeEventListener('visibilitychange', handleVisibilityChange))
</script>
