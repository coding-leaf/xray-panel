import { generateSubToken } from '../../utils/crypto'
import { nextUid } from '../../utils/uid'
import type { InboundFormData, InboundItem, InboundPayload, SubRouteItem } from './types'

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
    xhttpMode: 'auto',
    wsPath: '/ws',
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
    sniffingDestOverride: ['http', 'tls', 'quic'],
    sniffingMetadataOnly: false,
    sniffingDomainsExcluded: '',
    sniffingIpsExcluded: '',
    acceptProxyProtocol: false,
    rawSockopt: undefined,
    clientFingerprint: '',
    vmessAlterId: 0,
    vmessDisableInsecure: false,
    trojanPassword: '',
    ssNetwork: 'tcp,udp',
    ssIvCheck: false,
    socksIp: '127.0.0.1',
    httpAllowTransparent: false,
    httpTimeout: 300,
    dokoFollowRedirect: false,
    dokoTimeout: 300,
  }
}

export function populateInboundForm(inb: InboundItem, usersList: any[] = []): InboundFormData {
  const form = getDefaultInboundFormData(usersList, inb.subExposed !== false)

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

  let srs: SubRouteItem[] = []
  try {
    srs = JSON.parse(inb.subRoutesJson || '[]')
  } catch {
    /* ignore */
  }
  form.subRoutes =
    srs.length > 0
      ? srs.map((r: any) => ({
          ...r,
          name: r.name || r.remark || '',
          sortOrder: Number(r.sortOrder || 0),
          allowedUsers: Array.isArray(r.allowedUsers) ? r.allowedUsers : [],
        }))
      : []

  let settings: any = {}
  try {
    settings = JSON.parse(inb.settingsJson || '{}')
  } catch {
    /* ignore */
  }

  let stream: any = {}
  try {
    const rawStream = inb.streamSettingsJson || inb.streamSettings
    stream = typeof rawStream === 'string' ? JSON.parse(rawStream || '{}') : rawStream || {}
  } catch {
    /* ignore */
  }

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
  if (settings.clients?.length > 0) {
    for (const c of settings.clients) {
      if (c.email) assignedEmails.push(c.email)
    }
  }
  for (const u of usersList) {
    const tags = (u.inboundTags || u.inboundTag || '').split(',').map((s: string) => s.trim())
    if (tags.includes(inb.tag) && !assignedEmails.includes(u.email)) {
      assignedEmails.push(u.email)
    }
  }
  form.selectedUserEmails = assignedEmails

  if (settings.fallbacks?.length > 0) {
    form.fallbacksEnabled = true
    form.fallbackDest = settings.fallbacks[0].dest || '80'
    form.fallbackXver = settings.fallbacks[0].xver || 0
    form.fallbackAlpn = settings.fallbacks[0].alpn || ''
    form.fallbackPath = settings.fallbacks[0].path || ''
  } else {
    form.fallbacksEnabled = false
    form.fallbackDest = '80'
    form.fallbackXver = 0
    form.fallbackAlpn = ''
    form.fallbackPath = ''
  }

  if (inb.protocol === 'socks') {
    form.socksAuth = settings.auth || 'noauth'
    form.socksUdp = settings.udp !== false
    form.socksIp = settings.ip || '127.0.0.1'
    if (settings.accounts?.length > 0) {
      form.socksUsername = settings.accounts[0].user || ''
      form.socksPassword = settings.accounts[0].pass || ''
    } else {
      form.socksUsername = ''
      form.socksPassword = ''
    }
  } else {
    form.socksAuth = 'noauth'
    form.socksUdp = true
    form.socksUsername = ''
    form.socksPassword = ''
    form.socksIp = '127.0.0.1'
  }

  if (inb.protocol === 'http') {
    form.httpAllowTransparent = settings.allowTransparent === true
    form.httpTimeout = settings.timeout !== undefined ? Number(settings.timeout) : 300
    if (settings.accounts?.length > 0) {
      form.httpUsername = settings.accounts[0].user || ''
      form.httpPassword = settings.accounts[0].pass || ''
    } else {
      form.httpUsername = ''
      form.httpPassword = ''
    }
  } else {
    form.httpUsername = ''
    form.httpPassword = ''
    form.httpAllowTransparent = false
    form.httpTimeout = 300
  }

  if (inb.protocol === 'shadowsocks') {
    form.ssMethod = settings.method || '2022-blake3-aes-128-gcm'
    form.ssPassword = settings.password || ''
    form.ssNetwork = settings.network || 'tcp,udp'
    form.ssIvCheck = settings.ivCheck === true
  } else {
    form.ssMethod = '2022-blake3-aes-128-gcm'
    form.ssPassword = ''
    form.ssNetwork = 'tcp,udp'
    form.ssIvCheck = false
  }

  if (inb.protocol === 'vmess') {
    form.vmessAlterId =
      settings.default?.alterId !== undefined ? Number(settings.default.alterId) : 0
    form.vmessDisableInsecure = settings.disableInsecureEncryption === true
  } else {
    form.vmessAlterId = 0
    form.vmessDisableInsecure = false
  }

  if (inb.protocol === 'trojan') {
    form.trojanPassword = settings.password || ''
  } else {
    form.trojanPassword = ''
  }

  form.dokoAddress = settings.address || '127.0.0.1'
  form.dokoPort = settings.port || 53
  form.dokoNetwork = settings.network || 'tcp,udp'
  form.dokoFollowRedirect = settings.followRedirect === true
  form.dokoTimeout = settings.timeout !== undefined ? Number(settings.timeout) : 300

  form.network = stream.network || 'tcp'
  form.security = stream.security || 'none'
  if (stream.xhttpSettings) {
    form.xhttpPath = stream.xhttpSettings.path || ''
    form.xhttpMode = stream.xhttpSettings.mode || 'auto'
  }
  if (stream.wsSettings) {
    form.wsPath = stream.wsSettings.path || ''
  }
  if (stream.grpcSettings) {
    form.grpcService = stream.grpcSettings.serviceName || ''
  }
  if (stream.httpupgradeSettings) {
    form.httpupgradePath = stream.httpupgradeSettings.path || '/httpupgrade'
    form.httpupgradeHost = stream.httpupgradeSettings.host || ''
  } else {
    form.httpupgradePath = '/httpupgrade'
    form.httpupgradeHost = ''
  }
  if (stream.kcpSettings) {
    form.kcpHeaderType = stream.kcpSettings.header?.type || 'none'
    form.kcpSeed = stream.kcpSettings.seed || ''
    form.kcpMtu = stream.kcpSettings.mtu || 1350
    form.kcpTti = stream.kcpSettings.tti || 50
    form.kcpUplinkCapacity = stream.kcpSettings.uplinkCapacity || 5
    form.kcpDownlinkCapacity = stream.kcpSettings.downlinkCapacity || 20
    form.kcpCongestion = stream.kcpSettings.congestion === true
  } else {
    form.kcpHeaderType = 'none'
    form.kcpSeed = ''
    form.kcpMtu = 1350
    form.kcpTti = 50
    form.kcpUplinkCapacity = 5
    form.kcpDownlinkCapacity = 20
    form.kcpCongestion = false
  }
  if (stream.realitySettings) {
    form.realityTarget = stream.realitySettings.dest || stream.realitySettings.target || ''
    form.realityServerNames = (stream.realitySettings.serverNames || []).join(', ')
    form.realityPrivateKey = stream.realitySettings.privateKey || ''
    form.realityShortIds = (stream.realitySettings.shortIds || []).join(', ')
  }
  form.realityPublicKey = inb.realityPublicKey || ''
  form.clientFingerprint =
    stream.realitySettings?.fingerprint || stream.tlsSettings?.fingerprint || ''
  if (stream.tlsSettings) {
    form.tlsServerName = stream.tlsSettings.serverName || ''
    form.tlsAlpn = Array.isArray(stream.tlsSettings.alpn) ? stream.tlsSettings.alpn.join(', ') : ''
    if (stream.tlsSettings.certificates?.length > 0) {
      form.tlsCertFile = stream.tlsSettings.certificates[0].certificateFile || ''
      form.tlsKeyFile = stream.tlsSettings.certificates[0].keyFile || ''
    } else {
      form.tlsCertFile = ''
      form.tlsKeyFile = ''
    }
  } else {
    form.tlsServerName = ''
    form.tlsAlpn = ''
    form.tlsCertFile = ''
    form.tlsKeyFile = ''
  }

  if (stream.sockopt) {
    form.acceptProxyProtocol = stream.sockopt.acceptProxyProtocol === true
    const { acceptProxyProtocol: _acceptProxyProtocol, ...restSockopt } = stream.sockopt
    form.rawSockopt = Object.keys(restSockopt).length > 0 ? restSockopt : undefined
  } else {
    form.acceptProxyProtocol = false
    form.rawSockopt = undefined
  }

  let sniff: any = {}
  try {
    const rawSniff = inb.sniffingJson || inb.sniffing
    sniff = typeof rawSniff === 'string' ? JSON.parse(rawSniff || '{}') : rawSniff || {}
  } catch {
    /* ignore */
  }
  form.sniffingEnabled = sniff.enabled !== false
  form.sniffingRouteOnly = sniff.routeOnly === true
  form.sniffingDestOverride =
    Array.isArray(sniff.destOverride) && sniff.destOverride.length > 0
      ? sniff.destOverride
      : ['http', 'tls', 'quic']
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
    subExposed: raw.subExposed !== false,
    protocol: raw.protocol || 'vless',
    network: raw.network || 'tcp',
    security: raw.security || 'none',
    sniffingEnabled: raw.sniffingEnabled !== false,
    sniffingRouteOnly: raw.sniffingRouteOnly === true,
    sniffingDestOverride:
      Array.isArray(raw.sniffingDestOverride) && raw.sniffingDestOverride.length > 0
        ? [...raw.sniffingDestOverride]
        : ['http', 'tls', 'quic'],
    sniffingMetadataOnly: Boolean(raw.sniffingMetadataOnly),
    sniffingDomainsExcluded: (raw.sniffingDomainsExcluded || '').trim(),
    sniffingIpsExcluded: (raw.sniffingIpsExcluded || '').trim(),
    acceptProxyProtocol: Boolean(raw.acceptProxyProtocol),
    rawSockopt: raw.rawSockopt ? { ...raw.rawSockopt } : undefined,
    subRoutes: [],
    vlessFlow: '',
    selectedUserEmails: [],
    xhttpPath: '',
    xhttpMode: 'auto',
    wsPath: '',
    grpcService: '',
    httpupgradePath: '',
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
    realityShortIds: '',
    tlsServerName: '',
    tlsCertFile: '',
    tlsKeyFile: '',
    tlsAlpn: '',
    fallbacksEnabled: false,
    fallbackDest: '',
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
    clientFingerprint: '',
    vmessAlterId: 0,
    vmessDisableInsecure: false,
    trojanPassword: '',
    ssNetwork: 'tcp,udp',
    ssIvCheck: false,
    socksIp: '127.0.0.1',
    httpAllowTransparent: false,
    httpTimeout: 300,
    dokoFollowRedirect: false,
    dokoTimeout: 300,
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
    clean.fallbacksEnabled = Boolean(raw.fallbacksEnabled)
    clean.fallbackDest = raw.fallbackDest || '80'
    clean.fallbackXver = raw.fallbackXver || 0
    if (clean.fallbacksEnabled) {
      clean.fallbackAlpn = (raw.fallbackAlpn || '').trim()
      clean.fallbackPath = (raw.fallbackPath || '').trim()
    }
    if (clean.network === 'tcp' && ['reality', 'tls'].includes(clean.security)) {
      if (raw.vlessFlow === 'none') {
        clean.vlessFlow = 'none'
      } else if (raw.vlessFlow) {
        clean.vlessFlow = raw.vlessFlow
      } else {
        clean.vlessFlow = 'xtls-rprx-vision'
      }
    } else {
      clean.vlessFlow = ''
    }
  } else if (clean.protocol === 'vmess') {
    clean.selectedUserEmails = Array.isArray(raw.selectedUserEmails)
      ? [...raw.selectedUserEmails]
      : []
    clean.vlessFlow = ''
    clean.vmessAlterId = Number(raw.vmessAlterId) || 0
    clean.vmessDisableInsecure = Boolean(raw.vmessDisableInsecure)
    if (clean.security === 'reality') {
      clean.security = 'tls'
    }
  } else if (clean.protocol === 'trojan') {
    clean.selectedUserEmails = Array.isArray(raw.selectedUserEmails)
      ? [...raw.selectedUserEmails]
      : []
    clean.trojanPassword = (raw.trojanPassword || '').trim()
    clean.fallbacksEnabled = Boolean(raw.fallbacksEnabled)
    clean.fallbackDest = raw.fallbackDest || '80'
    clean.fallbackXver = raw.fallbackXver || 0
    if (clean.fallbacksEnabled) {
      clean.fallbackAlpn = (raw.fallbackAlpn || '').trim()
      clean.fallbackPath = (raw.fallbackPath || '').trim()
    }
    clean.vlessFlow = ''
  } else if (clean.protocol === 'shadowsocks') {
    clean.ssMethod = raw.ssMethod || '2022-blake3-aes-128-gcm'
    clean.ssPassword = raw.ssPassword || ''
    clean.ssNetwork = raw.ssNetwork || 'tcp,udp'
    clean.ssIvCheck = Boolean(raw.ssIvCheck)
    clean.selectedUserEmails = Array.isArray(raw.selectedUserEmails)
      ? [...raw.selectedUserEmails]
      : []
    clean.security = 'none'
    clean.vlessFlow = ''
  } else if (clean.protocol === 'socks') {
    clean.socksAuth = raw.socksAuth || 'noauth'
    clean.socksUdp = raw.socksUdp !== false
    clean.socksUsername = raw.socksUsername || ''
    clean.socksPassword = raw.socksPassword || ''
    clean.socksIp = (raw.socksIp || '127.0.0.1').trim()
    clean.network = 'tcp'
    clean.security = 'none'
    clean.vlessFlow = ''
  } else if (clean.protocol === 'http') {
    clean.httpUsername = raw.httpUsername || ''
    clean.httpPassword = raw.httpPassword || ''
    clean.httpAllowTransparent = Boolean(raw.httpAllowTransparent)
    clean.httpTimeout = Number(raw.httpTimeout) || 300
    clean.network = 'tcp'
    clean.security = 'none'
    clean.vlessFlow = ''
  } else if (clean.protocol === 'dokodemo-door') {
    clean.dokoAddress = raw.dokoAddress || '127.0.0.1'
    clean.dokoPort = raw.dokoPort || 53
    clean.dokoNetwork = raw.dokoNetwork || 'tcp,udp'
    clean.dokoFollowRedirect = Boolean(raw.dokoFollowRedirect)
    clean.dokoTimeout = Number(raw.dokoTimeout) || 300
    clean.network = 'tcp'
    clean.security = 'none'
    clean.vlessFlow = ''
  }

  // 2. 传输层网络清洗 (仅在支持流传输的协议下生效)
  if (!['socks', 'http', 'dokodemo-door', 'shadowsocks'].includes(clean.protocol)) {
    if (clean.network === 'xhttp') {
      clean.xhttpPath = raw.xhttpPath || '/split'
      clean.xhttpMode = raw.xhttpMode || 'auto'
    } else if (clean.network === 'ws') {
      clean.wsPath = raw.wsPath || '/ws'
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
  }

  // 3. 安全协议清洗 (仅在支持安全层的协议下生效)
  if (!['socks', 'http', 'dokodemo-door', 'shadowsocks'].includes(clean.protocol)) {
    if (clean.security === 'reality') {
      clean.realityTarget = raw.realityTarget || ''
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

export function buildSettingsJSON(clean: InboundFormData, usersList: any[] = []): string {
  const settings: any = {}

  if (clean.protocol === 'socks') {
    settings.auth = clean.socksAuth || 'noauth'
    settings.udp = clean.socksUdp !== false
    settings.ip = (clean.socksIp || '').trim() || '127.0.0.1'
    if (clean.socksAuth === 'password' && (clean.socksUsername || clean.socksPassword)) {
      settings.accounts = [
        {
          user: clean.socksUsername || '',
          pass: clean.socksPassword || '',
        },
      ]
    }
    return JSON.stringify(settings, null, 2)
  }

  if (clean.protocol === 'http') {
    settings.allowTransparent = !!clean.httpAllowTransparent
    settings.timeout = Number(clean.httpTimeout) || 300
    if (clean.httpUsername || clean.httpPassword) {
      settings.accounts = [
        {
          user: clean.httpUsername || '',
          pass: clean.httpPassword || '',
        },
      ]
    }
    return JSON.stringify(settings, null, 2)
  }

  if (clean.protocol === 'dokodemo-door') {
    settings.address = clean.dokoAddress || '127.0.0.1'
    settings.port = clean.dokoPort || 53
    settings.network = clean.dokoNetwork || 'tcp,udp'
    settings.followRedirect = !!clean.dokoFollowRedirect
    settings.timeout = Number(clean.dokoTimeout) || 300
    return JSON.stringify(settings, null, 2)
  }

  if (clean.protocol === 'shadowsocks') {
    settings.method = clean.ssMethod || '2022-blake3-aes-128-gcm'
    settings.network = clean.ssNetwork || 'tcp,udp'
    settings.ivCheck = !!clean.ssIvCheck
    if (clean.ssPassword) {
      settings.password = clean.ssPassword
    }
    const is2022 = (clean.ssMethod || '').includes('2022-blake3')
    const clients: any[] = []
    for (const email of clean.selectedUserEmails) {
      const userObj = usersList.find((u: any) => u.email === email)
      if (userObj) {
        const c: any = {
          password: userObj.uuid,
          email: userObj.email,
          level: 0,
        }
        if (!is2022) {
          c.method = clean.ssMethod || 'aes-128-gcm'
        }
        clients.push(c)
      }
    }
    if (clients.length > 0) {
      settings.clients = clients
    }
    return JSON.stringify(settings, null, 2)
  }

  if (clean.protocol === 'trojan') {
    if (clean.trojanPassword?.trim()) {
      settings.password = clean.trojanPassword.trim()
    }
    const clients: any[] = []
    for (const email of clean.selectedUserEmails) {
      const userObj = usersList.find((u: any) => u.email === email)
      if (userObj) {
        clients.push({
          password: userObj.uuid,
          email: userObj.email,
          level: 0,
        })
      }
    }
    settings.clients = clients
    if (clean.fallbacksEnabled && clean.fallbackDest) {
      const fb: any = {
        dest: clean.fallbackDest,
        xver: clean.fallbackXver || 0,
      }
      if (clean.fallbackAlpn) {
        fb.alpn = clean.fallbackAlpn
      }
      if (clean.fallbackPath) {
        fb.path = clean.fallbackPath
      }
      settings.fallbacks = [fb]
    }
    return JSON.stringify(settings, null, 2)
  }

  if (clean.protocol === 'vmess') {
    settings.default = { alterId: Number(clean.vmessAlterId) || 0 }
    settings.disableInsecureEncryption = !!clean.vmessDisableInsecure
    const clients: any[] = []
    for (const email of clean.selectedUserEmails) {
      const userObj = usersList.find((u: any) => u.email === email)
      if (userObj) {
        clients.push({
          id: userObj.uuid,
          email: userObj.email,
          level: 0,
        })
      }
    }
    settings.clients = clients
    return JSON.stringify(settings, null, 2)
  }

  // VLESS
  const isTcp = clean.network === 'tcp'
  const isTlsOrReality = clean.security === 'reality' || clean.security === 'tls'
  const flowVal = isTcp && isTlsOrReality ? clean.vlessFlow || '' : ''
  settings.decryption = 'none'
  if (flowVal) {
    settings.flow = flowVal
  }

  const clients: any[] = []
  for (const email of clean.selectedUserEmails) {
    const userObj = usersList.find((u: any) => u.email === email)
    if (userObj) {
      const c: any = {
        id: userObj.uuid,
        email: userObj.email,
        level: 0,
      }
      const userFlow = typeof userObj.flow === 'string' ? userObj.flow.trim() : ''
      const effectiveClientFlow =
        userFlow.toLowerCase() === 'none'
          ? ''
          : userFlow || (flowVal && flowVal !== 'none' ? flowVal : '')
      if (effectiveClientFlow && isTcp && isTlsOrReality) {
        c.flow = effectiveClientFlow
      }
      clients.push(c)
    }
  }
  settings.clients = clients

  if (clean.fallbacksEnabled && clean.fallbackDest) {
    const fb: any = {
      dest: clean.fallbackDest,
      xver: clean.fallbackXver || 0,
    }
    if (clean.fallbackAlpn) {
      fb.alpn = clean.fallbackAlpn
    }
    if (clean.fallbackPath) {
      fb.path = clean.fallbackPath
    }
    settings.fallbacks = [fb]
  }

  return JSON.stringify(settings, null, 2)
}

export function buildStreamSettingsJSON(clean: InboundFormData): string {
  if (['socks', 'http', 'dokodemo-door'].includes(clean.protocol)) {
    return ''
  }

  const stream: any = {
    network: clean.network,
    security: clean.security,
  }

  if (clean.network === 'xhttp') {
    stream.xhttpSettings = {
      path: clean.xhttpPath || '/',
      mode: clean.xhttpMode || 'auto',
      extra: {
        xPaddingBytes: '100-1000',
        scMaxEachPostBytes: '500000-1000000',
        scStreamUpServerSecs: '20-80',
      },
    }
  } else if (clean.network === 'ws') {
    stream.wsSettings = {
      path: clean.wsPath || '/',
    }
  } else if (clean.network === 'grpc') {
    stream.grpcSettings = {
      serviceName: clean.grpcService || 'xray-grpc',
    }
  } else if (clean.network === 'httpupgrade') {
    const hu: any = {
      path: clean.httpupgradePath || '/httpupgrade',
    }
    if (clean.httpupgradeHost) {
      hu.host = clean.httpupgradeHost
    }
    stream.httpupgradeSettings = hu
  } else if (clean.network === 'mkcp') {
    const kcp: any = {
      mtu: clean.kcpMtu || 1350,
      tti: clean.kcpTti || 50,
      uplinkCapacity: clean.kcpUplinkCapacity || 5,
      downlinkCapacity: clean.kcpDownlinkCapacity || 20,
      congestion: Boolean(clean.kcpCongestion),
      header: {
        type: clean.kcpHeaderType || 'none',
      },
    }
    if (clean.kcpSeed) {
      kcp.seed = clean.kcpSeed
    }
    stream.kcpSettings = kcp
  }

  if (clean.security === 'reality') {
    const sNames = (clean.realityServerNames || '')
      .split(',')
      .map((s: string) => s.trim())
      .filter((s: string) => s)
    const sIds = (clean.realityShortIds || '').split(',').map((s: string) => s.trim())

    stream.realitySettings = {
      dest: clean.realityTarget || '',
      serverNames: sNames,
      privateKey: clean.realityPrivateKey,
      shortIds: sIds,
      ...(clean.clientFingerprint ? { fingerprint: clean.clientFingerprint } : {}),
    }
  } else if (clean.security === 'tls') {
    const certs: any[] = []
    if (clean.tlsCertFile?.trim() || clean.tlsKeyFile?.trim()) {
      certs.push({
        certificateFile: clean.tlsCertFile?.trim() || '',
        keyFile: clean.tlsKeyFile?.trim() || '',
      })
    }
    const tlsObj: any = {
      serverName: clean.tlsServerName || '',
      ...(certs.length > 0 ? { certificates: certs } : {}),
      ...(clean.clientFingerprint ? { fingerprint: clean.clientFingerprint } : {}),
    }
    if (clean.tlsAlpn) {
      const alpnList = clean.tlsAlpn
        .split(',')
        .map((s: string) => s.trim())
        .filter(Boolean)
      if (alpnList.length > 0) {
        tlsObj.alpn = alpnList
      }
    }
    stream.tlsSettings = tlsObj
  }

  const sockopt: Record<string, any> = { ...(clean.rawSockopt || {}) }
  if (clean.acceptProxyProtocol) {
    sockopt.acceptProxyProtocol = true
  } else {
    delete sockopt.acceptProxyProtocol
  }
  if (Object.keys(sockopt).length > 0) {
    stream.sockopt = sockopt
  }

  return JSON.stringify(stream, null, 2)
}

export function buildSniffingJSON(clean: InboundFormData): string {
  const destOverride =
    clean.sniffingDestOverride && clean.sniffingDestOverride.length > 0
      ? clean.sniffingDestOverride
      : ['http', 'tls', 'quic']
  const sniffingObj: any = {
    enabled: clean.sniffingEnabled,
    destOverride,
    routeOnly: clean.sniffingRouteOnly,
  }
  if (clean.sniffingMetadataOnly) {
    sniffingObj.metadataOnly = true
  }
  const domainsExcluded = (clean.sniffingDomainsExcluded || '')
    .split(/[\n,]/)
    .map((s: string) => s.trim())
    .filter(Boolean)
  if (domainsExcluded.length > 0) {
    sniffingObj.domainsExcluded = domainsExcluded
  }
  const ipsExcluded = (clean.sniffingIpsExcluded || '')
    .split(/[\n,]/)
    .map((s) => s.trim())
    .filter(Boolean)
  if (ipsExcluded.length > 0) {
    sniffingObj.ipsExcluded = ipsExcluded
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
