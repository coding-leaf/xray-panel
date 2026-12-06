import api from './index'
import type { InboundItem, MessageResponse } from './types'

export interface DashboardMetrics {
  cpuUsagePercent: number
  memoryUsagePercent: number
  memoryUsedBytes: number
  memoryTotalBytes: number
  diskUsagePercent: number
  diskUsedBytes: number
  diskTotalBytes: number
  netUpSpeedBps: number
  netDownSpeedBps: number
  netTotalSent: number
  netTotalRecv: number
  uptimeSeconds: number
  xrayRunning: boolean
  xrayVersion: string
  [key: string]: any
}

export interface DashboardServiceStatus {
  active: boolean
  subState?: string
  [key: string]: any
}

export interface DashboardResponse {
  metrics?: DashboardMetrics
  service?: DashboardServiceStatus
  userCount?: number
  activeUsers?: number
  inbounds?: InboundItem[]
  totalUp?: number
  totalDown?: number
  [key: string]: any
}

export interface ServiceStatusResponse {
  active: boolean
  subState?: string
  version?: string
  panelVersion?: string
}

export const getDashboard = async (options?: { force?: boolean }): Promise<DashboardResponse> => {
  return api.get<DashboardResponse>('/dashboard', options?.force ? { force: true } : undefined)
}

export const getServiceStatus = async (): Promise<ServiceStatusResponse> => {
  return api.get<ServiceStatusResponse>('/service/status')
}

export const restartService = async (): Promise<MessageResponse> => {
  return api.post<MessageResponse>('/service/restart')
}
