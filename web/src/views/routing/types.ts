export interface RoutingRule {
  tag?: string
  type?: string
  inboundTag?: string[]
  outboundTag?: string
  balancerTag?: string
  domainMatcher?: string
  vlessRoute?: string
  domain?: string[]
  ip?: string[]
  port?: string
  network?: string
  protocol?: string[]
  user?: string[]
  attrs?: string
  source?: string[]
  sourcePort?: string
}

export interface RoutingConfig {
  domainStrategy: string
  domainMatcher?: string
  rules: RoutingRule[]
  balancers?: any[]
}

export interface RuleFormData {
  tag: string
  targetType: 'outbound' | 'balancer'
  outboundTag: string
  customOutboundTag: string
  balancerTag: string
  domainMatcher: string
  selectedInboundTag: string
  inboundTagsStr: string
  vlessRoute: string
  userStr: string
  domainStr: string
  ipStr: string
  sourceStr: string
  sourcePort: string
  port: string
  network: string
  protocolStr: string
}

export type RoutingPresetType = 'ads' | 'private_ip' | 'bt' | 'smtp' | 'cn'

export interface RoutingPresetData {
  type: RoutingPresetType | ''
  title: string
  description: string
  selectedOutbound: string
  rules: RoutingRule[]
}

export function getOutboundBadgeVariant(
  tag: string
): 'default' | 'secondary' | 'outline' | 'destructive' {
  switch (tag?.toLowerCase()) {
    case 'direct':
      return 'default'
    case 'block':
      return 'destructive'
    case 'warp-out':
      return 'secondary'
    default:
      return 'outline'
  }
}
