export { CLIENT_FINGERPRINT_OPTIONS } from '../../constants/xray'
export {
  getDefaultInboundFormData,
  populateInboundForm,
  sanitizeInboundPayload,
  buildSettingsJSON,
  buildStreamSettingsJSON,
  buildSniffingJSON,
  buildInboundPayload,
} from './schema'

export interface SubRouteItem {
  id: string
  name: string
  routeId: number
  sortOrder?: number
  outboundTag: string
  enabled: boolean
  allowedUsers?: string[]
}

export interface InboundItem {
  id: number
  nodeId?: number
  tag: string
  port: number
  listen: string
  protocol: string
  settingsJson?: string
  streamSettings?: string
  streamSettingsJson?: string
  sniffing?: string
  sniffingJson?: string
  remark?: string
  externalPort?: number
  externalHost?: string
  routeId?: number
  sortOrder?: number
  subRoutesJson?: string
  subRoutes?: SubRouteItem[]
  boundUserEmail?: string
  upBytes?: number
  downBytes?: number
  enabled?: boolean
  subExposed?: boolean
  realityPublicKey?: string
  createdAt?: string
  updatedAt?: string
  latencyMs?: number
  isAlive?: boolean
}

export interface InboundFormData {
  id: number
  nodeId: number
  tag: string
  remark: string
  listen: string
  port: number
  externalPort: number
  externalHost: string
  routeId: number
  sortOrder: number
  subRoutes: SubRouteItem[]
  boundUserEmail: string
  subExposed: boolean
  protocol: string
  vlessFlow: string
  network: string
  security: string
  selectedUserEmails: string[]
  xhttpPath: string
  xhttpMode: string
  wsPath: string
  grpcService: string
  httpupgradePath: string
  httpupgradeHost: string
  kcpHeaderType: string
  kcpSeed: string
  kcpMtu: number
  kcpTti: number
  kcpUplinkCapacity: number
  kcpDownlinkCapacity: number
  kcpCongestion: boolean
  realityTarget: string
  realityServerNames: string
  realityPrivateKey: string
  realityPublicKey: string
  realityShortIds: string
  tlsServerName: string
  tlsCertFile: string
  tlsKeyFile: string
  tlsAlpn: string
  fallbacksEnabled: boolean
  fallbackDest: string
  fallbackXver: number
  fallbackAlpn: string
  fallbackPath: string
  socksAuth: string
  socksUdp: boolean
  socksUsername: string
  socksPassword: string
  httpUsername: string
  httpPassword: string
  dokoAddress: string
  dokoPort: number
  dokoNetwork: string
  ssMethod: string
  ssPassword: string
  sniffingEnabled: boolean
  sniffingRouteOnly: boolean
  sniffingDestOverride: string[]
  sniffingMetadataOnly: boolean
  sniffingDomainsExcluded: string
  sniffingIpsExcluded: string
  acceptProxyProtocol: boolean
  rawSockopt?: Record<string, any>
  clientFingerprint: string
  vmessAlterId: number
  vmessDisableInsecure: boolean
  trojanPassword: string
  ssNetwork: 'tcp,udp' | 'tcp' | 'udp'
  ssIvCheck: boolean
  socksIp: string
  httpAllowTransparent: boolean
  httpTimeout: number
  dokoFollowRedirect: boolean
  dokoTimeout: number
}

export interface InboundPayload {
  id: number
  nodeId: number
  tag: string
  remark?: string
  port: number
  externalPort: number
  externalHost: string
  routeId: number
  sortOrder: number
  subRoutesJson: string
  boundUserEmail: string
  listen: string
  protocol: string
  settingsJson: string
  streamSettings: string
  sniffingJson: string
  enabled: boolean
  subExposed: boolean
}
