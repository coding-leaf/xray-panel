import api from './index'
import type { MessageResponse, OutboundItem } from './types'

const buildNodeQuery = (nodeId?: number) =>
  nodeId !== undefined ? `?nodeId=${encodeURIComponent(String(nodeId))}` : ''

export const getOutbounds = async (nodeId?: number): Promise<OutboundItem[]> => {
  const res = await api.get<OutboundItem[]>(`/outbounds${buildNodeQuery(nodeId)}`)
  return Array.isArray(res) ? res : []
}

export const saveOutbounds = async (
  payload: Record<string, any>,
  nodeId?: number
): Promise<OutboundItem> => {
  return api.post<OutboundItem>(`/outbounds${buildNodeQuery(nodeId)}`, payload)
}

export const deleteOutbound = async (tag: string, nodeId?: number): Promise<MessageResponse> => {
  return api.delete<MessageResponse>(
    `/outbounds/${encodeURIComponent(tag)}${buildNodeQuery(nodeId)}`
  )
}
