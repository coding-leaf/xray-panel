import { safeJsonParse } from './json'
import { toast } from './toast'

/** Parse a JSON string or already-parsed object into a non-null plain object. */
export function parseJsonObject(
  raw: unknown,
  onError?: (err: unknown) => void
): Record<string, any> {
  if (!raw) return {}
  if (typeof raw === 'string') {
    const parsed = safeJsonParse<unknown>(raw, {}, onError)
    return parsed && typeof parsed === 'object' && !Array.isArray(parsed)
      ? (parsed as Record<string, any>)
      : {}
  }
  return typeof raw === 'object' && !Array.isArray(raw) ? (raw as Record<string, any>) : {}
}

/** Canonical inbound streamSettings reader (`streamSettingsJson || streamSettings`). */
export function parseInboundStream(
  inb: { streamSettingsJson?: unknown; streamSettings?: unknown } | null | undefined,
  onError?: (err: unknown) => void
): Record<string, any> {
  return parseJsonObject(inb?.streamSettingsJson || inb?.streamSettings, onError)
}

/** Creates a once-per-populate warning callback for corrupted JSON config fields. */
export function createJsonCorruptWarner(scopeLabel: string): (field: string, err: unknown) => void {
  let warned = false
  return (field: string, err: unknown) => {
    console.warn(`Failed to parse ${scopeLabel} ${field} JSON:`, err)
    if (!warned) {
      warned = true
      toast.warning('部分原始 JSON 配置解析失败，已回退为默认值，保存前请核对配置')
    }
  }
}

export function splitDelimitedList(raw?: string, delimiter: string | RegExp = ','): string[] {
  return (raw || '')
    .split(delimiter)
    .map((s) => s.trim())
    .filter(Boolean)
}

export function parseAlpnString(alpn: unknown, joiner = ', '): string {
  if (Array.isArray(alpn)) {
    return alpn
      .filter((s): s is string => typeof s === 'string' && Boolean(s.trim()))
      .map((s) => s.trim())
      .join(joiner)
  }
  return typeof alpn === 'string' ? alpn.trim() : ''
}

/**
 * Extracts managed sockopt keys and preserves all remaining unknown keys
 * in `rawSockopt` for non-destructive round-trip serialization.
 */
export function extractRawSockopt(
  sockopt: unknown,
  stripKeys: readonly string[]
): Record<string, any> | undefined {
  if (!sockopt || typeof sockopt !== 'object' || Array.isArray(sockopt)) {
    return undefined
  }
  const rest: Record<string, any> = { ...(sockopt as Record<string, any>) }
  for (const key of stripKeys) {
    delete rest[key]
  }
  return Object.keys(rest).length > 0 ? rest : undefined
}

/**
 * Non-destructively merges `rawSockopt` with managed field overrides.
 * Keys set to `undefined` are deleted; returns `undefined` if result is empty.
 */
export function mergeRawSockopt(
  rawSockopt: Record<string, any> | undefined,
  overrides: Record<string, unknown>
): Record<string, any> | undefined {
  const merged: Record<string, any> = { ...(rawSockopt || {}) }
  for (const [key, value] of Object.entries(overrides)) {
    if (value === undefined) {
      delete merged[key]
    } else {
      merged[key] = value
    }
  }
  return Object.keys(merged).length > 0 ? merged : undefined
}

export interface TransportBuildInput {
  network: string
  xhttpPath?: string
  xhttpHost?: string
  xhttpMode?: string
  xhttpExtra?: Record<string, unknown>
  wsPath?: string
  wsHost?: string
  grpcServiceName?: string
  httpupgradePath?: string
  httpupgradeHost?: string
  kcp?: {
    mtu?: number
    tti?: number
    uplinkCapacity?: number
    downlinkCapacity?: number
    congestion?: boolean
    headerType?: string
    seed?: string
  }
}

function isPlainObject(val: unknown): val is Record<string, any> {
  return Boolean(val && typeof val === 'object' && !Array.isArray(val))
}

function lookupKeyCI(
  obj: Record<string, any>,
  exactKey: string
): { found: boolean; value: unknown } {
  if (Object.prototype.hasOwnProperty.call(obj, exactKey)) {
    return { found: true, value: obj[exactKey] }
  }
  const target = exactKey.toLowerCase()
  const matched = Object.keys(obj)
    .filter((k) => k.toLowerCase() === target)
    .sort()
  if (matched.length === 0) return { found: false, value: undefined }
  return { found: true, value: obj[matched[0]] }
}

/** 确定性提取传输层 host：优先顶层 host，其次按 "Host" > "host" > 字典序匹配 headers */
export function extractTransportHost(block?: Record<string, any> | null): string {
  if (!isPlainObject(block)) return ''
  if (typeof block.host === 'string' && block.host.trim() !== '') {
    return block.host.trim()
  }
  const headersLookup = lookupKeyCI(block, 'headers')
  const headers =
    headersLookup.found && isPlainObject(headersLookup.value) ? headersLookup.value : null
  if (!headers) return ''
  if (typeof headers.Host === 'string' && headers.Host.trim() !== '') {
    return headers.Host.trim()
  }
  if (typeof headers.host === 'string' && headers.host.trim() !== '') {
    return headers.host.trim()
  }
  const extraKeys = Object.keys(headers)
    .filter((k) => k.toLowerCase() === 'host' && k !== 'Host' && k !== 'host')
    .sort()
  for (const key of extraKeys) {
    const val = headers[key]
    if (typeof val === 'string' && val.trim() !== '') return val.trim()
  }
  return ''
}

function cloneJsonObject(val: Record<string, any>): Record<string, any> {
  return JSON.parse(JSON.stringify(val)) as Record<string, any>
}

/** 提取非空 plain object 形态的 xhttpSettings.extra 深拷贝，过滤 null/""/{}/非对象 */
export function extractXhttpExtra(
  xhttpSettings?: Record<string, any> | null
): Record<string, any> | undefined {
  if (!isPlainObject(xhttpSettings)) return undefined
  const lookup = lookupKeyCI(xhttpSettings, 'extra')
  if (!lookup.found || !isPlainObject(lookup.value) || Object.keys(lookup.value).length === 0) {
    return undefined
  }
  return cloneJsonObject(lookup.value)
}

function parseRealityTargetValue(val: unknown): string {
  if (typeof val === 'string' && val.trim() !== '') return val.trim()
  if (typeof val === 'number' && Number.isInteger(val) && val >= 1 && val <= 65535) {
    return String(val)
  }
  return ''
}

/** 提取 REALITY 目标地址：target 优先于 dest，兼容字符串与 1..65535 整数端口 */
export function extractRealityTarget(reality?: Record<string, any> | null): string {
  if (!isPlainObject(reality)) return ''
  const target = parseRealityTargetValue(reality.target)
  if (target) return target
  return parseRealityTargetValue(reality.dest)
}

/** 大小写不敏感读取 Shadowsocks 加密算法：method 优先于 cipher */
export function resolveShadowsocksMethod(
  settings?: Record<string, any> | null,
  fallback = '2022-blake3-aes-128-gcm'
): string {
  if (!isPlainObject(settings)) return fallback
  const method = lookupKeyCI(settings, 'method')
  if (method.found && typeof method.value === 'string' && method.value.trim() !== '') {
    return method.value.trim()
  }
  const cipher = lookupKeyCI(settings, 'cipher')
  if (cipher.found && typeof cipher.value === 'string' && cipher.value.trim() !== '') {
    return cipher.value.trim()
  }
  return fallback
}

function extractInboundCredList(
  settings: Record<string, any> | null | undefined,
  primaryKey: 'clients' | 'accounts'
): any[] {
  if (!isPlainObject(settings)) return []
  const primary = lookupKeyCI(settings, primaryKey)
  // 严格对齐 Xray 优先级：主建非 null/undefined 时（含空数组 []）绝不回退 users
  if (primary.found && primary.value !== null && primary.value !== undefined) {
    return Array.isArray(primary.value) ? primary.value : []
  }
  const users = lookupKeyCI(settings, 'users')
  if (users.found && Array.isArray(users.value)) return users.value
  return []
}

export function extractInboundClients(settings?: Record<string, any> | null): any[] {
  return extractInboundCredList(settings, 'clients')
}

export function extractInboundAccounts(settings?: Record<string, any> | null): any[] {
  return extractInboundCredList(settings, 'accounts')
}

/** Attaches transport-specific `*Settings` block onto `stream` object. */
export function applyTransportSettings(
  stream: Record<string, any>,
  input: TransportBuildInput
): void {
  const { network } = input
  if (network === 'xhttp') {
    const xh: Record<string, any> = {
      path: input.xhttpPath || '/',
      mode: input.xhttpMode || 'auto',
    }
    const xhHost = (input.xhttpHost || '').trim()
    if (xhHost) xh.host = xhHost
    const extra =
      isPlainObject(input.xhttpExtra) && Object.keys(input.xhttpExtra).length > 0
        ? cloneJsonObject(input.xhttpExtra)
        : undefined
    if (extra) xh.extra = extra
    stream.xhttpSettings = xh
  } else if (network === 'ws') {
    const wsHost = (input.wsHost || '').trim()
    stream.wsSettings = {
      path: input.wsPath || '/ws',
      ...(wsHost ? { host: wsHost } : {}),
    }
  } else if (network === 'grpc') {
    stream.grpcSettings = {
      serviceName: input.grpcServiceName || 'xray-grpc',
    }
  } else if (network === 'httpupgrade') {
    const hu: Record<string, any> = {
      path: input.httpupgradePath || '/httpupgrade',
    }
    const huHost = (input.httpupgradeHost || '').trim()
    if (huHost) hu.host = huHost
    stream.httpupgradeSettings = hu
  } else if (network === 'mkcp' && input.kcp) {
    const kcp: Record<string, any> = {
      mtu: input.kcp.mtu || 1350,
      tti: input.kcp.tti || 50,
      uplinkCapacity: input.kcp.uplinkCapacity || 5,
      downlinkCapacity: input.kcp.downlinkCapacity || 20,
      congestion: Boolean(input.kcp.congestion),
      header: { type: input.kcp.headerType || 'none' },
    }
    if (input.kcp.seed) kcp.seed = input.kcp.seed
    stream.kcpSettings = kcp
  }
}
