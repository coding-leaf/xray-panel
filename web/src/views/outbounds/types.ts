export { generateSecureUuid, generateSecurePassword } from '../../utils/crypto'
export {
  parseConcurrency,
  parseMuxConfig,
  parseDialerProxy,
  createDefaultOutboundForm,
  populateOutboundForm,
  buildSettingsJSON,
  buildStreamSettingsJSON,
  sanitizeOutboundPayload,
} from './schema'
export {
  parseMuxSummary,
  getProtocolBadgeVariant,
  getUsageDesc,
  getTargetEndpoint,
  getOutboundStreamInfo,
  getParsedSettings,
  formatSettingsSummary,
  formatJsonPretty,
} from './formatters'
export {
  RELAY_SUPPORTED_PROTOCOLS,
  isRelaySupportedProtocol,
  buildOutboundFormFromInbound,
} from './relay'

export interface OutboundItem {
  tag: string
  protocol: string // freedom, blackhole, wireguard, vless, vmess, trojan, shadowsocks, socks, http, dns
  sendThrough?: string
  targetStrategy?: string
  settingsJson?: string
  streamSettings?: string
  mux?: string
}

export interface OutboundFormState {
  tag: string
  protocol: string
  freedomDomainStrategy: string
  blackholeResponse: string
  wgSecretKey: string
  wgPeerPublicKey: string
  wgEndpoint: string
  wgAddress: string
  proxyHost: string
  proxyPort: number
  proxyPassword: string
  proxyUsername?: string
  vmessSecurity?: string
  vmessAlterId?: number
  ssMethod?: string
  vlessFlow: string
  streamNetwork: string
  streamSecurity: string
  xhttpPath: string
  xhttpHost: string
  xhttpMode: string
  wsPath: string
  wsHost: string
  grpcServiceName: string
  realityServerName: string
  realityFingerprint: string
  realityPublicKey: string
  realityShortId: string
  tlsServerName: string
  tlsAlpn: string
  tlsFingerprint: string
  realitySpiderX: string
  wgMtu: number
  wgNoKernelTun: boolean
  httpupgradePath: string
  httpupgradeHost: string
  muxEnabled: boolean
  muxConcurrency: number
  muxXudpConcurrency: number
  muxXudpProxyUDP443: 'reject' | 'allow' | 'skip'
  sendThrough: string
  targetStrategy: string
  dialerProxy: string
  rawSockopt?: Record<string, any>
}

export interface OutboundPayload {
  tag: string
  protocol: string
  settingsJson: string
  streamSettings: string
  sendThrough?: string
  targetStrategy?: string
  mux?: string
}

export interface MuxConfig {
  enabled: boolean
  concurrency: number
  xudpConcurrency: number
  xudpProxyUDP443: 'reject' | 'allow' | 'skip'
}

export interface RelayInboundCandidate {
  id: number
  nodeId?: number
  tag: string
  port: number
  protocol: string
  remark?: string
  enabled?: boolean
  externalPort?: number
  externalHost?: string
  settingsJson?: string
  streamSettings?: string
  streamSettingsJson?: string
  realityPublicKey?: string
}

export interface RelayImportNodeMeta {
  id: number
  name: string
  host: string
}

export interface RelayImportResult {
  form: OutboundFormState
  missingAddress: boolean
  missingRealityPublicKey: boolean
  isMasterTarget: boolean
}
