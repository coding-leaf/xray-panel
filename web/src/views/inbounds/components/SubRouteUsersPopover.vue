<template>
  <div class="relative shrink-0">
    <label class="block text-[10px] text-muted-foreground mb-1 truncate">授权用户</label>
    <button
      type="button"
      @click.stop="emit('toggle')"
      class="h-8 px-2.5 rounded border text-xs font-mono flex items-center gap-1.5 transition-colors cursor-pointer select-none"
      :class="[
        isAllOpen
          ? 'border-border bg-neutral-900 text-muted-foreground hover:text-foreground hover:border-neutral-700'
          : 'border-border bg-neutral-900 text-foreground font-medium hover:border-neutral-700',
        open ? 'ring-1 ring-ring border-neutral-600' : '',
      ]"
    >
      <span
        class="w-1.5 h-1.5 rounded-full shrink-0"
        :class="isAllOpen ? 'bg-neutral-500' : 'bg-emerald-400'"
      />
      <span class="truncate max-w-[110px]">
        {{ isAllOpen ? '全员开放' : `已选 ${allowedUsers?.length || 0} 人` }}
      </span>
      <ChevronDown
        class="w-3 h-3 text-muted-foreground transition-transform duration-150 shrink-0"
        :class="{ 'rotate-180': open }"
      />
    </button>

    <!-- Floating Popover Menu -->
    <div
      v-if="open"
      @click.stop
      class="absolute right-0 top-full mt-1.5 w-72 rounded-lg border border-border bg-neutral-950 shadow-2xl shadow-black/80 z-30 py-1 text-xs select-none"
    >
      <!-- Search input -->
      <div class="p-2 border-b border-border/60">
        <div class="relative">
          <Search
            class="w-3.5 h-3.5 text-muted-foreground absolute left-2.5 top-1/2 -translate-y-1/2 pointer-events-none"
          />
          <input
            ref="searchInputRef"
            v-model="userSearch"
            type="text"
            placeholder="搜索用户..."
            class="w-full bg-neutral-900 border border-border rounded px-2 pl-8 h-7 text-foreground text-xs placeholder:text-muted-foreground focus:outline-none focus:ring-1 focus:ring-ring"
            @keydown.enter.prevent.stop
            @keydown.stop
          />
        </div>
      </div>

      <!-- Mode Radios: All vs Specific -->
      <div class="p-1.5 space-y-0.5 border-b border-border/60">
        <button
          type="button"
          @click="setMode('all')"
          class="w-full flex items-center gap-2 px-2 py-1.5 rounded hover:bg-neutral-900 text-left transition-colors cursor-pointer group"
        >
          <span
            class="w-3.5 h-3.5 rounded-full border flex items-center justify-center shrink-0 transition-colors"
            :class="
              isAllOpen ? 'border-foreground' : 'border-neutral-600 group-hover:border-neutral-500'
            "
          >
            <span v-if="isAllOpen" class="w-1.5 h-1.5 rounded-full bg-foreground" />
          </span>
          <span
            class="text-xs"
            :class="
              isAllOpen
                ? 'text-foreground font-medium'
                : 'text-muted-foreground group-hover:text-foreground'
            "
          >
            全员开放 (不限制具体用户)
          </span>
        </button>
        <button
          type="button"
          @click="setMode('specific')"
          class="w-full flex items-center gap-2 px-2 py-1.5 rounded hover:bg-neutral-900 text-left transition-colors cursor-pointer group"
        >
          <span
            class="w-3.5 h-3.5 rounded-full border flex items-center justify-center shrink-0 transition-colors"
            :class="
              !isAllOpen ? 'border-foreground' : 'border-neutral-600 group-hover:border-neutral-500'
            "
          >
            <span v-if="!isAllOpen" class="w-1.5 h-1.5 rounded-full bg-foreground" />
          </span>
          <span
            class="text-xs"
            :class="
              !isAllOpen
                ? 'text-foreground font-medium'
                : 'text-muted-foreground group-hover:text-foreground'
            "
          >
            指定具体用户
          </span>
        </button>
      </div>

      <!-- User Checkbox List -->
      <div class="max-h-48 overflow-y-auto p-1.5 space-y-0.5">
        <div
          v-for="u in filteredUsers"
          :key="u.email"
          @click="toggleUser(u.email)"
          class="flex items-center gap-2 px-2 py-1.5 rounded hover:bg-neutral-900 cursor-pointer group transition-colors"
        >
          <div
            class="w-3.5 h-3.5 rounded border flex items-center justify-center shrink-0 transition-colors"
            :class="
              isUserSelected(u.email)
                ? 'bg-foreground border-foreground text-background'
                : 'border-neutral-600 bg-neutral-900 group-hover:border-neutral-500'
            "
          >
            <Check v-if="isUserSelected(u.email)" class="w-2.5 h-2.5 stroke-[3]" />
          </div>
          <span
            class="truncate font-mono text-[11px]"
            :class="
              isUserSelected(u.email)
                ? 'text-foreground font-medium'
                : 'text-muted-foreground group-hover:text-foreground'
            "
          >
            {{ u.email }}
          </span>
        </div>

        <div
          v-if="usersList.length > 0 && filteredUsers.length === 0"
          class="py-3 text-center text-muted-foreground font-mono text-[11px]"
        >
          无匹配用户
        </div>

        <div
          v-if="usersList.length === 0"
          class="py-3 text-center text-muted-foreground text-[11px]"
        >
          暂无用户，可在「用户与订阅」模块添加
        </div>
      </div>

      <!-- Quick Actions Footer -->
      <div
        v-if="usersList.length > 0"
        class="px-2.5 py-1.5 border-t border-border/60 flex items-center justify-between text-[10px] font-mono text-muted-foreground"
      >
        <button
          type="button"
          @click="selectAllUsers"
          class="hover:text-foreground transition-colors cursor-pointer"
        >
          全选
        </button>
        <button
          type="button"
          @click="clearUsers"
          class="hover:text-foreground transition-colors cursor-pointer"
        >
          清空 (恢复全员)
        </button>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { ref, computed, watch, nextTick } from 'vue'
import { ChevronDown, Search, Check } from 'lucide-vue-next'

const props = defineProps<{
  open: boolean
  allowedUsers?: string[]
  usersList: any[]
}>()

const emit = defineEmits<{
  (e: 'toggle'): void
  (e: 'update:allowedUsers', val: string[]): void
}>()

const userSearch = ref('')
const searchInputRef = ref<HTMLInputElement | null>(null)

const isAllOpen = computed(() => !props.allowedUsers || props.allowedUsers.length === 0)

const filteredUsers = computed(() => {
  const query = userSearch.value.trim().toLowerCase()
  if (!query) return props.usersList
  return props.usersList.filter((u: any) => (u.email || '').toLowerCase().includes(query))
})

watch(
  () => props.open,
  (isOpen) => {
    userSearch.value = ''
    if (isOpen) {
      nextTick(() => {
        searchInputRef.value?.focus()
      })
    }
  }
)

const isUserSelected = (email: string): boolean => {
  return Array.isArray(props.allowedUsers) && props.allowedUsers.includes(email)
}

const setMode = (mode: 'all' | 'specific') => {
  if (mode === 'all') {
    emit('update:allowedUsers', [])
  } else if (isAllOpen.value) {
    emit(
      'update:allowedUsers',
      props.usersList.map((u: any) => u.email)
    )
  }
}

const selectAllUsers = () => {
  emit(
    'update:allowedUsers',
    props.usersList.map((u: any) => u.email)
  )
}

const clearUsers = () => {
  emit('update:allowedUsers', [])
}

const toggleUser = (email: string) => {
  const current = Array.isArray(props.allowedUsers) ? [...props.allowedUsers] : []
  const idx = current.indexOf(email)
  if (idx > -1) {
    current.splice(idx, 1)
  } else {
    current.push(email)
  }
  emit('update:allowedUsers', current)
}
</script>
