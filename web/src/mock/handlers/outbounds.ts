import {
  delay,
  findMockNodeOrThrow,
  getMockNodeOutbounds,
  parseMockNodeId,
  saveAndDelay,
} from '../state/storage'
import type { MockRequestContext } from '../state/types'

function upsertOutbound(list: any[], item: any) {
  const idx = list.findIndex((o) => o.tag === item.tag)
  if (idx !== -1) {
    list[idx] = { ...list[idx], ...item }
  } else {
    list.push(item)
  }
}

export function handleOutboundsMock({
  url,
  cleanUrl,
  method,
  data,
  state,
}: MockRequestContext): Promise<any> | null {
  if (cleanUrl.endsWith('/outbounds') && method === 'GET') {
    const nodeId = parseMockNodeId(url)
    return delay(
      nodeId > 0 ? getMockNodeOutbounds(findMockNodeOrThrow(state, nodeId)) : state.outbounds
    )
  }

  if (cleanUrl.endsWith('/outbounds') && method === 'POST') {
    const nodeId = parseMockNodeId(url)
    if (nodeId > 0) {
      const node = findMockNodeOrThrow(state, nodeId)
      const list = getMockNodeOutbounds(node)
      upsertOutbound(list, data)
      node.outboundsJson = JSON.stringify(list)
      node.updatedAt = new Date().toISOString()
    } else {
      upsertOutbound(state.outbounds, data)
    }
    return saveAndDelay(state, data)
  }

  const outboundTagMatch = cleanUrl.match(/\/outbounds\/([^/]+)$/)
  if (outboundTagMatch && method === 'DELETE') {
    const tag = decodeURIComponent(outboundTagMatch[1])
    const nodeId = parseMockNodeId(url)
    if (nodeId > 0) {
      const node = findMockNodeOrThrow(state, nodeId)
      node.outboundsJson = JSON.stringify(getMockNodeOutbounds(node).filter((o) => o.tag !== tag))
      node.updatedAt = new Date().toISOString()
    } else {
      state.outbounds = state.outbounds.filter((o) => o.tag !== tag)
    }
    return saveAndDelay(state, { message: 'outbound deleted' })
  }

  return null
}
