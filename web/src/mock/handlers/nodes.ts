import {
  enrichMockNode,
  extractMockReferencingOutbounds,
  generateMockNodeToken,
  handleMockNodeCommandPoll,
  removeDeletedTagsFromMockUsers,
} from '../state/nodeHelpers'
import { delay, parseMockNodeOutbounds, saveMockState } from '../state/storage'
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
  const trimmed = String(current || '').trim()
  const match = trimmed.match(/^v?(\d+)\.(\d+)\.(\d+)$/)
  if (match) {
    return `v${match[1]}.${match[2]}.${Number(match[3]) + 1}`
  }
  return 'v2.11.0'
}

function buildMockProbeResults(outbounds: any[], probedAt: string): any[] {
  if (!Array.isArray(outbounds)) return []
  const results: any[] = []
  for (let i = 0; i < outbounds.length && results.length < 32; i++) {
    const ob = outbounds[i]
    if (!ob) continue
    const protocol = String(ob.protocol || '').toLowerCase()
    if (!protocol || SKIP_PROBE_PROTOCOLS.has(protocol)) continue

    let settings: any = ob.settings
    if (!settings && typeof ob.settingsJson === 'string') {
      try {
        settings = JSON.parse(ob.settingsJson || '{}')
      } catch {
        settings = {}
      }
    }
    let stream: any = ob.streamSettings
    if (typeof stream === 'string') {
      try {
        stream = JSON.parse(stream || '{}')
      } catch {
        stream = {}
      }
    }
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
  results.sort((a, b) => a.tag.localeCompare(b.tag))
  return results
}

export function handleNodesMock({
  url,
  cleanUrl,
  method,
  data,
  state,
}: MockRequestContext): Promise<any> | null {
  const nodeCmdMatch = cleanUrl.match(/\/admin\/nodes\/(\d+)\/commands\/([^/]+)$/)
  if (nodeCmdMatch && method === 'GET') {
    const nodeId = Number(nodeCmdMatch[1])
    const commandId = decodeURIComponent(nodeCmdMatch[2])
    const nowIso = new Date().toISOString()

    const upgRec = mockUpgradeCommands.get(commandId)
    if (upgRec && upgRec.nodeId === nodeId) {
      upgRec.pollCount++
      if (upgRec.pollCount === 1) {
        return delay({
          id: upgRec.id,
          nodeId,
          type: 'agent_upgrade',
          status: 'dispatched',
          createdAt: upgRec.createdAt,
          updatedAt: nowIso,
        })
      }
      const node = (state.nodes || []).find((n: any) => n.id === nodeId)
      if (node) {
        node.agentVersion = upgRec.newVersion
        node.updatedAt = nowIso
        saveMockState(state)
      }
      mockUpgradeCommands.delete(commandId)
      return delay({
        id: upgRec.id,
        nodeId,
        type: 'agent_upgrade',
        status: 'succeeded',
        createdAt: upgRec.createdAt,
        updatedAt: nowIso,
        previousVersion: upgRec.previousVersion,
        newVersion: upgRec.newVersion,
        appliedSha256: upgRec.appliedSha256,
        restartScheduled: true,
      })
    }

    const rttRec = mockRttCommands.get(commandId)
    if (rttRec && rttRec.nodeId === nodeId) {
      rttRec.pollCount++
      if (rttRec.pollCount === 1) {
        return delay({
          id: rttRec.id,
          nodeId,
          type: 'probe_rtt',
          status: 'dispatched',
          createdAt: rttRec.createdAt,
          updatedAt: nowIso,
        })
      }
      mockRttCache.set(nodeId, { probedAt: nowIso, results: rttRec.results })
      mockRttCommands.delete(commandId)
      return delay({
        id: rttRec.id,
        nodeId,
        type: 'probe_rtt',
        status: 'succeeded',
        createdAt: rttRec.createdAt,
        updatedAt: nowIso,
        probeResults: rttRec.results,
      })
    }

    return handleMockNodeCommandPoll(nodeId, commandId)
  }

  if (!Array.isArray(state.nodes)) state.nodes = []

  const nodeUpgradeMatch = cleanUrl.match(/\/admin\/nodes\/(\d+)\/agent-upgrade$/)
  if (nodeUpgradeMatch && method === 'POST') {
    const id = parseInt(nodeUpgradeMatch[1], 10)
    if (id <= 0) return Promise.reject('仅支持对远端托管节点执行 Agent 升级')
    const node = state.nodes.find((n: any) => n.id === id)
    if (!node) return Promise.reject('节点不存在')

    const downloadUrl = String(data?.downloadUrl || '').trim()
    const checksumsUrl = String(data?.checksumsUrl || '').trim()
    const expectedSha256 = String(data?.expectedSha256 || '').trim()
    if (downloadUrl && !isValidMockHttpsUrl(downloadUrl)) {
      return Promise.reject('downloadUrl 必须为合法的 https:// URL')
    }
    if (checksumsUrl && !isValidMockHttpsUrl(checksumsUrl)) {
      return Promise.reject('checksumsUrl 必须为合法的 https:// URL')
    }
    if (expectedSha256 && !MOCK_SHA256_RE.test(expectedSha256)) {
      return Promise.reject('expectedSha256 必须为 64 位十六进制字符串')
    }

    const commandId = `mock-cmd-upgrade-${id}-${Date.now()}`
    const previousVersion = String(node.agentVersion || 'v2.10.0')
    const newVersion = bumpMockAgentVersion(previousVersion, data?.targetVersion)
    mockUpgradeCommands.set(commandId, {
      id: commandId,
      nodeId: id,
      createdAt: new Date().toISOString(),
      pollCount: 0,
      previousVersion,
      newVersion,
      appliedSha256:
        expectedSha256 || 'e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855',
    })
    return delay({
      nodeId: id,
      commandId,
      status: 'queued',
      message: 'Agent OTA 升级指令已入队',
    })
  }

  const nodeRttGetMatch = cleanUrl.match(/\/admin\/nodes\/(\d+)\/outbound-rtt$/)
  if (nodeRttGetMatch && method === 'GET') {
    const id = parseInt(nodeRttGetMatch[1], 10)
    if (id > 0 && !state.nodes.some((n: any) => n.id === id)) {
      return Promise.reject('节点不存在')
    }
    const cached = mockRttCache.get(id)
    if (cached) {
      return delay({
        nodeId: id,
        cached: true,
        pending: false,
        commandId: '',
        status: 'succeeded',
        probedAt: cached.probedAt,
        results: cached.results,
      })
    }
    return delay({
      nodeId: id,
      cached: false,
      pending: false,
      commandId: '',
      status: '',
      probedAt: '',
      results: [],
    })
  }

  const nodeRttProbeMatch = cleanUrl.match(/\/admin\/nodes\/(\d+)\/probe-rtt$/)
  if (nodeRttProbeMatch && method === 'POST') {
    const id = parseInt(nodeRttProbeMatch[1], 10)
    const nowIso = new Date().toISOString()
    let rawOutbounds: any[]
    if (id === 0) {
      rawOutbounds = state.outbounds || []
    } else {
      const node = state.nodes.find((n: any) => n.id === id)
      if (!node) return Promise.reject('节点不存在')
      rawOutbounds = parseMockNodeOutbounds(
        node?.outboundsJson ?? node?.OutboundsJSON ?? node?.outbounds
      )
    }
    const results = buildMockProbeResults(rawOutbounds, nowIso)
    if (id === 0 || results.length === 0) {
      mockRttCache.set(id, { probedAt: nowIso, results })
      return delay({
        nodeId: id,
        cached: false,
        pending: false,
        commandId: '',
        status: 'succeeded',
        probedAt: nowIso,
        results,
      })
    }
    const commandId = `mock-cmd-rtt-${id}-${Date.now()}`
    mockRttCommands.set(commandId, {
      id: commandId,
      nodeId: id,
      createdAt: nowIso,
      pollCount: 0,
      results,
    })
    const prev = mockRttCache.get(id)
    return delay({
      nodeId: id,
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
    const nextId = state.nodes.reduce((max: number, n: any) => Math.max(max, n.id || 0), 0) + 1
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
    saveMockState(state)
    return delay({ ...enrichMockNode(created, state.inbounds), token })
  }

  const nodeRotateMatch = cleanUrl.match(/\/admin\/nodes\/(\d+)\/rotate-token$/)
  if (nodeRotateMatch && method === 'POST') {
    const id = parseInt(nodeRotateMatch[1], 10)
    const node = state.nodes.find((n: any) => n.id === id)
    if (!node) return Promise.reject('节点不存在')
    const { token, tokenPrefix } = generateMockNodeToken()
    node.tokenPrefix = tokenPrefix
    node.updatedAt = new Date().toISOString()
    saveMockState(state)
    return delay({ nodeId: id, tokenPrefix, token })
  }

  const nodeResetTrafficMatch = cleanUrl.match(/\/admin\/nodes\/(\d+)\/reset-traffic$/)
  if (nodeResetTrafficMatch && method === 'POST') {
    const id = parseInt(nodeResetTrafficMatch[1], 10)
    const node = state.nodes.find((n: any) => n.id === id)
    if (!node) return Promise.reject('节点不存在')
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
    saveMockState(state)
    return delay(enrichMockNode(node, state.inbounds))
  }

  const nodeInstallScriptMatch = cleanUrl.match(/\/admin\/nodes\/(\d+)\/install-script$/)
  if (nodeInstallScriptMatch && method === 'GET') {
    const id = parseInt(nodeInstallScriptMatch[1], 10)
    const node = state.nodes.find((n: any) => n.id === id)
    if (!node) return Promise.reject('节点不存在')
    const urlObj = new URL(url, 'http://localhost')
    const masterUrl =
      urlObj.searchParams.get('masterUrl') ||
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
    return delay({ nodeId: id, script })
  }

  const nodeDepsMatch = cleanUrl.match(/\/admin\/nodes\/(\d+)\/dependencies\/?$/)
  if (nodeDepsMatch && method === 'GET') {
    const id = parseInt(nodeDepsMatch[1], 10)
    const node = state.nodes.find((n: any) => n.id === id)
    if (!node) return Promise.reject('节点不存在')
    const boundInboundRaw = (state.inbounds || []).filter(
      (ib: any) => Number(ib?.nodeId || 0) === id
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
      ...(state.nodes || [])
        .filter((n: any) => Number(n?.id || 0) !== id)
        .map((n: any) => ({
          sourceNodeId: Number(n.id),
          sourceNodeName: String(n.name || `节点 #${n.id}`),
          outbounds: parseMockNodeOutbounds(n?.outboundsJson ?? n?.OutboundsJSON ?? n?.outbounds),
        })),
    ]
    const referencingOutbounds = extractMockReferencingOutbounds(targetHosts, outboundSources)
    const enriched = enrichMockNode(node, state.inbounds)
    return delay({
      nodeId: Number(enriched.id),
      nodeName: String(enriched.name || ''),
      canDelete: boundInbounds.length === 0,
      boundInbounds,
      referencingOutbounds,
      hasCustomOutbounds: enriched.hasCustomOutbounds,
      hasCustomRouting: enriched.hasCustomRouting,
      hasCustomDNS: enriched.hasCustomDNS,
    })
  }

  const nodeItemMatch = cleanUrl.match(/\/admin\/nodes\/(\d+)\/?$/)
  if (nodeItemMatch && method === 'GET') {
    const id = parseInt(nodeItemMatch[1], 10)
    const node = state.nodes.find((n: any) => n.id === id)
    return node ? delay(enrichMockNode(node, state.inbounds)) : Promise.reject('节点不存在')
  }

  if (nodeItemMatch && method === 'PUT') {
    const id = parseInt(nodeItemMatch[1], 10)
    const idx = state.nodes.findIndex((n: any) => n.id === id)
    if (idx === -1) return Promise.reject('节点不存在')
    const prev = state.nodes[idx]
    const updated = { ...prev, ...data, id, updatedAt: new Date().toISOString() }
    if (data?.desiredState && data.desiredState !== prev.desiredState)
      updated.autoStateReason = 'manual'
    state.nodes[idx] = updated
    saveMockState(state)
    return delay(enrichMockNode(updated, state.inbounds))
  }

  if (nodeItemMatch && method === 'DELETE') {
    const id = parseInt(nodeItemMatch[1], 10)
    const action = (new URL(url, 'http://localhost').searchParams.get('action') || '').trim()
    if (action !== '' && action !== 'cascade')
      return Promise.reject(`unsupported delete action "${action}"`)
    const idx = state.nodes.findIndex((n: any) => n.id === id)
    if (idx === -1) return Promise.reject('节点不存在')
    const boundInbounds = (state.inbounds || []).filter((ib: any) => Number(ib?.nodeId || 0) === id)
    if (action === '') {
      if (boundInbounds.length > 0) {
        const tags = boundInbounds.map((ib: any) => String(ib?.tag || '').trim()).filter(Boolean)
        return Promise.reject(
          `cannot delete node: still has ${boundInbounds.length} bound inbound(s)${tags.length > 0 ? `: [${tags.join(', ')}]` : ''}`
        )
      }
      state.nodes.splice(idx, 1)
      mockRttCache.delete(id)
      saveMockState(state)
      return delay({ message: 'node deleted', deletedInboundTags: [] })
    }
    const deletedInboundTags = boundInbounds
      .map((ib: any) => String(ib?.tag || '').trim())
      .filter(Boolean)
    state.inbounds = (state.inbounds || []).filter((ib: any) => Number(ib?.nodeId || 0) !== id)
    removeDeletedTagsFromMockUsers(state.users, deletedInboundTags)
    state.nodes.splice(idx, 1)
    mockRttCache.delete(id)
    saveMockState(state)
    return delay({ message: 'node deleted', deletedInboundTags })
  }

  return null
}
