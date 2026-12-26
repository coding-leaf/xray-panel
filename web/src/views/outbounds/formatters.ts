import { tryJsonParse } from '../../utils/json'
import {
  extractPrimaryOutboundEndpoint,
  isProxyOutboundProtocol,
} from '../../utils/outboundEndpoint'
import { parseJsonObject } from '../../utils/xrayStream'
import { parseDialerProxy, parseMuxConfig } from './schema'
import type { OutboundItem } from './types'

export function parseMuxSummary(
  ob: Pick<OutboundItem, 'protocol' | 'settingsJson' | 'mux'>
): string {
  const m = parseMuxConfig(ob)
  if (!m) return ''
  const tcpText = m.maxInnerConns === 0 ? 'TCP 关闭' : `TCP ${m.maxInnerConns}`
  const xudpText = m.xudpMaxInnerConns > 0 ? `XUDP ${m.xudpMaxInnerConns}` : 'XUDP 共享主池 (0)'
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
    const s = parseJsonObject(ob.settingsJson)
    return s.peers?.[0]?.endpoint || 'engage.cloudflareclient.com:2408'
  }
  if (['freedom', 'blackhole', 'dns'].includes(ob.protocol)) {
    return '内置策略'
  }
  const ep = extractPrimaryOutboundEndpoint(ob.settingsJson)
  if (ep) return `${ep.address}:${ep.port}`
  return isProxyOutboundProtocol(ob.protocol) ? '未配置端点' : '-'
}

export function getOutboundStreamInfo(ob: OutboundItem): Record<string, any> {
  return parseJsonObject(ob.streamSettings)
}

export function getParsedSettings(ob: OutboundItem): Record<string, any> {
  return parseJsonObject(ob.settingsJson)
}

export function formatSettingsSummary(ob: OutboundItem): string {
  let baseSummary: string
  if (ob.protocol === 'dns') baseSummary = '内置 DNS 路由解析'
  else if (ob.protocol === 'freedom') {
    const s = getParsedSettings(ob)
    const ds = getOutboundStreamInfo(ob).sockopt?.domainStrategy || s.domainStrategy
    baseSummary = ds ? `解析策略：${ds}` : '默认系统策略'
  } else if (isProxyOutboundProtocol(ob.protocol)) {
    // 代理出站仅展示端点，禁止回退输出原始 settings（含凭据）
    const ep = extractPrimaryOutboundEndpoint(ob.settingsJson)
    const label = ['vless', 'vmess'].includes(ob.protocol) ? '上游代理' : '代理服务器'
    baseSummary = ep ? `${label}：${ep.address}:${ep.port}` : '未配置端点'
  } else if (!ob.settingsJson || ob.settingsJson === '{}') baseSummary = '默认系统策略'
  else {
    const parsed = tryJsonParse<Record<string, any>>(ob.settingsJson)
    if (!parsed.ok || !parsed.value || typeof parsed.value !== 'object') {
      baseSummary = ob.settingsJson
    } else {
      const s = parsed.value
      if (s.domainStrategy) baseSummary = `解析策略：${s.domainStrategy}`
      else if (s.peers?.length > 0) baseSummary = `WARP Endpoint：${s.peers[0].endpoint}`
      else if (s.response?.type) baseSummary = `拦截类型：${s.response.type}`
      else baseSummary = JSON.stringify(s)
    }
  }

  const extras: string[] = []
  const dialer = parseDialerProxy(ob.streamSettings)
  if (dialer) {
    extras.push(`前置：${dialer}`)
  }
  const muxSummary = parseMuxSummary(ob)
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
  const parsed = tryJsonParse(str)
  return parsed.ok ? JSON.stringify(parsed.value, null, 2) : str
}
