import api from './index'
import type { MessageResponse, RoutingConfig } from './types'

const buildNodeQuery = (nodeId?: number) =>
  nodeId !== undefined ? `?nodeId=${encodeURIComponent(String(nodeId))}` : ''

export const getRouting = async (nodeId?: number): Promise<RoutingConfig> => {
  return api.get<RoutingConfig>(`/routing${buildNodeQuery(nodeId)}`)
}

export const saveRouting = async (
  config: RoutingConfig,
  nodeId?: number
): Promise<MessageResponse> => {
  return api.post<MessageResponse>(`/routing${buildNodeQuery(nodeId)}`, config)
}
