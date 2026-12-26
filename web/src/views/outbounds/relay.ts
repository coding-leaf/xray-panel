import { RELAY_SUPPORTED_PROTOCOLS } from '../../constants/xray'
import { generateSecurePassword, generateSecureUuid } from '../../utils/crypto'
import { isDeprecatedShadowsocksMethod } from '../../utils/outboundEndpoint'
import { extractInboundClients, parseInboundStream, parseJsonObject } from '../../utils/xrayStream'
import { createDefaultOutboundForm } from './schema'
import type { RelayImportNodeMeta, RelayImportResult, RelayInboundCandidate } from './types'

export { RELAY_SUPPORTED_PROTOCOLS }

export function isRelaySupportedProtocol(proto?: string): boolean {
  const normalized = (proto || '').toLowerCase().trim()
  return (RELAY_SUPPORTED_PROTOCOLS as readonly string[]).includes(normalized)
}

function sanitizeRelaySlug(raw: string, lowercase = false): string {
  const trimmed = raw.trim()
  const base = lowercase ? trimmed.toLowerCase() : trimmed
  return base
    .replace(/[^a-zA-Z0-9_-]+/g, '-')
    .replace(/-+/g, '-')
    .replace(/^-|-$/g, '')
}

function inboundHasVisionFlow(settings: Record<string, any>): boolean {
  if (typeof settings.flow === 'string' && settings.flow.toLowerCase().includes('vision')) {
    return true
  }
  const clients = extractInboundClients(settings)
  if (clients.length > 0) {
    return clients.some(
      (c: any) => typeof c?.flow === 'string' && c.flow.toLowerCase().includes('vision')
    )
  }
  return false
}

export function buildOutboundFormFromInbound(
  inb: RelayInboundCandidate,
  targetNode: RelayImportNodeMeta | null
): RelayImportResult {
  const form = createDefaultOutboundForm()
  const protocol = (inb.protocol || 'vless').toLowerCase().trim()
  const targetNodeId = inb.nodeId || 0
  const isMasterTarget = targetNodeId === 0

  const nodeSlug = isMasterTarget
    ? 'master'
    : sanitizeRelaySlug(targetNode?.name || '', true) || `node-${targetNodeId}`
  const tagSlug = sanitizeRelaySlug(inb.tag || '', false) || `inb-${inb.id}`
  form.tag = `relay-${nodeSlug}-${tagSlug}`
  form.protocol = isRelaySupportedProtocol(protocol) ? protocol : 'vless'

  const externalHost = (inb.externalHost || '').trim()
  const targetNodeHost = isMasterTarget ? '' : (targetNode?.host || '').trim()
  form.proxyHost = externalHost || targetNodeHost
  const missingAddress = !form.proxyHost

  form.proxyPort = inb.externalPort && inb.externalPort > 0 ? inb.externalPort : inb.port || 443

  const settings = parseJsonObject(inb.settingsJson)
  const stream = parseInboundStream(inb)

  // 凭据填充
  if (form.protocol === 'vless' || form.protocol === 'vmess') {
    form.proxyPassword = generateSecureUuid()
    if (form.protocol === 'vmess') {
      form.vmessSecurity = 'auto'
      form.vmessAlterId = 0
    }
  } else if (form.protocol === 'trojan') {
    form.proxyPassword = generateSecurePassword(24)
  } else if (form.protocol === 'shadowsocks') {
    const rawMethod = settings.method ?? settings.cipher
    const normalizedMethod = typeof rawMethod === 'string' ? rawMethod.trim() : ''
    form.ssMethod =
      !normalizedMethod || isDeprecatedShadowsocksMethod(normalizedMethod)
        ? '2022-blake3-aes-128-gcm'
        : normalizedMethod
    const clients = extractInboundClients(settings)
    form.proxyPassword =
      (typeof settings.password === 'string' && settings.password) ||
      (typeof clients[0]?.password === 'string' ? clients[0].password : '') ||
      ''
  }

  // 传输层参数
  const rawNetwork = (typeof stream.network === 'string' ? stream.network : 'tcp')
    .toLowerCase()
    .trim()
  let network = rawNetwork
  if (network === 'raw') network = 'tcp'
  if (network === 'splithttp') network = 'xhttp'
  if (!['tcp', 'ws', 'grpc', 'httpupgrade', 'xhttp'].includes(network)) {
    network = 'tcp'
  }
  form.streamNetwork = network

  if (network === 'ws' && stream.wsSettings) {
    form.wsPath = stream.wsSettings.path || '/'
    form.wsHost =
      stream.wsSettings.host ||
      stream.wsSettings.headers?.Host ||
      stream.wsSettings.headers?.host ||
      ''
  } else if (network === 'httpupgrade' && stream.httpupgradeSettings) {
    form.httpupgradePath = stream.httpupgradeSettings.path || '/httpupgrade'
    form.httpupgradeHost =
      stream.httpupgradeSettings.host ||
      stream.httpupgradeSettings.headers?.Host ||
      stream.httpupgradeSettings.headers?.host ||
      ''
  } else if (network === 'xhttp') {
    const xh = stream.xhttpSettings || stream.splithttpSettings || {}
    form.xhttpPath = xh.path || '/'
    form.xhttpHost = xh.host || ''
    form.xhttpMode = xh.mode || 'auto'
  } else if (network === 'grpc') {
    form.grpcServiceName = stream.grpcSettings?.serviceName || 'xray-grpc'
  }

  // 安全层参数
  const rawSecurity = (typeof stream.security === 'string' ? stream.security : 'none')
    .toLowerCase()
    .trim()
  let missingRealityPublicKey = false

  if (
    rawSecurity === 'reality' &&
    ['vless', 'trojan'].includes(form.protocol) &&
    ['tcp', 'xhttp', 'grpc'].includes(form.streamNetwork)
  ) {
    form.streamSecurity = 'reality'
    const r = stream.realitySettings || {}
    const pbk = (
      (inb as any).realityPublicKey ||
      (typeof r.publicKey === 'string' ? r.publicKey : '') ||
      ''
    ).trim()
    form.realityPublicKey = pbk
    missingRealityPublicKey = !pbk

    const shortIds = Array.isArray(r.shortIds) ? r.shortIds : []
    form.realityShortId =
      typeof shortIds[0] === 'string'
        ? shortIds[0].trim()
        : typeof r.shortId === 'string'
          ? r.shortId.trim()
          : ''

    const serverNames = Array.isArray(r.serverNames)
      ? r.serverNames.filter((s: unknown): s is string => typeof s === 'string' && !!s.trim())
      : []
    form.realityServerName = (
      serverNames[0] ||
      (typeof r.serverName === 'string' ? r.serverName : '') ||
      ''
    ).trim()
    form.realityFingerprint =
      (typeof r.fingerprint === 'string' && r.fingerprint.trim()) || 'chrome'
    form.realitySpiderX = (typeof r.spiderX === 'string' ? r.spiderX : '').trim()
  } else if (rawSecurity === 'tls') {
    form.streamSecurity = 'tls'
    const t = stream.tlsSettings || {}
    form.tlsServerName = (
      (typeof t.serverName === 'string' ? t.serverName : '') ||
      form.proxyHost ||
      ''
    ).trim()
    form.tlsFingerprint = (typeof t.fingerprint === 'string' && t.fingerprint.trim()) || 'chrome'
    if (Array.isArray(t.alpn)) {
      form.tlsAlpn = t.alpn
        .filter((s: unknown): s is string => typeof s === 'string' && !!s.trim())
        .map((s) => s.trim())
        .join(',')
    } else if (typeof t.alpn === 'string') {
      form.tlsAlpn = t.alpn.trim()
    } else {
      form.tlsAlpn = ''
    }
  } else {
    form.streamSecurity = 'none'
  }

  // VLESS Flow
  if (
    form.protocol === 'vless' &&
    form.streamNetwork === 'tcp' &&
    ['reality', 'tls'].includes(form.streamSecurity) &&
    inboundHasVisionFlow(settings)
  ) {
    form.vlessFlow = 'xtls-rprx-vision'
  } else {
    form.vlessFlow = ''
  }

  return {
    form,
    missingAddress,
    missingRealityPublicKey,
    isMasterTarget,
  }
}
