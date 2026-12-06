import { safeJsonParse } from '../../utils/json'
import {
  delay,
  findMockNodeOrThrow,
  getMockNodeDNS,
  matchRouteId,
  mockInvalidInput,
  nextMockId,
  parseMockNodeId,
  saveAndDelay,
} from '../state/storage'
import type { MockRequestContext } from '../state/types'

function applyConfigSections(state: MockRequestContext['state'], parsed: Record<string, any>) {
  if (parsed.inbounds) state.inbounds = parsed.inbounds
  if (parsed.outbounds) state.outbounds = parsed.outbounds
  if (parsed.routing) state.routing = parsed.routing
  if (parsed.dns) state.dns = parsed.dns
}

export function handleConfigMock({
  url,
  cleanUrl,
  method,
  data,
  state,
}: MockRequestContext): Promise<any> | null {
  if (cleanUrl.endsWith('/dns') && method === 'GET') {
    const nodeId = parseMockNodeId(url)
    return delay(nodeId > 0 ? getMockNodeDNS(findMockNodeOrThrow(state, nodeId)) : state.dns)
  }

  if (cleanUrl.endsWith('/dns') && (method === 'POST' || method === 'PUT')) {
    const nodeId = parseMockNodeId(url)
    if (nodeId > 0) {
      const node = findMockNodeOrThrow(state, nodeId)
      node.dnsJson = JSON.stringify(data || {})
      node.updatedAt = new Date().toISOString()
    } else {
      state.dns = data
    }
    return saveAndDelay(state, { message: 'dns saved' })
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

  const rollbackId = matchRouteId(cleanUrl, /\/config\/snapshots\/(\d+)\/rollback$/)
  if (rollbackId !== null && method === 'POST') {
    const snap = (state.snapshots || []).find((s: any) => s.id === rollbackId)
    const parsed = safeJsonParse<Record<string, any> | null>(snap?.content, null)
    if (parsed) {
      applyConfigSections(state, parsed)
      return saveAndDelay(state, { message: 'snapshot rolled back' })
    }
    return delay({ message: 'snapshot rolled back' })
  }

  if (cleanUrl.endsWith('/config/validate') && method === 'POST') {
    try {
      if (typeof data === 'string') JSON.parse(data)
      return delay({
        valid: true,
        message: 'Official Xray-core 26.x syntax pre-check 100% passed.',
      })
    } catch (e: any) {
      const msg = 'JSON 语法错误：' + (e?.message || 'Invalid syntax')
      mockInvalidInput(msg, { valid: false, error: msg, code: 'INVALID_INPUT' })
    }
  }

  if (cleanUrl.endsWith('/config/save') && method === 'POST') {
    try {
      const parsed = typeof data === 'string' ? JSON.parse(data) : data
      applyConfigSections(state, parsed)
      const snaps = state.snapshots || []
      snaps.unshift({
        id: nextMockId(snaps),
        remark: 'Web 面板在线保存快照',
        createdAt: new Date().toISOString(),
        content: typeof data === 'string' ? data : JSON.stringify(data, null, 2),
      })
      state.snapshots = snaps.slice(0, 10)
      return saveAndDelay(state, { message: 'configuration saved' })
    } catch (e: any) {
      mockInvalidInput('配置保存失败：' + (e?.message || 'Invalid syntax'))
    }
  }

  return null
}
