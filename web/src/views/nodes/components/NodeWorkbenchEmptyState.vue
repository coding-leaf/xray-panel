<template>
  <div
    v-if="!isValidRouteId"
    class="rounded-lg border border-border bg-card p-10 text-center space-y-3"
  >
    <AlertTriangle class="w-8 h-8 text-amber-400 mx-auto" />
    <div class="space-y-1">
      <h2 class="text-sm font-semibold text-foreground">节点标识无效</h2>
      <p class="text-xs text-muted-foreground font-mono">
        路由参数「{{ rawRouteId || '-' }}」不是合法的节点 ID（仅支持 0 或正整数）
      </p>
    </div>
    <Button variant="secondary" size="sm" @click="$emit('back')">
      <ArrowLeft class="w-3.5 h-3.5 mr-1.5" />
      <span>返回节点列表</span>
    </Button>
  </div>

  <div
    v-else-if="isLoading"
    class="rounded-lg border border-border bg-card p-10 text-center space-y-2.5"
  >
    <RefreshCw class="w-6 h-6 text-muted-foreground animate-spin mx-auto" />
    <p class="text-xs font-mono text-muted-foreground">正在加载节点 #{{ parsedNodeId }} 信息...</p>
  </div>

  <div v-else class="rounded-lg border border-border bg-card p-10 text-center space-y-3">
    <Server class="w-8 h-8 text-neutral-500 mx-auto" />
    <div class="space-y-1">
      <h2 class="text-sm font-semibold text-foreground">未找到对应托管节点</h2>
      <p class="text-xs text-muted-foreground font-mono">
        节点 ID #{{ parsedNodeId }} 不存在，可能已被删除或尚未注册
      </p>
    </div>
    <div class="pt-1 flex items-center justify-center gap-2">
      <Button variant="secondary" size="sm" @click="$emit('back')">
        <ArrowLeft class="w-3.5 h-3.5 mr-1.5" />
        <span>返回节点列表</span>
      </Button>
      <Button variant="outline" size="sm" @click="$emit('goMaster')">
        <span>前往本机 Master (#0)</span>
      </Button>
    </div>
  </div>
</template>

<script setup lang="ts">
import { AlertTriangle, ArrowLeft, RefreshCw, Server } from 'lucide-vue-next'
import Button from '../../../components/ui/Button.vue'

defineProps<{
  isValidRouteId: boolean
  isLoading: boolean
  rawRouteId: string
  parsedNodeId: number | null
}>()

defineEmits<{
  (e: 'back'): void
  (e: 'goMaster'): void
}>()
</script>
