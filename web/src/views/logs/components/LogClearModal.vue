<template>
  <Modal
    :model-value="modelValue"
    @update:model-value="$emit('update:modelValue', $event)"
    :title="`确认清空 ${logType === 'access' ? '访问' : '错误'} 日志`"
    description="高危维护操作，请谨慎确认"
    size="sm"
  >
    <template #icon><AlertTriangle class="w-4 h-4 text-rose-400" /></template>
    <div
      class="bg-rose-950/20 p-3 rounded-md border border-rose-800/40 text-xs text-rose-300 leading-relaxed font-sans"
    >
      确定要清空当前的
      <strong>xray-{{ logType }}.log</strong> 磁盘文件吗？已记录的数据将被截断置空且无法撤销。
    </div>
    <template #footer>
      <button
        type="button"
        @click="$emit('update:modelValue', false)"
        :disabled="clearing"
        class="px-3.5 py-1.5 rounded-md text-xs font-semibold text-muted-foreground hover:text-foreground bg-neutral-900 border border-border transition-colors"
      >
        取消
      </button>
      <button
        type="button"
        @click="$emit('confirm')"
        :disabled="clearing"
        class="px-3.5 py-1.5 rounded-md text-xs font-semibold text-white bg-rose-600 hover:bg-rose-500 transition-all flex items-center gap-1.5 disabled:opacity-50"
      >
        <RefreshCw v-if="clearing" class="w-3.5 h-3.5 animate-spin" />
        <Trash2 v-else class="w-3.5 h-3.5" />
        <span>{{ clearing ? '正在清空...' : '确认清空' }}</span>
      </button>
    </template>
  </Modal>
</template>

<script setup lang="ts">
import { AlertTriangle, RefreshCw, Trash2 } from 'lucide-vue-next'
import Modal from '../../../components/ui/Modal.vue'
import type { LogType } from '../composables/useMasterLogs'

defineProps<{
  modelValue: boolean
  logType: LogType
  clearing: boolean
}>()

defineEmits<{
  (e: 'update:modelValue', value: boolean): void
  (e: 'confirm'): void
}>()
</script>
