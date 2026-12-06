import api from './index'
import type { RemoteGeoUpdateResult } from './nodes'
import type { MessageResponse } from './types'

export interface GeoDataStatus {
  platform?: string
  geoipExists?: boolean
  geoipSize?: number
  geoipModTime?: string
  geositeExists?: boolean
  geositeSize?: number
  geositeModTime?: string
  targetDirectory?: string
  [key: string]: any
}

export interface GeoDataProgress {
  isUpdating: boolean
  percentage: number
  step?: string
  message?: string
  speedBps?: number
  [key: string]: any
}

export const getGeoDataStatus = async (): Promise<GeoDataStatus> => {
  return api.get<GeoDataStatus>('/geodata/status')
}

export const getGeoDataProgress = async (): Promise<GeoDataProgress> => {
  return api.get<GeoDataProgress>('/geodata/progress')
}

export const triggerGeoDataUpdate = async (
  nodeId?: number
): Promise<RemoteGeoUpdateResult & Partial<MessageResponse>> => {
  const query =
    nodeId !== undefined && nodeId > 0 ? `?nodeId=${encodeURIComponent(String(nodeId))}` : ''
  return api.post<RemoteGeoUpdateResult & Partial<MessageResponse>>(`/geodata/update${query}`)
}
