import api from './index'

export type RealityDomainStatus = 'ok' | 'warning' | 'error'

export interface RealityCheckItem {
  inboundId: number
  inboundTag: string
  dest: string
  serverName: string
  status: RealityDomainStatus
  errorType?: string
  details: string
  tlsVersion?: string
  alpn?: string
  certExpiry?: string
  daysLeft: number
  latencyMs: number
  checkedAt: string
}

export interface RealitySummaryStatus {
  totalChecked: number
  totalCount?: number
  okCount: number
  warningCount: number
  errorCount: number
  items: RealityCheckItem[]
  lastCheckAt?: string
  checkedAt?: string
}

const normalizeRealityStatus = (res: any): RealitySummaryStatus => {
  if (res?.data && typeof res.data === 'object' && res.data.totalChecked !== undefined) {
    return res.data as RealitySummaryStatus
  }
  return res as RealitySummaryStatus
}

export const getRealityStatus = async (): Promise<RealitySummaryStatus> => {
  const res = await api.get<RealitySummaryStatus>('/inbounds/reality-status')
  return normalizeRealityStatus(res)
}

export const triggerRealityCheck = async (): Promise<RealitySummaryStatus> => {
  const res = await api.post<RealitySummaryStatus>('/inbounds/reality-status/check', undefined, {
    invalidateCache: false,
  })
  return normalizeRealityStatus(res)
}

export const checkRealityStatus = triggerRealityCheck
