import { computed, ref, type Ref } from 'vue'
import { toast } from '../../../utils/toast'
import type { RoutingConfig } from '../types'

export function useRuleReorder(routingConfig: Ref<RoutingConfig>) {
  const draggedIndex = ref<number | null>(null)
  const dragOverIndex = ref<number | null>(null)

  const showReorderModal = ref(false)
  const reorderSourceIndex = ref<number>(-1)
  const reorderTargetPosition = ref<number>(1)

  const currentReorderRule = computed(() => {
    if (reorderSourceIndex.value >= 0 && routingConfig.value.rules) {
      return routingConfig.value.rules[reorderSourceIndex.value] || null
    }
    return null
  })

  const moveRule = (idx: number, delta: number) => {
    const rules = routingConfig.value.rules
    if (!rules) return
    const newIdx = idx + delta
    if (newIdx < 0 || newIdx >= rules.length) return
    const [moved] = rules.splice(idx, 1)
    rules.splice(newIdx, 0, moved)
  }

  const onDragStart = (e: DragEvent, idx: number) => {
    draggedIndex.value = idx
    if (e.dataTransfer) {
      e.dataTransfer.effectAllowed = 'move'
      e.dataTransfer.setData('text/plain', String(idx))
    }
  }

  const onDragOver = (e: DragEvent, idx: number) => {
    if (draggedIndex.value === null) return
    e.preventDefault()
    if (e.dataTransfer) e.dataTransfer.dropEffect = 'move'
    if (dragOverIndex.value !== idx) dragOverIndex.value = idx
  }

  const onDrop = (idx: number) => {
    if (draggedIndex.value === null) return
    const fromIdx = draggedIndex.value
    const toIdx = idx
    const rules = routingConfig.value.rules
    if (
      rules &&
      fromIdx !== toIdx &&
      fromIdx >= 0 &&
      fromIdx < rules.length &&
      toIdx >= 0 &&
      toIdx < rules.length
    ) {
      const [moved] = rules.splice(fromIdx, 1)
      rules.splice(toIdx, 0, moved)
    }
    draggedIndex.value = null
    dragOverIndex.value = null
  }

  const onDragEnd = () => {
    draggedIndex.value = null
    dragOverIndex.value = null
  }

  const openQuickReorder = (idx: number) => {
    reorderSourceIndex.value = idx
    reorderTargetPosition.value = idx + 1
    showReorderModal.value = true
  }

  const confirmQuickReorder = (targetPosition?: number) => {
    const rules = routingConfig.value.rules
    if (!rules || reorderSourceIndex.value < 0 || reorderSourceIndex.value >= rules.length) {
      showReorderModal.value = false
      return
    }
    const total = rules.length
    if (total <= 1) {
      showReorderModal.value = false
      return
    }
    const rawTarget = targetPosition ?? reorderTargetPosition.value
    const target = Math.max(1, Math.min(total, Math.floor(Number(rawTarget) || 1)))
    const targetIdx = target - 1
    if (targetIdx !== reorderSourceIndex.value) {
      const fromIdx = reorderSourceIndex.value
      const [item] = rules.splice(fromIdx, 1)
      rules.splice(targetIdx, 0, item)
      toast.success(`规则已从 #${fromIdx + 1} 调整至 #${target}`)
    }
    showReorderModal.value = false
  }

  return {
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
  }
}
