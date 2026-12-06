import api from './index'
import type { MessageResponse } from './types'

export interface RawConfigResponse {
  raw?: string
  readOnly?: boolean
  nodeId?: number
  [key: string]: any
}

export interface ConfigSnapshot {
  id: number
  remark: string
  createdAt: string
  content?: string
  [key: string]: any
}

export interface ConfigValidateResponse {
  valid: boolean
  message?: string
  error?: string
}

export const getRawConfig = async (nodeId = 0): Promise<RawConfigResponse | string> => {
  return api.get<RawConfigResponse | string>(
    `/config/raw?nodeId=${encodeURIComponent(String(nodeId))}`
  )
}

export const validateRawConfig = async (rawJson: string): Promise<ConfigValidateResponse> => {
  return api.post<ConfigValidateResponse>('/config/validate', rawJson, {
    headers: { 'Content-Type': 'application/json' },
    invalidateCache: false,
  })
}

export const saveRawConfig = async (rawJson: string): Promise<MessageResponse> => {
  return api.post<MessageResponse>('/config/save', rawJson, {
    headers: { 'Content-Type': 'application/json' },
  })
}

export const listConfigSnapshots = async (): Promise<ConfigSnapshot[]> => {
  const res = await api.get<ConfigSnapshot[]>('/config/snapshots')
  return Array.isArray(res) ? res : []
}

export const rollbackConfigSnapshot = async (id: number): Promise<MessageResponse> => {
  return api.post<MessageResponse>(`/config/snapshots/${id}/rollback`)
}
