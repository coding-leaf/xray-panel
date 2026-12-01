import { delay, getMockNodeRouting, parseMockNodeId, saveMockState } from '../state/storage'
import type { MockRequestContext } from '../state/types'

export function handleRoutingMock({
  url,
  cleanUrl,
  method,
  data,
  state,
}: MockRequestContext): Promise<any> | null {
  if (cleanUrl.endsWith('/routing') && method === 'GET') {
    const nodeId = parseMockNodeId(url)
    if (nodeId > 0) {
      const node = (state.nodes || []).find((n: any) => Number(n?.id) === nodeId)
      if (!node) return Promise.reject('节点不存在')
      return delay(getMockNodeRouting(node))
    }
    const routing =
      state.routing && typeof state.routing === 'object'
        ? {
            ...state.routing,
            domainStrategy: state.routing.domainStrategy || 'IPIfNonMatch',
            rules: Array.isArray(state.routing.rules) ? state.routing.rules : [],
          }
        : { domainStrategy: 'IPIfNonMatch', rules: [] }
    return delay(routing)
  }

  if (cleanUrl.endsWith('/routing') && (method === 'POST' || method === 'PUT')) {
    const nextRouting = {
      ...(data && typeof data === 'object' ? data : {}),
      domainStrategy: data?.domainStrategy || 'IPIfNonMatch',
      rules: Array.isArray(data?.rules) ? data.rules : [],
    }
    const nodeId = parseMockNodeId(url)
    if (nodeId > 0) {
      const node = (state.nodes || []).find((n: any) => Number(n?.id) === nodeId)
      if (!node) return Promise.reject('节点不存在')
      node.routingJson = JSON.stringify(nextRouting)
      node.updatedAt = new Date().toISOString()
      saveMockState(state)
      return delay({ success: true })
    }
    state.routing = nextRouting
    saveMockState(state)
    return delay({ success: true })
  }

  return null
}
