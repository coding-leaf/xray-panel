import api from './index'
import type { MessageResponse } from './types'

export interface AccessLogEntry {
  time: string
  from_ip: string
  protocol: string
  target: string
  route: string
  inbound_tag: string
  outbound_tag: string
  email: string
  action: string
  raw: string
  [key: string]: any
}

export interface ErrorLogEntry {
  time: string
  level: string
  module: string
  message: string
  smartTip?: string
  raw: string
  [key: string]: any
}

export interface MasterLogsResponse {
  access?: AccessLogEntry[]
  errors?: ErrorLogEntry[]
  lines?: string[]
}

export interface LogsQueryParams {
  type?: string
  lines?: number
  inbound?: string
  outbound?: string
  level?: string
  keyword?: string
  nodeId?: number
  service?: string
  refresh?: boolean | string | number
}

export interface AuditLogItem {
  id: number
  createdAt: string
  operator: string
  clientIp: string
  action: string
  target: string
  details: string
  status: string
}

export interface AuditLogsQueryParams {
  page?: number
  pageSize?: number
  action?: string
  operator?: string
  keyword?: string
}

export interface AuditLogsResponse {
  items: AuditLogItem[]
  total: number
  page: number
  pageSize: number
}

const buildQueryString = (params: Record<string, unknown>): string => {
  const qs = new URLSearchParams()
  for (const [key, value] of Object.entries(params)) {
    if (value !== undefined && value !== null && value !== '') {
      qs.append(key, String(value))
    }
  }
  const encoded = qs.toString()
  return encoded ? `?${encoded}` : ''
}

export const getLogs = async <T = MasterLogsResponse>(params: LogsQueryParams = {}): Promise<T> => {
  return api.get<T>(`/logs${buildQueryString(params as Record<string, unknown>)}`)
}

export const clearLogs = async (type: string): Promise<MessageResponse> => {
  return api.post<MessageResponse>(`/logs/clear?type=${encodeURIComponent(type)}`)
}

export const getAuditLogs = async (
  params: AuditLogsQueryParams = {}
): Promise<AuditLogsResponse> => {
  return api.get<AuditLogsResponse>(
    `/audit-logs${buildQueryString(params as Record<string, unknown>)}`
  )
}

export const clearAuditLogs = async (): Promise<MessageResponse> => {
  return api.delete<MessageResponse>('/audit-logs')
}
