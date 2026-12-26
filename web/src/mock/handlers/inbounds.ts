import { safeJsonParse } from '../../utils/json'
import { renameInboundTagInMockRouting, renameInboundTagInMockUsers } from '../state/nodeHelpers'
import {
  delay,
  getQueryParams,
  matchRouteId,
  mockConflict,
  mockInvalidInput,
  mockNotFound,
  nextMockId,
  saveAndDelay,
} from '../state/storage'
import type { MockRequestContext } from '../state/types'

function validateMockInboundTag(rawTag: unknown, inbounds: any[], excludeId?: number): string {
  const tag = typeof rawTag === 'string' ? rawTag.trim() : ''
  if (!tag) mockInvalidInput('入站标识 (Tag) 不能为空')
  if (tag.toLowerCase() === 'api') mockInvalidInput('入站标识 (Tag) 不能使用保留字 "api"')
  const duplicate = inbounds.find(
    (item: any) =>
      item &&
      (excludeId === undefined || item.id !== excludeId) &&
      typeof item.tag === 'string' &&
      item.tag.trim() === tag
  )
  if (duplicate) mockConflict(`入站标识 "${tag}" 已存在`)
  return tag
}

function enrichMockInbound(ib: any) {
  if (!ib || typeof ib !== 'object') return ib
  let realityPublicKey = typeof ib.realityPublicKey === 'string' ? ib.realityPublicKey.trim() : ''
  if (!realityPublicKey) {
    const stream = safeJsonParse<Record<string, any>>(
      ib.streamSettingsJson || ib.streamSettings,
      {}
    )
    if (stream?.security === 'reality') {
      const pk = stream?.realitySettings?.publicKey
      if (typeof pk === 'string' && pk.trim()) {
        realityPublicKey = pk.trim()
      } else if (
        typeof stream?.realitySettings?.privateKey === 'string' &&
        stream.realitySettings.privateKey.trim()
      ) {
        realityPublicKey = 'FMdWD0uS9lrXUAoMmTP5e2LLD-mk8vO8JTZmAE9vdww'
      }
    }
  }
  return realityPublicKey ? { ...ib, realityPublicKey } : ib
}

function buildRealityStatusPayload(inbounds: any[], latencyMs: number) {
  const items: any[] = []
  const nowIso = new Date().toISOString()
  const certExpiry = new Date(Date.now() + 60 * 86400000)
    .toISOString()
    .replace('T', ' ')
    .substring(0, 19)

  for (const inb of inbounds) {
    const stream = safeJsonParse<Record<string, any>>(
      inb.streamSettingsJson || inb.streamSettings,
      {}
    )
    if (stream.security !== 'reality') continue
    const reality = stream.realitySettings || {}
    const pickTarget = (v: unknown) =>
      typeof v === 'string' && v.trim()
        ? v.trim()
        : typeof v === 'number' && Number.isInteger(v) && v >= 1 && v <= 65535
          ? String(v)
          : ''
    const dest = pickTarget(reality.target) || pickTarget(reality.dest) || 'gateway.icloud.com:443'
    const serverNames =
      reality.serverNames || (reality.serverName ? [reality.serverName] : ['gateway.icloud.com'])
    for (const sn of serverNames) {
      items.push({
        inboundId: inb.id,
        inboundTag: inb.tag,
        dest,
        serverName: sn,
        status: 'ok',
        errorType: '',
        details: '域名检测正常 (支持 TLS 1.3 与 ALPN, 证书有效)',
        tlsVersion: 'TLS 1.3',
        alpn: 'h2',
        certExpiry,
        daysLeft: 60,
        latencyMs,
        checkedAt: nowIso,
      })
    }
  }

  return {
    totalChecked: items.length,
    okCount: items.filter((i) => i.status === 'ok').length,
    warningCount: items.filter((i) => i.status === 'warning').length,
    errorCount: items.filter((i) => i.status === 'error').length,
    items,
    lastCheckAt: nowIso,
  }
}

export function handleInboundsMock({
  url,
  cleanUrl,
  method,
  data,
  state,
}: MockRequestContext): Promise<any> | null {
  if (cleanUrl.endsWith('/inbounds') && method === 'GET') {
    const rawNodeId = (getQueryParams(url).get('nodeId') || '').trim()
    const list = state.inbounds || []
    if (rawNodeId !== '') {
      const nodeId = Number(rawNodeId)
      if (!Number.isNaN(nodeId) && nodeId >= 0) {
        return delay(
          list.filter((ib: any) => Number(ib?.nodeId || 0) === nodeId).map(enrichMockInbound)
        )
      }
    }
    return delay(list.map(enrichMockInbound))
  }

  if (cleanUrl.endsWith('/inbounds') && method === 'POST') {
    const tag = validateMockInboundTag(data?.tag, state.inbounds)
    const newInbound = {
      ...data,
      tag,
      subExposed: data?.subExposed !== false,
      id: nextMockId(state.inbounds),
      isAlive: true,
      latencyMs: 15,
    }
    state.inbounds.push(newInbound)
    return saveAndDelay(state, enrichMockInbound(newInbound))
  }

  const inboundId = matchRouteId(cleanUrl, /\/inbounds\/(\d+)$/)
  if (inboundId !== null) {
    if (method === 'PUT') {
      const idx = state.inbounds.findIndex((i) => i.id === inboundId)
      if (idx === -1) mockNotFound('入站不存在')
      const existing = state.inbounds[idx]
      const newTag = validateMockInboundTag(data?.tag, state.inbounds, inboundId)
      const oldTag = typeof existing.tag === 'string' ? existing.tag.trim() : ''
      const prevNodeId = Number(existing.nodeId || 0)
      const nextInbound = { ...existing, ...data, id: existing.id, tag: newTag }
      const newNodeId = Number(nextInbound.nodeId || 0)
      state.inbounds[idx] = nextInbound
      if (oldTag && newTag && oldTag !== newTag) {
        renameInboundTagInMockUsers(state.users, oldTag, newTag)
        if (prevNodeId === newNodeId) {
          if (newNodeId === 0) {
            renameInboundTagInMockRouting(state.routing, oldTag, newTag)
          } else {
            const node = (state.nodes || []).find((n: any) => Number(n?.id || 0) === newNodeId)
            if (node && typeof node.routingJson === 'string' && node.routingJson.trim()) {
              let parsedRouting: any
              try {
                parsedRouting = JSON.parse(node.routingJson)
              } catch {
                parsedRouting = null
              }
              if (parsedRouting && renameInboundTagInMockRouting(parsedRouting, oldTag, newTag)) {
                node.routingJson = JSON.stringify(parsedRouting)
              }
            }
          }
        }
      }
      return saveAndDelay(state, enrichMockInbound(state.inbounds[idx]))
    }
    if (method === 'DELETE') {
      state.inbounds = state.inbounds.filter((i) => i.id !== inboundId)
      return saveAndDelay(state, { message: 'inbound deleted' })
    }
  }

  if (cleanUrl.endsWith('/inbounds/reality-keypair')) {
    return delay({
      privateKey: 'OCiaG7JluOeRDE9IIuqPleHWArqqmnKJ_' + Math.random().toString(36).substring(2, 10),
      publicKey: 'FMdWD0uS9lrXUAoMmTP5e2LLD-' + Math.random().toString(36).substring(2, 10),
      shortId: Math.random().toString(16).substring(2, 18),
    })
  }

  if (cleanUrl.endsWith('/inbounds/reality-status') && method === 'GET') {
    return delay(buildRealityStatusPayload(state.inbounds, 38))
  }

  if (cleanUrl.endsWith('/inbounds/reality-status/check') && method === 'POST') {
    return delay(buildRealityStatusPayload(state.inbounds, 42), 400)
  }

  return null
}
