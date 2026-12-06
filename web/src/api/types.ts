export interface MessageResponse {
  message: string
}

export interface UserItem {
  id: number
  email: string
  uuid?: string
  subToken?: string
  inboundTags?: string
  inboundTag?: string
  flow?: string
  remark?: string
  totalBytes: number
  upBytes: number
  downBytes: number
  expireTime: number
  resetDay: number
  ipLimit: number
  enabled: boolean
  isOnline?: boolean
  upSpeed?: number
  downSpeed?: number
  onlineIpCount?: number
  onlineIps?: string[]
  suspendedUntil?: number
  [key: string]: any
}

export interface UserSpeedItem {
  email?: string
  upSpeed: number
  downSpeed: number
  lastActive?: number
  isOnline: boolean
  onlineIpCount: number
  onlineIps: string[]
  suspendedUntil: number
}

export interface TrafficRecord {
  id: number
  userId: number
  date: string
  upBytes: number
  downBytes: number
  totalBytes?: number
}

export interface UserShareNode {
  tag: string
  protocol?: string
  remark?: string
  shareLink?: string
  singleSub?: string
  url?: string
}

export interface UserShareData {
  userId?: number
  email?: string
  subToken?: string
  token?: string
  subUrl?: string
  allSubUrl?: string
  nodes?: UserShareNode[]
  links?: (string | { tag: string; url?: string; shareLink?: string })[]
  user?: UserItem
}

export interface InboundItem {
  id: number
  nodeId?: number
  tag: string
  remark?: string
  protocol: string
  listen?: string
  port: number
  externalHost?: string
  externalPort?: number
  settings?: string
  settingsJson?: string
  streamSettings?: string
  streamSettingsJson?: string
  sniffing?: string
  sniffingJson?: string
  subRoutesJson?: string
  subExposed?: boolean
  enabled?: boolean
  upBytes?: number
  downBytes?: number
  realityPublicKey?: string
  [key: string]: any
}

export interface OutboundItem {
  tag: string
  protocol: string
  settings?: any
  settingsJson?: string
  streamSettings?: any
  mux?: any
  sendThrough?: string
  [key: string]: any
}

export interface RoutingRule {
  type?: string
  domain?: string[]
  ip?: string[]
  port?: string
  sourcePort?: string
  network?: string
  source?: string[]
  user?: string[]
  inboundTag?: string[]
  protocol?: string[]
  attrs?: string
  outboundTag?: string
  balancerTag?: string
  [key: string]: any
}

export interface RoutingConfig {
  domainStrategy: string
  domainMatcher?: string
  rules: RoutingRule[]
  balancers?: any[]
  [key: string]: any
}

export interface DnsConfig {
  queryStrategy: string
  disableCache: boolean
  clientIp?: string
  servers: any[]
  hosts: Record<string, any>
  [key: string]: any
}
