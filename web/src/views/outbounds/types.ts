export { generateSecureUuid, generateSecurePassword } from '../../utils/crypto'
export {
  isMultiplexProtocol,
  isVisionFlowOutbound,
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
  /** @deprecated Xray 扁平 VMess 出站已移除 alterId，仅为兼容旧调用方保留，不再写出 */
  vmessAlterId?: number
  ssMethod?: string
  vlessFlow: string
  vlessEncryption?: string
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
  muxMaxInnerConns: number
  muxXudpMaxInnerConns: number
  muxXudpProxyUDP443: 'reject' | 'allow' | 'skip'
  muxMaxReuseTimes: number
  muxXudpMaxReuseTimes: number
  /** 读回时保留的 settings.multiplex 未知扩展键 */
  rawMultiplex?: Record<string, any>
  sendThrough: string
  targetStrategy: string
  dialerProxy: string
  rawSockopt?: Record<string, any>
  /** 读回时保留的非托管 settings 扩展键（如 level/email/headers），仅在协议一致时合并写回 */
  rawSettings?: Record<string, any>
  rawSettingsProtocol?: string
  /** 保留的 xhttpSettings.extra 扩展对象（仅在协议未切换且 network==='xhttp' 时写回） */
  xhttpExtra?: Record<string, any>
  xhttpExtraProtocol?: string
  /** 旧版嵌套配置含多个 vnext/servers/users 条目，保存后仅保留首个扁平端点 */
  legacyMultiEntryWarning?: boolean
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

export interface ParsedMuxConfig {
  enabled: boolean
  maxInnerConns: number
  xudpMaxInnerConns: number
  xudpProxyUDP443: 'reject' | 'allow' | 'skip'
  maxReuseTimes: number
  xudpMaxReuseTimes: number
  isLegacy?: boolean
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
