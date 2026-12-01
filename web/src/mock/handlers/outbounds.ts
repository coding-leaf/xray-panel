import { delay, getMockNodeOutbounds, parseMockNodeId, saveMockState } from '../state/storage'
import type { MockRequestContext } from '../state/types'

export function handleOutboundsMock({
  url,
  cleanUrl,
  method,
  data,
  state,
}: MockRequestContext): Promise<any> | null {
  if (cleanUrl.endsWith('/outbounds') && method === 'GET') {
    const nodeId = parseMockNodeId(url)
    if (nodeId > 0) {
      const node = (state.nodes || []).find((n: any) => Number(n?.id) === nodeId)
      if (!node) return Promise.reject('节点不存在')
      return delay(getMockNodeOutbounds(node))
    }
    return delay(state.outbounds)
  }

  if (cleanUrl.endsWith('/outbounds') && method === 'POST') {
    const nodeId = parseMockNodeId(url)
    if (nodeId > 0) {
      const node = (state.nodes || []).find((n: any) => Number(n?.id) === nodeId)
      if (!node) return Promise.reject('节点不存在')
      const list = getMockNodeOutbounds(node)
      const idx = list.findIndex((o) => o.tag === data.tag)
      if (idx !== -1) {
        list[idx] = { ...list[idx], ...data }
      } else {
        list.push(data)
      }
      node.outboundsJson = JSON.stringify(list)
      node.updatedAt = new Date().toISOString()
      saveMockState(state)
      return delay(data)
    }
    const idx = state.outbounds.findIndex((o) => o.tag === data.tag)
    if (idx !== -1) {
      state.outbounds[idx] = { ...state.outbounds[idx], ...data }
    } else {
      state.outbounds.push(data)
    }
    saveMockState(state)
    return delay(data)
  }

  const outboundTagMatch = cleanUrl.match(/\/outbounds\/([^/]+)$/)
  if (outboundTagMatch && method === 'DELETE') {
    const tag = decodeURIComponent(outboundTagMatch[1])
    const nodeId = parseMockNodeId(url)
    if (nodeId > 0) {
      const node = (state.nodes || []).find((n: any) => Number(n?.id) === nodeId)
      if (!node) return Promise.reject('节点不存在')
      const list = getMockNodeOutbounds(node).filter((o) => o.tag !== tag)
      node.outboundsJson = JSON.stringify(list)
      node.updatedAt = new Date().toISOString()
      saveMockState(state)
      return delay({ success: true })
    }
    state.outbounds = state.outbounds.filter((o) => o.tag !== tag)
    saveMockState(state)
    return delay({ success: true })
  }

  return null
}
