<template>
  <SectionCard>
    <template #header>
      <div>
        <span>⑤ 分流订阅线路 (Sub-Routes)</span>
        <p class="text-[10px] text-muted-foreground mt-0.5 normal-case tracking-normal font-normal">
          所有线路共用该入站的单端口与 REALITY
          密钥；添加分流线路后将按各线路的订阅显示名称导出，替代上方单一入站名称
        </p>
      </div>
    </template>
    <template #actions>
      <Button type="button" variant="secondary" size="sm" class="h-7 text-[11px]" @click="addRoute">
        <Plus class="w-3 h-3 mr-1" />
        <span>添加线路</span>
      </Button>
    </template>

    <div v-if="modelValue?.length" class="space-y-2">
      <div
        v-for="(sr, index) in modelValue"
        :key="sr.id || index"
        class="p-2.5 rounded-md border border-border/60 bg-neutral-950"
        :class="{ 'relative z-20': activePopoverIndex === index }"
      >
        <div class="flex flex-col sm:flex-row items-stretch sm:items-end gap-2">
          <!-- Route ID -->
          <div class="w-full sm:w-14 shrink-0">
            <label class="block text-[10px] text-muted-foreground font-mono mb-1 truncate"
              >ID</label
            >
            <input
              :value="sr.routeId"
              type="number"
              min="1"
              class="w-full bg-neutral-900 border border-border rounded px-2 h-8 text-foreground font-mono text-xs focus:outline-none focus:ring-1 focus:ring-ring text-center"
              @input="
                updateItem(index, { routeId: Number(($event.target as HTMLInputElement).value) })
              "
            />
          </div>

          <!-- 排序 SortOrder -->
          <div class="w-full sm:w-14 shrink-0">
            <label
              class="block text-[10px] text-muted-foreground font-mono mb-1 truncate"
              title="显示排序权重 (数值越小越靠前)"
              >排序</label
            >
            <input
              :value="sr.sortOrder ?? 0"
              type="number"
              placeholder="0"
              class="w-full bg-neutral-900 border border-border rounded px-2 h-8 text-foreground font-mono text-xs focus:outline-none focus:ring-1 focus:ring-ring text-center"
              title="显示排序权重 (数值越小越靠前)"
              @input="
                updateItem(index, { sortOrder: Number(($event.target as HTMLInputElement).value) })
              "
            />
          </div>

          <!-- 订阅显示名称（分流线路） -->
          <div class="flex-1 min-w-[120px]">
            <label class="block text-[10px] text-muted-foreground mb-1 truncate"
              >订阅显示名称（分流线路）</label
            >
            <input
              :value="sr.name"
              type="text"
              placeholder="如 🇯🇵 日本原生 / 新加坡中转"
              class="w-full bg-neutral-900 border border-border rounded px-2.5 h-8 text-foreground text-xs focus:outline-none focus:ring-1 focus:ring-ring"
              @input="updateItem(index, { name: ($event.target as HTMLInputElement).value })"
            />
          </div>

          <!-- 目标出站 -->
          <div class="w-full sm:w-36 shrink-0">
            <label class="block text-[10px] text-muted-foreground mb-1 truncate">目标出站</label>
            <select
              :value="sr.outboundTag"
              class="w-full bg-neutral-900 border border-border rounded px-2 h-8 text-foreground font-mono text-xs focus:outline-none focus:ring-1 focus:ring-ring"
              @change="
                updateItem(index, { outboundTag: ($event.target as HTMLSelectElement).value })
              "
            >
              <option v-for="tag in availableOutbounds" :key="tag" :value="tag">
                {{ tag }}
              </option>
            </select>
          </div>

          <!-- 授权用户 Popover -->
          <SubRouteUsersPopover
            :open="activePopoverIndex === index"
            :allowed-users="sr.allowedUsers"
            :users-list="usersList"
            @toggle="togglePopover(index)"
            @update:allowed-users="updateItem(index, { allowedUsers: $event })"
          />

          <!-- 启用 & 删除 操作 -->
          <div class="flex items-center gap-2 pt-1 sm:pt-0 shrink-0 h-8">
            <label
              class="flex items-center gap-1 cursor-pointer text-muted-foreground hover:text-foreground text-[11px] select-none h-8 px-1"
            >
              <input
                type="checkbox"
                :checked="sr.enabled"
                class="rounded bg-neutral-950 border-border text-neutral-200"
                @change="
                  updateItem(index, { enabled: ($event.target as HTMLInputElement).checked })
                "
              />
              <span>启用</span>
            </label>
            <Button
              type="button"
              variant="ghost"
              size="sm"
              class="h-8 w-8 p-0 text-muted-foreground hover:text-rose-400 hover:bg-rose-500/10"
              @click="removeRoute(index)"
              title="删除线路"
            >
              <Trash2 class="w-3.5 h-3.5" />
            </Button>
          </div>
        </div>
      </div>
    </div>
    <div
      v-else
      class="text-center py-3 text-muted-foreground font-mono text-[11px] border border-dashed border-border rounded"
    >
      暂未配置分流线路（将仅作为单一常规节点导出）
    </div>
  </SectionCard>
</template>

<script setup lang="ts">
import { ref, watch, onMounted, onUnmounted } from 'vue'
import { Plus, Trash2 } from 'lucide-vue-next'
import Button from '../../../components/ui/Button.vue'
import SectionCard from '../../../components/ui/SectionCard.vue'
import SubRouteUsersPopover from './SubRouteUsersPopover.vue'
import { nextUid } from '../../../utils/uid'
import type { SubRouteItem } from '../types'

const props = defineProps<{
  modelValue: SubRouteItem[]
  availableOutbounds: string[]
  usersList: any[]
  drawerOpen?: boolean
}>()

const emit = defineEmits<{
  (e: 'update:modelValue', val: SubRouteItem[]): void
}>()

const activePopoverIndex = ref<number | null>(null)

const closePopover = () => {
  activePopoverIndex.value = null
}

const togglePopover = (index: number) => {
  activePopoverIndex.value = activePopoverIndex.value === index ? null : index
}

watch(
  () => props.drawerOpen,
  (open) => {
    if (!open) {
      closePopover()
    }
  }
)

const updateItem = (index: number, patch: Partial<SubRouteItem>) => {
  const next = props.modelValue.map((item, i) => (i === index ? { ...item, ...patch } : item))
  emit('update:modelValue', next)
}

const addRoute = () => {
  const list = props.modelValue || []
  const currentMax = list.reduce((max, sr) => Math.max(max, sr.routeId || 0), 0)
  const nextId = currentMax + 1
  emit('update:modelValue', [
    ...list,
    {
      id: nextUid('sr'),
      name: `分流线路 #${nextId}`,
      routeId: nextId,
      sortOrder: 0,
      outboundTag: props.availableOutbounds[0] || 'direct',
      enabled: true,
      allowedUsers: [],
    },
  ])
}

const removeRoute = (idx: number) => {
  if (activePopoverIndex.value === idx) {
    closePopover()
  } else if (activePopoverIndex.value !== null && activePopoverIndex.value > idx) {
    activePopoverIndex.value -= 1
  }
  emit(
    'update:modelValue',
    props.modelValue.filter((_, i) => i !== idx)
  )
}

const handleDocumentClick = () => {
  if (activePopoverIndex.value !== null) {
    closePopover()
  }
}

const handleKeyDown = (e: KeyboardEvent) => {
  if (e.key === 'Escape' && activePopoverIndex.value !== null) {
    e.stopPropagation()
    closePopover()
  }
}

onMounted(() => {
  window.addEventListener('click', handleDocumentClick)
  window.addEventListener('keydown', handleKeyDown, { capture: true })
})

onUnmounted(() => {
  window.removeEventListener('click', handleDocumentClick)
  window.removeEventListener('keydown', handleKeyDown, { capture: true })
})
</script>
