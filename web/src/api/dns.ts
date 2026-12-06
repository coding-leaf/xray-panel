import api from './index'
import type { DnsConfig, MessageResponse } from './types'

const buildNodeQuery = (nodeId?: number) =>
  nodeId !== undefined ? `?nodeId=${encodeURIComponent(String(nodeId))}` : ''

export const getDNS = async (nodeId?: number): Promise<DnsConfig> => {
  return api.get<DnsConfig>(`/dns${buildNodeQuery(nodeId)}`)
}

export const saveDNS = async (config: DnsConfig, nodeId?: number): Promise<MessageResponse> => {
  return api.post<MessageResponse>(`/dns${buildNodeQuery(nodeId)}`, config)
}
