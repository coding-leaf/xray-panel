<template>
  <div
    class="rounded-lg border border-border bg-neutral-950 p-5 text-center flex flex-col items-center justify-center gap-3"
  >
    <div
      class="w-9 h-9 rounded-md bg-rose-500/10 border border-rose-500/20 flex items-center justify-center text-rose-400"
    >
      <AlertTriangle class="w-4 h-4" />
    </div>
    <div class="space-y-1 max-w-sm">
      <p class="text-sm font-medium text-foreground">模块资源加载失败</p>
      <p class="text-xs text-muted-foreground leading-relaxed">
        页面资源可能已更新或网络连接中断，请重新加载页面。
      </p>
    </div>
    <Button type="button" variant="secondary" size="sm" @click="reloadPage">
      <RefreshCw class="w-3.5 h-3.5 mr-1.5" />
      <span>重新加载</span>
    </Button>
  </div>
</template>

<script setup lang="ts">
import { AlertTriangle, RefreshCw } from 'lucide-vue-next'
import Button from './ui/Button.vue'

const reloadPage = () => {
  window.location.reload()
}
</script>
