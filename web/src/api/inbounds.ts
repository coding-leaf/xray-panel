import api from './index'
import type { InboundItem, MessageResponse } from './types'

export interface RealityKeypairResponse {
  privateKey: string
  publicKey: string
  shortId: string
}

export const getInbounds = async (nodeId?: number): Promise<InboundItem[]> => {
  const query = nodeId !== undefined ? `?nodeId=${encodeURIComponent(String(nodeId))}` : ''
  const res = await api.get<InboundItem[]>(`/inbounds${query}`)
  return Array.isArray(res) ? res : []
}

export const createInbound = async (payload: Record<string, any>): Promise<InboundItem> => {
  return api.post<InboundItem>('/inbounds', payload)
}

export const updateInbound = async (
  id: number,
  payload: Record<string, any>
): Promise<InboundItem> => {
  return api.put<InboundItem>(`/inbounds/${id}`, payload)
}

export const deleteInbound = async (id: number): Promise<MessageResponse> => {
  return api.delete<MessageResponse>(`/inbounds/${id}`)
}

export const generateRealityKeypair = async (): Promise<RealityKeypairResponse> => {
  return api.get<RealityKeypairResponse>('/inbounds/reality-keypair')
}
