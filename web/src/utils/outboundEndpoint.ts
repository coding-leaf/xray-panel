// 代理出站端点纯提取工具：零依赖（禁止引入 Vue/UI/toast/views），供视图与 mock-demo 分包共用。
// 兼容 Xray v26.12.22 扁平格式（顶层 address/port）与旧版嵌套 vnext/servers，二者严格互斥。

export interface OutboundEndpoint {
  address: string
  port: number
}

export const PROXY_OUTBOUND_PROTOCOLS = [
  'vless',
  'vmess',
  'trojan',
  'shadowsocks',
  'socks',
  'http',
] as const

export function isProxyOutboundProtocol(protocol?: string | null): boolean {
  if (typeof protocol !== 'string') return false
  return (PROXY_OUTBOUND_PROTOCOLS as readonly string[]).includes(protocol.trim().toLowerCase())
}

function toSettingsObject(
  settings: Record<string, any> | string | null | undefined
): Record<string, any> | null {
  if (settings === null || settings === undefined) return null
  let value: unknown = settings
  if (typeof settings === 'string') {
    if (settings.trim() === '') return null
    try {
      value = JSON.parse(settings)
    } catch {
      return null
    }
  }
  if (!value || typeof value !== 'object' || Array.isArray(value)) return null
  return value as Record<string, any>
}

function parsePort(raw: unknown): number {
  const n = typeof raw === 'string' && raw.trim() !== '' ? Number(raw) : raw
  return typeof n === 'number' && Number.isInteger(n) && n > 0 ? n : 0
}

function pickNonEmptyAddress(entry: unknown): OutboundEndpoint | null {
  if (!entry || typeof entry !== 'object') return null
  const { address, port } = entry as Record<string, unknown>
  if (typeof address !== 'string' || address.trim() === '') return null
  return { address: address.trim(), port: parsePort(port) }
}

export function extractOutboundEndpoints(
  settings: Record<string, any> | string | null | undefined
): OutboundEndpoint[] {
  const obj = toSettingsObject(settings)
  if (!obj) return []

  // 扁平分支：仅以顶层非空字符串 address 为判据（wireguard 的数组 address 自然被排除）
  const flat = pickNonEmptyAddress(obj)
  if (flat) return [flat]

  const result: OutboundEndpoint[] = []
  for (const key of Object.keys(obj)) {
    const lower = key.toLowerCase()
    if (lower !== 'vnext' && lower !== 'servers') continue
    const list = obj[key]
    if (!Array.isArray(list)) continue
    for (const entry of list) {
      const ep = pickNonEmptyAddress(entry)
      if (ep) result.push(ep)
    }
  }
  return result
}

export function extractPrimaryOutboundEndpoint(
  settings: Record<string, any> | string | null | undefined
): OutboundEndpoint | null {
  return extractOutboundEndpoints(settings)[0] ?? null
}

const PRIVATE_DOMAINS = [
  'lan',
  'localdomain',
  'example',
  'invalid',
  'localhost',
  'test',
  'local',
  'home.arpa',
  'internal',
] as const

const SINGLE_LABEL_HOST_RE = /^[a-z]([a-z0-9-]{0,61}[a-z0-9])?$/
const HEX_GROUP_RE = /^[0-9a-fA-F]{1,4}$/
const IPV4_OCTET_RE = /^(?:0|[1-9]\d{0,2})$/

export function isDeprecatedShadowsocksMethod(method?: string | null): boolean {
  if (typeof method !== 'string') return false
  const normalized = method.trim().toLowerCase()
  return normalized === 'none' || normalized === 'plain'
}

export function isDeprecatedVmessSecurity(security?: string | null): boolean {
  if (typeof security !== 'string') return false
  const normalized = security.trim().toLowerCase()
  return normalized === 'none' || normalized === 'zero'
}

function parseIPv4(s: string): number[] | null {
  const parts = s.split('.')
  if (parts.length !== 4) return null
  const octets: number[] = []
  for (const part of parts) {
    if (!IPV4_OCTET_RE.test(part)) return null
    const n = Number(part)
    if (n > 255) return null
    octets.push(n)
  }
  return octets
}

function parseIPv6Side(raw: string, allowIPv4Tail: boolean): number[] | null {
  if (raw === '') return []
  const parts = raw.split(':')
  const groups: number[] = []
  for (let i = 0; i < parts.length; i++) {
    const part = parts[i]
    if (allowIPv4Tail && i === parts.length - 1 && part.includes('.')) {
      const v4 = parseIPv4(part)
      if (!v4) return null
      groups.push((v4[0] << 8) | v4[1], (v4[2] << 8) | v4[3])
      continue
    }
    if (!HEX_GROUP_RE.test(part)) return null
    groups.push(parseInt(part, 16))
  }
  return groups
}

function parseIPv6(s: string): number[] | null {
  if (!s.includes(':') || s.includes('%')) return null
  const halves = s.split('::')
  if (halves.length > 2) return null
  if (halves.length === 1) {
    const groups = parseIPv6Side(halves[0], true)
    return groups && groups.length === 8 ? groups : null
  }
  const left = parseIPv6Side(halves[0], false)
  const right = parseIPv6Side(halves[1], true)
  if (!left || !right || left.length + right.length >= 8) return null
  const fill = new Array<number>(8 - left.length - right.length).fill(0)
  return [...left, ...fill, ...right]
}

function isPrivateOrLocalIPv4(octets: number[]): boolean {
  const [a, b] = octets
  return (
    a === 10 ||
    (a === 172 && b >= 16 && b <= 31) ||
    (a === 192 && b === 168) ||
    a === 127 ||
    (a === 169 && b === 254)
  )
}

/**
 * 1:1 对齐 Xray-core v26.12.22 的私有/回环/本地主机判定（requiresTransportSecurity + privateDomainMatcher）。
 * 空串、非法地址、CGNAT 100.64.0.0/10、0.0.0.0、::、带 zone ID 的 IPv6 与带尾点 IP 均按公网返回 false。
 */
export function isPrivateOrLocalHost(raw?: string | null): boolean {
  if (typeof raw !== 'string') return false
  let host = raw.trim()
  if (!host) return false
  if (host.startsWith('[') && host.endsWith(']')) {
    host = host.slice(1, -1).trim()
    if (!host) return false
  }

  const v4 = parseIPv4(host)
  if (v4) return isPrivateOrLocalIPv4(v4)

  const v6 = parseIPv6(host)
  if (v6) {
    const isMappedV4 =
      v6[0] === 0 && v6[1] === 0 && v6[2] === 0 && v6[3] === 0 && v6[4] === 0 && v6[5] === 0xffff
    if (isMappedV4) {
      return isPrivateOrLocalIPv4([v6[6] >> 8, v6[6] & 0xff, v6[7] >> 8, v6[7] & 0xff])
    }
    const isLoopback =
      v6[0] === 0 &&
      v6[1] === 0 &&
      v6[2] === 0 &&
      v6[3] === 0 &&
      v6[4] === 0 &&
      v6[5] === 0 &&
      v6[6] === 0 &&
      v6[7] === 1
    if (isLoopback) return true
    if ((v6[0] & 0xfe00) === 0xfc00) return true
    if ((v6[0] & 0xffc0) === 0xfe80) return true
    return false
  }

  // 域名分支：仅剥除单个尾部 '.'，避免将 "127.0.0.1." 误当成 IP
  const lower = host.toLowerCase()
  const domain = lower.endsWith('.') ? lower.slice(0, -1) : lower
  if (!domain) return false
  if (PRIVATE_DOMAINS.some((suffix) => domain === suffix || domain.endsWith(`.${suffix}`))) {
    return true
  }
  return SINGLE_LABEL_HOST_RE.test(domain)
}

export function isUnencryptedPublicProxyOutbound(
  protocol?: string | null,
  host?: string | null,
  streamSecurity?: string | null,
  vlessEncryption?: string | null
): boolean {
  const proto = typeof protocol === 'string' ? protocol.trim().toLowerCase() : ''
  if (proto !== 'vless' && proto !== 'trojan') return false
  const sec = typeof streamSecurity === 'string' ? streamSecurity.trim().toLowerCase() : ''
  if (sec === 'tls' || sec === 'reality') return false
  if (proto === 'vless') {
    const enc = typeof vlessEncryption === 'string' ? vlessEncryption.trim().toLowerCase() : ''
    if (enc !== '' && enc !== 'none') return false
  }
  return !isPrivateOrLocalHost(host)
}
