import api from './index'

export type NodeDesiredState = 'active' | 'draining' | 'circuit_broken'
export type NodeTrafficCountMode = 'both' | 'outbound' | 'max'
export type NodeSyncStatus = 'synced' | 'pending' | 'error'

export interface NodeItem {
  id: number
  name: string
  host: string
  region: string
  tokenPrefix: string
  enabled: boolean
  directSubEnabled?: boolean
  desiredState: NodeDesiredState
  lastSeenAt: string | null
  agentVersion: string
  xrayVersion: string
  lastConfigHash: string
  expectedConfigHash?: string
  configSyncStatus?: NodeSyncStatus
  lastUsersHash: string
  lastSyncError: string
  cpuPercent: number
  memPercent: number
  nicUpBytes: number
  nicDownBytes: number
  xrayUpBytes: number
  xrayDownBytes: number
  trafficLimitBytes: number
  billingResetDay: number
  lastResetMonth: number
  trafficCountMode: NodeTrafficCountMode
  trafficMultiplier: number
  warnThresholdPct: number
  drainThresholdPct: number
  breakThresholdPct: number
  cycleXrayUpBytes: number
  cycleXrayDownBytes: number
  cycleNicUpBytes: number
  cycleNicDownBytes: number
  cycleUsedBytes: number
  autoStateReason: string
  remark: string
  createdAt: string
  updatedAt: string
  online: boolean
  inboundCount?: number
  hasCustomOutbounds?: boolean
  hasCustomRouting?: boolean
  hasCustomDNS?: boolean
}

export interface NodeBoundInboundSummary {
  id: number
  tag: string
  remark: string
  protocol: string
  port: number
  enabled: boolean
  subExposed: boolean
}

export interface NodeReferencingOutboundSummary {
  tag: string
  protocol: string
  targetAddress: string
  targetPort: number
  sourceNodeId?: number
  sourceNodeName?: string
}

export interface NodeDependencies {
  nodeId: number
  nodeName: string
  canDelete: boolean
  boundInbounds: NodeBoundInboundSummary[]
  referencingOutbounds: NodeReferencingOutboundSummary[]
  hasCustomOutbounds: boolean
  hasCustomRouting: boolean
  hasCustomDNS: boolean
}

export interface CreateNodePayload {
  name: string
  host: string
  region?: string
  enabled?: boolean
  directSubEnabled?: boolean
  desiredState?: NodeDesiredState
  trafficLimitBytes?: number
  billingResetDay?: number
  trafficCountMode?: NodeTrafficCountMode
  trafficMultiplier?: number
  warnThresholdPct?: number
  drainThresholdPct?: number
  breakThresholdPct?: number
  remark?: string
}

export interface CreateNodeResult extends NodeItem {
  token: string
}

export interface UpdateNodePayload {
  name?: string
  host?: string
  region?: string
  enabled?: boolean
  directSubEnabled?: boolean
  desiredState?: NodeDesiredState
  trafficLimitBytes?: number
  billingResetDay?: number
  trafficCountMode?: NodeTrafficCountMode
  trafficMultiplier?: number
  warnThresholdPct?: number
  drainThresholdPct?: number
  breakThresholdPct?: number
  remark?: string
}

export interface RotateTokenResult {
  nodeId: number
  tokenPrefix: string
  token: string
}

export interface InstallScriptResult {
  nodeId: number
  script: string
}

export type NodeCommandStatus = 'queued' | 'dispatched' | 'succeeded' | 'failed' | 'expired'
export type NodeCommandType = 'log_tail' | 'geodata_update' | 'agent_upgrade' | 'probe_rtt'

export interface AgentUpgradePayload {
  downloadUrl?: string
  checksumsUrl?: string
  expectedSha256?: string
  targetVersion?: string
}

export interface AgentUpgradeTriggerResponse {
  nodeId: number
  commandId: string
  status: NodeCommandStatus
  message: string
}

export interface OutboundProbeResult {
  tag: string
  protocol: string
  address: string
  port: number
  security: string
  ok: boolean
  tcpRttMs: number
  tlsRttMs: number
  error: string
  probedAt: string
}

export interface NodeOutboundRTTResponse {
  nodeId: number
  cached: boolean
  pending: boolean
  commandId: string
  status: string
  probedAt: string
  results: OutboundProbeResult[]
}

export interface NodeCommandLogResult {
  service: string
  lines: string[]
  collectedAt?: string
}

export interface NodeCommandGeoResult {
  geoipSize: number
  geositeSize: number
  durationMs: number
  updatedAt?: string
}

export interface NodeCommandSnapshot {
  id: string
  nodeId: number
  type: NodeCommandType
  status: NodeCommandStatus
  createdAt: string
  updatedAt: string
  error?: string
  logResult?: NodeCommandLogResult
  geoResult?: NodeCommandGeoResult
  previousVersion?: string
  newVersion?: string
  appliedSha256?: string
  restartScheduled?: boolean
  probeResults?: OutboundProbeResult[]
}

export interface RemoteLogResponse {
  nodeId: number
  service: string
  lines: string[]
  cached: boolean
  pending: boolean
  commandId?: string
  status?: NodeCommandStatus
  collectedAt?: string
  error?: string
}

export interface RemoteGeoUpdateResult {
  nodeId: number
  pending: boolean
  commandId?: string
  status?: NodeCommandStatus
  geoipSize?: number
  geositeSize?: number
  durationMs?: number
  updatedAt?: string
  error?: string
}

export function getNodeSyncStatus(
  node?: Pick<
    NodeItem,
    'lastSyncError' | 'lastConfigHash' | 'expectedConfigHash' | 'configSyncStatus'
  > | null
): NodeSyncStatus {
  if (!node) return 'pending'
  if (
    node.configSyncStatus === 'synced' ||
    node.configSyncStatus === 'pending' ||
    node.configSyncStatus === 'error'
  ) {
    return node.configSyncStatus
  }
  if ((node.lastSyncError || '').trim() !== '') {
    return 'error'
  }
  if (
    node.lastConfigHash &&
    node.expectedConfigHash &&
    node.lastConfigHash === node.expectedConfigHash
  ) {
    return 'synced'
  }
  return 'pending'
}

export function formatShortHash(hash?: string): string {
  const trimmed = (hash || '').trim()
  return trimmed ? trimmed.slice(0, 8) : '-'
}

export const listNodes = async (): Promise<NodeItem[]> => {
  const res = await api.get<NodeItem[]>('/admin/nodes')
  return Array.isArray(res) ? res : []
}

export const getNode = async (id: number): Promise<NodeItem> => {
  return api.get<NodeItem>(`/admin/nodes/${id}`)
}

export const createNode = async (payload: CreateNodePayload): Promise<CreateNodeResult> => {
  return api.post<CreateNodeResult>('/admin/nodes', payload)
}

export const updateNode = async (id: number, payload: UpdateNodePayload): Promise<NodeItem> => {
  return api.put<NodeItem>(`/admin/nodes/${id}`, payload)
}

export const getNodeDependencies = async (id: number): Promise<NodeDependencies> => {
  return api.get<NodeDependencies>(`/admin/nodes/${id}/dependencies`)
}

export const deleteNode = async (
  id: number,
  action?: 'cascade'
): Promise<{ message: string; deletedInboundTags?: string[] }> => {
  const query = action === 'cascade' ? '?action=cascade' : ''
  return api.delete<{ message: string; deletedInboundTags?: string[] }>(
    `/admin/nodes/${id}${query}`
  )
}

export const rotateNodeToken = async (id: number): Promise<RotateTokenResult> => {
  return api.post<RotateTokenResult>(`/admin/nodes/${id}/rotate-token`)
}

export const resetNodeTraffic = async (id: number): Promise<NodeItem> => {
  return api.post<NodeItem>(`/admin/nodes/${id}/reset-traffic`)
}

export const getNodeInstallScript = async (
  id: number,
  masterUrl?: string
): Promise<InstallScriptResult> => {
  const trimmed = (masterUrl || '').trim()
  const query = trimmed ? `?masterUrl=${encodeURIComponent(trimmed)}` : ''
  return api.get<InstallScriptResult>(`/admin/nodes/${id}/install-script${query}`)
}

export const getNodeCommandStatus = async (
  nodeId: number,
  commandId: string
): Promise<NodeCommandSnapshot> => {
  return api.get<NodeCommandSnapshot>(
    `/admin/nodes/${nodeId}/commands/${encodeURIComponent(commandId)}`
  )
}

export const triggerAgentUpgrade = async (
  nodeId: number,
  payload?: AgentUpgradePayload
): Promise<AgentUpgradeTriggerResponse> => {
  return api.post<AgentUpgradeTriggerResponse>(
    `/admin/nodes/${nodeId}/agent-upgrade`,
    payload || {}
  )
}

export const getNodeOutboundRtt = async (nodeId: number): Promise<NodeOutboundRTTResponse> => {
  return api.get<NodeOutboundRTTResponse>(`/admin/nodes/${nodeId}/outbound-rtt`)
}

export const triggerNodeOutboundProbe = async (
  nodeId: number
): Promise<NodeOutboundRTTResponse> => {
  return api.post<NodeOutboundRTTResponse>(`/admin/nodes/${nodeId}/probe-rtt`, undefined, {
    timeout: 20000,
  })
}
