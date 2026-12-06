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
    if (input.xhttpHost?.trim()) xh.host = input.xhttpHost.trim()
    if (input.xhttpExtra) xh.extra = input.xhttpExtra
    stream.xhttpSettings = xh
  } else if (network === 'ws') {
    stream.wsSettings = {
      path: input.wsPath || '/',
      ...(input.wsHost !== undefined
        ? { headers: input.wsHost ? { Host: input.wsHost } : undefined }
        : {}),
    }
  } else if (network === 'grpc') {
    stream.grpcSettings = {
      serviceName: input.grpcServiceName || 'xray-grpc',
    }
  } else if (network === 'httpupgrade') {
    const hu: Record<string, any> = {
      path: input.httpupgradePath || '/httpupgrade',
    }
    if (input.httpupgradeHost) hu.host = input.httpupgradeHost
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
