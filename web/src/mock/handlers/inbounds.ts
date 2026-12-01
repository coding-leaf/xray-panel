import { delay, saveMockState } from '../state/storage'
import type { MockRequestContext } from '../state/types'

function enrichMockInbound(ib: any) {
  if (!ib || typeof ib !== 'object') return ib
  let realityPublicKey = typeof ib.realityPublicKey === 'string' ? ib.realityPublicKey.trim() : ''
  if (!realityPublicKey) {
    try {
      const stream = JSON.parse(ib.streamSettingsJson || ib.streamSettings || '{}')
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
    } catch {
      /* ignore */
    }
  }
  return realityPublicKey ? { ...ib, realityPublicKey } : ib
}

function buildRealityStatusPayload(inbounds: any[], latencyMs: number) {
  const items: any[] = []
  inbounds.forEach((inb) => {
    try {
      const stream = JSON.parse(inb.streamSettings || '{}')
      if (stream.security === 'reality') {
        const reality = stream.realitySettings || {}
        const dest = reality.dest || 'gateway.icloud.com:443'
        const serverNames =
          reality.serverNames ||
          (reality.serverName ? [reality.serverName] : ['gateway.icloud.com'])
        serverNames.forEach((sn: string) => {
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
            certExpiry: new Date(Date.now() + 60 * 86400000)
              .toISOString()
              .replace('T', ' ')
              .substring(0, 19),
            daysLeft: 60,
            latencyMs,
            checkedAt: new Date().toISOString(),
          })
        })
      }
    } catch {
      /* ignore */
    }
  })

  return {
    totalChecked: items.length,
    okCount: items.filter((i) => i.status === 'ok').length,
    warningCount: items.filter((i) => i.status === 'warning').length,
    errorCount: items.filter((i) => i.status === 'error').length,
    items,
    lastCheckAt: new Date().toISOString(),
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
    const urlObj = new URL(url, 'http://localhost')
    const rawNodeId = (urlObj.searchParams.get('nodeId') || '').trim()
    if (rawNodeId !== '') {
      const nodeId = Number(rawNodeId)
      if (!Number.isNaN(nodeId) && nodeId >= 0) {
        return delay(
          (state.inbounds || [])
            .filter((ib: any) => Number(ib?.nodeId || 0) === nodeId)
            .map(enrichMockInbound)
        )
      }
    }
    return delay((state.inbounds || []).map(enrichMockInbound))
  }

  if (cleanUrl.endsWith('/inbounds') && method === 'POST') {
    const newId = state.inbounds.reduce((max, i) => Math.max(max, i.id || 0), 0) + 1
    const newInbound = {
      ...data,
      subExposed: data?.subExposed !== false,
      id: newId,
      isAlive: true,
      latencyMs: 15,
    }
    state.inbounds.push(newInbound)
    saveMockState(state)
    return delay(enrichMockInbound(newInbound))
  }

  const inboundIdMatch = cleanUrl.match(/\/inbounds\/(\d+)$/)
  if (inboundIdMatch) {
    const id = parseInt(inboundIdMatch[1], 10)
    if (method === 'PUT') {
      const idx = state.inbounds.findIndex((i) => i.id === id)
      if (idx !== -1) {
        state.inbounds[idx] = { ...state.inbounds[idx], ...data }
        saveMockState(state)
        return delay(enrichMockInbound(state.inbounds[idx]))
      }
    }
    if (method === 'DELETE') {
      state.inbounds = state.inbounds.filter((i) => i.id !== id)
      saveMockState(state)
      return delay({ success: true })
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
