import { delay, getMockNodeDNS, parseMockNodeId, saveMockState } from '../state/storage'
import type { MockRequestContext } from '../state/types'

export function handleConfigMock({
  url,
  cleanUrl,
  method,
  data,
  state,
}: MockRequestContext): Promise<any> | null {
  if (cleanUrl.endsWith('/dns') && method === 'GET') {
    const nodeId = parseMockNodeId(url)
    if (nodeId > 0) {
      const node = (state.nodes || []).find((n: any) => Number(n?.id) === nodeId)
      if (!node) return Promise.reject('节点不存在')
      return delay(getMockNodeDNS(node))
    }
    return delay(state.dns)
  }

  if (cleanUrl.endsWith('/dns') && (method === 'POST' || method === 'PUT')) {
    const nodeId = parseMockNodeId(url)
    if (nodeId > 0) {
      const node = (state.nodes || []).find((n: any) => Number(n?.id) === nodeId)
      if (!node) return Promise.reject('节点不存在')
      node.dnsJson = JSON.stringify(data || {})
      node.updatedAt = new Date().toISOString()
      saveMockState(state)
      return delay({ success: true })
    }
    state.dns = data
    saveMockState(state)
    return delay({ success: true })
  }

  if (cleanUrl.endsWith('/config/raw') && method === 'GET') {
    const nodeId = parseMockNodeId(url)
    if (nodeId > 0) {
      const nodeInbounds = (state.inbounds || []).filter(
        (ib: any) => Number(ib.nodeId || 0) === nodeId
      )
      return delay({
        readOnly: true,
        nodeId,
        raw: JSON.stringify(
          {
            log: { loglevel: 'warning' },
            inbounds: nodeInbounds.length ? nodeInbounds : state.inbounds.slice(0, 1),
            outbounds: state.outbounds,
            routing: state.routing,
            dns: state.dns,
          },
          null,
          2
        ),
      })
    }
    return delay({
      raw: JSON.stringify(
        {
          inbounds: state.inbounds,
          outbounds: state.outbounds,
          routing: state.routing,
          dns: state.dns,
        },
        null,
        2
      ),
    })
  }

  if (cleanUrl.endsWith('/config/snapshots') && method === 'GET') {
    return delay(state.snapshots || [])
  }

  const rollbackMatch = cleanUrl.match(/\/config\/snapshots\/(\d+)\/rollback$/)
  if (rollbackMatch && method === 'POST') {
    const id = parseInt(rollbackMatch[1], 10)
    const snap = (state.snapshots || []).find((s: any) => s.id === id)
    if (snap && snap.content) {
      try {
        const parsed = JSON.parse(snap.content)
        if (parsed.inbounds) state.inbounds = parsed.inbounds
        if (parsed.outbounds) state.outbounds = parsed.outbounds
        if (parsed.routing) state.routing = parsed.routing
        if (parsed.dns) state.dns = parsed.dns
        saveMockState(state)
      } catch {
        /* ignore */
      }
    }
    return delay({ success: true })
  }

  if (cleanUrl.endsWith('/config/validate') && method === 'POST') {
    try {
      if (typeof data === 'string') JSON.parse(data)
      return delay({
        valid: true,
        message: 'Official Xray-core 26.x syntax pre-check 100% passed.',
      })
    } catch (e: any) {
      return delay({ valid: false, message: 'JSON 语法错误：' + (e?.message || 'Invalid syntax') })
    }
  }

  if (cleanUrl.endsWith('/config/save') && method === 'POST') {
    try {
      const parsed = typeof data === 'string' ? JSON.parse(data) : data
      if (parsed.inbounds) state.inbounds = parsed.inbounds
      if (parsed.outbounds) state.outbounds = parsed.outbounds
      if (parsed.routing) state.routing = parsed.routing
      if (parsed.dns) state.dns = parsed.dns

      const snaps = state.snapshots || []
      const newSnapId = snaps.reduce((max: number, s: any) => Math.max(max, s.id || 0), 0) + 1
      snaps.unshift({
        id: newSnapId,
        remark: 'Web 面板在线保存快照',
        createdAt: new Date().toISOString(),
        content: typeof data === 'string' ? data : JSON.stringify(data, null, 2),
      })
      state.snapshots = snaps.slice(0, 10)
      saveMockState(state)
      return delay({ success: true })
    } catch (e: any) {
      return delay({ success: false, message: '配置保存失败：' + e?.message }, 200)
    }
  }

  return null
}
