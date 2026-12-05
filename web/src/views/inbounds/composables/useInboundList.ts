import { ref, shallowRef, computed } from 'vue'
import api from '../../../api'
import { toast } from '../../../utils/toast'
import { confirmDialog } from '../../../utils/confirm'
import {
  getRealityStatus,
  checkRealityStatus,
  type RealitySummaryStatus,
} from '../../../api/reality'
import type { NodeItem } from '../../../api/nodes'
import { useActiveNode } from '../../../composables/useActiveNode'
import type { InboundItem } from '../types'

export function getRealityBadgeClass(status: 'ok' | 'warning' | 'error') {
  switch (status) {
    case 'ok':
      return 'bg-emerald-500/10 text-emerald-400 border-emerald-500/20'
    case 'warning':
      return 'bg-amber-500/10 text-amber-400 border-amber-500/20'
    case 'error':
      return 'bg-rose-500/10 text-rose-400 border-rose-500/20'
  }
}

export function getRealityDotClass(status: 'ok' | 'warning' | 'error') {
  switch (status) {
    case 'ok':
      return 'bg-emerald-400'
    case 'warning':
      return 'bg-amber-400'
    case 'error':
      return 'bg-rose-400'
  }
}

export function getProtocolBadgeVariant(proto?: string) {
  switch (proto?.toLowerCase()) {
    case 'vless':
    case 'trojan':
    case 'vmess':
      return 'default' as const
    case 'shadowsocks':
    case 'socks':
      return 'secondary' as const
    case 'http':
    case 'dokodemo-door':
      return 'outline' as const
    default:
      return 'secondary' as const
  }
}

export function getSecurityBadgeVariant(sec?: string) {
  switch (sec?.toLowerCase()) {
    case 'reality':
      return 'default' as const
    case 'tls':
      return 'secondary' as const
    case 'none':
      return 'outline' as const
    default:
      return 'outline' as const
  }
}

export interface InboundRuntimeState {
  label: string
  tooltip: string
  dotClass: string
  textClass: string
  badgeVariant: 'success' | 'warning' | 'destructive' | 'secondary' | 'outline'
}

export function getInboundRuntimeState(
  inb: InboundItem,
  node?: NodeItem | null
): InboundRuntimeState {
  if (inb.enabled === false) {
    return {
      label: '已停用',
      tooltip: '入站已手动停用，未向 Xray 下发监听',
      dotClass: 'bg-neutral-500',
      textClass: 'text-muted-foreground',
      badgeVariant: 'secondary',
    }
  }

  const nodeId = Number(inb.nodeId || 0)
  if (nodeId <= 0) {
    if (inb.isAlive) {
      const proto = String(inb.protocol || '').toLowerCase()
      const network = getStreamNetwork(inb).toLowerCase()
      const isUdp = proto === 'hysteria2' || network === 'mkcp' || network === 'kcp'
      if (isUdp) {
        return {
          label: '核心运行中',
          tooltip: `纯 UDP 入站（:${inb.port}），本机 Xray 核心运行正常`,
          dotClass: 'bg-emerald-400',
          textClass: 'text-emerald-300',
          badgeVariant: 'success',
        }
      }
      return {
        label: '监听中',
        tooltip: `本机端口 :${inb.port} TCP 监听正常（回环探测 ${inb.latencyMs || 1}ms）`,
        dotClass: 'bg-emerald-400',
        textClass: 'text-emerald-300',
        badgeVariant: 'success',
      }
    }
    return {
      label: '未监听',
      tooltip: `本机端口 :${inb.port} 未响应，请检查本机 Xray 服务状态或端口冲突`,
      dotClass: 'bg-rose-500',
      textClass: 'text-rose-400',
      badgeVariant: 'destructive',
    }
  }

  if (!node) {
    return {
      label: '节点未知',
      tooltip: `未匹配到归属节点 #${nodeId} 的运行态`,
      dotClass: 'bg-neutral-500',
      textClass: 'text-muted-foreground',
      badgeVariant: 'secondary',
    }
  }

  if (!node.enabled) {
    return {
      label: '节点停用',
      tooltip: `归属节点 ${node.name} 已停用`,
      dotClass: 'bg-neutral-500',
      textClass: 'text-muted-foreground',
      badgeVariant: 'secondary',
    }
  }

  if (node.desiredState === 'circuit_broken') {
    return {
      label: '节点熔断',
      tooltip: `归属节点 ${node.name} 已触发流量熔断，暂停承接入站流量`,
      dotClass: 'bg-rose-500',
      textClass: 'text-rose-400',
      badgeVariant: 'destructive',
    }
  }

  if (node.desiredState === 'draining') {
    return {
      label: '节点排水',
      tooltip: `归属节点 ${node.name} 处于排水维护状态`,
      dotClass: 'bg-amber-400',
      textClass: 'text-amber-300',
      badgeVariant: 'warning',
    }
  }

  if (!node.online) {
    return {
      label: '节点离线',
      tooltip: `归属节点 ${node.name} 超过 180s 未上报心跳，入站可用性未知`,
      dotClass: 'bg-rose-500',
      textClass: 'text-rose-400',
      badgeVariant: 'destructive',
    }
  }

  if (node.configSyncStatus === 'error') {
    return {
      label: '同步异常',
      tooltip: `节点在线，但最近一次配置下发失败：${node.lastSyncError || '请前往节点工作台查看'}`,
      dotClass: 'bg-amber-400',
      textClass: 'text-amber-300',
      badgeVariant: 'warning',
    }
  }

  if (node.configSyncStatus === 'pending') {
    return {
      label: '待同步',
      tooltip: `归属节点 ${node.name} 在线，等待下次心跳拉取最新入站配置`,
      dotClass: 'bg-sky-400',
      textClass: 'text-sky-300',
      badgeVariant: 'outline',
    }
  }

  return {
    label: '节点在线',
    tooltip: `归属节点 ${node.name} 在线且配置已同步（Agent ${node.agentVersion || '-'}），入站由远端 Xray 托管监听`,
    dotClass: 'bg-emerald-400',
    textClass: 'text-emerald-300',
    badgeVariant: 'success',
  }
}

export function getNodeFlow(inb: any): string {
  if (inb?.protocol?.toLowerCase() !== 'vless') {
    return 'none'
  }
  let network = 'tcp'
  let security = 'none'
  try {
    const rawStream = inb?.streamSettingsJson || inb?.streamSettings
    const stream = typeof rawStream === 'string' ? JSON.parse(rawStream || '{}') : rawStream || {}
    network = (stream.network || 'tcp').toLowerCase()
    security = (stream.security || 'none').toLowerCase()
  } catch {
    // fallback to defaults
  }
  if (network !== 'tcp' || !['tls', 'reality'].includes(security)) {
    return 'none'
  }
  try {
    const s = JSON.parse(inb.settingsJson || '{}')
    const flow = typeof s.flow === 'string' ? s.flow.trim() : ''
    return flow || 'xtls-rprx-vision'
  } catch {
    return 'xtls-rprx-vision'
  }
}

export function getStreamNetwork(inb: any): string {
  try {
    const s = JSON.parse(inb.streamSettings || '{}')
    return s.network || 'tcp'
  } catch {
    return 'tcp'
  }
}

export function getSecurityType(inb: any): string {
  try {
    const s = JSON.parse(inb.streamSettings || '{}')
    return s.security || 'none'
  } catch {
    return 'none'
  }
}

export function isReality(inb: any): boolean {
  return getSecurityType(inb) === 'reality'
}

export function hasProxyProtocol(inb: any): boolean {
  try {
    const raw = inb?.streamSettingsJson || inb?.streamSettings
    if (!raw) return false
    const s = typeof raw === 'string' ? JSON.parse(raw) : raw
    return s?.sockopt?.acceptProxyProtocol === true
  } catch {
    return false
  }
}

export function getSniffingConfig(inb: any): {
  enabled: boolean
  routeOnly?: boolean
  metadataOnly?: boolean
  destOverride?: string[]
  domainsExcluded?: string[]
  ipsExcluded?: string[]
} | null {
  try {
    const raw = inb?.sniffingJson || inb?.sniffing
    if (!raw) return null
    const s = typeof raw === 'string' ? JSON.parse(raw) : raw
    return s && typeof s === 'object' ? s : null
  } catch {
    return null
  }
}

export function getClientCount(inb: any, usersList: any[] = []): number {
  if (['socks', 'http', 'dokodemo-door'].includes(inb.protocol)) {
    return 0
  }
  if (Array.isArray(usersList) && usersList.length > 0) {
    return usersList.filter((u: any) => {
      const tags = (u.inboundTags || u.inboundTag || '').split(',').map((s: string) => s.trim())
      return tags.includes(inb.tag)
    }).length
  }
  try {
    const s = JSON.parse(inb.settingsJson || '{}')
    return s.clients?.length || 0
  } catch {
    return 0
  }
}

export function getInboundRealityOverallStatus(tag: string, summary: RealitySummaryStatus | null) {
  const items = summary?.items?.filter((item) => item.inboundTag === tag) || []
  if (!items.length) return null
  if (items.some((i) => i.status === 'error')) {
    const firstErr = items.find((i) => i.status === 'error')!
    return {
      status: 'error' as const,
      badgeText: `REALITY 异常：${firstErr.details || firstErr.errorType || '合规异常'}`,
      item: firstErr,
      items,
    }
  }
  if (items.some((i) => i.status === 'warning')) {
    const firstWarn = items.find((i) => i.status === 'warning')!
    return {
      status: 'warning' as const,
      badgeText: `REALITY 预警：${firstWarn.details || firstWarn.errorType || '临期或预警'}`,
      item: firstWarn,
      items,
    }
  }
  const firstOk = items[0]
  const tls = firstOk.tlsVersion || 'TLS 1.3'
  const alpn = firstOk.alpn ? ` / ${firstOk.alpn}` : ''
  return {
    status: 'ok' as const,
    badgeText: `REALITY 正常 (${tls}${alpn})`,
    item: firstOk,
    items,
  }
}

export function getInboundRealityField(inb: any, field: string): string {
  try {
    const stream = JSON.parse(inb.streamSettingsJson || inb.streamSettings || '{}')
    if (stream.realitySettings) {
      if (field === 'serverNames' && Array.isArray(stream.realitySettings.serverNames)) {
        return stream.realitySettings.serverNames.join(', ')
      }
      if (field === 'shortIds' && Array.isArray(stream.realitySettings.shortIds)) {
        return stream.realitySettings.shortIds.join(', ')
      }
      return stream.realitySettings[field] || ''
    }
    return ''
  } catch {
    return ''
  }
}

export function getAssignedUserEmails(inb: any, usersList: any[] = []): string[] {
  const result: string[] = []
  try {
    const s = JSON.parse(inb.settingsJson || '{}')
    if (Array.isArray(s.clients)) {
      for (const c of s.clients) {
        if (c.email) result.push(c.email)
      }
    }
  } catch {
    /* ignore */
  }
  if (Array.isArray(usersList)) {
    for (const u of usersList) {
      const tags = (u.inboundTags || u.inboundTag || '').split(',').map((s: string) => s.trim())
      if (tags.includes(inb.tag) && !result.includes(u.email)) {
        result.push(u.email)
      }
    }
  }
  return result
}

export function useInboundList() {
  const { nodesList, loadNodes } = useActiveNode()

  const inbounds = shallowRef<InboundItem[]>([])
  const usersList = shallowRef<any[]>([])
  const availableOutbounds = ref<string[]>(['direct', 'block'])
  const checkingReality = ref(false)
  const realitySummary = ref<RealitySummaryStatus | null>(null)
  const searchQuery = ref('')
  const protocolFilter = ref('all')
  const nodeFilter = ref<'all' | number>('all')

  const nodeMap = computed<Record<number, NodeItem>>(() => {
    const map: Record<number, NodeItem> = {}
    for (const n of nodesList.value) {
      map[n.id] = n
    }
    return map
  })

  const inboundCountByNode = computed<Record<number, number>>(() => {
    const counts: Record<number, number> = {}
    for (const ib of inbounds.value) {
      const nid = Number(ib.nodeId || 0)
      counts[nid] = (counts[nid] || 0) + 1
    }
    return counts
  })

  const filteredInbounds = computed(() => {
    return inbounds.value.filter((ib) => {
      // Explicit node filter (defaults to 'all' so all nodes' inbounds are visible)
      if (nodeFilter.value !== 'all' && (ib.nodeId || 0) !== nodeFilter.value) {
        return false
      }
      // Protocol filter
      if (
        protocolFilter.value !== 'all' &&
        ib.protocol?.toLowerCase() !== protocolFilter.value.toLowerCase()
      ) {
        return false
      }
      // Search query
      if (!searchQuery.value) return true
      const q = searchQuery.value.toLowerCase().trim()
      const tagMatch = ib.tag?.toLowerCase().includes(q)
      const remarkMatch = ib.remark?.toLowerCase().includes(q)
      const portMatch = String(ib.port).includes(q) || String(ib.externalPort || '').includes(q)
      const protoMatch = ib.protocol?.toLowerCase().includes(q)
      const hostMatch = ib.externalHost?.toLowerCase().includes(q)
      const nodeNameMatch = ib.nodeId
        ? (nodeMap.value[ib.nodeId]?.name || '').toLowerCase().includes(q)
        : false
      return tagMatch || remarkMatch || portMatch || protoMatch || hostMatch || nodeNameMatch
    })
  })

  const realityAlertCount = computed(() => {
    return (realitySummary.value?.errorCount || 0) + (realitySummary.value?.warningCount || 0)
  })

  const fetchRealityStatus = async () => {
    try {
      const rawRes: any = await getRealityStatus()
      realitySummary.value =
        rawRes?.data && typeof rawRes.data === 'object' && rawRes.data.totalChecked !== undefined
          ? rawRes.data
          : rawRes
    } catch (err) {
      console.error('Failed to fetch reality status:', err)
    }
  }

  const triggerRealityCheck = async () => {
    checkingReality.value = true
    try {
      const rawRes: any = await checkRealityStatus()
      const res: RealitySummaryStatus =
        rawRes?.data && typeof rawRes.data === 'object' && rawRes.data.totalChecked !== undefined
          ? rawRes.data
          : rawRes
      realitySummary.value = res
      const count = res?.totalChecked ?? res?.totalCount ?? (res?.items?.length || 0)
      const errCount = res?.errorCount ?? 0
      const warnCount = res?.warningCount ?? 0
      if (errCount > 0) {
        toast.warning(`检测完成：发现 ${errCount} 个 REALITY 异常域名`)
      } else if (warnCount > 0) {
        toast.warning(`检测完成：发现 ${warnCount} 个 REALITY 预警域名`)
      } else {
        toast.success(`REALITY 检测完成：共巡检 ${count} 个目标，全部合规`)
      }
    } catch (err: any) {
      toast.error('检测失败：' + (err?.message || err))
    } finally {
      checkingReality.value = false
    }
  }

  const applyOutboundsList = (obRes: any) => {
    const tags = Array.isArray(obRes) ? obRes.map((o: any) => o.tag).filter((t: string) => t) : []
    if (!tags.includes('direct')) {
      tags.unshift('direct')
    }
    if (!tags.includes('block')) {
      tags.push('block')
    }
    availableOutbounds.value = tags
  }

  const fetchOutboundsForNode = async (nodeId: number) => {
    try {
      const obRes: any = await api.get(`/outbounds?nodeId=${nodeId}`).catch(() => [])
      applyOutboundsList(obRes)
    } catch {
      // keep existing fallback
    }
  }

  const fetchAll = async () => {
    try {
      const defaultOutboundsNodeId = typeof nodeFilter.value === 'number' ? nodeFilter.value : 0
      const [inbRes, uRes, obRes]: any = await Promise.all([
        api.get('/inbounds'),
        api.get('/users'),
        api.get(`/outbounds?nodeId=${defaultOutboundsNodeId}`).catch(() => []),
        loadNodes(),
      ])
      inbounds.value = (inbRes || []).map((ib: any) => {
        let srs: any[] = []
        try {
          srs = JSON.parse(ib.subRoutesJson || '[]')
        } catch {
          /* ignore */
        }
        return {
          ...ib,
          subRoutes: srs.map((r: any) => ({
            ...r,
            name: r.name || r.remark || '',
            allowedUsers: Array.isArray(r.allowedUsers) ? r.allowedUsers : [],
          })),
        }
      })
      usersList.value = uRes || []
      applyOutboundsList(obRes)
      fetchRealityStatus()
    } catch (err) {
      console.error(err)
    }
  }

  const deleteInbound = async (id: number): Promise<boolean> => {
    const confirmed = await confirmDialog({
      title: '删除入站节点',
      message: '确定删除该入站节点吗？',
      confirmText: '确认删除',
      variant: 'destructive',
    })
    if (!confirmed) return false
    try {
      await api.delete(`/inbounds/${id}`)
      toast.success('入站节点已删除')
      await fetchAll()
      return true
    } catch (err: any) {
      toast.error('删除失败：' + err)
      return false
    }
  }

  return {
    inbounds,
    usersList,
    nodesList,
    nodeMap,
    inboundCountByNode,
    availableOutbounds,
    checkingReality,
    realitySummary,
    searchQuery,
    protocolFilter,
    nodeFilter,
    filteredInbounds,
    realityAlertCount,
    fetchAll,
    fetchOutboundsForNode,
    fetchRealityStatus,
    triggerRealityCheck,
    deleteInbound,
    getInboundRealityOverallStatus: (tag: string) =>
      getInboundRealityOverallStatus(tag, realitySummary.value),
    getInboundRealityField,
    getAssignedUserEmails: (inb: any) => getAssignedUserEmails(inb, usersList.value),
    getRealityBadgeClass,
    getRealityDotClass,
    getProtocolBadgeVariant,
    getSecurityBadgeVariant,
    getNodeFlow,
    getClientCount: (inb: any) => getClientCount(inb, usersList.value),
    getStreamNetwork,
    getSecurityType,
    isReality,
  }
}
