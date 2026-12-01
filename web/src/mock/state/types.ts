export interface MockState {
  inbounds: any[]
  outbounds: any[]
  routing: any
  dns: any
  users: any[]
  nodes?: any[]
  logs: string[]
  auditLogs?: any[]
  settings?: any
  snapshots?: any[]
  geodata?: any
}

export interface MockNodeCommandRecord {
  id: string
  nodeId: number
  type: 'log_tail' | 'geodata_update'
  service?: string
  lines?: number
  createdAt: string
  pollCount: number
}

export interface MockRequestContext {
  url: string
  cleanUrl: string
  method: string
  data?: any
  state: MockState
}

export type MockHandler = (ctx: MockRequestContext) => Promise<any> | null
