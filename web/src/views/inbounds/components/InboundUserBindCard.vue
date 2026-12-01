<template>
  <SectionCard title="⑥ 关联授权用户 (双向绑定)">
    <template #actions>
      <button
        type="button"
        @click="toggleSelectAll"
        class="text-neutral-300 hover:text-white text-[11px] font-mono underline"
      >
        {{ isAllSelected ? '取消全选' : '全选所有用户' }}
      </button>
    </template>

    <div
      class="grid grid-cols-1 sm:grid-cols-2 md:grid-cols-3 gap-2 max-h-48 overflow-y-auto p-2 bg-neutral-950 rounded-md border border-border"
    >
      <label
        v-for="u in usersList"
        :key="u.email"
        class="flex items-center justify-between p-2 rounded hover:bg-neutral-900 cursor-pointer font-mono text-[11px] border border-border/40"
      >
        <div class="flex items-center gap-2 min-w-0 pr-1">
          <input
            type="checkbox"
            :checked="modelValue.includes(u.email)"
            class="rounded bg-neutral-900 border-border text-neutral-200"
            @change="toggleUser(u.email, ($event.target as HTMLInputElement).checked)"
          />
          <span class="text-foreground truncate">{{ u.email }}</span>
        </div>
        <span class="text-muted-foreground text-[10px] shrink-0"
          >{{ u.uuid?.substring(0, 6) }}...</span
        >
      </label>
      <div
        v-if="!usersList.length"
        class="col-span-full text-center py-3 text-muted-foreground text-[11px]"
      >
        暂无用户，可在「用户与订阅」模块中创建
      </div>
    </div>
  </SectionCard>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import SectionCard from '../../../components/ui/SectionCard.vue'

const props = defineProps<{
  modelValue: string[]
  usersList: any[]
}>()

const emit = defineEmits<{
  (e: 'update:modelValue', val: string[]): void
}>()

const isAllSelected = computed(() => {
  if (!props.usersList.length) return false
  return props.modelValue.length === props.usersList.length
})

const toggleSelectAll = () => {
  if (isAllSelected.value) {
    emit('update:modelValue', [])
  } else {
    emit(
      'update:modelValue',
      props.usersList.map((u) => u.email)
    )
  }
}

const toggleUser = (email: string, checked: boolean) => {
  const next = new Set(props.modelValue)
  if (checked) {
    next.add(email)
  } else {
    next.delete(email)
  }
  emit('update:modelValue', Array.from(next))
}
</script>
