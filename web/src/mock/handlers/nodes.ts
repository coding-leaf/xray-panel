import {
  enrichMockNode,
  extractMockReferencingOutbounds,
  generateMockNodeToken,
  handleMockNodeCommandPoll,
  removeDeletedTagsFromMockUsers,
} from '../state/nodeHelpers'
import {
  delay,
  findMockNodeOrThrow,
  getQueryParams,
  matchRouteId,
  mockConflict,
  mockInvalidInput,
  nextMockId,
  parseMockNodeJSON,
  parseMockNodeOutbounds,
  saveAndDelay,
  saveMockState,
} from '../state/storage'
import type { MockRequestContext } from '../state/types'

interface MockUpgradeCommandRecord {
  id: string
  nodeId: number
  createdAt: string
  pollCount: number
  previousVersion: string
  newVersion: string
  appliedSha256: string
}

interface MockRttCommandRecord {
  id: string
  nodeId: number
  createdAt: string
  pollCount: number
  results: any[]
}

const mockUpgradeCommands = new Map<string, MockUpgradeCommandRecord>()
const mockRttCommands = new Map<string, MockRttCommandRecord>()
const mockRttCache = new Map<number, { probedAt: string; results: any[] }>()

const MOCK_SHA256_RE = /^[0-9a-fA-F]{64}$/
const SKIP_PROBE_PROTOCOLS = new Set(['freedom', 'blackhole', 'dns', 'wireguard'])

function isValidMockHttpsUrl(raw: string): boolean {
  if (!raw || /[\s\r\n\t]/.test(raw)) return false
  try {
    const u = new URL(raw)
    return u.protocol === 'https:' && Boolean(u.hostname)
  } catch {
    return false
  }
}

function bumpMockAgentVersion(current: string, targetVersion?: string): string {
  const explicit = String(targetVersion || '').trim()
  if (explicit) return explicit
  const match = String(current || '')
    .trim()
    .match(/^v?(\d+)\.(\d+)\.(\d+)$/)
  return match ? `v${match[1]}.${match[2]}.${Number(match[3]) + 1}` : 'v2.11.0'
}

function buildMockProbeResults(outbounds: any[], probedAt: string): any[] {
  if (!Array.isArray(outbounds)) return []
  const results: any[] = []
  for (let i = 0; i < outbounds.length && results.length < 32; i++) {
    const ob = outbounds[i]
    const protocol = String(ob?.protocol || '').toLowerCase()
    if (!protocol || SKIP_PROBE_PROTOCOLS.has(protocol)) continue

    const settings = ob.settings || parseMockNodeJSON(ob.settingsJson) || {}
    const stream = parseMockNodeJSON(ob.streamSettings) || {}
    const ep =
      (Array.isArray(settings?.vnext) && settings.vnext[0]) ||
      (Array.isArray(settings?.servers) && settings.servers[0]) ||
      null
    if (!ep?.address || !ep?.port) continue

    const security = String(stream?.security || 'none').toLowerCase()
    const baseTcp = 28 + ((i * 37) % 140)
    const hasTls = security === 'tls' || security === 'reality'
    results.push({
      tag: String(ob.tag || `outbound-${i + 1}`),
      protocol,
      address: String(ep.address),
      port: Number(ep.port),
      security,
      ok: true,
      tcpRttMs: baseTcp,
      tlsRttMs: hasTls ? baseTcp + 24 + ((i * 19) % 45) : 0,
      error: '',
      probedAt,
    })
  }
  return results.sort((a, b) => a.tag.localeCompare(b.tag))
}

function pollMockRecord<
  T extends { id: string; nodeId: number; createdAt: string; pollCount: number },
>(
  store: Map<string, T>,
  commandId: string,
  nodeId: number,
  type: 'agent_upgrade' | 'probe_rtt',
  onSucceeded: (rec: T, nowIso: string) => Record<string, any>
): Promise<any> | null {
  const rec = store.get(commandId)
  if (!rec || rec.nodeId !== nodeId) return null
  const nowIso = new Date().toISOString()
  rec.pollCount++
  if (rec.pollCount === 1) {
    return delay({
      id: rec.id,
      nodeId,
      type,
      status: 'dispatched',
      createdAt: rec.createdAt,
      updatedAt: nowIso,
    })
  }
  store.delete(commandId)
  return delay({
    id: rec.id,
    nodeId,
    type,
    status: 'succeeded',
    createdAt: rec.createdAt,
    updatedAt: nowIso,
    ...onSucceeded(rec, nowIso),
  })
}

export function handleNodesMock({
  url,
  cleanUrl,
  method,
  data,
  state,
}: MockRequestContext): Promise<any> | null {
  if (!Array.isArray(state.nodes)) state.nodes = []

  const nodeCmdMatch = cleanUrl.match(/\/admin\/nodes\/(\d+)\/commands\/([^/]+)$/)
  if (nodeCmdMatch && method === 'GET') {
    const nodeId = Number(nodeCmdMatch[1])
    const commandId = decodeURIComponent(nodeCmdMatch[2])

    const upgradeRes = pollMockRecord(
      mockUpgradeCommands,
      commandId,
      nodeId,
      'agent_upgrade',
      (rec, nowIso) => {
        const node = state.nodes.find((n: any) => n.id === nodeId)
        if (node) {
          node.agentVersion = rec.newVersion
          node.updatedAt = nowIso
          saveMockState(state)
        }
        return {
          previousVersion: rec.previousVersion,
          newVersion: rec.newVersion,
          appliedSha256: rec.appliedSha256,
          restartScheduled: true,
        }
      }
    )
    if (upgradeRes) return upgradeRes

    const rttRes = pollMockRecord(
      mockRttCommands,
      commandId,
      nodeId,
      'probe_rtt',
      (rec, nowIso) => {
        mockRttCache.set(nodeId, { probedAt: nowIso, results: rec.results })
        return { probeResults: rec.results }
      }
    )
    if (rttRes) return rttRes

    return handleMockNodeCommandPoll(nodeId, commandId)
  }

  const upgradeId = matchRouteId(cleanUrl, /\/admin\/nodes\/(\d+)\/agent-upgrade$/)
  if (upgradeId !== null && method === 'POST') {
    if (upgradeId <= 0) mockInvalidInput('仅支持对远端托管节点执行 Agent 升级')
    const node = findMockNodeOrThrow(state, upgradeId)

    const downloadUrl = String(data?.downloadUrl || '').trim()
    const checksumsUrl = String(data?.checksumsUrl || '').trim()
    const expectedSha256 = String(data?.expectedSha256 || '').trim()
    if (downloadUrl && !isValidMockHttpsUrl(downloadUrl))
      mockInvalidInput('downloadUrl 必须为合法的 https:// URL')
    if (checksumsUrl && !isValidMockHttpsUrl(checksumsUrl))
      mockInvalidInput('checksumsUrl 必须为合法的 https:// URL')
    if (expectedSha256 && !MOCK_SHA256_RE.test(expectedSha256))
      mockInvalidInput('expectedSha256 必须为 64 位十六进制字符串')

    const commandId = `mock-cmd-upgrade-${upgradeId}-${Date.now()}`
    const previousVersion = String(node.agentVersion || 'v2.10.0')
    mockUpgradeCommands.set(commandId, {
      id: commandId,
      nodeId: upgradeId,
      createdAt: new Date().toISOString(),
      pollCount: 0,
      previousVersion,
      newVersion: bumpMockAgentVersion(previousVersion, data?.targetVersion),
      appliedSha256:
        expectedSha256 || 'e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855',
    })
    return delay({
      nodeId: upgradeId,
      commandId,
      status: 'queued',
      message: 'Agent OTA 升级指令已入队',
    })
  }

  const rttGetId = matchRouteId(cleanUrl, /\/admin\/nodes\/(\d+)\/outbound-rtt$/)
  if (rttGetId !== null && method === 'GET') {
    if (rttGetId > 0) findMockNodeOrThrow(state, rttGetId)
    const cached = mockRttCache.get(rttGetId)
    return delay({
      nodeId: rttGetId,
      cached: Boolean(cached),
      pending: false,
      commandId: '',
      status: cached ? 'succeeded' : '',
      probedAt: cached?.probedAt || '',
      results: cached?.results || [],
    })
  }

  const rttProbeId = matchRouteId(cleanUrl, /\/admin\/nodes\/(\d+)\/probe-rtt$/)
  if (rttProbeId !== null && method === 'POST') {
    const nowIso = new Date().toISOString()
    let rawOutbounds: any[]
    if (rttProbeId === 0) {
      rawOutbounds = state.outbounds || []
    } else {
      const node = findMockNodeOrThrow(state, rttProbeId)
      rawOutbounds = parseMockNodeOutbounds(
        node?.outboundsJson ?? node?.OutboundsJSON ?? node?.outbounds
      )
    }
    const results = buildMockProbeResults(rawOutbounds, nowIso)
    if (rttProbeId === 0 || results.length === 0) {
      mockRttCache.set(rttProbeId, { probedAt: nowIso, results })
      return delay({
        nodeId: rttProbeId,
        cached: false,
        pending: false,
        commandId: '',
        status: 'succeeded',
        probedAt: nowIso,
        results,
      })
    }
    const commandId = `mock-cmd-rtt-${rttProbeId}-${Date.now()}`
    mockRttCommands.set(commandId, {
      id: commandId,
      nodeId: rttProbeId,
      createdAt: nowIso,
      pollCount: 0,
      results,
    })
    const prev = mockRttCache.get(rttProbeId)
    return delay({
      nodeId: rttProbeId,
      cached: false,
      pending: true,
      commandId,
      status: 'queued',
      probedAt: prev?.probedAt || '',
      results: prev?.results || [],
    })
  }

  if (cleanUrl.endsWith('/admin/nodes') && method === 'GET') {
    return delay(state.nodes.map((n: any) => enrichMockNode(n, state.inbounds)))
  }

  if (cleanUrl.endsWith('/admin/nodes') && method === 'POST') {
    const nowIso = new Date().toISOString()
    const nextId = nextMockId(state.nodes)
    const { token, tokenPrefix } = generateMockNodeToken()
    const created = {
      id: nextId,
      name: String(data?.name || `node-${nextId}`).trim(),
      host: String(data?.host || `node${nextId}.example.com`).trim(),
      region: String(data?.region || '').trim(),
      tokenPrefix,
      enabled: data?.enabled !== false,
      directSubEnabled: data?.directSubEnabled !== false,
      desiredState: data?.desiredState || 'active',
      lastSeenAt: null,
      agentVersion: '',
      xrayVersion: '',
      lastConfigHash: '',
      expectedConfigHash: `demo${String(nextId).padStart(4, '0')}0001`,
      configSyncStatus: 'pending',
      lastUsersHash: '',
      lastSyncError: '',
      cpuPercent: 0,
      memPercent: 0,
      nicUpBytes: 0,
      nicDownBytes: 0,
      xrayUpBytes: 0,
      xrayDownBytes: 0,
      trafficLimitBytes: Number(data?.trafficLimitBytes || 0),
      billingResetDay: Number(data?.billingResetDay || 0),
      lastResetMonth: 0,
      trafficCountMode: data?.trafficCountMode || 'both',
      trafficMultiplier: Number(data?.trafficMultiplier) > 0 ? Number(data.trafficMultiplier) : 1.0,
      warnThresholdPct: Number(data?.warnThresholdPct) > 0 ? Number(data.warnThresholdPct) : 80,
      drainThresholdPct: Number(data?.drainThresholdPct) > 0 ? Number(data.drainThresholdPct) : 90,
      breakThresholdPct: Number(data?.breakThresholdPct) > 0 ? Number(data.breakThresholdPct) : 95,
      cycleXrayUpBytes: 0,
      cycleXrayDownBytes: 0,
      cycleNicUpBytes: 0,
      cycleNicDownBytes: 0,
      cycleUsedBytes: 0,
      autoStateReason: '',
      remark: String(data?.remark || '').trim(),
      createdAt: nowIso,
      updatedAt: nowIso,
      online: false,
    }
    state.nodes.push(created)
    return saveAndDelay(state, { ...enrichMockNode(created, state.inbounds), token })
  }

  const rotateId = matchRouteId(cleanUrl, /\/admin\/nodes\/(\d+)\/rotate-token$/)
  if (rotateId !== null && method === 'POST') {
    const node = findMockNodeOrThrow(state, rotateId)
    const { token, tokenPrefix } = generateMockNodeToken()
    node.tokenPrefix = tokenPrefix
    node.updatedAt = new Date().toISOString()
    return saveAndDelay(state, { nodeId: rotateId, tokenPrefix, token })
  }

  const resetTrafficId = matchRouteId(cleanUrl, /\/admin\/nodes\/(\d+)\/reset-traffic$/)
  if (resetTrafficId !== null && method === 'POST') {
    const node = findMockNodeOrThrow(state, resetTrafficId)
    node.cycleXrayUpBytes = 0
    node.cycleXrayDownBytes = 0
    node.cycleNicUpBytes = 0
    node.cycleNicDownBytes = 0
    node.cycleUsedBytes = 0
    if (
      node.autoStateReason === 'auto_drain_quota' ||
      node.autoStateReason === 'auto_break_quota'
    ) {
      node.desiredState = 'active'
      node.autoStateReason = ''
    }
    node.updatedAt = new Date().toISOString()
    return saveAndDelay(state, enrichMockNode(node, state.inbounds))
  }

  const installScriptId = matchRouteId(cleanUrl, /\/admin\/nodes\/(\d+)\/install-script$/)
  if (installScriptId !== null && method === 'GET') {
    const node = findMockNodeOrThrow(state, installScriptId)
    const masterUrl =
      getQueryParams(url).get('masterUrl') ||
      state.settings?.public_url ||
      'https://panel.example.com'
    const script = [
      '#!/usr/bin/env bash',
      'set -euo pipefail',
      `# Demo xray-agent systemd installer for node #${node.id} (${node.name})`,
      `export MASTER_URL="${masterUrl}"`,
      `export NODE_TOKEN="<REPLACE_WITH_ONE_TIME_TOKEN_${node.tokenPrefix || 'xpa_demo'}>"`,
      'echo "Installing xray-agent for ${MASTER_URL}..."',
      'systemctl daemon-reload && systemctl enable --now xray-agent',
    ].join('\n')
    return delay({ nodeId: installScriptId, script })
  }

  const depsId = matchRouteId(cleanUrl, /\/admin\/nodes\/(\d+)\/dependencies\/?$/)
  if (depsId !== null && method === 'GET') {
    const node = findMockNodeOrThrow(state, depsId)
    const boundInboundRaw = (state.inbounds || []).filter(
      (ib: any) => Number(ib?.nodeId || 0) === depsId
    )
    const boundInbounds = boundInboundRaw.map((ib: any) => ({
      id: Number(ib.id),
      tag: String(ib.tag || ''),
      remark: String(ib.remark || ''),
      protocol: String(ib.protocol || ''),
      port: Number(ib.port || 0),
      enabled: ib.enabled !== false,
      subExposed: ib.subExposed !== false,
    }))
    const targetHosts = [
      String(node.host || ''),
      ...boundInboundRaw.map((ib: any) => String(ib?.externalHost || '')),
    ]
    const outboundSources = [
      { sourceNodeId: 0, sourceNodeName: '本机 Master', outbounds: state.outbounds || [] },
      ...state.nodes
        .filter((n: any) => Number(n?.id || 0) !== depsId)
        .map((n: any) => ({
          sourceNodeId: Number(n.id),
          sourceNodeName: String(n.name || `节点 #${n.id}`),
          outbounds: parseMockNodeOutbounds(n?.outboundsJson ?? n?.OutboundsJSON ?? n?.outbounds),
        })),
    ]
    const enriched = enrichMockNode(node, state.inbounds)
    return delay({
      nodeId: Number(enriched.id),
      nodeName: String(enriched.name || ''),
      canDelete: boundInbounds.length === 0,
      boundInbounds,
      referencingOutbounds: extractMockReferencingOutbounds(targetHosts, outboundSources),
      hasCustomOutbounds: enriched.hasCustomOutbounds,
      hasCustomRouting: enriched.hasCustomRouting,
      hasCustomDNS: enriched.hasCustomDNS,
    })
  }

  const itemId = matchRouteId(cleanUrl, /\/admin\/nodes\/(\d+)\/?$/)
  if (itemId !== null && method === 'GET') {
    return delay(enrichMockNode(findMockNodeOrThrow(state, itemId), state.inbounds))
  }

  if (itemId !== null && method === 'PUT') {
    const node = findMockNodeOrThrow(state, itemId)
    const idx = state.nodes.indexOf(node)
    const updated = { ...node, ...data, id: itemId, updatedAt: new Date().toISOString() }
    if (data?.desiredState && data.desiredState !== node.desiredState) {
      updated.autoStateReason = 'manual'
    }
    state.nodes[idx] = updated
    return saveAndDelay(state, enrichMockNode(updated, state.inbounds))
  }

  if (itemId !== null && method === 'DELETE') {
    const action = (getQueryParams(url).get('action') || '').trim()
    if (action !== '' && action !== 'cascade') {
      mockInvalidInput(`unsupported delete action "${action}"`)
    }
    const node = findMockNodeOrThrow(state, itemId)
    const idx = state.nodes.indexOf(node)
    const boundInbounds = (state.inbounds || []).filter(
      (ib: any) => Number(ib?.nodeId || 0) === itemId
    )
    const deletedInboundTags = boundInbounds
      .map((ib: any) => String(ib?.tag || '').trim())
      .filter(Boolean)
    if (action === '' && boundInbounds.length > 0) {
      mockConflict(
        `cannot delete node: still has ${boundInbounds.length} bound inbound(s)${deletedInboundTags.length > 0 ? `: [${deletedInboundTags.join(', ')}]` : ''}`
      )
    }
    if (action === 'cascade') {
      state.inbounds = (state.inbounds || []).filter(
        (ib: any) => Number(ib?.nodeId || 0) !== itemId
      )
      removeDeletedTagsFromMockUsers(state.users, deletedInboundTags)
    }
    state.nodes.splice(idx, 1)
    mockRttCache.delete(itemId)
    return saveAndDelay(state, {
      message: 'node deleted',
      deletedInboundTags: action === 'cascade' ? deletedInboundTags : [],
    })
  }

  return null
}
