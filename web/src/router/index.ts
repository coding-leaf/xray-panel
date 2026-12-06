import {
  createRouter,
  createWebHistory,
  type RouteLocationNormalized,
  type RouteRecordRaw,
} from 'vue-router'
import { isMockMode } from '../mock/env'
import { isChunkLoadError } from '../utils/asyncComponent'
import { getErrorMessage } from '../utils/error'
import { toast } from '../utils/toast'
import {
  loadDashboardView,
  loadInboundsView,
  loadLoginView,
  loadNodesView,
  loadNodeWorkbenchView,
  loadPortalClaimView,
  loadSettingsView,
  loadTopologyView,
  loadUsersView,
} from './prefetch'

const LoginView = loadLoginView
const PortalClaimView = loadPortalClaimView
const DashboardView = loadDashboardView
const NodesView = loadNodesView
const NodeWorkbenchView = loadNodeWorkbenchView
const InboundsView = loadInboundsView
const UsersView = loadUsersView
const TopologyView = loadTopologyView
const SettingsView = loadSettingsView

const redirectToWorkbenchTab = (tab: string) => (to: RouteLocationNormalized) => {
  const rawId = Array.isArray(to.query.nodeId) ? to.query.nodeId[0] : to.query.nodeId
  const parsed =
    rawId !== undefined && rawId !== null && /^\d+$/.test(String(rawId).trim())
      ? String(rawId).trim()
      : '0'
  const restQuery = { ...to.query }
  delete restQuery.nodeId
  return { path: `/nodes/${parsed}`, query: { ...restQuery, tab } }
}

const routes: RouteRecordRaw[] = [
  { path: '/login', component: LoginView, meta: { layout: 'blank' } },
  { path: '/portal', component: PortalClaimView, meta: { layout: 'blank' } },
  { path: '/', component: DashboardView, meta: { requiresAuth: true } },
  { path: '/nodes', component: NodesView, meta: { requiresAuth: true } },
  { path: '/nodes/:id', component: NodeWorkbenchView, meta: { requiresAuth: true } },
  { path: '/inbounds', component: InboundsView, meta: { requiresAuth: true } },
  { path: '/users', component: UsersView, meta: { requiresAuth: true } },
  { path: '/topology', component: TopologyView, meta: { requiresAuth: true } },
  { path: '/settings', component: SettingsView, meta: { requiresAuth: true } },
  { path: '/outbounds', redirect: redirectToWorkbenchTab('outbounds') },
  { path: '/routing', redirect: redirectToWorkbenchTab('routing') },
  { path: '/dns', redirect: redirectToWorkbenchTab('dns') },
  { path: '/config', redirect: redirectToWorkbenchTab('config') },
  {
    path: '/logs',
    redirect: (to) => {
      const rawType = Array.isArray(to.query.type) ? to.query.type[0] : to.query.type
      if (rawType === 'audit') {
        const restQuery = { ...to.query }
        delete restQuery.type
        delete restQuery.nodeId
        return { path: '/settings', query: { ...restQuery, tab: 'audit' } }
      }
      return redirectToWorkbenchTab('logs')(to)
    },
  },
  { path: '/:pathMatch(.*)*', redirect: '/' },
]

const router = createRouter({
  history: createWebHistory((import.meta as any).env?.BASE_URL || '/'),
  routes,
})

router.beforeEach((to, _from, next) => {
  if (isMockMode() && !localStorage.getItem('token')) {
    localStorage.setItem('token', 'demo-mock-jwt-token')
  }
  const token = localStorage.getItem('token')
  if (to.meta.requiresAuth && !token) {
    next('/login')
  } else if (to.path === '/login' && token && !isMockMode()) {
    next('/')
  } else {
    next()
  }
})

router.afterEach((to) => {
  if (to.path === '/portal') {
    document.title = '分布式网管接入点'
  } else if (to.path === '/login') {
    document.title = '系统登录 - System Management Console'
  } else {
    document.title = 'System Management Console'
  }
})

const CHUNK_RELOAD_WINDOW_MS = 15_000

router.onError((err, to) => {
  const targetPath = to?.fullPath || window.location.pathname

  if (isChunkLoadError(err)) {
    console.error('[Router Chunk Error]', { targetPath, error: err })
    const storageKey = `xray-panel:chunk-reload:${targetPath}`
    const now = Date.now()
    let lastAttempt = 0
    try {
      lastAttempt = Number(sessionStorage.getItem(storageKey) || '0')
    } catch {
      // Ignore storage access failures in restricted environments
    }

    if (!Number.isFinite(lastAttempt) || now - lastAttempt > CHUNK_RELOAD_WINDOW_MS) {
      try {
        sessionStorage.setItem(storageKey, String(now))
      } catch {
        // Ignore storage write failures
      }
      const targetHref = to ? router.resolve(to).href : ''
      const currentHref = `${window.location.pathname}${window.location.search}${window.location.hash}`
      if (targetHref && targetHref !== currentHref) {
        window.location.assign(targetHref)
      } else {
        window.location.reload()
      }
      return
    }

    toast.error('页面资源已更新，请刷新浏览器后重试')
    return
  }

  console.error('[Router Error]', { targetPath, error: err })
  toast.error(`页面跳转失败：${getErrorMessage(err, '请稍后重试')}`)
})

export default router
