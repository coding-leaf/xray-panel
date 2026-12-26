import { extractOutboundEndpoints } from '../../utils/outboundEndpoint'
import { delay, mockNodeCommands } from './storage'

function hasNonEmptyMockConfig(raw: any): boolean {
  if (typeof raw === 'boolean') return raw
  if (Array.isArray(raw)) return raw.length > 0
  if (raw && typeof raw === 'object') return Object.keys(raw).length > 0
  if (typeof raw === 'string') {
    const trimmed = raw.trim()
    return trimmed !== '' && trimmed !== '[]' && trimmed !== '{}' && trimmed !== 'null'
  }
  return false
}

function normalizeMockHost(host: any): string {
  let h = String(host || '').trim()
  if (h.startsWith('[')) h = h.slice(1)
  if (h.endsWith(']')) h = h.slice(0, -1)
  return h.trim().toLowerCase()
}

export function extractMockReferencingOutbounds(
  targetHosts: string[],
  sources: Array<{ sourceNodeId: number; sourceNodeName: string; outbounds: any[] }>
) {
  const hostSet = new Set(targetHosts.map((h) => normalizeMockHost(h)).filter(Boolean))
  if (hostSet.size === 0 || !Array.isArray(sources)) return []
  const results: Array<{
    tag: string
    protocol: string
    targetAddress: string
    targetPort: number
    sourceNodeId: number
    sourceNodeName: string
  }> = []
  const seen = new Set<string>()
  for (const src of sources) {
    if (!src || !Array.isArray(src.outbounds)) continue
    for (const ob of src.outbounds) {
      if (!ob) continue
      let settings: any = ob.settings
      if (!settings && typeof ob.settingsJson === 'string') {
        const raw = ob.settingsJson.trim()
        if (!raw || raw === '{}' || raw === 'null') continue
        try {
          settings = JSON.parse(raw)
        } catch {
          continue
        }
      }
      if (!settings || typeof settings !== 'object') continue
      // 同时兼容扁平格式与旧缓存的 vnext/servers 嵌套格式
      for (const ep of extractOutboundEndpoints(settings)) {
        if (!ep || !hostSet.has(normalizeMockHost(ep.address))) continue
        const targetAddress = String(ep.address || '').trim()
        const targetPort = Number(ep.port || 0)
        const tag = String(ob.tag || '')
        const dedupKey = `${src.sourceNodeId}|${tag}|${targetAddress}|${targetPort}`
        if (seen.has(dedupKey)) continue
        seen.add(dedupKey)
        results.push({
          tag,
          protocol: String(ob.protocol || ''),
          targetAddress,
          targetPort,
          sourceNodeId: src.sourceNodeId,
          sourceNodeName: src.sourceNodeName,
        })
      }
    }
  }
  return results
}

export function enrichMockNode(node: any, inbounds: any[]) {
  const nodeId = Number(node?.id || 0)
  const inboundCount = Array.isArray(inbounds)
    ? inbounds.filter((ib: any) => Number(ib?.nodeId || 0) === nodeId).length
    : 0
  const rawOutbounds = node?.outboundsJson ?? node?.OutboundsJSON ?? node?.outbounds
  const rawRouting = node?.routingJson ?? node?.RoutingJSON ?? node?.routing
  const rawDNS = node?.dnsJson ?? node?.DNSJSON ?? node?.dns
  return {
    ...node,
    inboundCount,
    hasCustomOutbounds:
      rawOutbounds !== undefined
        ? hasNonEmptyMockConfig(rawOutbounds)
        : Boolean(node?.hasCustomOutbounds),
    hasCustomRouting:
      rawRouting !== undefined
        ? hasNonEmptyMockConfig(rawRouting)
        : Boolean(node?.hasCustomRouting),
    hasCustomDNS:
      rawDNS !== undefined ? hasNonEmptyMockConfig(rawDNS) : Boolean(node?.hasCustomDNS),
  }
}

export function removeDeletedTagsFromMockUsers(users: any[], deletedTags: string[]) {
  if (!Array.isArray(users) || deletedTags.length === 0) return
  const deletedSet = new Set(deletedTags)
  for (const user of users) {
    if (!user) continue
    const rawList = Array.isArray(user.inboundTags)
      ? user.inboundTags.map((t: any) => String(t || '').trim())
      : typeof user.inboundTags === 'string'
        ? user.inboundTags.split(',').map((t: string) => t.trim())
        : []
    const remaining = rawList.filter((t: string) => t !== '' && !deletedSet.has(t))
    if (Array.isArray(user.inboundTags) || typeof user.inboundTags === 'string') {
      user.inboundTags = remaining.join(',')
    }
    if (typeof user.inboundTag === 'string' && deletedSet.has(user.inboundTag.trim())) {
      user.inboundTag = remaining[0] || ''
    }
  }
}

function dedupeMockTags(tags: string[]): string[] {
  const seen = new Set<string>()
  const result: string[] = []
  for (const tag of tags) {
    if (!tag || seen.has(tag)) continue
    seen.add(tag)
    result.push(tag)
  }
  return result
}

export function renameInboundTagInMockUsers(users: any[], oldTag: string, newTag: string): boolean {
  const fromTag = String(oldTag || '').trim()
  const toTag = String(newTag || '').trim()
  if (!Array.isArray(users) || !fromTag || !toTag || fromTag === toTag) return false
  let anyChanged = false
  for (const user of users) {
    if (!user) continue
    let userChanged = false
    const hasTagsField = Array.isArray(user.inboundTags) || typeof user.inboundTags === 'string'
    if (hasTagsField) {
      const rawList = Array.isArray(user.inboundTags)
        ? user.inboundTags.map((t: any) => String(t || '').trim()).filter(Boolean)
        : user.inboundTags
            .split(',')
            .map((t: string) => t.trim())
            .filter(Boolean)
      if (rawList.includes(fromTag)) {
        const replaced = dedupeMockTags(rawList.map((t: string) => (t === fromTag ? toTag : t)))
        user.inboundTags = replaced.join(',')
        userChanged = true
      }
    }
    if (typeof user.inboundTag === 'string' && user.inboundTag.trim() === fromTag) {
      user.inboundTag = toTag
      userChanged = true
    }
    if (userChanged) anyChanged = true
  }
  return anyChanged
}

export function renameInboundTagInMockRouting(
  routing: any,
  oldTag: string,
  newTag: string
): boolean {
  const fromTag = String(oldTag || '').trim()
  const toTag = String(newTag || '').trim()
  if (!routing || typeof routing !== 'object' || !Array.isArray(routing.rules)) return false
  if (!fromTag || !toTag || fromTag === toTag) return false
  let anyChanged = false
  for (const rule of routing.rules) {
    if (!rule || rule.inboundTag === undefined || rule.inboundTag === null) continue
    if (Array.isArray(rule.inboundTag)) {
      const rawTags = rule.inboundTag.map((t: any) => String(t ?? '').trim())
      if (!rawTags.includes(fromTag)) continue
      rule.inboundTag = dedupeMockTags(
        rawTags.map((t: string) => (t === fromTag ? toTag : t)).filter(Boolean)
      )
      anyChanged = true
    } else if (typeof rule.inboundTag === 'string' && rule.inboundTag.trim() === fromTag) {
      rule.inboundTag = toTag
      anyChanged = true
    }
  }
  return anyChanged
}

export function generateMockNodeToken() {
  const bytes = new Uint8Array(16)
  if (typeof crypto !== 'undefined' && typeof crypto.getRandomValues === 'function') {
    crypto.getRandomValues(bytes)
  } else {
    for (let i = 0; i < bytes.length; i++) bytes[i] = (Date.now() + i * 31) & 0xff
  }
  const hex = Array.from(bytes, (b) => b.toString(16).padStart(2, '0')).join('')
  const token = `xpa_demo_${hex}`
  return { token, tokenPrefix: token.slice(0, 12) }
}

export function handleMockNodeCommandPoll(nodeId: number, commandId: string) {
  const rec = mockNodeCommands.get(commandId)
  const nowIso = new Date().toISOString()

  if (rec && rec.nodeId === nodeId) {
    rec.pollCount++
    if (rec.pollCount === 1) {
      return delay({
        id: rec.id,
        nodeId: rec.nodeId,
        type: rec.type,
        status: 'dispatched',
        createdAt: rec.createdAt,
        updatedAt: nowIso,
      })
    }
    if (rec.type === 'geodata_update') {
      return delay({
        id: rec.id,
        nodeId: rec.nodeId,
        type: 'geodata_update',
        status: 'succeeded',
        createdAt: rec.createdAt,
        updatedAt: nowIso,
        geoResult: {
          geoipSize: 8941200,
          geositeSize: 23518400,
          durationMs: 1420,
          updatedAt: nowIso,
        },
      })
    }
    const svc = rec.service || 'xray'
    const sampleCount = Math.min(rec.lines || 5, 5)
    const lines = Array.from(
      { length: sampleCount },
      (_, idx) =>
        `${nowIso} [Info] ${svc}: mock remote journalctl line #${idx + 1} (node=${nodeId})`
    )
    return delay({
      id: rec.id,
      nodeId: rec.nodeId,
      type: 'log_tail',
      status: 'succeeded',
      createdAt: rec.createdAt,
      updatedAt: nowIso,
      logResult: { service: svc, lines, collectedAt: nowIso },
    })
  }

  const isGeo = commandId.includes('geo')
  return delay({
    id: commandId,
    nodeId,
    type: isGeo ? 'geodata_update' : 'log_tail',
    status: 'succeeded',
    createdAt: nowIso,
    updatedAt: nowIso,
    ...(isGeo
      ? {
          geoResult: {
            geoipSize: 8941200,
            geositeSize: 23518400,
            durationMs: 1420,
            updatedAt: nowIso,
          },
        }
      : {
          logResult: {
            service: 'xray',
            lines: [`${nowIso} [Info] xray: mock remote journalctl line #1 (node=${nodeId})`],
            collectedAt: nowIso,
          },
        }),
  })
}
