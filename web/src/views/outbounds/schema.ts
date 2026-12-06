import {
  applyTransportSettings,
  createJsonCorruptWarner,
  extractRawSockopt,
  mergeRawSockopt,
  parseAlpnString,
  parseJsonObject,
  splitDelimitedList,
} from '../../utils/xrayStream'
import type { MuxConfig, OutboundFormState, OutboundItem, OutboundPayload } from './types'

export function parseConcurrency(val: unknown, fallback: number): number {
  if (val === undefined || val === null || val === '') return fallback
  const n = Number(val)
  return isNaN(n) ? fallback : n
}

export function parseMuxConfig(muxStr?: string): MuxConfig | null {
  if (!muxStr || muxStr === '{}' || muxStr === 'null') return null
  const m = parseJsonObject(muxStr, (err) =>
    console.warn('Failed to parse outbound mux JSON:', err)
  )
  if (m.enabled !== true) return null
  const rawConcurrency = parseConcurrency(m.concurrency, 8)
  return {
    enabled: true,
    concurrency: rawConcurrency === 0 ? 8 : rawConcurrency,
    xudpConcurrency: parseConcurrency(m.xudpConcurrency, 16),
    xudpProxyUDP443: m.xudpProxyUDP443 || 'reject',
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
  const onJsonError = createJsonCorruptWarner(`outbound ${ob.tag}`)

  form.tag = ob.tag || ''
  form.protocol = ob.protocol || 'vless'
  form.sendThrough = ob.sendThrough || ''
  form.targetStrategy = ob.targetStrategy === 'AsIs' ? '' : ob.targetStrategy || ''

  if (ob.mux) {
    const m = parseJsonObject(ob.mux, (err) => onJsonError('mux', err))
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
    form.tlsAlpn = parseAlpnString(str.tlsSettings.alpn, ',')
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
    if (s.peers?.[0]) {
      form.wgEndpoint = s.peers[0].endpoint || ''
      form.wgPeerPublicKey = s.peers[0].publicKey || ''
    }
  } else if (['vless', 'vmess'].includes(ob.protocol)) {
    const target = s.vnext?.[0]
    if (target) {
      form.proxyHost = target.address || ''
      form.proxyPort = target.port || 443
      const u = target.users?.[0]
      if (u) {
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
        } else {
          form.vmessSecurity = u.security || 'auto'
          form.vmessAlterId = u.alterId || 0
        }
      }
    }
  } else if (['trojan', 'shadowsocks', 'socks', 'http'].includes(ob.protocol)) {
    const srv = s.servers?.[0]
    if (srv) {
      const defaultPort = ['socks', 'http'].includes(ob.protocol) ? 1080 : 443
      form.proxyHost = srv.address || ''
      form.proxyPort = srv.port || defaultPort
      if (ob.protocol === 'trojan' || ob.protocol === 'shadowsocks') {
        form.proxyPassword = srv.password || ''
        if (ob.protocol === 'shadowsocks') {
          form.ssMethod = srv.method || '2022-blake3-aes-128-gcm'
        }
      } else if (srv.users?.[0]) {
        form.proxyUsername = srv.users[0].user || ''
        form.proxyPassword = srv.users[0].pass || ''
      }
    }
  }

  return form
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
  if (form.protocol === 'vless') {
    const isTcp = form.streamNetwork === 'tcp'
    const isTlsOrReality = ['reality', 'tls'].includes(form.streamSecurity)
    const flowVal = isTcp && isTlsOrReality ? form.vlessFlow || '' : ''
    const effectiveFlow = flowVal && flowVal !== 'none' ? flowVal : ''
    const settings: Record<string, any> = {
      vnext: [
        {
          address: form.proxyHost,
          port: form.proxyPort,
          users: [{ id: form.proxyPassword, encryption: 'none', flow: effectiveFlow }],
        },
      ],
      ...(effectiveFlow ? { flow: effectiveFlow } : {}),
    }
    return JSON.stringify(settings)
  }
  if (form.protocol === 'vmess') {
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
  }
  if (form.protocol === 'shadowsocks') {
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
  }
  if (form.protocol === 'trojan') {
    return JSON.stringify({
      servers: [{ address: form.proxyHost, port: form.proxyPort, password: form.proxyPassword }],
    })
  }
  if (['socks', 'http'].includes(form.protocol)) {
    const srv: Record<string, any> = { address: form.proxyHost, port: form.proxyPort }
    if (form.proxyUsername || form.proxyPassword) {
      srv.users = [{ user: form.proxyUsername || '', pass: form.proxyPassword || '' }]
    }
    return JSON.stringify({ servers: [srv] })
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
    const rawConcurrency = parseConcurrency(form.muxConcurrency, 8)
    muxStr = JSON.stringify({
      enabled: true,
      concurrency: rawConcurrency === 0 ? 8 : rawConcurrency,
      xudpConcurrency: parseConcurrency(form.muxXudpConcurrency, 16),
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
