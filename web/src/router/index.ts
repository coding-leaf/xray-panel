import {
  createRouter,
  createWebHistory,
  type RouteLocationNormalized,
  type RouteRecordRaw,
} from 'vue-router'
import { isMockMode } from '../mock/env'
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

export default router
