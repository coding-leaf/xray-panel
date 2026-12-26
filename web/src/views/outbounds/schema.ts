import {
  applyTransportSettings,
  createJsonCorruptWarner,
  extractRawSockopt,
  extractTransportHost,
  extractXhttpExtra,
  mergeRawSockopt,
  parseAlpnString,
  parseJsonObject,
  splitDelimitedList,
} from '../../utils/xrayStream'
import { isProxyOutboundProtocol } from '../../utils/outboundEndpoint'
import type { OutboundFormState, OutboundItem, OutboundPayload, ParsedMuxConfig } from './types'

// 代理出站由表单托管的 settings 键（大小写不敏感剥离，防 Go JSON 大小写不敏感解码时旧值覆盖新值）
const PROXY_MANAGED_SETTING_KEYS = new Set([
  'address',
  'port',
  'id',
  'flow',
  'encryption',
  'security',
  'alterid',
  'password',
  'method',
  'user',
  'pass',
  'users',
  'multiplex',
])

const MULTIPLEX_MANAGED_KEYS = new Set([
  'maxinnerconns',
  'xudpmaxinnerconns',
  'xudpproxyudp443',
  'maxreusetimes',
  'xudpmaxreusetimes',
  'concurrency',
  'xudpconcurrency',
  'enabled',
])

const MULTIPLEX_MAX_INNER_CONNS = 32767
const MULTIPLEX_MAX_REUSE_TIMES = 2147483647

export function isMultiplexProtocol(protocol?: string | null): boolean {
  if (typeof protocol !== 'string') return false
  const normalized = protocol.trim().toLowerCase()
  return normalized === 'vless' || normalized === 'vmess'
}

export function isVisionFlowOutbound(
  form: Pick<OutboundFormState, 'protocol' | 'streamNetwork' | 'streamSecurity' | 'vlessFlow'>
): boolean {
  const flow = typeof form.vlessFlow === 'string' ? form.vlessFlow.trim().toLowerCase() : ''
  return (
    form.protocol?.trim().toLowerCase() === 'vless' &&
    form.streamNetwork === 'tcp' &&
    ['reality', 'tls'].includes(form.streamSecurity) &&
    (flow === 'xtls-rprx-vision' || flow === 'xtls-rprx-vision-udp443')
  )
}

function lookupKeyFold(obj: Record<string, any>, name: string): unknown {
  if (Object.prototype.hasOwnProperty.call(obj, name)) return obj[name]
  const target = name.toLowerCase()
  for (const key of Object.keys(obj)) {
    if (key.toLowerCase() === target) return obj[key]
  }
  return undefined
}

function findExplicitMultiplex(s: Record<string, any>): { exists: boolean; value: unknown } {
  let exists = false
  let value: unknown = undefined
  for (const key of Object.keys(s)) {
    if (key.toLowerCase() !== 'multiplex') continue
    if (!exists || key === 'multiplex') {
      exists = true
      value = s[key]
    }
  }
  return { exists, value }
}

function stripMultiplexManagedKeys(src: Record<string, any>): Record<string, any> {
  const out: Record<string, any> = {}
  for (const [key, val] of Object.entries(src)) {
    if (MULTIPLEX_MANAGED_KEYS.has(key.toLowerCase())) continue
    out[key] = val
  }
  return out
}

function normalizeProxyUDP443(raw: unknown): 'reject' | 'allow' | 'skip' {
  return raw === 'allow' || raw === 'skip' || raw === 'reject' ? raw : 'reject'
}

function toNonNegativeInt(raw: unknown, fallback: number, max: number): number {
  if (raw === undefined || raw === null || raw === '' || typeof raw === 'boolean') return fallback
  const n = Number(raw)
  if (!Number.isInteger(n)) return fallback
  if (n < 0) return 0
  return n > max ? max : n
}

function parseMultiplexObject(raw: Record<string, any>): ParsedMuxConfig | null {
  const maxInnerRaw = lookupKeyFold(raw, 'maxInnerConns')
  const xudpInnerRaw = lookupKeyFold(raw, 'xudpMaxInnerConns')
  const maxInnerConns = toNonNegativeInt(
    maxInnerRaw !== undefined ? maxInnerRaw : lookupKeyFold(raw, 'concurrency'),
    0,
    MULTIPLEX_MAX_INNER_CONNS
  )
  const xudpMaxInnerConns = toNonNegativeInt(
    xudpInnerRaw !== undefined ? xudpInnerRaw : lookupKeyFold(raw, 'xudpConcurrency'),
    0,
    MULTIPLEX_MAX_INNER_CONNS
  )
  if (maxInnerConns === 0 && xudpMaxInnerConns === 0) return null
  return {
    enabled: true,
    maxInnerConns,
    xudpMaxInnerConns,
    xudpProxyUDP443: normalizeProxyUDP443(lookupKeyFold(raw, 'xudpProxyUDP443')),
    maxReuseTimes: toNonNegativeInt(
      lookupKeyFold(raw, 'maxReuseTimes'),
      0,
      MULTIPLEX_MAX_REUSE_TIMES
    ),
    xudpMaxReuseTimes: toNonNegativeInt(
      lookupKeyFold(raw, 'xudpMaxReuseTimes'),
      0,
      MULTIPLEX_MAX_REUSE_TIMES
    ),
    isLegacy: false,
  }
}

function extractRawMultiplex(
  ob: Pick<OutboundItem, 'protocol' | 'settingsJson'>
): Record<string, any> | undefined {
  if (!isMultiplexProtocol(ob.protocol)) return undefined
  const s = parseJsonObject(ob.settingsJson)
  const explicit = findExplicitMultiplex(s)
  if (!explicit.exists) return undefined
  const obj = asPlainObject(explicit.value)
  if (!obj) return undefined
  const extra = stripMultiplexManagedKeys(obj)
  return Object.keys(extra).length > 0 ? extra : undefined
}

const isLegacyContainerKey = (key: string) => {
  const lower = key.toLowerCase()
  return lower === 'vnext' || lower === 'servers'
}

const asPlainObject = (val: unknown): Record<string, any> | null =>
  val && typeof val === 'object' && !Array.isArray(val) ? (val as Record<string, any>) : null

const nonEmptyString = (val: unknown): string =>
  typeof val === 'string' && val.trim() !== '' ? val.trim() : ''

function findLegacyList(s: Record<string, any>, name: 'vnext' | 'servers'): any[] {
  for (const key of Object.keys(s)) {
    if (key.toLowerCase() === name && Array.isArray(s[key])) return s[key]
  }
  return []
}

/** 剥离 vnext/servers 与托管键，仅保留 level/email/headers 等非托管扩展键 */
function stripManagedSettingKeys(src: Record<string, any>): Record<string, any> {
  const out: Record<string, any> = {}
  for (const [key, val] of Object.entries(src)) {
    if (isLegacyContainerKey(key) || PROXY_MANAGED_SETTING_KEYS.has(key.toLowerCase())) continue
    out[key] = val
  }
  return out
}

function toProxyPort(raw: unknown, fallback: number): number {
  const n = Number(raw)
  return Number.isInteger(n) && n > 0 ? n : fallback
}

export function parseConcurrency(val: unknown, fallback: number): number {
  if (val === undefined || val === null || val === '') return fallback
  const n = Number(val)
  return isNaN(n) ? fallback : n
}

export function parseMuxConfig(
  ob: Pick<OutboundItem, 'protocol' | 'settingsJson' | 'mux'>
): ParsedMuxConfig | null {
  if (!isMultiplexProtocol(ob.protocol)) return null

  const s = parseJsonObject(ob.settingsJson)
  const explicit = findExplicitMultiplex(s)
  if (explicit.exists) {
    // 显式 settings.multiplex（含 null/{}/全 0）完全屏蔽旧版顶层 ob.mux 回退
    const obj = asPlainObject(explicit.value)
    return obj ? parseMultiplexObject(obj) : null
  }

  const muxStr = ob.mux
  if (!muxStr || muxStr === '{}' || muxStr === 'null') return null
  const m = parseJsonObject(muxStr, (err) =>
    console.warn('Failed to parse outbound mux JSON:', err)
  )
  if (m.enabled !== true) return null

  const rawConc = m.concurrency
  const maxInnerConns =
    rawConc === undefined || rawConc === null || rawConc === '' || typeof rawConc === 'boolean'
      ? 8
      : (() => {
          const n = Number(rawConc)
          if (!Number.isInteger(n) || n === 0) return 8
          if (n < 0) return 0
          return Math.min(n, MULTIPLEX_MAX_INNER_CONNS)
        })()

  // 与后端保持 100% 一致：旧版 xudpConcurrency 缺省与 <= 0 统一映射为 0（不回退 16）
  const rawXudp = m.xudpConcurrency
  const xudpMaxInnerConns =
    rawXudp === undefined || rawXudp === null || rawXudp === '' || typeof rawXudp === 'boolean'
      ? 0
      : (() => {
          const n = Number(rawXudp)
          if (!Number.isInteger(n) || n <= 0) return 0
          return Math.min(n, MULTIPLEX_MAX_INNER_CONNS)
        })()

  if (maxInnerConns === 0 && xudpMaxInnerConns === 0) return null
  return {
    enabled: true,
    maxInnerConns,
    xudpMaxInnerConns,
    xudpProxyUDP443: normalizeProxyUDP443(m.xudpProxyUDP443),
    maxReuseTimes: 0,
    xudpMaxReuseTimes: 0,
    isLegacy: true,
  }
}

export function parseDialerProxy(streamSettingsStr?: string): string {
  if (!streamSettingsStr) return ''
  const s = parseJsonObject(streamSettingsStr, (err) =>
    console.warn('Failed to parse outbound streamSettings JSON:', err)
  )
  return s.sockopt?.dialerProxy || ''
}

export function createDefaultOutboundForm(): OutboundFormState {
  return {
    tag: '',
    protocol: 'vless',
    freedomDomainStrategy: 'UseIPv4',
    blackholeResponse: 'none',
    wgSecretKey: '',
    wgPeerPublicKey: '',
    wgEndpoint: '162.159.192.1:2408',
    wgAddress: '172.16.0.2/32',
    proxyHost: '',
    proxyPort: 443,
    proxyPassword: '',
    proxyUsername: '',
    vmessSecurity: 'auto',
    vmessAlterId: 0,
    ssMethod: '2022-blake3-aes-128-gcm',
    vlessFlow: '',
    vlessEncryption: 'none',
    streamNetwork: 'xhttp',
    streamSecurity: 'reality',
    xhttpPath: '/mbqyfa4grswh5ntz',
    xhttpHost: '',
    xhttpMode: 'auto',
    wsPath: '/ws',
    wsHost: '',
    grpcServiceName: 'xray-grpc',
    realityServerName: '',
    realityFingerprint: 'chrome',
    realityPublicKey: '',
    realityShortId: '0123456789abcdef',
    tlsServerName: '',
    tlsAlpn: '',
    tlsFingerprint: 'chrome',
    realitySpiderX: '',
    wgMtu: 1280,
    wgNoKernelTun: true,
    httpupgradePath: '/httpupgrade',
    httpupgradeHost: '',
    muxEnabled: false,
    muxMaxInnerConns: 8,
    muxXudpMaxInnerConns: 0,
    muxXudpProxyUDP443: 'reject',
    muxMaxReuseTimes: 0,
    muxXudpMaxReuseTimes: 0,
    rawMultiplex: undefined,
    sendThrough: '',
    targetStrategy: '',
    dialerProxy: '',
    rawSockopt: undefined,
    rawSettings: undefined,
    rawSettingsProtocol: undefined,
    xhttpExtra: undefined,
    xhttpExtraProtocol: undefined,
    legacyMultiEntryWarning: false,
  }
}

export function populateOutboundForm(ob: OutboundItem): OutboundFormState {
  const form = createDefaultOutboundForm()
  const onJsonError = createJsonCorruptWarner(`outbound ${ob.tag}`)

  form.tag = ob.tag || ''
  form.protocol = ob.protocol || 'vless'
  form.sendThrough = ob.sendThrough || ''
  form.targetStrategy = ob.targetStrategy === 'AsIs' ? '' : ob.targetStrategy || ''

  if (isMultiplexProtocol(ob.protocol)) {
    const parsedMux = parseMuxConfig(ob)
    if (parsedMux) {
      form.muxEnabled = true
      form.muxMaxInnerConns = parsedMux.maxInnerConns
      form.muxXudpMaxInnerConns = parsedMux.xudpMaxInnerConns
      form.muxXudpProxyUDP443 = parsedMux.xudpProxyUDP443
      form.muxMaxReuseTimes = parsedMux.maxReuseTimes
      form.muxXudpMaxReuseTimes = parsedMux.xudpMaxReuseTimes
      form.rawMultiplex = extractRawMultiplex(ob)
    }
  }

  const s = parseJsonObject(ob.settingsJson, (err) => onJsonError('settingsJson', err))
  const str = parseJsonObject(ob.streamSettings, (err) => onJsonError('streamSettings', err))

  if (str.sockopt && typeof str.sockopt === 'object') {
    form.dialerProxy = str.sockopt.dialerProxy || ''
    form.rawSockopt = extractRawSockopt(
      str.sockopt,
      ob.protocol === 'freedom' ? ['dialerProxy', 'domainStrategy'] : ['dialerProxy']
    )
  }

  form.streamNetwork = str.network || 'tcp'
  form.streamSecurity = str.security || 'none'
  if (ob.protocol === 'freedom') {
    form.freedomDomainStrategy =
      str.sockopt?.domainStrategy ||
      s.domainStrategy ||
      (ob.targetStrategy && ob.targetStrategy !== 'AsIs' ? ob.targetStrategy : '') ||
      'UseIPv4'
    form.targetStrategy = ''
  } else {
    form.freedomDomainStrategy = s.domainStrategy || 'UseIPv4'
  }
  form.blackholeResponse = s.response?.type || 'none'

  if (['freedom', 'blackhole', 'wireguard', 'socks', 'http', 'dns'].includes(ob.protocol)) {
    form.streamNetwork = 'tcp'
    form.streamSecurity = 'none'
    form.vlessFlow = ''
  } else if (['vmess', 'shadowsocks'].includes(ob.protocol) && form.streamSecurity === 'reality') {
    form.streamSecurity = 'none'
  }

  if (str.xhttpSettings) {
    form.xhttpPath = str.xhttpSettings.path || '/mbqyfa4grswh5ntz'
    form.xhttpHost = extractTransportHost(str.xhttpSettings)
    form.xhttpMode = str.xhttpSettings.mode || 'auto'
    form.xhttpExtra = extractXhttpExtra(str.xhttpSettings)
    form.xhttpExtraProtocol = ob.protocol
  }
  if (str.wsSettings) {
    form.wsPath = str.wsSettings.path || '/ws'
    form.wsHost = extractTransportHost(str.wsSettings)
  }
  if (str.grpcSettings) {
    form.grpcServiceName = str.grpcSettings.serviceName || 'xray-grpc'
  }
  if (str.realitySettings) {
    form.realityServerName = str.realitySettings.serverName || ''
    form.realityPublicKey = str.realitySettings.publicKey || ''
    form.realityShortId = str.realitySettings.shortId || ''
    form.realityFingerprint = str.realitySettings.fingerprint || 'chrome'
    form.realitySpiderX = str.realitySettings.spiderX || ''
  }
  if (str.tlsSettings) {
    form.tlsServerName = str.tlsSettings.serverName || ''
    form.tlsFingerprint = str.tlsSettings.fingerprint || 'chrome'
    form.tlsAlpn = parseAlpnString(str.tlsSettings.alpn, ',')
  }
  if (str.httpupgradeSettings) {
    form.httpupgradePath = str.httpupgradeSettings.path || '/httpupgrade'
    form.httpupgradeHost = extractTransportHost(str.httpupgradeSettings)
  }

  if (ob.protocol === 'wireguard') {
    form.wgSecretKey = s.secretKey || ''
    form.wgAddress = (s.address || ['172.16.0.2/32'])[0]
    form.wgMtu = s.mtu !== undefined ? s.mtu : 1280
    form.wgNoKernelTun = s.noKernelTun !== undefined ? s.noKernelTun : true
    if (s.peers?.[0]) {
      form.wgEndpoint = s.peers[0].endpoint || ''
      form.wgPeerPublicKey = s.peers[0].publicKey || ''
    }
  } else if (isProxyOutboundProtocol(ob.protocol)) {
    populateProxySettings(form, ob.protocol, s)
  }

  return form
}

/**
 * 双兼容读取代理出站：顶层 address 为非空字符串时走扁平分支，否则回退旧版 vnext/servers，两者严格互斥。
 */
function populateProxySettings(
  form: OutboundFormState,
  protocol: string,
  s: Record<string, any>
): void {
  const isFlat = nonEmptyString(s.address) !== ''
  const defaultPort = ['socks', 'http'].includes(protocol) ? 1080 : 443
  // 扁平分支 entry/user 均指向顶层；旧版分支指向首个嵌套节点及其首个用户
  let entry: Record<string, any> = s
  let user: Record<string, any> = s
  let extras: Record<string, any> = s

  if (!isFlat) {
    const vnext = findLegacyList(s, 'vnext')
    const servers = findLegacyList(s, 'servers')
    const vnext0 = asPlainObject(vnext[0]) || {}
    const servers0 = asPlainObject(servers[0]) || {}
    const vnextUsers = Array.isArray(vnext0.users) ? vnext0.users : []
    const serversUsers = Array.isArray(servers0.users) ? servers0.users : []
    const vnextUser0 = asPlainObject(vnextUsers[0]) || {}
    const serversUser0 = asPlainObject(serversUsers[0]) || {}

    const useVnext = protocol === 'vless' || protocol === 'vmess'
    entry = useVnext ? vnext0 : servers0
    const users = useVnext ? vnextUsers : serversUsers
    user = useVnext
      ? vnextUser0
      : protocol === 'socks' || protocol === 'http'
        ? serversUser0
        : entry

    form.legacyMultiEntryWarning = vnext.length > 1 || servers.length > 1 || users.length > 1
    extras = { ...vnext0, ...vnextUser0, ...servers0, ...serversUser0, ...s }
  }

  form.proxyHost = nonEmptyString(entry.address)
  form.proxyPort = toProxyPort(entry.port, defaultPort)

  if (protocol === 'vless') {
    form.proxyPassword = user.id || user.password || ''
    // 旧版仅在顶层 flow 为非空字符串时覆盖 users[0].flow；缺省流控回填 'none'，不自动升级 Vision
    const flow = nonEmptyString(s.flow) || (isFlat ? '' : nonEmptyString(user.flow))
    form.vlessFlow = flow && flow !== 'none' ? flow : 'none'
    form.vlessEncryption = nonEmptyString(user.encryption) || 'none'
  } else if (protocol === 'vmess') {
    form.proxyPassword = user.id || ''
    form.vmessSecurity = nonEmptyString(user.security) || 'auto'
  } else if (protocol === 'trojan' || protocol === 'shadowsocks') {
    form.proxyPassword = entry.password || ''
    if (protocol === 'shadowsocks') {
      form.ssMethod = nonEmptyString(entry.method) || '2022-blake3-aes-128-gcm'
    }
  } else {
    // socks / http：扁平格式为顶层 user/pass，兼容扁平条目下残留的 users[0]
    const flatUsers = isFlat && Array.isArray(s.users) ? asPlainObject(s.users[0]) : null
    const cred = isFlat && s.user === undefined && flatUsers ? flatUsers : user
    form.proxyUsername = typeof cred.user === 'string' ? cred.user : ''
    form.proxyPassword = typeof cred.pass === 'string' ? cred.pass : ''
  }

  const raw = stripManagedSettingKeys(extras)
  form.rawSettings = Object.keys(raw).length > 0 ? raw : undefined
  form.rawSettingsProtocol = protocol
}

/** 输出 Xray v26.12.22 扁平代理出站 settings，并无损合并同协议非托管扩展键 */
function buildProxySettings(form: OutboundFormState): Record<string, any> {
  const base = form.rawSettingsProtocol === form.protocol ? form.rawSettings || {} : {}
  const extras = stripManagedSettingKeys({ ...base })
  const out: Record<string, any> = { address: form.proxyHost.trim(), port: form.proxyPort }

  if (form.protocol === 'vless') {
    const isTcp = form.streamNetwork === 'tcp'
    const isTlsOrReality = ['reality', 'tls'].includes(form.streamSecurity)
    const flowVal = isTcp && isTlsOrReality ? form.vlessFlow || '' : ''
    const effectiveFlow = flowVal && flowVal !== 'none' ? flowVal : ''
    out.id = form.proxyPassword
    out.encryption = form.vlessEncryption?.trim() || 'none'
    if (effectiveFlow) out.flow = effectiveFlow
  } else if (form.protocol === 'vmess') {
    out.id = form.proxyPassword
    out.security = form.vmessSecurity || 'auto'
  } else if (form.protocol === 'trojan') {
    out.password = form.proxyPassword
  } else if (form.protocol === 'shadowsocks') {
    out.method = form.ssMethod || '2022-blake3-aes-128-gcm'
    out.password = form.proxyPassword
  } else {
    // socks / http：Xray 仅在 len(user) > 0 时启用认证
    const username = form.proxyUsername?.trim() || ''
    if (username) {
      out.user = username
      if (form.proxyPassword) out.pass = form.proxyPassword
    }
  }

  if (isMultiplexProtocol(form.protocol) && form.muxEnabled && !isVisionFlowOutbound(form)) {
    const maxInnerConns = Number(form.muxMaxInnerConns) || 0
    const xudpMaxInnerConns = Number(form.muxXudpMaxInnerConns) || 0
    if (maxInnerConns > 0 || xudpMaxInnerConns > 0) {
      const extraMux = form.rawMultiplex ? stripMultiplexManagedKeys(form.rawMultiplex) : {}
      const multiplex: Record<string, any> = {
        ...extraMux,
        maxInnerConns,
        xudpMaxInnerConns,
        xudpProxyUDP443: normalizeProxyUDP443(form.muxXudpProxyUDP443),
      }
      const maxReuseTimes = Number(form.muxMaxReuseTimes) || 0
      const xudpMaxReuseTimes = Number(form.muxXudpMaxReuseTimes) || 0
      if (maxReuseTimes > 0) multiplex.maxReuseTimes = maxReuseTimes
      if (xudpMaxReuseTimes > 0) multiplex.xudpMaxReuseTimes = xudpMaxReuseTimes
      out.multiplex = multiplex
    }
  }

  return { ...extras, ...out }
}

export function buildSettingsJSON(form: OutboundFormState): string {
  if (form.protocol === 'freedom' || form.protocol === 'dns') return '{}'
  if (form.protocol === 'blackhole') {
    return JSON.stringify({ response: { type: form.blackholeResponse || 'none' } })
  }
  if (form.protocol === 'wireguard') {
    return JSON.stringify({
      secretKey: form.wgSecretKey,
      address: [form.wgAddress || '172.16.0.2/32'],
      noKernelTun: form.wgNoKernelTun !== false,
      mtu: form.wgMtu || 1280,
      peers: [{ endpoint: form.wgEndpoint, publicKey: form.wgPeerPublicKey }],
    })
  }
  if (isProxyOutboundProtocol(form.protocol)) {
    return JSON.stringify(buildProxySettings(form))
  }
  return '{}'
}

export function buildStreamSettingsJSON(form: OutboundFormState): string {
  if (['blackhole', 'dns'].includes(form.protocol)) return ''

  const sockopt = mergeRawSockopt(form.rawSockopt, {
    dialerProxy: form.dialerProxy?.trim() || undefined,
    ...(form.protocol === 'freedom'
      ? { domainStrategy: form.freedomDomainStrategy || 'UseIPv4' }
      : {}),
  })

  if (['freedom', 'wireguard', 'socks', 'http'].includes(form.protocol)) {
    return sockopt ? JSON.stringify({ sockopt }, null, 2) : ''
  }

  // vmess 与 shadowsocks 禁止 REALITY
  const security =
    ['vmess', 'shadowsocks'].includes(form.protocol) && form.streamSecurity === 'reality'
      ? 'none'
      : form.streamSecurity

  const stream: Record<string, any> = {
    network: form.streamNetwork,
    security,
  }

  applyTransportSettings(stream, {
    network: form.streamNetwork,
    xhttpPath: form.xhttpPath,
    xhttpHost: form.xhttpHost,
    xhttpMode: form.xhttpMode,
    xhttpExtra:
      form.streamNetwork === 'xhttp' && form.xhttpExtraProtocol === form.protocol
        ? form.xhttpExtra
        : undefined,
    wsPath: form.wsPath,
    wsHost: form.wsHost,
    grpcServiceName: form.grpcServiceName,
    httpupgradePath: form.httpupgradePath,
    httpupgradeHost: form.httpupgradeHost,
  })

  if (security === 'reality') {
    stream.realitySettings = {
      serverName: form.realityServerName || '',
      publicKey: form.realityPublicKey || '',
      shortId: form.realityShortId || '',
      fingerprint: form.realityFingerprint || 'chrome',
      ...(form.realitySpiderX ? { spiderX: form.realitySpiderX } : {}),
    }
  } else if (security === 'tls') {
    const alpnList = splitDelimitedList(form.tlsAlpn)
    stream.tlsSettings = {
      serverName: form.tlsServerName || '',
      fingerprint: form.tlsFingerprint || 'chrome',
      ...(alpnList.length > 0 ? { alpn: alpnList } : {}),
    }
  }

  if (sockopt) stream.sockopt = sockopt
  return JSON.stringify(stream, null, 2)
}

export function sanitizeOutboundPayload(form: OutboundFormState): OutboundPayload {
  const normalizedTargetStrategy =
    form.protocol === 'freedom' || form.targetStrategy?.trim() === 'AsIs'
      ? ''
      : form.targetStrategy?.trim() || ''

  return {
    tag: form.tag.trim(),
    protocol: form.protocol,
    sendThrough: form.sendThrough?.trim() || '',
    targetStrategy: normalizedTargetStrategy,
    settingsJson: buildSettingsJSON(form),
    streamSettings: buildStreamSettingsJSON(form),
    // 统一发送空对象，清理服务端遗留的顶层 ob.Mux
    mux: '{}',
  }
}
