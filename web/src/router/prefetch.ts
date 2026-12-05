type LoaderFn = () => Promise<unknown>

const inflightLoaders = new Map<string, Promise<unknown>>()

const memoizeLoader = (key: string, loader: LoaderFn): LoaderFn => {
  return () => {
    const existing = inflightLoaders.get(key)
    if (existing) return existing
    const promise = loader().catch((err) => {
      inflightLoaders.delete(key)
      throw err
    })
    inflightLoaders.set(key, promise)
    return promise
  }
}

export const loadLoginView = memoizeLoader('LoginView', () => import('../views/LoginView.vue'))
export const loadPortalClaimView = memoizeLoader(
  'PortalClaimView',
  () => import('../views/PortalClaimView.vue')
)
export const loadDashboardView = memoizeLoader(
  'DashboardView',
  () => import('../views/DashboardView.vue')
)
export const loadNodesView = memoizeLoader('NodesView', () => import('../views/NodesView.vue'))
export const loadNodeWorkbenchView = memoizeLoader(
  'NodeWorkbenchView',
  () => import('../views/NodeWorkbenchView.vue')
)
export const loadInboundsView = memoizeLoader(
  'InboundsView',
  () => import('../views/InboundsView.vue')
)
export const loadUsersView = memoizeLoader('UsersView', () => import('../views/UsersView.vue'))
export const loadTopologyView = memoizeLoader(
  'TopologyView',
  () => import('../views/TopologyView.vue')
)
export const loadSettingsView = memoizeLoader(
  'SettingsView',
  () => import('../views/SettingsView.vue')
)

export const loadOutboundsView = memoizeLoader(
  'OutboundsView',
  () => import('../views/OutboundsView.vue')
)
export const loadRoutingView = memoizeLoader(
  'RoutingView',
  () => import('../views/RoutingView.vue')
)
export const loadDNSView = memoizeLoader('DNSView', () => import('../views/DNSView.vue'))
export const loadConfigView = memoizeLoader('ConfigView', () => import('../views/ConfigView.vue'))
export const loadLogsView = memoizeLoader('LogsView', () => import('../views/LogsView.vue'))

const ROUTE_PREFETCHERS: Record<string, LoaderFn> = {
  '/': loadDashboardView,
  '/nodes': loadNodesView,
  '/inbounds': loadInboundsView,
  '/users': loadUsersView,
  '/topology': loadTopologyView,
  '/settings': loadSettingsView,
}

const WORKBENCH_TAB_PREFETCHERS: Record<string, LoaderFn> = {
  inbounds: loadInboundsView,
  outbounds: loadOutboundsView,
  routing: loadRoutingView,
  dns: loadDNSView,
  config: loadConfigView,
  logs: loadLogsView,
}

export const prefetchRoute = (path: string) => {
  if (!path) return
  if (path.startsWith('/nodes/')) {
    void loadNodeWorkbenchView().catch(() => {})
    return
  }
  const loader = ROUTE_PREFETCHERS[path]
  if (loader) {
    void loader().catch(() => {})
  }
}

export const prefetchWorkbenchTab = (tab: string) => {
  const loader = WORKBENCH_TAB_PREFETCHERS[tab]
  if (loader) {
    void loader().catch(() => {})
  }
}

const isConstrainedNetwork = (): boolean => {
  if (typeof navigator === 'undefined') return false
  const conn = (navigator as any).connection
  if (!conn) return false
  if (conn.saveData) return true
  const eff = String(conn.effectiveType || '').toLowerCase()
  return eff === 'slow-2g' || eff === '2g'
}

let idlePrefetchScheduled = false

export const scheduleIdleRoutePrefetch = (currentPath: string) => {
  if (idlePrefetchScheduled || typeof window === 'undefined' || isConstrainedNetwork()) {
    return
  }
  idlePrefetchScheduled = true

  const targets = ['/', '/nodes', '/inbounds', '/users', '/topology', '/settings'].filter(
    (p) => p !== currentPath
  )
  let index = 0

  const scheduleNext = (cb: () => void) => {
    const ric = (window as any).requestIdleCallback
    if (typeof ric === 'function') {
      ric(cb, { timeout: 2500 })
    } else {
      window.setTimeout(cb, 350)
    }
  }

  const pump = () => {
    if (typeof document !== 'undefined' && document.hidden) {
      window.setTimeout(pump, 1500)
      return
    }
    if (index >= targets.length) return
    const target = targets[index++]
    prefetchRoute(target)
    if (index < targets.length) {
      scheduleNext(pump)
    }
  }

  window.setTimeout(() => scheduleNext(pump), 800)
}
