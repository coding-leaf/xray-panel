import type { RoutingPresetData, RoutingPresetType, RoutingRule } from './types'

export const ROUTING_PRESET_BUTTONS: Array<{ type: RoutingPresetType; label: string }> = [
  { type: 'ads', label: '🛡️ 拦截广告 (category-ads)' },
  { type: 'private_ip', label: '🔒 屏蔽私有局域网 (private)' },
  { type: 'bt', label: '🚫 拦截 BT 下载 (bittorrent)' },
  { type: 'smtp', label: '📧 封禁邮件 25 端口 (port: 25)' },
  { type: 'cn', label: '⚡ 国内流量分流 (geosite:cn)' },
]

export function buildPresetData(
  type: RoutingPresetType,
  availableOutboundTags: string[]
): RoutingPresetData {
  const defOutbound =
    type === 'cn'
      ? availableOutboundTags.includes('warp-out')
        ? 'warp-out'
        : availableOutboundTags.includes('direct')
          ? 'direct'
          : availableOutboundTags[0] || 'direct'
      : availableOutboundTags.includes('block')
        ? 'block'
        : availableOutboundTags[0] || 'block'

  switch (type) {
    case 'ads':
      return {
        type,
        title: '🛡️ 广告拦截预设向导',
        description: '拦截常见广告联盟与追踪域名',
        selectedOutbound: defOutbound,
        rules: [{ domain: ['geosite:category-ads-all'] }],
      }
    case 'private_ip':
      return {
        type,
        title: '🔒 局域网私有 IP 屏蔽向导',
        description: '防止穿透访问服务器内网私有地址',
        selectedOutbound: defOutbound,
        rules: [{ ip: ['geoip:private'] }],
      }
    case 'bt':
      return {
        type,
        title: '🚫 BT/BitTorrent 拦截向导',
        description: '防止服务器遭遇版权版权投诉 (DMCA)',
        selectedOutbound: defOutbound,
        rules: [{ protocol: ['bittorrent'] }],
      }
    case 'smtp':
      return {
        type,
        title: '📧 邮件 25 端口封锁向导',
        description: '防止滥用服务器发送垃圾邮件',
        selectedOutbound: defOutbound,
        rules: [{ port: '25', network: 'tcp' }],
      }
    case 'cn':
      return {
        type,
        title: '⚡ 国内流量分流向导',
        description: '将国内域名与 IP 路由至指定出站（如 WARP 或直连）',
        selectedOutbound: defOutbound,
        rules: [{ domain: ['geosite:cn'] }, { ip: ['geoip:cn'] }],
      }
  }
}

export function formatRuleSummary(rule: RoutingRule): string {
  if (rule.tag) return `[${rule.tag}]`
  if (rule.vlessRoute) return `vlessRoute: ${rule.vlessRoute}`
  if (rule.user?.length) return `用户：${rule.user.join(', ')}`
  if (rule.domain?.length) return `域名：${rule.domain.join(', ')}`
  if (rule.ip?.length) return `IP：${rule.ip.join(', ')}`
  if (rule.source?.length) return `源 IP：${rule.source.join(', ')}`
  if (rule.sourcePort) return `源端口：${rule.sourcePort}`
  if (rule.protocol?.length) return `协议：${rule.protocol.join(', ')}`
  if (rule.port) return `端口：${rule.port} (${rule.network || '全部'})`
  if (rule.balancerTag) return `Balancer：${rule.balancerTag}`
  return JSON.stringify(rule)
}
