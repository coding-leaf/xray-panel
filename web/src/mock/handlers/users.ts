import { safeJsonParse } from '../../utils/json'
import {
  delay,
  getQueryParams,
  matchRouteId,
  mockInvalidInput,
  mockNotFound,
  nextMockId,
  saveAndDelay,
} from '../state/storage'
import type { MockRequestContext } from '../state/types'

const MOCK_REALITY_PBK = 'FMdWD0uS9lrXUAoMmTP5e2LLD-mk8vO8JTZmAE9vdww'

function safeBtoa(str: string): string {
  try {
    return btoa(
      encodeURIComponent(str).replace(/%([0-9A-F]{2})/g, (_, p1) =>
        String.fromCharCode(parseInt(p1, 16))
      )
    )
  } catch {
    return btoa(str)
  }
}

function randomToken(): string {
  return Math.random().toString(36).substring(2, 18) + Math.random().toString(36).substring(2, 18)
}

function applyRouteIdToUuid(uuid: string, routeId: number): string {
  if (!routeId || routeId <= 0) return uuid
  const parts = uuid.split('-')
  if (parts.length !== 5) return uuid
  parts[2] = routeId.toString(16).padStart(4, '0')
  return parts.join('-')
}

function normalizeUserOnline(u: any) {
  const onlineIps = Array.isArray(u.onlineIps) ? [...u.onlineIps] : []
  const onlineIpCount = typeof u.onlineIpCount === 'number' ? u.onlineIpCount : onlineIps.length
  return {
    ...u,
    onlineIps,
    onlineIpCount,
    suspendedUntil: Number(u.suspendedUntil) || 0,
  }
}

function buildShareLinks(state: MockRequestContext['state'], user: any): string[] {
  const links: string[] = []
  const userInboundTags = (user?.inboundTags || user?.inboundTag || '')
    .split(',')
    .map((s: string) => s.trim())

  const assignedInbounds = state.inbounds.filter((inb) => {
    if (!userInboundTags.includes(inb.tag)) return false
    if (inb.enabled === false || inb.subExposed === false) return false
    const nid = Number(inb.nodeId || 0)
    if (nid > 0) {
      const node = (state.nodes || []).find((n: any) => n.id === nid)
      if (
        !node ||
        node.enabled === false ||
        node.desiredState !== 'active' ||
        node.directSubEnabled === false
      ) {
        return false
      }
    }
    return true
  })

  for (const inb of assignedInbounds) {
    const proto = (inb.protocol || 'vless').toLowerCase()
    const extHost = inb.externalHost || 'demo.example.com'
    const port = inb.externalPort || inb.port || 443

    if (proto === 'vless') {
      const stream = safeJsonParse<Record<string, any>>(inb.streamSettings, {})
      const network = String(stream.network || 'tcp').toLowerCase()
      const security = String(stream.security || 'none').toLowerCase()
      const isTcpVision =
        (network === 'tcp' || network === '') && (security === 'reality' || security === 'tls')
      const flowParam = isTcpVision ? `&flow=${user?.flow || 'xtls-rprx-vision'}` : ''
      const subRoutes = safeJsonParse<any[]>(inb.subRoutesJson, [])

      if (subRoutes.length > 0) {
        for (const sr of subRoutes) {
          if (!sr.enabled || !(sr.routeId > 0)) continue
          if (Array.isArray(sr.allowedUsers) && sr.allowedUsers.length > 0) {
            if (!user?.email || !sr.allowedUsers.includes(user.email)) continue
          }
          const routeUuid = applyRouteIdToUuid(user?.uuid || 'uuid', sr.routeId)
          const remark = sr.name || sr.remark || inb.remark || `${inb.tag}-${sr.routeId}`
          links.push(
            `vless://${routeUuid}@${extHost}:${port}?security=reality&sni=www.example.com&fp=chrome&pbk=${MOCK_REALITY_PBK}&sid=0123456789abcdef&type=${network}${flowParam}#${encodeURIComponent(remark)}`
          )
        }
      } else {
        links.push(
          `vless://${user?.uuid || 'uuid'}@${extHost}:${port}?security=reality&sni=www.example.com&fp=chrome&pbk=${MOCK_REALITY_PBK}&sid=0123456789abcdef&type=${network}${flowParam}#${encodeURIComponent(inb.remark || inb.tag)}`
        )
      }
    } else if (proto === 'vmess') {
      const vmessObj = {
        v: '2',
        ps: inb.remark || `${inb.tag} (VMess WS)`,
        add: extHost,
        port,
        id: user?.uuid || 'uuid',
        aid: 0,
        net: 'ws',
        type: 'none',
        host: extHost,
        path: '/vmess',
        tls: 'none',
      }
      links.push(`vmess://${safeBtoa(JSON.stringify(vmessObj))}`)
    } else if (proto === 'trojan') {
      links.push(
        `trojan://${user?.uuid || 'password'}@${extHost}:${port}?security=reality&sni=gateway.icloud.com&fp=chrome&pbk=${MOCK_REALITY_PBK}&sid=0123456789abcdef&type=tcp#${encodeURIComponent(inb.remark || inb.tag)}`
      )
    } else if (proto === 'shadowsocks' || proto === 'ss') {
      const ssAuth = safeBtoa(`2022-blake3-aes-128-gcm:${user?.uuid || 'password'}`)
      links.push(`ss://${ssAuth}@${extHost}:${port}#${encodeURIComponent(inb.remark || inb.tag)}`)
    }
  }

  if (!links.length) {
    links.push(
      `vless://${user?.uuid || 'uuid'}@demo.example.com:443?security=reality&sni=www.example.com&fp=chrome&pbk=${MOCK_REALITY_PBK}&sid=0123456789abcdef&type=tcp&flow=xtls-rprx-vision#🇯🇵+日本东京原生+(直连出口)`
    )
  }
  return links
}

export function handleUsersMock({
  url,
  cleanUrl,
  method,
  data,
  state,
}: MockRequestContext): Promise<any> | null {
  if (cleanUrl.endsWith('/users/speeds') && method === 'GET') {
    const now = Date.now()
    const speeds: Record<string, any> = {}
    for (const rawUser of state.users) {
      const u = normalizeUserOnline(rawUser)
      const suspended = u.suspendedUntil > now
      const onlineIps = suspended ? [] : u.onlineIps
      const onlineIpCount = suspended ? 0 : u.onlineIpCount
      const isOnline = !suspended && Boolean(u.isOnline || onlineIpCount > 0)
      speeds[u.email] = {
        email: u.email,
        upSpeed: isOnline ? Math.floor(800000 + Math.random() * 500000) : 0,
        downSpeed: isOnline ? Math.floor(6000000 + Math.random() * 3000000) : 0,
        lastActive: now,
        isOnline,
        onlineIpCount,
        onlineIps,
        suspendedUntil: suspended ? u.suspendedUntil : 0,
      }
    }
    return delay(speeds, 40)
  }

  if (cleanUrl.endsWith('/users') && method === 'GET') {
    return delay(state.users.map(normalizeUserOnline))
  }

  if (cleanUrl.endsWith('/users') && method === 'POST') {
    const expireTime =
      data.expireTime !== undefined
        ? data.expireTime
        : data.expireDays > 0
          ? Date.now() + data.expireDays * 86400000
          : 0
    const user = {
      id: nextMockId(state.users),
      email: data.email,
      uuid: data.uuid || '7117295b-4362-4260-a133-' + Math.random().toString(16).substring(2, 14),
      remark: data.remark || '',
      inboundTag: Array.isArray(data.inboundTags) ? data.inboundTags[0] : data.inboundTag,
      inboundTags: Array.isArray(data.inboundTags)
        ? data.inboundTags.join(',')
        : data.inboundTags || data.inboundTag,
      flow: data.flow || '',
      subToken: data.subToken || randomToken(),
      upBytes: 1024 * 1024 * Math.floor(Math.random() * 50),
      downBytes: 1024 * 1024 * Math.floor(Math.random() * 200),
      totalBytes: data.totalBytes || 0,
      expireTime,
      resetDay: data.resetDay || 0,
      ipLimit: data.ipLimit || 0,
      enabled: data.enabled !== false,
      isOnline: false,
      upSpeed: 0,
      downSpeed: 0,
      onlineIpCount: 0,
      onlineIps: [],
      suspendedUntil: 0,
      createdAt: new Date().toISOString(),
    }
    state.users.push(user)
    return saveAndDelay(state, user)
  }

  if (cleanUrl.endsWith('/users/batch-renew') && method === 'POST') {
    const { ids = [], days = 30 } = data || {}
    for (const u of state.users) {
      if (ids.includes(u.id)) {
        u.expireTime = Math.max(u.expireTime || 0, Date.now()) + days * 86400000
      }
    }
    return saveAndDelay(state, { message: 'users renewed', count: ids.length })
  }

  if (cleanUrl.endsWith('/users/batch-reset-traffic') && method === 'POST') {
    const ids: number[] = Array.isArray(data?.ids) ? data.ids : []
    for (const u of state.users) {
      if (ids.includes(u.id)) {
        u.upBytes = 0
        u.downBytes = 0
      }
    }
    return saveAndDelay(state, { message: 'traffic reset', count: ids.length })
  }

  if (cleanUrl.endsWith('/users/batch-status') && method === 'POST') {
    const { ids = [], enabled = true } = data || {}
    for (const u of state.users) {
      if (ids.includes(u.id)) {
        u.enabled = enabled
        if (enabled) u.suspendedUntil = 0
      }
    }
    return saveAndDelay(state, { message: 'users updated', count: ids.length })
  }

  if (cleanUrl.endsWith('/users/batch-delete') && method === 'POST') {
    const ids: number[] = Array.isArray(data?.ids) ? data.ids : []
    state.users = state.users.filter((u) => !ids.includes(u.id))
    return saveAndDelay(state, { message: 'users deleted', count: ids.length })
  }

  const unsuspendId = matchRouteId(cleanUrl, /\/users\/(\d+)\/unsuspend$/)
  if (unsuspendId !== null && method === 'POST') {
    const user = state.users.find((u) => u.id === unsuspendId)
    if (!user) mockNotFound('用户不存在')
    user.suspendedUntil = 0
    return saveAndDelay(state, {
      message: '已解除用户限流冷却',
      user: { ...normalizeUserOnline(user), suspendedUntil: 0 },
    })
  }

  const userId = matchRouteId(cleanUrl, /\/users\/(\d+)$/)
  if (userId !== null) {
    if (method === 'PUT') {
      const idx = state.users.findIndex((u) => u.id === userId)
      if (idx === -1) mockNotFound('用户不存在')
      const current = state.users[idx]
      state.users[idx] = {
        ...current,
        ...data,
        email: data.email || current.email,
        uuid: data.uuid || current.uuid,
        subToken: data.subToken || current.subToken,
        remark: data.remark !== undefined ? data.remark : current.remark || '',
        expireTime: data.expireTime !== undefined ? data.expireTime : current.expireTime,
        upBytes: current.upBytes,
        downBytes: current.downBytes,
        suspendedUntil: data.enabled === true ? 0 : current.suspendedUntil || 0,
        createdAt: current.createdAt,
      }
      return saveAndDelay(state, state.users[idx])
    }
    if (method === 'DELETE') {
      state.users = state.users.filter((u) => u.id !== userId)
      return saveAndDelay(state, { message: 'user deleted' })
    }
  }

  const historyId = matchRouteId(cleanUrl, /\/users\/(\d+)\/traffic-history$/)
  if (historyId !== null && method === 'GET') {
    const days = parseInt(getQueryParams(url).get('days') || '14', 10)
    const today = Date.now()
    const history = Array.from({ length: days }, (_, i) => {
      const downBytes = Math.floor((120 + (i % 5) * 80 + Math.sin(i * 1.5) * 60) * 1024 * 1024)
      const upBytes = Math.floor((25 + (i % 3) * 20 + Math.cos(i * 1.2) * 15) * 1024 * 1024)
      return {
        id: i + 1,
        userId: historyId,
        date: new Date(today - i * 86400000).toISOString().split('T')[0],
        upBytes,
        downBytes,
        totalBytes: upBytes + downBytes,
      }
    })
    return delay(history)
  }

  const shareId = matchRouteId(cleanUrl, /\/users\/(\d+)\/share$/)
  if (shareId !== null && method === 'GET') {
    const user = state.users.find((u) => u.id === shareId)
    const token = user?.subToken || 'mock-token'
    return delay({
      token,
      subUrl: `${window.location.origin}${window.location.pathname}#/sub/${token}`,
      links: buildShareLinks(state, user),
    })
  }

  const resetTokenId = matchRouteId(cleanUrl, /\/users\/(\d+)\/reset-token$/)
  if (resetTokenId !== null && method === 'POST') {
    const newToken = randomToken()
    const user = state.users.find((u) => u.id === resetTokenId)
    if (user) {
      user.subToken = newToken
      return saveAndDelay(state, { subToken: newToken })
    }
    return delay({ subToken: newToken })
  }

  const resetTrafficId = matchRouteId(cleanUrl, /\/users\/(\d+)\/reset-traffic$/)
  if (resetTrafficId !== null && method === 'POST') {
    const user = state.users.find((u) => u.id === resetTrafficId)
    if (user) {
      user.upBytes = 0
      user.downBytes = 0
      return saveAndDelay(state, { message: 'traffic reset' })
    }
    return delay({ message: 'traffic reset' })
  }

  const ticketId = matchRouteId(cleanUrl, /\/users\/(\d+)\/tickets$/)
  if (ticketId !== null && method === 'POST') {
    const ttl = data?.ttl_minutes || 15
    const maxUses = data?.max_uses || 2
    const code = '7K9X2P'
    const portalUrl = `${window.location.protocol}//${window.location.host}/portal`
    return delay({
      code,
      user_id: ticketId,
      remaining_uses: maxUses,
      expires_at: Math.floor(Date.now() / 1000) + ttl * 60,
      share_text: `【安全数据交换】\n提取码：${code}\n门户：${portalUrl}\n有效时间：${ttl}分钟（限${maxUses}次提取）`,
    })
  }

  if (cleanUrl.endsWith('/portal/claim') && method === 'POST') {
    const code = (data?.code || '').toUpperCase().trim()
    if (!code) mockInvalidInput('提取码不能为空')
    const host = window.location.host
    const demoUser = state.users[0] || { email: 'demo@example.com', subToken: 'demo-sub-token' }
    const baseNode = `vless://11111111-2222-3333-4444-555555555555@${host.split(':')[0]}:443?encryption=none&security=reality&sni=www.example.com&fp=chrome&pbk=1111111111111111111111111111111111111111111&sid=12345678&type=tcp`
    return delay({
      user_email: demoUser.email,
      emergency_nodes: [
        `${baseNode}#%E6%80%A5%E6%95%91%E8%8A%82%E7%82%B9-01`,
        `${baseNode}#%E6%80%A5%E6%95%91%E8%8A%82%E7%82%B9-02`,
      ],
      subscription_url: `${window.location.protocol}//${host}/sub/${demoUser.subToken}`,
      remaining_uses: 1,
      expires_at: Math.floor(Date.now() / 1000) + 900,
    })
  }

  return null
}
