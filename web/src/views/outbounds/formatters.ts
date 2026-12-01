import { parseDialerProxy, parseMuxConfig } from './schema'
import type { OutboundItem } from './types'

export function parseMuxSummary(muxStr?: string): string {
  const m = parseMuxConfig(muxStr)
  if (!m) return ''
  const tcpText = m.concurrency === -1 ? 'TCP 关闭' : `TCP ${m.concurrency}`
  let xudpText = `XUDP ${m.xudpConcurrency}`
  if (m.xudpConcurrency === -1) {
    xudpText = 'XUDP 关闭'
  } else if (m.xudpConcurrency === 0) {
    xudpText = 'XUDP 共享 TCP'
  }
  return `${tcpText} / ${xudpText}`
}

export function getProtocolBadgeVariant(
  proto?: string
): 'default' | 'secondary' | 'outline' | 'destructive' {
  switch (proto?.toLowerCase()) {
    case 'freedom':
      return 'default'
    case 'blackhole':
      return 'destructive'
    case 'wireguard':
    case 'dns':
      return 'secondary'
    default:
      return 'outline'
  }
}

export function getUsageDesc(ob: OutboundItem): string {
  switch (ob.protocol?.toLowerCase()) {
    case 'freedom':
      return '直接向目标发起网络连接'
    case 'blackhole':
      return '静默丢弃或拦截阻断连接'
    case 'wireguard':
      return 'Cloudflare WARP 清洁 IP 出站'
    case 'dns':
      return '内置 DNS 路由分流出站'
    default:
      return '转发至上游代理'
  }
}

export function getTargetEndpoint(ob: OutboundItem): string {
  if (ob.protocol === 'wireguard') {
    try {
      const s = JSON.parse(ob.settingsJson || '{}')
      return s.peers?.[0]?.endpoint || 'engage.cloudflareclient.com:2408'
    } catch {
      return '-'
    }
  }
  if (['freedom', 'blackhole', 'dns'].includes(ob.protocol)) {
    return '内置策略'
  }
  try {
    const s = JSON.parse(ob.settingsJson || '{}')
    if (s.vnext?.[0]) return `${s.vnext[0].address}:${s.vnext[0].port}`
    if (s.servers?.[0]) return `${s.servers[0].address}:${s.servers[0].port}`
  } catch {
    /* ignore */
  }
  return '-'
}

export function getOutboundStreamInfo(ob: OutboundItem): Record<string, any> {
  if (!ob.streamSettings) return {}
  try {
    return JSON.parse(ob.streamSettings)
  } catch {
    return {}
  }
}

export function getParsedSettings(ob: OutboundItem): Record<string, any> {
  if (!ob.settingsJson) return {}
  try {
    return JSON.parse(ob.settingsJson)
  } catch {
    return {}
  }
}

export function formatSettingsSummary(ob: OutboundItem): string {
  let baseSummary: string
  if (ob.protocol === 'dns') baseSummary = '内置 DNS 路由解析'
  else if (ob.protocol === 'freedom') {
    const s = getParsedSettings(ob)
    const ds = getOutboundStreamInfo(ob).sockopt?.domainStrategy || s.domainStrategy
    baseSummary = ds ? `解析策略：${ds}` : '默认系统策略'
  } else if (!ob.settingsJson || ob.settingsJson === '{}') baseSummary = '默认系统策略'
  else {
    try {
      const s = JSON.parse(ob.settingsJson)
      if (s.domainStrategy) baseSummary = `解析策略：${s.domainStrategy}`
      else if (s.peers?.length > 0) baseSummary = `WARP Endpoint：${s.peers[0].endpoint}`
      else if (s.response?.type) baseSummary = `拦截类型：${s.response.type}`
      else if (s.vnext?.length > 0)
        baseSummary = `上游代理：${s.vnext[0].address}:${s.vnext[0].port}`
      else if (s.servers?.length > 0)
        baseSummary = `代理服务器：${s.servers[0].address}:${s.servers[0].port}`
      else baseSummary = JSON.stringify(s)
    } catch {
      baseSummary = ob.settingsJson
    }
  }

  const extras: string[] = []
  const dialer = parseDialerProxy(ob.streamSettings)
  if (dialer) {
    extras.push(`前置：${dialer}`)
  }
  const muxSummary = parseMuxSummary(ob.mux)
  if (muxSummary) {
    extras.push(`Mux (${muxSummary})`)
  }
  if (ob.targetStrategy) {
    extras.push(`解析：${ob.targetStrategy}`)
  }
  if (ob.sendThrough) {
    extras.push(`绑定 IP：${ob.sendThrough}`)
  }

  if (extras.length > 0) {
    return `${baseSummary} [${extras.join(' | ')}]`
  }
  return baseSummary
}

export function formatJsonPretty(str?: string): string {
  if (!str) return '{}'
  try {
    return JSON.stringify(JSON.parse(str), null, 2)
  } catch {
    return str
  }
}
