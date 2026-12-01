import type { MuxConfig, OutboundFormState, OutboundItem, OutboundPayload } from './types'

export function parseConcurrency(val: unknown, fallback: number): number {
  if (val === undefined || val === null || val === '') return fallback
  const n = Number(val)
  return isNaN(n) ? fallback : n
}

export function parseMuxConfig(muxStr?: string): MuxConfig | null {
  if (!muxStr || muxStr === '{}' || muxStr === 'null') return null
  try {
    const m = typeof muxStr === 'string' ? JSON.parse(muxStr) : muxStr
    if (!m || m.enabled !== true) return null
    let concurrency = parseConcurrency(m.concurrency, 8)
    if (concurrency === 0) concurrency = 8
    const xudpConcurrency = parseConcurrency(m.xudpConcurrency, 16)
    return {
      enabled: true,
      concurrency,
      xudpConcurrency,
      xudpProxyUDP443: m.xudpProxyUDP443 || 'reject',
    }
  } catch {
    return null
  }
}

export function parseDialerProxy(streamSettingsStr?: string): string {
  if (!streamSettingsStr) return ''
  try {
    const s =
      typeof streamSettingsStr === 'string' ? JSON.parse(streamSettingsStr) : streamSettingsStr
    return s.sockopt?.dialerProxy || ''
  } catch {
    return ''
  }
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
    muxConcurrency: 8,
    muxXudpConcurrency: 16,
    muxXudpProxyUDP443: 'reject',
    sendThrough: '',
    targetStrategy: '',
    dialerProxy: '',
    rawSockopt: undefined,
  }
}

export function populateOutboundForm(ob: OutboundItem): OutboundFormState {
  const form = createDefaultOutboundForm()
  form.tag = ob.tag || ''
  form.protocol = ob.protocol || 'vless'
  form.sendThrough = ob.sendThrough || ''
  form.targetStrategy = ob.targetStrategy === 'AsIs' ? '' : ob.targetStrategy || ''

  if (ob.mux) {
    try {
      const m = typeof ob.mux === 'string' ? JSON.parse(ob.mux) : ob.mux
      if (m && typeof m === 'object') {
        form.muxEnabled = m.enabled === true
        if (m.concurrency !== undefined) {
          const c = parseConcurrency(m.concurrency, 8)
          form.muxConcurrency = c === 0 ? 8 : c
        }
        if (m.xudpConcurrency !== undefined) {
          form.muxXudpConcurrency = parseConcurrency(m.xudpConcurrency, 16)
        }
        if (m.xudpProxyUDP443) form.muxXudpProxyUDP443 = m.xudpProxyUDP443
      }
    } catch {
      form.muxEnabled = false
    }
  }

  let s: Record<string, any>
  try {
    s = JSON.parse(ob.settingsJson || '{}')
  } catch {
    s = {}
  }

  let str: Record<string, any>
  try {
    str = JSON.parse(ob.streamSettings || '{}')
  } catch {
    str = {}
  }

  if (str.sockopt && typeof str.sockopt === 'object') {
    const { dialerProxy, ...restSockopt } = str.sockopt
    form.dialerProxy = dialerProxy || ''
    if (ob.protocol === 'freedom' && 'domainStrategy' in restSockopt) {
      delete restSockopt.domainStrategy
    }
    form.rawSockopt = Object.keys(restSockopt).length > 0 ? restSockopt : undefined
  } else {
    form.dialerProxy = ''
    form.rawSockopt = undefined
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
    form.xhttpHost = str.xhttpSettings.host || ''
    form.xhttpMode = str.xhttpSettings.mode || 'auto'
  }
  if (str.wsSettings) {
    form.wsPath = str.wsSettings.path || '/ws'
    form.wsHost = str.wsSettings.headers?.Host || ''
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
    if (Array.isArray(str.tlsSettings.alpn)) {
      form.tlsAlpn = str.tlsSettings.alpn.filter(Boolean).join(',')
    } else if (typeof str.tlsSettings.alpn === 'string') {
      form.tlsAlpn = str.tlsSettings.alpn
    }
  }
  if (str.httpupgradeSettings) {
    form.httpupgradePath = str.httpupgradeSettings.path || '/httpupgrade'
    form.httpupgradeHost = str.httpupgradeSettings.host || ''
  }

  if (ob.protocol === 'wireguard') {
    form.wgSecretKey = s.secretKey || ''
    form.wgAddress = (s.address || ['172.16.0.2/32'])[0]
    form.wgMtu = s.mtu !== undefined ? s.mtu : 1280
    form.wgNoKernelTun = s.noKernelTun !== undefined ? s.noKernelTun : true
    if (s.peers?.length > 0) {
      form.wgEndpoint = s.peers[0].endpoint || ''
      form.wgPeerPublicKey = s.peers[0].publicKey || ''
    }
  } else if (['vless', 'vmess'].includes(ob.protocol)) {
    if (s.vnext?.length > 0) {
      form.proxyHost = s.vnext[0].address || ''
      form.proxyPort = s.vnext[0].port || 443
      if (s.vnext[0].users?.length > 0) {
        const u = s.vnext[0].users[0]
        form.proxyPassword = u.id || u.password || ''
        if (ob.protocol === 'vless') {
          const flowCandidate = s.flow !== undefined ? s.flow : u.flow
          if (flowCandidate !== undefined) {
            form.vlessFlow =
              flowCandidate === '' || flowCandidate === 'none' ? 'none' : flowCandidate
          } else {
            const isTcp = form.streamNetwork === 'tcp'
            const isTlsOrReality = ['reality', 'tls'].includes(form.streamSecurity)
            form.vlessFlow = isTcp && isTlsOrReality ? 'xtls-rprx-vision' : 'none'
          }
        } else if (ob.protocol === 'vmess') {
          form.vmessSecurity = u.security || 'auto'
          form.vmessAlterId = u.alterId || 0
        }
      }
    }
  } else if (ob.protocol === 'trojan') {
    if (s.servers?.length > 0) {
      form.proxyHost = s.servers[0].address || ''
      form.proxyPort = s.servers[0].port || 443
      form.proxyPassword = s.servers[0].password || ''
    }
  } else if (ob.protocol === 'shadowsocks') {
    if (s.servers?.length > 0) {
      form.proxyHost = s.servers[0].address || ''
      form.proxyPort = s.servers[0].port || 443
      form.proxyPassword = s.servers[0].password || ''
      form.ssMethod = s.servers[0].method || '2022-blake3-aes-128-gcm'
    }
  } else if (['socks', 'http'].includes(ob.protocol)) {
    if (s.servers?.length > 0) {
      form.proxyHost = s.servers[0].address || ''
      form.proxyPort = s.servers[0].port || 1080
      if (s.servers[0].users?.length > 0) {
        form.proxyUsername = s.servers[0].users[0].user || ''
        form.proxyPassword = s.servers[0].users[0].pass || ''
      }
    }
  }

  return form
}

export function buildSettingsJSON(form: OutboundFormState): string {
  if (form.protocol === 'freedom') {
    return '{}'
  } else if (form.protocol === 'blackhole') {
    return JSON.stringify({
      response: {
        type: form.blackholeResponse || 'none',
      },
    })
  } else if (form.protocol === 'wireguard') {
    return JSON.stringify({
      secretKey: form.wgSecretKey,
      address: [form.wgAddress || '172.16.0.2/32'],
      noKernelTun: form.wgNoKernelTun !== false,
      mtu: form.wgMtu || 1280,
      peers: [
        {
          endpoint: form.wgEndpoint,
          publicKey: form.wgPeerPublicKey,
        },
      ],
    })
  } else if (form.protocol === 'vless') {
    const isTcp = form.streamNetwork === 'tcp'
    const isTlsOrReality = ['reality', 'tls'].includes(form.streamSecurity)
    const flowVal = isTcp && isTlsOrReality ? form.vlessFlow || '' : ''
    const userObj: Record<string, any> = {
      id: form.proxyPassword,
      encryption: 'none',
    }
    if (flowVal && flowVal !== 'none') {
      userObj.flow = flowVal
    } else {
      userObj.flow = ''
    }
    const settings: Record<string, any> = {
      vnext: [
        {
          address: form.proxyHost,
          port: form.proxyPort,
          users: [userObj],
        },
      ],
    }
    if (flowVal && flowVal !== 'none') {
      settings.flow = flowVal
    }
    return JSON.stringify(settings)
  } else if (form.protocol === 'vmess') {
    return JSON.stringify({
      vnext: [
        {
          address: form.proxyHost,
          port: form.proxyPort,
          users: [
            {
              id: form.proxyPassword,
              security: form.vmessSecurity || 'auto',
              alterId: form.vmessAlterId || 0,
            },
          ],
        },
      ],
    })
  } else if (form.protocol === 'shadowsocks') {
    return JSON.stringify({
      servers: [
        {
          address: form.proxyHost,
          port: form.proxyPort,
          method: form.ssMethod || '2022-blake3-aes-128-gcm',
          password: form.proxyPassword,
        },
      ],
    })
  } else if (form.protocol === 'trojan') {
    return JSON.stringify({
      servers: [
        {
          address: form.proxyHost,
          port: form.proxyPort,
          password: form.proxyPassword,
        },
      ],
    })
  } else if (['socks', 'http'].includes(form.protocol)) {
    const srv: Record<string, any> = {
      address: form.proxyHost,
      port: form.proxyPort,
    }
    if (form.proxyUsername || form.proxyPassword) {
      srv.users = [
        {
          user: form.proxyUsername || '',
          pass: form.proxyPassword || '',
        },
      ]
    }
    return JSON.stringify({
      servers: [srv],
    })
  } else if (form.protocol === 'dns') {
    return '{}'
  }
  return '{}'
}

export function buildStreamSettingsJSON(form: OutboundFormState): string {
  const sockopt: Record<string, any> = { ...(form.rawSockopt || {}) }
  const trimmedDialer = form.dialerProxy?.trim()
  if (trimmedDialer) {
    sockopt.dialerProxy = trimmedDialer
  } else {
    delete sockopt.dialerProxy
  }
  if (form.protocol === 'freedom') {
    sockopt.domainStrategy = form.freedomDomainStrategy || 'UseIPv4'
  }
  const hasSockopt = Object.keys(sockopt).length > 0

  if (['blackhole', 'dns'].includes(form.protocol)) {
    return ''
  }

  if (['freedom', 'wireguard', 'socks', 'http'].includes(form.protocol)) {
    if (!hasSockopt) {
      return ''
    }
    return JSON.stringify({ sockopt }, null, 2)
  }

  const stream: Record<string, any> = {
    network: form.streamNetwork,
    security: form.streamSecurity,
  }

  // vmess 与 shadowsocks 禁止 REALITY
  if (['vmess', 'shadowsocks'].includes(form.protocol) && stream.security === 'reality') {
    stream.security = 'none'
  }

  if (form.streamNetwork === 'xhttp') {
    const xh: Record<string, any> = {
      path: form.xhttpPath || '/',
      mode: form.xhttpMode || 'auto',
    }
    if (form.xhttpHost?.trim()) {
      xh.host = form.xhttpHost.trim()
    }
    stream.xhttpSettings = xh
  } else if (form.streamNetwork === 'ws') {
    stream.wsSettings = {
      path: form.wsPath || '/',
      headers: form.wsHost ? { Host: form.wsHost } : undefined,
    }
  } else if (form.streamNetwork === 'grpc') {
    stream.grpcSettings = {
      serviceName: form.grpcServiceName || 'xray-grpc',
    }
  } else if (form.streamNetwork === 'httpupgrade') {
    const hu: Record<string, any> = {
      path: form.httpupgradePath || '/httpupgrade',
    }
    if (form.httpupgradeHost) {
      hu.host = form.httpupgradeHost
    }
    stream.httpupgradeSettings = hu
  }

  if (form.streamSecurity === 'reality') {
    const r: Record<string, any> = {
      serverName: form.realityServerName || '',
      publicKey: form.realityPublicKey || '',
      shortId: form.realityShortId || '',
      fingerprint: form.realityFingerprint || 'chrome',
    }
    if (form.realitySpiderX) {
      r.spiderX = form.realitySpiderX
    }
    stream.realitySettings = r
  } else if (form.streamSecurity === 'tls') {
    const tlsObj: Record<string, any> = {
      serverName: form.tlsServerName || '',
      fingerprint: form.tlsFingerprint || 'chrome',
    }
    if (form.tlsAlpn?.trim()) {
      const alpnList = form.tlsAlpn
        .split(',')
        .map((s) => s.trim())
        .filter(Boolean)
      if (alpnList.length > 0) {
        tlsObj.alpn = alpnList
      }
    }
    stream.tlsSettings = tlsObj
  }

  if (hasSockopt) {
    stream.sockopt = sockopt
  }

  return JSON.stringify(stream, null, 2)
}

export function sanitizeOutboundPayload(form: OutboundFormState): OutboundPayload {
  const supportsMux = ['vless', 'vmess', 'trojan', 'shadowsocks', 'socks', 'http'].includes(
    form.protocol
  )
  const isVision =
    form.protocol === 'vless' &&
    form.streamNetwork === 'tcp' &&
    ['reality', 'tls'].includes(form.streamSecurity) &&
    (form.vlessFlow === 'xtls-rprx-vision' || form.vlessFlow === 'xtls-rprx-vision-udp443')

  let muxStr = '{}'
  if (supportsMux && form.muxEnabled && !isVision) {
    let concurrency = parseConcurrency(form.muxConcurrency, 8)
    if (concurrency === 0) concurrency = 8
    const xudpConcurrency = parseConcurrency(form.muxXudpConcurrency, 16)
    muxStr = JSON.stringify({
      enabled: true,
      concurrency,
      xudpConcurrency,
      xudpProxyUDP443: form.muxXudpProxyUDP443 || 'reject',
    })
  }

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
    mux: muxStr,
  }
}
