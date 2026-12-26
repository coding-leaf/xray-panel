import { generateSubToken } from '../../utils/crypto'
import { safeJsonParse } from '../../utils/json'
import { nextUid } from '../../utils/uid'
import {
  applyTransportSettings,
  createJsonCorruptWarner,
  extractInboundAccounts,
  extractInboundClients,
  extractRawSockopt,
  extractRealityTarget,
  extractTransportHost,
  extractXhttpExtra,
  mergeRawSockopt,
  parseAlpnString,
  parseInboundStream,
  parseJsonObject,
  resolveShadowsocksMethod,
  splitDelimitedList,
} from '../../utils/xrayStream'
import type { InboundFormData, InboundItem, InboundPayload, SubRouteItem } from './types'

const NON_STREAM_PROTOCOLS = ['socks', 'http', 'dokodemo-door', 'shadowsocks']
const NO_STREAM_JSON_PROTOCOLS = ['socks', 'http', 'dokodemo-door']
const DYNAMIC_USER_PROTOCOLS = ['vless', 'vmess', 'trojan', 'shadowsocks']
const DEFAULT_SNIFF_DEST = ['http', 'tls', 'quic']
const DEFAULT_INBOUND_XHTTP_EXTRA: Record<string, any> = {
  xPaddingBytes: '100-1000',
  scMaxEachPostBytes: '500000-1000000',
  scStreamUpServerSecs: '20-80',
}

function pickStringCI(obj: Record<string, any>, keys: readonly string[]): string {
  for (const target of keys) {
    const lower = target.toLowerCase()
    if (Object.prototype.hasOwnProperty.call(obj, target)) {
      const val = obj[target]
      if (typeof val === 'string' && val.trim() !== '') return val.trim()
    }
    for (const k of Object.keys(obj)) {
      if (k.toLowerCase() === lower) {
        const val = obj[k]
        if (typeof val === 'string' && val.trim() !== '') return val.trim()
      }
    }
  }
  return ''
}

function pickPositiveIntCI(obj: Record<string, any>, keys: readonly string[]): number {
  for (const target of keys) {
    const lower = target.toLowerCase()
    const check = (val: unknown): number => {
      if (typeof val === 'boolean' || val === null || val === undefined || val === '') return 0
      const n = Number(val)
      return Number.isInteger(n) && n > 0 ? n : 0
    }
    if (Object.prototype.hasOwnProperty.call(obj, target)) {
      const hit = check(obj[target])
      if (hit > 0) return hit
    }
    for (const k of Object.keys(obj)) {
      if (k.toLowerCase() === lower) {
        const hit = check(obj[k])
        if (hit > 0) return hit
      }
    }
  }
  return 0
}

export function getDefaultInboundFormData(
  usersList: any[] = [],
  defaultSubExposed = true
): InboundFormData {
  return {
    id: 0,
    nodeId: 0,
    tag: 'vless-tcp',
    remark: '',
    listen: '0.0.0.0',
    port: 443,
    externalPort: 443,
    externalHost: '',
    routeId: 0,
    sortOrder: 0,
    subRoutes: [],
    boundUserEmail: '',
    subExposed: defaultSubExposed,
    protocol: 'vless',
    vlessFlow: 'xtls-rprx-vision',
    network: 'tcp',
    security: 'reality',
    selectedUserEmails: defaultSubExposed ? usersList.map((u) => u.email) : [],
    xhttpPath: '/' + generateSubToken().slice(0, 10),
    xhttpHost: '',
    xhttpMode: 'auto',
    xhttpExtra: undefined,
    preserveExistingXhttpExtra: false,
    wsPath: '/ws',
    wsHost: '',
    grpcService: 'xray-grpc',
    httpupgradePath: '/httpupgrade',
    httpupgradeHost: '',
    kcpHeaderType: 'none',
    kcpSeed: '',
    kcpMtu: 1350,
    kcpTti: 50,
    kcpUplinkCapacity: 5,
    kcpDownlinkCapacity: 20,
    kcpCongestion: false,
    realityTarget: '',
    realityServerNames: '',
    realityPrivateKey: '',
    realityPublicKey: '',
    realityShortIds: '0123456789abcdef',
    tlsServerName: '',
    tlsCertFile: '',
    tlsKeyFile: '',
    tlsAlpn: '',
    fallbacksEnabled: false,
    fallbackDest: '80',
    fallbackXver: 0,
    fallbackAlpn: '',
    fallbackPath: '',
    socksAuth: 'noauth',
    socksUdp: true,
    socksUsername: '',
    socksPassword: '',
    httpUsername: '',
    httpPassword: '',
    dokoAddress: '127.0.0.1',
    dokoPort: 53,
    dokoNetwork: 'tcp,udp',
    ssMethod: '2022-blake3-aes-128-gcm',
    ssPassword: '',
    sniffingEnabled: true,
    sniffingRouteOnly: true,
    sniffingDestOverride: [...DEFAULT_SNIFF_DEST],
    sniffingMetadataOnly: false,
    sniffingDomainsExcluded: '',
    sniffingIpsExcluded: '',
    acceptProxyProtocol: false,
    rawSockopt: undefined,
    clientFingerprint: '',
    trojanPassword: '',
    ssNetwork: 'tcp,udp',
    socksIp: '127.0.0.1',
    httpAllowTransparent: false,
    dokoFollowRedirect: false,
  }
}

export function populateInboundForm(inb: InboundItem, usersList: any[] = []): InboundFormData {
  const form = getDefaultInboundFormData(usersList, inb.subExposed !== false)
  const onJsonError = createJsonCorruptWarner(`inbound ${inb.tag}`)

  form.id = inb.id
  form.nodeId = Number(inb.nodeId || 0)
  form.tag = inb.tag
  form.remark = inb.remark || ''
  form.listen = inb.listen || '0.0.0.0'
  form.port = inb.port
  form.externalPort = inb.externalPort || 0
  form.externalHost = inb.externalHost || ''
  form.routeId = inb.routeId || 0
  form.sortOrder = inb.sortOrder || 0
  form.boundUserEmail = inb.boundUserEmail || ''
  form.subExposed = inb.subExposed !== false
  form.protocol = inb.protocol

  const parsedSubRoutes = safeJsonParse<unknown>(inb.subRoutesJson, [], (err) =>
    onJsonError('subRoutesJson', err)
  )
  const srs: SubRouteItem[] = Array.isArray(parsedSubRoutes) ? parsedSubRoutes : []
  form.subRoutes = srs.map((r: any) => ({
    ...r,
    name: r.name || r.remark || '',
    sortOrder: Number(r.sortOrder || 0),
    allowedUsers: Array.isArray(r.allowedUsers) ? r.allowedUsers : [],
  }))

  const settings = parseJsonObject(inb.settingsJson, (err) => onJsonError('settingsJson', err))
  const stream = parseInboundStream(inb, (err) => onJsonError('streamSettings', err))

  const isTcp = (stream.network || (inb.protocol === 'vless' ? 'tcp' : '')) === 'tcp'
  const isTlsOrReality = ['reality', 'tls'].includes(stream.security || 'none')
  if (inb.protocol !== 'vless' || !isTcp || !isTlsOrReality) {
    form.vlessFlow = 'none'
  } else if (settings.flow === 'none') {
    form.vlessFlow = 'none'
  } else if (typeof settings.flow === 'string' && settings.flow.trim() !== '') {
    form.vlessFlow = settings.flow.trim()
  } else {
    form.vlessFlow = 'xtls-rprx-vision'
  }

  const assignedEmails: string[] = []
  if (DYNAMIC_USER_PROTOCOLS.includes(inb.protocol)) {
    for (const c of extractInboundClients(settings)) {
      if (c?.email) assignedEmails.push(c.email)
    }
    for (const u of usersList) {
      const tags = splitDelimitedList(u.inboundTags || u.inboundTag)
      if (tags.includes(inb.tag) && !assignedEmails.includes(u.email)) {
        assignedEmails.push(u.email)
      }
    }
  }
  form.selectedUserEmails = assignedEmails

  if (settings.fallbacks?.length > 0) {
    const fb = settings.fallbacks[0]
    form.fallbacksEnabled = true
    form.fallbackDest = fb.dest || '80'
    form.fallbackXver = fb.xver || 0
    form.fallbackAlpn = fb.alpn || ''
    form.fallbackPath = fb.path || ''
  }

  if (inb.protocol === 'socks') {
    const acc = extractInboundAccounts(settings)[0]
    form.socksAuth = settings.auth || 'noauth'
    form.socksUdp = settings.udp !== false
    form.socksIp = settings.ip || '127.0.0.1'
    form.socksUsername = acc?.user || ''
    form.socksPassword = acc?.pass || ''
  } else if (inb.protocol === 'http') {
    const acc = extractInboundAccounts(settings)[0]
    form.httpAllowTransparent = settings.allowTransparent === true
    form.httpUsername = acc?.user || ''
    form.httpPassword = acc?.pass || ''
  } else if (inb.protocol === 'shadowsocks') {
    form.ssMethod = resolveShadowsocksMethod(settings)
    form.ssPassword = settings.password || ''
    form.ssNetwork = settings.network || 'tcp,udp'
  } else if (inb.protocol === 'trojan') {
    form.trojanPassword = settings.password || ''
  } else if (inb.protocol === 'dokodemo-door') {
    form.dokoAddress = pickStringCI(settings, ['address', 'rewriteAddress']) || '127.0.0.1'
    form.dokoPort = pickPositiveIntCI(settings, ['port', 'rewritePort']) || 53
    form.dokoNetwork = pickStringCI(settings, ['network', 'allowedNetwork']) || 'tcp,udp'
    form.dokoFollowRedirect = settings.followRedirect === true
  }

  form.network = stream.network || 'tcp'
  form.security = stream.security || 'none'
  form.preserveExistingXhttpExtra = stream.network === 'xhttp' || Boolean(stream.xhttpSettings)
  if (stream.xhttpSettings) {
    form.xhttpPath = stream.xhttpSettings.path || ''
    form.xhttpHost = extractTransportHost(stream.xhttpSettings)
    form.xhttpMode = stream.xhttpSettings.mode || 'auto'
    form.xhttpExtra = extractXhttpExtra(stream.xhttpSettings)
  }
  if (stream.wsSettings) {
    form.wsPath = stream.wsSettings.path || ''
    form.wsHost = extractTransportHost(stream.wsSettings)
  }
  if (stream.grpcSettings) {
    form.grpcService = stream.grpcSettings.serviceName || ''
  }
  if (stream.httpupgradeSettings) {
    form.httpupgradePath = stream.httpupgradeSettings.path || '/httpupgrade'
    form.httpupgradeHost = extractTransportHost(stream.httpupgradeSettings)
  }
  if (stream.kcpSettings) {
    form.kcpHeaderType = stream.kcpSettings.header?.type || 'none'
    form.kcpSeed = stream.kcpSettings.seed || ''
    form.kcpMtu = stream.kcpSettings.mtu || 1350
    form.kcpTti = stream.kcpSettings.tti || 50
    form.kcpUplinkCapacity = stream.kcpSettings.uplinkCapacity || 5
    form.kcpDownlinkCapacity = stream.kcpSettings.downlinkCapacity || 20
    form.kcpCongestion = stream.kcpSettings.congestion === true
  }
  if (stream.realitySettings) {
    form.realityTarget = extractRealityTarget(stream.realitySettings)
    form.realityServerNames = (stream.realitySettings.serverNames || []).join(', ')
    form.realityPrivateKey = stream.realitySettings.privateKey || ''
    form.realityShortIds = (stream.realitySettings.shortIds || []).join(', ')
  }
  form.realityPublicKey = inb.realityPublicKey || ''
  form.clientFingerprint =
    stream.realitySettings?.fingerprint || stream.tlsSettings?.fingerprint || ''
  if (stream.tlsSettings) {
    form.tlsServerName = stream.tlsSettings.serverName || ''
    form.tlsAlpn = parseAlpnString(stream.tlsSettings.alpn, ', ')
    form.tlsCertFile = stream.tlsSettings.certificates?.[0]?.certificateFile || ''
    form.tlsKeyFile = stream.tlsSettings.certificates?.[0]?.keyFile || ''
  }

  if (stream.sockopt) {
    form.acceptProxyProtocol = stream.sockopt.acceptProxyProtocol === true
    form.rawSockopt = extractRawSockopt(stream.sockopt, ['acceptProxyProtocol'])
  }

  const sniff = parseJsonObject(inb.sniffingJson || inb.sniffing, (err) =>
    onJsonError('sniffing', err)
  )
  form.sniffingEnabled = sniff.enabled !== false
  form.sniffingRouteOnly = sniff.routeOnly === true
  form.sniffingDestOverride =
    Array.isArray(sniff.destOverride) && sniff.destOverride.length > 0
      ? sniff.destOverride
      : [...DEFAULT_SNIFF_DEST]
  form.sniffingMetadataOnly = sniff.metadataOnly === true
  form.sniffingDomainsExcluded = Array.isArray(sniff.domainsExcluded)
    ? sniff.domainsExcluded.join(', ')
    : ''
  form.sniffingIpsExcluded = Array.isArray(sniff.ipsExcluded) ? sniff.ipsExcluded.join(', ') : ''

  return form
}

/**
 * 自动裁剪当前协议与安全设置不适用的无关字段，杜绝脏数据入库
 */
export function sanitizeInboundPayload(raw: InboundFormData): InboundFormData {
  const clean: InboundFormData = {
    ...getDefaultInboundFormData([], raw.subExposed !== false),
    id: raw.id,
    nodeId: Number(raw.nodeId) || 0,
    tag: (raw.tag || '').trim(),
    remark: (raw.remark || '').trim(),
    listen: (raw.listen || '0.0.0.0').trim(),
    port: raw.port || 443,
    externalPort: raw.externalPort || 0,
    externalHost: (raw.externalHost || '').trim(),
    routeId: raw.routeId || 0,
    sortOrder: Number(raw.sortOrder || 0),
    boundUserEmail: (raw.boundUserEmail || '').trim(),
    protocol: raw.protocol || 'vless',
    network: raw.network || 'tcp',
    security: raw.security || 'none',
    sniffingEnabled: raw.sniffingEnabled !== false,
    sniffingRouteOnly: raw.sniffingRouteOnly === true,
    sniffingDestOverride:
      Array.isArray(raw.sniffingDestOverride) && raw.sniffingDestOverride.length > 0
        ? [...raw.sniffingDestOverride]
        : [...DEFAULT_SNIFF_DEST],
    sniffingMetadataOnly: Boolean(raw.sniffingMetadataOnly),
    sniffingDomainsExcluded: (raw.sniffingDomainsExcluded || '').trim(),
    sniffingIpsExcluded: (raw.sniffingIpsExcluded || '').trim(),
    acceptProxyProtocol: Boolean(raw.acceptProxyProtocol),
    rawSockopt: raw.rawSockopt ? { ...raw.rawSockopt } : undefined,
    vlessFlow: '',
    selectedUserEmails: [],
    xhttpPath: '',
    wsPath: '',
    grpcService: '',
    httpupgradePath: '',
    realityShortIds: '',
    fallbackDest: '',
  }

  const copyFallbacks = () => {
    clean.fallbacksEnabled = Boolean(raw.fallbacksEnabled)
    clean.fallbackDest = raw.fallbackDest || '80'
    clean.fallbackXver = raw.fallbackXver || 0
    if (clean.fallbacksEnabled) {
      clean.fallbackAlpn = (raw.fallbackAlpn || '').trim()
      clean.fallbackPath = (raw.fallbackPath || '').trim()
    }
  }

  // 1. 协议特定清洗与安全/传输约束
  if (clean.protocol === 'vless') {
    clean.subRoutes = (Array.isArray(raw.subRoutes) ? raw.subRoutes : []).map((sr: any) => ({
      ...sr,
      sortOrder: Number(sr.sortOrder || 0),
    }))
    clean.selectedUserEmails = Array.isArray(raw.selectedUserEmails)
      ? [...raw.selectedUserEmails]
      : []
    copyFallbacks()
    if (clean.network === 'tcp' && ['reality', 'tls'].includes(clean.security)) {
      clean.vlessFlow = raw.vlessFlow === 'none' ? 'none' : raw.vlessFlow || 'xtls-rprx-vision'
    }
  } else if (clean.protocol === 'vmess') {
    clean.selectedUserEmails = Array.isArray(raw.selectedUserEmails)
      ? [...raw.selectedUserEmails]
      : []
    if (clean.security === 'reality') clean.security = 'tls'
  } else if (clean.protocol === 'trojan') {
    clean.selectedUserEmails = Array.isArray(raw.selectedUserEmails)
      ? [...raw.selectedUserEmails]
      : []
    clean.trojanPassword = (raw.trojanPassword || '').trim()
    copyFallbacks()
  } else if (clean.protocol === 'shadowsocks') {
    clean.ssMethod = raw.ssMethod || '2022-blake3-aes-128-gcm'
    clean.ssPassword = raw.ssPassword || ''
    clean.ssNetwork = raw.ssNetwork || 'tcp,udp'
    clean.selectedUserEmails = Array.isArray(raw.selectedUserEmails)
      ? [...raw.selectedUserEmails]
      : []
    clean.security = 'none'
  } else if (clean.protocol === 'socks') {
    clean.socksAuth = raw.socksAuth || 'noauth'
    clean.socksUdp = raw.socksUdp !== false
    clean.socksUsername = raw.socksUsername || ''
    clean.socksPassword = raw.socksPassword || ''
    clean.socksIp = (raw.socksIp || '127.0.0.1').trim()
    clean.network = 'tcp'
    clean.security = 'none'
  } else if (clean.protocol === 'http') {
    clean.httpUsername = raw.httpUsername || ''
    clean.httpPassword = raw.httpPassword || ''
    clean.httpAllowTransparent = Boolean(raw.httpAllowTransparent)
    clean.network = 'tcp'
    clean.security = 'none'
  } else if (clean.protocol === 'dokodemo-door') {
    clean.dokoAddress = raw.dokoAddress || '127.0.0.1'
    clean.dokoPort = raw.dokoPort || 53
    clean.dokoNetwork = raw.dokoNetwork || 'tcp,udp'
    clean.dokoFollowRedirect = Boolean(raw.dokoFollowRedirect)
    clean.network = 'tcp'
    clean.security = 'none'
  }

  // 2. 传输层与安全协议清洗 (仅在支持流传输的协议下生效)
  if (!NON_STREAM_PROTOCOLS.includes(clean.protocol)) {
    if (clean.network === 'xhttp') {
      clean.xhttpPath = raw.xhttpPath || '/split'
      clean.xhttpHost = (raw.xhttpHost || '').trim()
      clean.xhttpMode = raw.xhttpMode || 'auto'
      clean.preserveExistingXhttpExtra = Boolean(raw.preserveExistingXhttpExtra)
      clean.xhttpExtra = extractXhttpExtra({ extra: raw.xhttpExtra })
    } else if (clean.network === 'ws') {
      clean.wsPath = raw.wsPath || '/ws'
      clean.wsHost = (raw.wsHost || '').trim()
    } else if (clean.network === 'grpc') {
      clean.grpcService = raw.grpcService || 'xray-grpc'
    } else if (clean.network === 'httpupgrade') {
      clean.httpupgradePath = raw.httpupgradePath || '/httpupgrade'
      clean.httpupgradeHost = (raw.httpupgradeHost || '').trim()
    } else if (clean.network === 'mkcp') {
      clean.kcpHeaderType = raw.kcpHeaderType || 'none'
      clean.kcpSeed = (raw.kcpSeed || '').trim()
      clean.kcpMtu = raw.kcpMtu || 1350
      clean.kcpTti = raw.kcpTti || 50
      clean.kcpUplinkCapacity = raw.kcpUplinkCapacity || 5
      clean.kcpDownlinkCapacity = raw.kcpDownlinkCapacity || 20
      clean.kcpCongestion = Boolean(raw.kcpCongestion)
    }

    if (clean.security === 'reality') {
      clean.realityTarget = (raw.realityTarget || '').trim()
      clean.realityServerNames = raw.realityServerNames || ''
      clean.realityPrivateKey = raw.realityPrivateKey || ''
      clean.realityPublicKey = raw.realityPublicKey || ''
      clean.realityShortIds = raw.realityShortIds || '0123456789abcdef'
      clean.clientFingerprint = (raw.clientFingerprint || '').trim()
    } else if (clean.security === 'tls') {
      clean.tlsServerName = raw.tlsServerName || ''
      clean.tlsCertFile = raw.tlsCertFile || ''
      clean.tlsKeyFile = raw.tlsKeyFile || ''
      clean.tlsAlpn = (raw.tlsAlpn || '').trim()
      clean.clientFingerprint = (raw.clientFingerprint || '').trim()
    }
  }

  return clean
}

function mapSelectedClients(
  emails: string[],
  usersList: any[],
  mapper: (user: any) => Record<string, any>
): Record<string, any>[] {
  const clients: Record<string, any>[] = []
  for (const email of emails) {
    const userObj = usersList.find((u: any) => u.email === email)
    if (userObj) clients.push(mapper(userObj))
  }
  return clients
}

function buildFallbackEntries(clean: InboundFormData): Record<string, any>[] | undefined {
  if (!clean.fallbacksEnabled || !clean.fallbackDest) return undefined
  const fb: Record<string, any> = {
    dest: clean.fallbackDest,
    xver: clean.fallbackXver || 0,
  }
  if (clean.fallbackAlpn) fb.alpn = clean.fallbackAlpn
  if (clean.fallbackPath) fb.path = clean.fallbackPath
  return [fb]
}

export function buildSettingsJSON(clean: InboundFormData, usersList: any[] = []): string {
  const settings: Record<string, any> = {}

  if (clean.protocol === 'socks') {
    settings.auth = clean.socksAuth || 'noauth'
    settings.udp = clean.socksUdp !== false
    settings.ip = (clean.socksIp || '').trim() || '127.0.0.1'
    if (clean.socksAuth === 'password' && (clean.socksUsername || clean.socksPassword)) {
      settings.accounts = [{ user: clean.socksUsername || '', pass: clean.socksPassword || '' }]
    }
  } else if (clean.protocol === 'http') {
    settings.allowTransparent = !!clean.httpAllowTransparent
    if (clean.httpUsername || clean.httpPassword) {
      settings.accounts = [{ user: clean.httpUsername || '', pass: clean.httpPassword || '' }]
    }
  } else if (clean.protocol === 'dokodemo-door') {
    settings.rewriteAddress = clean.dokoAddress || '127.0.0.1'
    settings.rewritePort = clean.dokoPort || 53
    settings.allowedNetwork = clean.dokoNetwork || 'tcp,udp'
    settings.followRedirect = !!clean.dokoFollowRedirect
  } else if (clean.protocol === 'shadowsocks') {
    settings.method = clean.ssMethod || '2022-blake3-aes-128-gcm'
    settings.network = clean.ssNetwork || 'tcp,udp'
    if (clean.ssPassword) settings.password = clean.ssPassword
    const is2022 = (clean.ssMethod || '').includes('2022-blake3')
    const clients = mapSelectedClients(clean.selectedUserEmails, usersList, (u) => ({
      password: u.uuid,
      email: u.email,
      level: 0,
      ...(is2022 ? {} : { method: clean.ssMethod || 'aes-128-gcm' }),
    }))
    if (clients.length > 0) settings.clients = clients
  } else if (clean.protocol === 'trojan') {
    if (clean.trojanPassword?.trim()) settings.password = clean.trojanPassword.trim()
    settings.clients = mapSelectedClients(clean.selectedUserEmails, usersList, (u) => ({
      password: u.uuid,
      email: u.email,
      level: 0,
    }))
    const fallbacks = buildFallbackEntries(clean)
    if (fallbacks) settings.fallbacks = fallbacks
  } else if (clean.protocol === 'vmess') {
    settings.clients = mapSelectedClients(clean.selectedUserEmails, usersList, (u) => ({
      id: u.uuid,
      email: u.email,
      level: 0,
    }))
  } else {
    // VLESS
    const isTcp = clean.network === 'tcp'
    const isTlsOrReality = clean.security === 'reality' || clean.security === 'tls'
    const flowVal = isTcp && isTlsOrReality ? clean.vlessFlow || '' : ''
    settings.decryption = 'none'
    if (flowVal) settings.flow = flowVal
    settings.clients = mapSelectedClients(clean.selectedUserEmails, usersList, (u) => {
      const userFlow = typeof u.flow === 'string' ? u.flow.trim() : ''
      const effectiveClientFlow =
        userFlow.toLowerCase() === 'none'
          ? ''
          : userFlow || (flowVal && flowVal !== 'none' ? flowVal : '')
      return {
        id: u.uuid,
        email: u.email,
        level: 0,
        ...(effectiveClientFlow && isTcp && isTlsOrReality ? { flow: effectiveClientFlow } : {}),
      }
    })
    const fallbacks = buildFallbackEntries(clean)
    if (fallbacks) settings.fallbacks = fallbacks
  }

  return JSON.stringify(settings, null, 2)
}

export function buildStreamSettingsJSON(clean: InboundFormData): string {
  if (NO_STREAM_JSON_PROTOCOLS.includes(clean.protocol)) {
    return ''
  }

  const stream: Record<string, any> = {
    network: clean.network,
    security: clean.security,
  }

  const resolvedExtra = clean.preserveExistingXhttpExtra
    ? clean.xhttpExtra
    : (clean.xhttpExtra ?? DEFAULT_INBOUND_XHTTP_EXTRA)

  applyTransportSettings(stream, {
    network: clean.network,
    xhttpPath: clean.xhttpPath,
    xhttpHost: clean.xhttpHost,
    xhttpMode: clean.xhttpMode,
    xhttpExtra: resolvedExtra,
    wsPath: clean.wsPath,
    wsHost: clean.wsHost,
    grpcServiceName: clean.grpcService,
    httpupgradePath: clean.httpupgradePath,
    httpupgradeHost: clean.httpupgradeHost,
    kcp: {
      mtu: clean.kcpMtu,
      tti: clean.kcpTti,
      uplinkCapacity: clean.kcpUplinkCapacity,
      downlinkCapacity: clean.kcpDownlinkCapacity,
      congestion: clean.kcpCongestion,
      headerType: clean.kcpHeaderType,
      seed: clean.kcpSeed,
    },
  })

  if (clean.security === 'reality') {
    stream.realitySettings = {
      target: (clean.realityTarget || '').trim(),
      serverNames: splitDelimitedList(clean.realityServerNames),
      privateKey: clean.realityPrivateKey,
      shortIds: (clean.realityShortIds || '').split(',').map((s: string) => s.trim()),
      ...(clean.clientFingerprint ? { fingerprint: clean.clientFingerprint } : {}),
    }
  } else if (clean.security === 'tls') {
    const certs: Record<string, string>[] = []
    if (clean.tlsCertFile?.trim() || clean.tlsKeyFile?.trim()) {
      certs.push({
        certificateFile: clean.tlsCertFile?.trim() || '',
        keyFile: clean.tlsKeyFile?.trim() || '',
      })
    }
    const alpnList = splitDelimitedList(clean.tlsAlpn)
    stream.tlsSettings = {
      serverName: clean.tlsServerName || '',
      ...(certs.length > 0 ? { certificates: certs } : {}),
      ...(clean.clientFingerprint ? { fingerprint: clean.clientFingerprint } : {}),
      ...(alpnList.length > 0 ? { alpn: alpnList } : {}),
    }
  }

  const sockopt = mergeRawSockopt(clean.rawSockopt, {
    acceptProxyProtocol: clean.acceptProxyProtocol ? true : undefined,
  })
  if (sockopt) stream.sockopt = sockopt

  return JSON.stringify(stream, null, 2)
}

export function buildSniffingJSON(clean: InboundFormData): string {
  const destOverride =
    clean.sniffingDestOverride && clean.sniffingDestOverride.length > 0
      ? clean.sniffingDestOverride
      : [...DEFAULT_SNIFF_DEST]
  const domainsExcluded = splitDelimitedList(clean.sniffingDomainsExcluded, /[\n,]/)
  const ipsExcluded = splitDelimitedList(clean.sniffingIpsExcluded, /[\n,]/)

  const sniffingObj: Record<string, any> = {
    enabled: clean.sniffingEnabled,
    destOverride,
    routeOnly: clean.sniffingRouteOnly,
    ...(clean.sniffingMetadataOnly ? { metadataOnly: true } : {}),
    ...(domainsExcluded.length > 0 ? { domainsExcluded } : {}),
    ...(ipsExcluded.length > 0 ? { ipsExcluded } : {}),
  }
  return JSON.stringify(sniffingObj, null, 2)
}

export function buildInboundPayload(raw: InboundFormData, usersList: any[] = []): InboundPayload {
  const clean = sanitizeInboundPayload(raw)
  return {
    id: clean.id,
    nodeId: Number(clean.nodeId) || 0,
    tag: clean.tag,
    remark: clean.remark || '',
    port: clean.port,
    externalPort: clean.externalPort || 0,
    externalHost: clean.externalHost || '',
    routeId: clean.routeId || 0,
    sortOrder: clean.sortOrder || 0,
    subRoutesJson: JSON.stringify(
      (clean.subRoutes || []).map((sr: any) => ({
        id: String(sr.id || nextUid('sr')),
        name: sr.name || '',
        routeId: Number(sr.routeId || 0),
        sortOrder: Number(sr.sortOrder || 0),
        outboundTag: sr.outboundTag || 'direct',
        enabled: Boolean(sr.enabled),
        allowedUsers:
          Array.isArray(sr.allowedUsers) && sr.allowedUsers.length > 0
            ? sr.allowedUsers
            : undefined,
      }))
    ),
    boundUserEmail: clean.boundUserEmail || '',
    listen: clean.listen || '0.0.0.0',
    protocol: clean.protocol,
    settingsJson: buildSettingsJSON(clean, usersList),
    streamSettings: buildStreamSettingsJSON(clean),
    sniffingJson: buildSniffingJSON(clean),
    enabled: true,
    subExposed: clean.subExposed,
  }
}
