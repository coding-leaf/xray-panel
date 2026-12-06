<template>
  <div
    v-if="capturedError"
    class="max-w-xl mx-auto my-8 rounded-lg border border-border bg-neutral-950 p-6 space-y-4"
  >
    <div class="flex items-start gap-3">
      <div
        class="w-9 h-9 rounded-md bg-rose-500/10 border border-rose-500/20 flex items-center justify-center text-rose-400 shrink-0 mt-0.5"
      >
        <AlertTriangle class="w-4 h-4" />
      </div>
      <div class="min-w-0 flex-1 space-y-1">
        <h2 class="text-sm font-medium text-foreground">视图渲染异常</h2>
        <p class="text-xs text-muted-foreground leading-relaxed">
          当前视图未能正常渲染，可尝试重试渲染或刷新页面。
        </p>
        <p class="text-xs font-mono text-rose-400/90 break-words pt-1">
          {{ errorSummary }}
        </p>
      </div>
    </div>

    <div class="border-t border-border/60 pt-3">
      <button
        type="button"
        class="inline-flex items-center gap-1.5 text-xs text-muted-foreground hover:text-foreground transition-colors"
        @click="detailExpanded = !detailExpanded"
      >
        <ChevronUp v-if="detailExpanded" class="w-3.5 h-3.5" />
        <ChevronDown v-else class="w-3.5 h-3.5" />
        <span>{{ detailExpanded ? '收起异常详情' : '查看异常详情' }}</span>
      </button>

      <pre
        v-if="detailExpanded"
        class="mt-2.5 rounded-md border border-border bg-background p-3 text-[11px] font-mono text-muted-foreground overflow-x-auto max-h-52 whitespace-pre-wrap break-all leading-relaxed"
        >{{ errorDetail }}</pre>
    </div>

    <div class="flex items-center justify-end gap-2 pt-1">
      <Button type="button" variant="secondary" size="sm" @click="reloadPage">
        <RefreshCw class="w-3.5 h-3.5 mr-1.5" />
        <span>刷新页面</span>
      </Button>
      <Button type="button" variant="default" size="sm" @click="retryRender">
        <RotateCcw class="w-3.5 h-3.5 mr-1.5" />
        <span>重试渲染</span>
      </Button>
    </div>
  </div>
  <div v-else :key="renderKey" class="contents">
    <slot />
  </div>
</template>

<script setup lang="ts">
import { computed, onErrorCaptured, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { AlertTriangle, ChevronDown, ChevronUp, RefreshCw, RotateCcw } from 'lucide-vue-next'
import Button from './ui/Button.vue'
import { getErrorMessage } from '../utils/error'

const route = useRoute()

const capturedError = ref<unknown>(null)
const capturedInfo = ref('')
const detailExpanded = ref(false)
const renderKey = ref(0)

const errorSummary = computed(() => getErrorMessage(capturedError.value, '未知渲染错误'))

const errorDetail = computed(() => {
  const lines: string[] = [`路由：${route.fullPath}`]
  if (capturedInfo.value) {
    lines.push(`阶段：${capturedInfo.value}`)
  }
  const err = capturedError.value
  if (err instanceof Error) {
    lines.push(err.stack || `${err.name}：${err.message}`)
  } else if (err !== null && err !== undefined) {
    lines.push(errorSummary.value)
  }
  return lines.join('\n')
})

const resetBoundary = () => {
  capturedError.value = null
  capturedInfo.value = ''
  detailExpanded.value = false
}

const retryRender = () => {
  resetBoundary()
  renderKey.value += 1
}

const reloadPage = () => {
  window.location.reload()
}

onErrorCaptured((err, instance, info) => {
  const componentName =
    (instance?.$options as { name?: string; __name?: string } | undefined)?.name ||
    (instance?.$options as { name?: string; __name?: string } | undefined)?.__name ||
    'anonymous'

  console.error('[ErrorBoundary] 视图渲染异常', {
    route: route.fullPath,
    component: componentName,
    info,
    error: err,
  })

  capturedError.value = err
  capturedInfo.value = info
  detailExpanded.value = false
  return false
})

watch(
  () => route.fullPath,
  () => {
    if (capturedError.value !== null) {
      resetBoundary()
    }
  }
)
</script>
