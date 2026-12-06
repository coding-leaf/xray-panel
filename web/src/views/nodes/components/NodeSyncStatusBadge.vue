<template>
  <Badge
    v-if="compact"
    :variant="
      syncStatus === 'error' ? 'destructive' : syncStatus === 'synced' ? 'success' : 'warning'
    "
    class="text-[10px] shrink-0"
    :title="
      syncStatus === 'error'
        ? node.lastSyncError || '配置同步失败'
        : syncStatus === 'synced'
          ? `配置已同步生效：${node.lastConfigHash || node.expectedConfigHash || '-'}`
          : `配置待同步 · 期望 ${node.expectedConfigHash || '-'} / 当前 ${node.lastConfigHash || '-'}`
    "
  >
    {{ syncStatus === 'error' ? '同步失败' : syncStatus === 'synced' ? '已同步' : '待同步' }}
  </Badge>

  <div
    v-else-if="syncStatus === 'error'"
    :class="
      mobile
        ? 'p-2 rounded bg-rose-500/10 border border-rose-500/20 text-rose-300 font-mono text-[10px] space-y-1'
        : 'space-y-1'
    "
  >
    <div :class="mobile ? 'flex items-center gap-1.5' : ''">
      <Badge
        variant="destructive"
        :dot="true"
        class="text-[10px]"
        :title="node.lastSyncError || '配置同步失败'"
      >
        同步失败
      </Badge>
    </div>
    <div
      v-if="node.lastSyncError"
      :class="
        mobile
          ? 'flex items-start gap-1.5'
          : 'inline-flex items-start gap-1 px-2 py-0.5 rounded bg-rose-500/10 border border-rose-500/20 text-rose-300 font-mono text-[10px] max-w-full'
      "
      :title="node.lastSyncError"
    >
      <AlertTriangle
        :class="
          mobile
            ? 'w-3.5 h-3.5 text-rose-400 shrink-0 mt-0.5'
            : 'w-3 h-3 text-rose-400 shrink-0 mt-0.5'
        "
      />
      <span :class="mobile ? 'break-all' : 'truncate'">{{ node.lastSyncError }}</span>
    </div>
  </div>

  <div
    v-else-if="syncStatus === 'synced'"
    :class="
      mobile
        ? 'flex items-center justify-between gap-2 px-2 py-1.5 rounded bg-emerald-500/5 border border-emerald-500/20 font-mono text-[10px]'
        : 'space-y-1'
    "
  >
    <Badge
      variant="success"
      :dot="true"
      class="text-[10px]"
      :title="`配置已同步生效：${node.lastConfigHash || node.expectedConfigHash || '-'}`"
    >
      已同步
    </Badge>
    <div
      :class="mobile ? 'text-muted-foreground' : 'text-[10px] font-mono text-muted-foreground'"
      :title="`配置 Hash：${node.lastConfigHash || node.expectedConfigHash || '-'}`"
    >
      #{{ formatShortHash(node.lastConfigHash || node.expectedConfigHash) }}
    </div>
  </div>

  <div
    v-else
    :class="
      mobile
        ? 'flex items-center justify-between gap-2 px-2 py-1.5 rounded bg-amber-500/5 border border-amber-500/20 font-mono text-[10px]'
        : 'space-y-1'
    "
  >
    <Badge
      variant="warning"
      :dot="true"
      dot-color="bg-amber-400 animate-pulse"
      class="text-[10px]"
      :title="`配置待同步 · 期望 ${node.expectedConfigHash || '-'} / 当前 ${node.lastConfigHash || '-'}`"
    >
      待同步
    </Badge>
    <div
      :class="
        mobile
          ? 'text-muted-foreground truncate'
          : 'text-[10px] font-mono text-muted-foreground truncate'
      "
      :title="`期望 ${node.expectedConfigHash || '-'} / 当前 ${node.lastConfigHash || '-'}`"
    >
      期望 {{ formatShortHash(node.expectedConfigHash) }} / 当前
      {{ formatShortHash(node.lastConfigHash) }}
    </div>
  </div>
</template>

<script setup lang="ts">
import { AlertTriangle } from 'lucide-vue-next'
import Badge from '../../../components/ui/Badge.vue'
import { formatShortHash, type NodeItem, type NodeSyncStatus } from '../../../api/nodes'

withDefaults(
  defineProps<{
    node: NodeItem
    syncStatus: NodeSyncStatus
    mobile?: boolean
    compact?: boolean
  }>(),
  {
    mobile: false,
    compact: false,
  }
)
</script>
