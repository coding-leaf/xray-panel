import {
  delay,
  findMockNodeOrThrow,
  getMockNodeRouting,
  parseMockNodeId,
  saveAndDelay,
} from '../state/storage'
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
      return delay(getMockNodeRouting(findMockNodeOrThrow(state, nodeId)))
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
      const node = findMockNodeOrThrow(state, nodeId)
      node.routingJson = JSON.stringify(nextRouting)
      node.updatedAt = new Date().toISOString()
    } else {
      state.routing = nextRouting
    }
    return saveAndDelay(state, { message: 'routing saved' })
  }

  return null
}
