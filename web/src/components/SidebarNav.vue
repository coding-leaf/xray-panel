<template>
  <div class="flex flex-col justify-between h-full">
    <div class="flex-1 overflow-y-auto py-3">
      <div
        :class="
          mobile
            ? 'h-12 flex items-center justify-between px-4 border-b border-border mb-2'
            : 'h-10 flex items-center px-4 gap-2.5 mb-2'
        "
      >
        <div class="flex items-center" :class="mobile ? 'gap-2' : 'gap-2.5'">
          <div
            class="w-6 h-6 rounded-md bg-neutral-900 border border-border flex items-center justify-center text-foreground"
          >
            <Radio class="w-3.5 h-3.5 text-neutral-200" />
          </div>
          <div class="flex items-center gap-1.5">
            <span class="font-mono font-semibold tracking-tight text-xs text-foreground"
              >XRAY PANEL</span
            >
            <span
              class="text-[9px] font-mono px-1 py-0.2 bg-muted text-muted-foreground rounded border border-border/60"
              >{{ panelVersion }}</span
            >
          </div>
        </div>
        <slot name="header-action" />
      </div>

      <slot name="before-nav" />

      <nav
        :aria-label="mobile ? '移动端导航' : '主导航'"
        :class="mobile ? 'px-2 space-y-4 pb-6' : 'px-2 space-y-4'"
      >
        <div v-for="section in sections" :key="section.title" class="space-y-0.5">
          <div
            class="text-[10px] font-mono uppercase tracking-wider text-muted-foreground/60 px-2 py-1"
          >
            {{ section.title }}
          </div>
          <router-link
            v-for="item in section.items"
            :key="item.path"
            :to="item.path"
            @pointerenter="prefetchRoute(item.path)"
            @focusin="prefetchRoute(item.path)"
            @click="$emit('navigate')"
            class="flex items-center gap-2.5 px-2.5 rounded-md text-xs font-medium transition-colors"
            :class="[
              mobile ? 'py-2' : 'py-1.5',
              isNavItemActive(item.path)
                ? 'bg-muted text-foreground border border-border/60 shadow-xs'
                : 'text-muted-foreground hover:text-foreground hover:bg-muted/40 border border-transparent',
            ]"
          >
            <component
              :is="item.icon"
              class="w-3.5 h-3.5 shrink-0"
              :class="isNavItemActive(item.path) ? 'text-foreground' : 'text-muted-foreground'"
            />
            <span>{{ item.name }}</span>
          </router-link>
        </div>
      </nav>
    </div>

    <div class="border-t border-border bg-neutral-950" :class="mobile ? 'p-3' : 'p-2.5'">
      <button
        type="button"
        @click="$emit('logout')"
        class="w-full flex items-center justify-between px-2.5 py-1.5 rounded-md text-xs font-medium text-muted-foreground hover:text-rose-400 hover:bg-rose-500/10 transition-colors group border border-transparent hover:border-rose-500/20"
      >
        <span class="flex items-center gap-2">
          <LogOut class="w-3.5 h-3.5 group-hover:-translate-x-0.5 transition-transform" />
          <span>退出系统</span>
        </span>
        <span
          class="text-[10px] text-muted-foreground font-mono bg-muted/60 px-1.5 py-0.5 rounded border border-border/40"
          >{{ username }}</span
        >
      </button>
    </div>
  </div>
</template>

<script setup lang="ts">
import { LogOut, Radio } from 'lucide-vue-next'
import { prefetchRoute } from '../router/prefetch'

export interface SidebarNavItem {
  name: string
  path: string
  icon: any
  shortName?: string
}

export interface SidebarNavSection {
  title: string
  items: SidebarNavItem[]
}

withDefaults(
  defineProps<{
    sections: SidebarNavSection[]
    panelVersion: string
    username: string
    isNavItemActive: (path: string) => boolean
    mobile?: boolean
  }>(),
  {
    mobile: false,
  }
)

defineEmits<{
  (e: 'navigate'): void
  (e: 'logout'): void
}>()
</script>
