<template>
  <!-- Global Toast & Confirm Containers -->
  <ToastContainer />
  <ConfirmDialog />

  <div v-if="isBlankLayout" class="min-h-screen bg-background">
    <ErrorBoundary>
      <router-view />
    </ErrorBoundary>
  </div>

  <div
    v-else
    class="min-h-screen flex bg-background text-foreground font-sans selection:bg-neutral-800 selection:text-neutral-200"
  >
    <!-- Compact Desktop Sidebar (Vercel / Linear Style) -->
    <aside class="w-56 bg-neutral-950 border-r border-border hidden md:flex flex-col shrink-0 z-20">
      <SidebarNav
        :sections="navSections"
        :panel-version="panelVersion"
        :username="username"
        :is-nav-item-active="isNavItemActive"
        @logout="logout"
      />
    </aside>

    <!-- Mobile Drawer -->
    <div v-if="isMobileDrawerOpen" class="fixed inset-0 z-50 md:hidden flex">
      <!-- Backdrop -->
      <div
        @click="isMobileDrawerOpen = false"
        class="fixed inset-0 bg-black/70 transition-opacity"
      ></div>

      <!-- Drawer Content -->
      <div
        class="relative w-72 max-w-xs bg-neutral-950 border-r border-border h-full z-10 shadow-2xl"
      >
        <SidebarNav
          mobile
          :sections="navSections"
          :panel-version="panelVersion"
          :username="username"
          :is-nav-item-active="isNavItemActive"
          @navigate="isMobileDrawerOpen = false"
          @logout="logout"
        >
          <template #header-action>
            <button
              type="button"
              aria-label="关闭导航菜单"
              @click="isMobileDrawerOpen = false"
              class="p-1 rounded-md text-muted-foreground hover:text-foreground hover:bg-muted"
            >
              <X class="w-4 h-4" />
            </button>
          </template>
          <template #before-nav>
            <div class="px-3 py-2">
              <div
                class="flex items-center justify-between gap-2 px-2.5 py-1.5 rounded-md border text-xs font-mono"
                :class="statusPill.pillClass"
                :title="statusPill.title"
              >
                <div class="flex items-center gap-1.5 min-w-0">
                  <span
                    class="w-1.5 h-1.5 rounded-full shrink-0"
                    :class="statusPill.dotClass"
                  ></span>
                  <span class="text-[11px] truncate">{{ statusPill.drawerLabel }}</span>
                </div>
                <button
                  type="button"
                  @click="restartCore"
                  :disabled="restarting"
                  title="重启本机 Master Xray 核心"
                  class="px-2 py-0.5 rounded bg-neutral-800 text-neutral-300 hover:text-white text-[10px] border border-border shrink-0 disabled:opacity-50 disabled:cursor-not-allowed"
                >
                  {{ restarting ? '...' : '重启' }}
                </button>
              </div>
            </div>
          </template>
        </SidebarNav>
      </div>
    </div>

    <!-- Main Shell Area -->
    <div class="flex-1 flex flex-col min-w-0 overflow-hidden">
      <!-- Desktop Top Console Bar -->
      <header
        class="h-12 bg-neutral-950 border-b border-border hidden md:flex items-center justify-between gap-4 px-6 z-10 shrink-0"
      >
        <!-- Breadcrumb -->
        <div class="flex items-center gap-2 min-w-0">
          <span class="text-[11px] text-muted-foreground font-mono shrink-0">{{
            currentSectionTitle
          }}</span>
          <span class="text-neutral-600 text-xs shrink-0">/</span>
          <span class="text-xs font-medium text-foreground truncate">{{ currentViewName }}</span>
        </div>

        <!-- Global Status Pill & Quick Controls -->
        <div class="flex items-center gap-2.5 shrink-0">
          <!-- Mock Demo Indicator -->
          <div
            v-if="isMock"
            class="flex items-center gap-1.5 bg-amber-500/10 border border-amber-500/20 px-2 py-0.5 rounded-md text-amber-300 text-[11px] font-mono"
          >
            <span class="w-1.5 h-1.5 rounded-full bg-amber-400 animate-pulse"></span>
            <span>DEMO</span>
            <button
              type="button"
              @click="handleResetDemo"
              class="ml-1 px-1.5 py-0.2 rounded bg-amber-500/20 hover:bg-amber-500/30 text-[10px] text-amber-200 transition-colors border border-amber-500/30"
              title="重置演示状态"
            >
              重置
            </button>
          </div>

          <!-- Master Core Status Badge -->
          <div
            class="flex items-center gap-1.5 px-2.5 py-1 rounded-md border text-[11px] font-mono transition-colors"
            :class="statusPill.pillClass"
            :title="statusPill.title"
          >
            <span class="w-1.5 h-1.5 rounded-full" :class="statusPill.dotClass"></span>
            <span>{{ statusPill.desktopLabel }}</span>
          </div>

          <!-- Quick Refresh Button -->
          <button
            type="button"
            aria-label="刷新数据"
            @click="triggerGlobalRefresh"
            :disabled="refreshing"
            class="h-7 w-7 rounded-md bg-muted/50 hover:bg-muted text-muted-foreground hover:text-foreground border border-border/60 flex items-center justify-center transition-colors"
            title="刷新数据"
          >
            <RefreshCw class="w-3.5 h-3.5" :class="{ 'animate-spin': refreshing }" />
          </button>

          <!-- Quick Restart Core -->
          <button
            type="button"
            @click="restartCore"
            :disabled="restarting"
            class="h-7 px-2.5 rounded-md bg-muted/60 hover:bg-muted text-muted-foreground hover:text-foreground border border-border/80 text-[11px] font-mono flex items-center gap-1.5 transition-colors disabled:opacity-50 disabled:cursor-not-allowed"
            title="重启本机 Master Xray 核心"
          >
            <Zap class="w-3 h-3 text-amber-400" />
            <span>{{ restarting ? '重启中...' : '重启核心' }}</span>
          </button>
        </div>
      </header>

      <!-- Mobile Top Navbar -->
      <header
        class="h-12 md:hidden bg-neutral-950 border-b border-border flex items-center justify-between gap-2 px-3.5 z-10 shrink-0"
      >
        <div class="flex items-center gap-2 min-w-0">
          <button
            type="button"
            aria-label="展开导航菜单"
            @click="isMobileDrawerOpen = true"
            class="p-1.5 rounded-md bg-muted text-muted-foreground hover:text-foreground border border-border shrink-0"
            title="展开导航菜单"
          >
            <Menu class="w-4 h-4" />
          </button>
          <span class="font-medium text-xs text-foreground truncate">{{ currentViewName }}</span>
        </div>

        <div class="flex items-center gap-1.5 shrink-0">
          <div
            class="flex items-center gap-1 px-2 py-0.5 rounded-md border text-[10px] font-mono"
            :class="statusPill.pillClass"
            :title="statusPill.title"
          >
            <span class="w-1.5 h-1.5 rounded-full" :class="statusPill.dotClass"></span>
            <span>{{ statusPill.mobileLabel }}</span>
          </div>

          <button
            type="button"
            aria-label="重启核心"
            @click="restartCore"
            :disabled="restarting"
            class="p-1.5 rounded-md bg-muted text-muted-foreground border border-border text-xs disabled:opacity-50 disabled:cursor-not-allowed"
            title="重启本机 Master Xray 核心"
          >
            <Zap class="w-3.5 h-3.5" :class="{ 'animate-spin': restarting }" />
          </button>

          <button
            type="button"
            aria-label="刷新"
            @click="triggerGlobalRefresh"
            :disabled="refreshing"
            class="p-1.5 rounded-md bg-muted text-muted-foreground border border-border text-xs"
            title="刷新"
          >
            <RefreshCw class="w-3.5 h-3.5" :class="{ 'animate-spin': refreshing }" />
          </button>
        </div>
      </header>

      <!-- Mobile Bottom Navigation Bar (4 high-frequency items) -->
      <nav
        aria-label="快捷导航"
        class="md:hidden fixed bottom-0 left-0 right-0 h-12 pb-[env(safe-area-inset-bottom)] box-content bg-neutral-950/95 border-t border-border flex items-center justify-around px-2 z-40"
      >
        <router-link
          v-for="item in mobileNavItems"
          :key="item.path"
          :to="item.path"
          @pointerenter="prefetchRoute(item.path)"
          @focusin="prefetchRoute(item.path)"
          class="flex flex-col items-center justify-center gap-0.5 text-[10px] font-medium transition-colors px-3 py-1 rounded-md"
          :class="
            isNavItemActive(item.path)
              ? 'text-foreground font-semibold bg-muted'
              : 'text-muted-foreground hover:text-foreground'
          "
        >
          <component :is="item.icon" class="w-3.5 h-3.5" />
          <span>{{ item.shortName || item.name }}</span>
        </router-link>
      </nav>

      <!-- Main Router Content View Area (zero-delay switch + controlled KeepAlive for primary views) -->
      <main class="flex-1 overflow-y-auto p-4 sm:p-6 lg:p-7 pb-20 md:pb-8 min-w-0">
        <ErrorBoundary>
          <router-view v-slot="{ Component, route: viewRoute }">
            <keep-alive :key="keepAliveResetKey" :include="KEEP_ALIVE_VIEWS" :max="6">
              <component :is="Component" :key="viewRoute.path" />
            </keep-alive>
          </router-view>
        </ErrorBoundary>
      </main>
    </div>
  </div>
</template>

<script setup lang="ts">
import { ref, computed, watch, onMounted, onUnmounted } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import {
  LayoutDashboard,
  Radio,
  Users,
  Settings,
  Zap,
  RefreshCw,
  Menu,
  X,
  Network,
  Server,
} from 'lucide-vue-next'
import ToastContainer from './components/ToastContainer.vue'
import ConfirmDialog from './components/ConfirmDialog.vue'
import ErrorBoundary from './components/ErrorBoundary.vue'
import SidebarNav, {
  type SidebarNavItem,
  type SidebarNavSection,
} from './components/SidebarNav.vue'
import { toast } from './utils/toast'
import api, { getServiceStatus, restartService } from './api'
import { useActiveNode } from './composables/useActiveNode'
import { runAsyncAction, runConfirmedAction } from './composables/useConfirmedAction'
import { clearMasterDashboardCache } from './composables/useMasterDashboard'
import { useVisibilityPoll } from './composables/useVisibilityPoll'
import { isMockMode } from './mock/env'
import { prefetchRoute, scheduleIdleRoutePrefetch } from './router/prefetch'

const KEEP_ALIVE_VIEWS = [
  'DashboardView',
  'NodesView',
  'InboundsView',
  'UsersView',
  'TopologyView',
  'SettingsView',
]
const keepAliveResetKey = ref(0)

const route = useRoute()
const router = useRouter()

const { nodesList, loadNodes, refreshNodesNow } = useActiveNode()

const hasToken = ref<boolean>(
  typeof window !== 'undefined' && Boolean(localStorage.getItem('token'))
)
const username = ref<string>(
  typeof window !== 'undefined' ? localStorage.getItem('username') || 'admin' : 'admin'
)

const syncAuthFromStorage = () => {
  if (typeof window === 'undefined') return
  hasToken.value = Boolean(localStorage.getItem('token'))
  username.value = localStorage.getItem('username') || 'admin'
}

const statusPill = computed(() => {
  const active = coreStatus.value.active
  return {
    pillClass: active
      ? 'bg-emerald-500/10 border-emerald-500/20 text-emerald-400'
      : 'bg-rose-500/10 border-rose-500/20 text-rose-400',
    dotClass: active ? 'bg-emerald-400 pulse-green' : 'bg-rose-500 animate-pulse',
    desktopLabel: active
      ? coreStatus.value.version
        ? `Master ${coreStatus.value.version}`
        : 'Master 运行中'
      : 'Master 已停止',
    mobileLabel: active ? '运行中' : '停止',
    drawerLabel: active ? 'Master 核心运行中' : 'Master 核心已停止',
    title: active ? '本机 Master Xray 核心运行中' : '本机 Master Xray 核心已停止',
  }
})

const isMock = computed(() => isMockMode())
const handleResetDemo = () =>
  runConfirmedAction({
    title: '重置演示数据',
    message: '确认将演示数据重置为初始状态吗？',
    confirmText: '确认重置',
    variant: 'warning',
    action: async () => {
      const { resetMockState } = await import('./mock')
      resetMockState()
    },
    successMessage: '已恢复初始状态',
    errorPrefix: '重置演示数据失败',
    onSuccess: () => {
      window.location.reload()
    },
  })

const isBlankLayout = computed(() => {
  const p = route.path || (typeof window !== 'undefined' ? window.location.pathname : '')
  return (
    ['/login', '/portal'].includes(p) ||
    p.startsWith('/portal') ||
    p.startsWith('/login') ||
    route.meta?.layout === 'blank'
  )
})
const isAuthenticated = computed(() => !isBlankLayout.value && hasToken.value)

const isMobileDrawerOpen = ref(false)
const refreshing = ref(false)
const restarting = ref(false)

const navSections: SidebarNavSection[] = [
  {
    title: '总览与节点',
    items: [
      { name: '运行监控', path: '/', icon: LayoutDashboard, shortName: '监控' },
      { name: '节点工作台', path: '/nodes', icon: Server, shortName: '节点' },
      { name: '入站总览', path: '/inbounds', icon: Radio, shortName: '入站' },
    ],
  },
  {
    title: '用户与策略',
    items: [
      { name: '用户与订阅', path: '/users', icon: Users, shortName: '用户' },
      { name: '线路与拓扑', path: '/topology', icon: Network, shortName: '拓扑' },
    ],
  },
  {
    title: '系统',
    items: [{ name: '系统与审计', path: '/settings', icon: Settings, shortName: '设置' }],
  },
]

const allNavItems = computed(() => navSections.flatMap((s) => s.items))

const mobileNavItems: SidebarNavItem[] = [
  navSections[0].items[0], // 监控 (/)
  navSections[0].items[1], // 节点 (/nodes)
  navSections[0].items[2], // 入站 (/inbounds)
  navSections[1].items[0], // 用户 (/users)
]

const isNavItemActive = (path: string) => {
  if (path === '/nodes') {
    return route.path === '/nodes' || route.path.startsWith('/nodes/')
  }
  return route.path === path
}

const currentSectionTitle = computed(() => {
  for (const s of navSections) {
    if (s.items.some((i) => isNavItemActive(i.path))) {
      return s.title
    }
  }
  return 'PANEL'
})

const currentViewName = computed(() => {
  if (route.path.startsWith('/nodes/')) {
    const rawId = Array.isArray(route.params.id) ? route.params.id[0] : route.params.id
    const id = Number(rawId)
    if (Number.isInteger(id) && id === 0) {
      return '节点工作台 · 本机 Master'
    }
    if (Number.isInteger(id) && id > 0) {
      const node = nodesList.value.find((n) => n.id === id)
      return node ? `节点工作台 · ${node.name}` : `节点工作台 · #${id}`
    }
    return '节点工作台'
  }
  const cur = allNavItems.value.find((n) => isNavItemActive(n.path))
  return cur ? cur.name : '控制面板'
})

const fallbackVersion = (import.meta as any).env?.VITE_APP_VERSION || 'v2.11.1'
const panelVersion = computed(() => coreStatus.value.panelVersion || fallbackVersion)

const coreStatus = ref<{
  active: boolean
  version?: string
  panelVersion?: string
}>({
  active: true,
  version: '',
  panelVersion: '',
})
let refreshToastTimer: ReturnType<typeof setTimeout> | null = null
let hasInitialCoreStatus = false

const fetchCoreStatus = async () => {
  if (isBlankLayout.value) return
  try {
    const res = await getServiceStatus()
    if (res) {
      hasInitialCoreStatus = true
      coreStatus.value = {
        active: !!res.active,
        version: res.version || '',
        panelVersion: res.panelVersion || coreStatus.value.panelVersion,
      }
    }
  } catch {
    coreStatus.value.active = false
  }
}

const coreStatusPoll = useVisibilityPoll(
  async (fromTimer) => {
    // Dashboard 页面已有 4s /dashboard 轮询，跳过重叠的周期性 /service/status 轮询
    if (fromTimer && route.path === '/' && hasInitialCoreStatus) return
    await fetchCoreStatus()
  },
  {
    intervalMs: 6000,
    canRun: () => !isBlankLayout.value,
    keepAlive: false,
  }
)

const triggerGlobalRefresh = () => {
  refreshing.value = true
  api.invalidateCache()
  void coreStatusPoll.triggerNow()
  if (isAuthenticated.value) {
    refreshNodesNow()
  }
  if (refreshToastTimer) {
    clearTimeout(refreshToastTimer)
  }
  refreshToastTimer = setTimeout(() => {
    refreshToastTimer = null
    refreshing.value = false
    toast.info('面板数据已同步')
  }, 400)
}

const restartCore = () =>
  runAsyncAction({
    loading: restarting,
    action: restartService,
    successMessage: 'Xray 核心已重启',
    errorPrefix: '重启失败',
    onSuccess: fetchCoreStatus,
  })

watch(isBlankLayout, (blank, wasBlank) => {
  if (blank === wasBlank) return
  syncAuthFromStorage()
  if (!blank && hasToken.value) {
    if (nodesList.value.length === 0) {
      loadNodes()
    }
    void coreStatusPoll.triggerNow()
    scheduleIdleRoutePrefetch(route.path)
  }
})

watch(
  () => route.path,
  (newPath, oldPath) => {
    if (oldPath === '/' && newPath !== '/' && !isBlankLayout.value && !document.hidden) {
      void coreStatusPoll.triggerNow()
    }
  }
)

onMounted(() => {
  syncAuthFromStorage()
  if (!isBlankLayout.value && hasToken.value) {
    loadNodes()
    scheduleIdleRoutePrefetch(route.path)
  }
  coreStatusPoll.start({ immediate: true })
  window.addEventListener('storage', syncAuthFromStorage)
})

onUnmounted(() => {
  if (refreshToastTimer) {
    clearTimeout(refreshToastTimer)
    refreshToastTimer = null
  }
  window.removeEventListener('storage', syncAuthFromStorage)
})

const logout = () => {
  api.invalidateCache()
  clearMasterDashboardCache()
  keepAliveResetKey.value += 1
  localStorage.removeItem('token')
  localStorage.removeItem('username')
  hasToken.value = false
  toast.info('已安全退出系统')
  router.push('/login')
}
</script>
