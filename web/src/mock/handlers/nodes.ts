import {
  enrichMockNode,
  extractMockReferencingOutbounds,
  generateMockNodeToken,
  handleMockNodeCommandPoll,
  removeDeletedTagsFromMockUsers,
} from '../state/nodeHelpers'
import { delay, parseMockNodeOutbounds, saveMockState } from '../state/storage'
import type { MockRequestContext } from '../state/types'

export function handleNodesMock({
  url,
  cleanUrl,
  method,
  data,
  state,
}: MockRequestContext): Promise<any> | null {
  const nodeCmdMatch = cleanUrl.match(/\/admin\/nodes\/(\d+)\/commands\/([^/]+)$/)
  if (nodeCmdMatch && method === 'GET') {
    return handleMockNodeCommandPoll(Number(nodeCmdMatch[1]), decodeURIComponent(nodeCmdMatch[2]))
  }

  if (!Array.isArray(state.nodes)) state.nodes = []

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
      saveMockState(state)
      return delay({ message: 'node deleted', deletedInboundTags: [] })
    }
    const deletedInboundTags = boundInbounds
      .map((ib: any) => String(ib?.tag || '').trim())
      .filter(Boolean)
    state.inbounds = (state.inbounds || []).filter((ib: any) => Number(ib?.nodeId || 0) !== id)
    removeDeletedTagsFromMockUsers(state.users, deletedInboundTags)
    state.nodes.splice(idx, 1)
    saveMockState(state)
    return delay({ message: 'node deleted', deletedInboundTags })
  }

  return null
}
