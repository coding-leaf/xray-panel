import { delay, saveMockState } from '../state/storage'
import type { MockRequestContext } from '../state/types'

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

function applyRouteIdToUuid(uuid: string, routeId: number): string {
  if (!routeId || routeId <= 0) return uuid
  const parts = uuid.split('-')
  if (parts.length === 5) {
    parts[2] = routeId.toString(16).padStart(4, '0')
    return parts.join('-')
  }
  return uuid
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
      let network = 'tcp'
      let security = 'none'
      try {
        const stream = JSON.parse(inb.streamSettings || '{}')
        if (stream.network) network = stream.network.toLowerCase()
        if (stream.security) security = stream.security.toLowerCase()
      } catch {
        /* ignore */
      }
      const isTcpVision =
        (network === 'tcp' || network === '') && (security === 'reality' || security === 'tls')
      const flowParam = isTcpVision ? `&flow=${user?.flow || 'xtls-rprx-vision'}` : ''

      let subRoutes: any[] = []
      try {
        subRoutes = JSON.parse(inb.subRoutesJson || '[]')
      } catch {
        /* ignore */
      }

      if (subRoutes.length > 0) {
        const enabledSubRoutes = subRoutes.filter((sr: any) => {
          if (!sr.enabled || !(sr.routeId > 0)) return false
          if (sr.allowedUsers && Array.isArray(sr.allowedUsers) && sr.allowedUsers.length > 0) {
            return user?.email ? sr.allowedUsers.includes(user.email) : false
          }
          return true
        })
        for (const sr of enabledSubRoutes) {
          const routeUuid = applyRouteIdToUuid(user?.uuid || 'uuid', sr.routeId)
          const remark = sr.name || sr.remark || inb.remark || `${inb.tag}-${sr.routeId}`
          links.push(
            `vless://${routeUuid}@${extHost}:${port}?security=reality&sni=www.example.com&fp=chrome&pbk=FMdWD0uS9lrXUAoMmTP5e2LLD-mk8vO8JTZmAE9vdww&sid=0123456789abcdef&type=${network}${flowParam}#${encodeURIComponent(remark)}`
          )
        }
      } else {
        const displayName = inb.remark || inb.tag
        links.push(
          `vless://${user?.uuid || 'uuid'}@${extHost}:${port}?security=reality&sni=www.example.com&fp=chrome&pbk=FMdWD0uS9lrXUAoMmTP5e2LLD-mk8vO8JTZmAE9vdww&sid=0123456789abcdef&type=${network}${flowParam}#${encodeURIComponent(displayName)}`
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
        `trojan://${user?.uuid || 'password'}@${extHost}:${port}?security=reality&sni=gateway.icloud.com&fp=chrome&pbk=FMdWD0uS9lrXUAoMmTP5e2LLD-mk8vO8JTZmAE9vdww&sid=0123456789abcdef&type=tcp#${encodeURIComponent(inb.remark || inb.tag)}`
      )
    } else if (proto === 'shadowsocks' || proto === 'ss') {
      const ssAuth = safeBtoa(`2022-blake3-aes-128-gcm:${user?.uuid || 'password'}`)
      links.push(`ss://${ssAuth}@${extHost}:${port}#${encodeURIComponent(inb.remark || inb.tag)}`)
    }
  }

  if (!links.length) {
    links.push(
      `vless://${user?.uuid || 'uuid'}@demo.example.com:443?security=reality&sni=www.example.com&fp=chrome&pbk=FMdWD0uS9lrXUAoMmTP5e2LLD-mk8vO8JTZmAE9vdww&sid=0123456789abcdef&type=tcp&flow=xtls-rprx-vision#🇯🇵+日本东京原生+(直连出口)`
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
    for (const u of state.users) {
      const suspendedUntil = Number(u.suspendedUntil) || 0
      const suspended = suspendedUntil > now
      const onlineIps = !suspended && Array.isArray(u.onlineIps) ? [...u.onlineIps] : []
      const onlineIpCount = !suspended
        ? typeof u.onlineIpCount === 'number'
          ? u.onlineIpCount
          : onlineIps.length
        : 0
      const isOnline = !suspended && Boolean(u.isOnline || onlineIpCount > 0)
      speeds[u.email] = {
        email: u.email,
        upSpeed: isOnline ? Math.floor(800000 + Math.random() * 500000) : 0,
        downSpeed: isOnline ? Math.floor(6000000 + Math.random() * 3000000) : 0,
        lastActive: now,
        isOnline,
        onlineIpCount,
        onlineIps,
        suspendedUntil: suspended ? suspendedUntil : 0,
      }
    }
    return delay(speeds, 40)
  }

  if (cleanUrl.endsWith('/users') && method === 'GET') {
    const normalized = state.users.map((u) => {
      const onlineIps = Array.isArray(u.onlineIps) ? u.onlineIps : []
      return {
        ...u,
        onlineIpCount: typeof u.onlineIpCount === 'number' ? u.onlineIpCount : onlineIps.length,
        onlineIps,
        suspendedUntil: Number(u.suspendedUntil) || 0,
      }
    })
    return delay(normalized)
  }

  if (cleanUrl.endsWith('/users') && method === 'POST') {
    const newId = state.users.reduce((max, u) => Math.max(max, u.id || 0), 0) + 1
    const subToken =
      data.subToken ||
      Math.random().toString(36).substring(2, 18) + Math.random().toString(36).substring(2, 18)
    const uuid =
      data.uuid || '7117295b-4362-4260-a133-' + Math.random().toString(16).substring(2, 14)
    let expireTime = 0
    if (data.expireTime !== undefined) {
      expireTime = data.expireTime
    } else if (data.expireDays > 0) {
      expireTime = Date.now() + data.expireDays * 86400000
    }
    const user = {
      id: newId,
      email: data.email,
      uuid,
      remark: data.remark || '',
      inboundTag: Array.isArray(data.inboundTags) ? data.inboundTags[0] : data.inboundTag,
      inboundTags: Array.isArray(data.inboundTags)
        ? data.inboundTags.join(',')
        : data.inboundTags || data.inboundTag,
      flow: data.flow || '',
      subToken,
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
    saveMockState(state)
    return delay(user)
  }

  if (cleanUrl.endsWith('/users/batch-renew') && method === 'POST') {
    const { ids = [], days = 30 } = data || {}
    for (const u of state.users) {
      if (ids.includes(u.id)) {
        const currentExpire = u.expireTime > Date.now() ? u.expireTime : Date.now()
        u.expireTime = currentExpire + days * 86400000
      }
    }
    saveMockState(state)
    return delay({ success: true, count: ids.length })
  }

  if (cleanUrl.endsWith('/users/batch-reset-traffic') && method === 'POST') {
    const { ids = [] } = data || {}
    for (const u of state.users) {
      if (ids.includes(u.id)) {
        u.upBytes = 0
        u.downBytes = 0
      }
    }
    saveMockState(state)
    return delay({ success: true, count: ids.length })
  }

  if (cleanUrl.endsWith('/users/batch-status') && method === 'POST') {
    const { ids = [], enabled = true } = data || {}
    for (const u of state.users) {
      if (ids.includes(u.id)) {
        u.enabled = enabled
        if (enabled) u.suspendedUntil = 0
      }
    }
    saveMockState(state)
    return delay({ success: true, count: ids.length })
  }

  const unsuspendMatch = cleanUrl.match(/\/users\/(\d+)\/unsuspend$/)
  if (unsuspendMatch && method === 'POST') {
    const id = parseInt(unsuspendMatch[1], 10)
    const user = state.users.find((u) => u.id === id)
    if (!user) {
      return Promise.reject('用户不存在')
    }
    user.suspendedUntil = 0
    saveMockState(state)
    return delay({
      message: '已解除用户限流冷却',
      user: {
        ...user,
        onlineIps: Array.isArray(user.onlineIps) ? user.onlineIps : [],
        onlineIpCount:
          typeof user.onlineIpCount === 'number'
            ? user.onlineIpCount
            : Array.isArray(user.onlineIps)
              ? user.onlineIps.length
              : 0,
        suspendedUntil: 0,
      },
    })
  }

  const userIdMatch = cleanUrl.match(/\/users\/(\d+)$/)
  if (userIdMatch) {
    const id = parseInt(userIdMatch[1], 10)
    if (method === 'PUT') {
      const idx = state.users.findIndex((u) => u.id === id)
      if (idx !== -1) {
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
        saveMockState(state)
        return delay(state.users[idx])
      }
    }
    if (method === 'DELETE') {
      state.users = state.users.filter((u) => u.id !== id)
      saveMockState(state)
      return delay({ success: true })
    }
  }

  const trafficHistoryMatch = cleanUrl.match(/\/users\/(\d+)\/traffic-history$/)
  if (trafficHistoryMatch) {
    const days = parseInt(new URL(url, 'http://localhost').searchParams.get('days') || '14', 10)
    const history: any[] = []
    const today = new Date()
    for (let i = 0; i < days; i++) {
      const d = new Date(today.getTime() - i * 86400000)
      const baseDown = Math.floor((120 + (i % 5) * 80 + Math.sin(i * 1.5) * 60) * 1024 * 1024)
      const baseUp = Math.floor((25 + (i % 3) * 20 + Math.cos(i * 1.2) * 15) * 1024 * 1024)
      history.push({
        id: i + 1,
        date: d.toISOString().split('T')[0],
        upBytes: baseUp,
        downBytes: baseDown,
        totalBytes: baseUp + baseDown,
      })
    }
    return delay(history)
  }

  const userSubMatch = cleanUrl.match(/\/users\/(\d+)\/share$/)
  if (userSubMatch) {
    const id = parseInt(userSubMatch[1], 10)
    const user = state.users.find((u) => u.id === id)
    return delay({
      token: user?.subToken || 'mock-token',
      subUrl: `${window.location.origin}${window.location.pathname}#/sub/${user?.subToken || 'mock-token'}`,
      links: buildShareLinks(state, user),
    })
  }

  const resetTokenMatch = cleanUrl.match(/\/users\/(\d+)\/reset-token$/)
  if (resetTokenMatch && method === 'POST') {
    const id = parseInt(resetTokenMatch[1], 10)
    const newToken =
      Math.random().toString(36).substring(2, 18) + Math.random().toString(36).substring(2, 18)
    const user = state.users.find((u) => u.id === id)
    if (user) {
      user.subToken = newToken
      saveMockState(state)
    }
    return delay({ subToken: newToken })
  }

  const resetTrafficMatch = cleanUrl.match(/\/users\/(\d+)\/reset-traffic$/)
  if (resetTrafficMatch && method === 'POST') {
    const id = parseInt(resetTrafficMatch[1], 10)
    const user = state.users.find((u) => u.id === id)
    if (user) {
      user.upBytes = 0
      user.downBytes = 0
      saveMockState(state)
    }
    return delay({ success: true })
  }

  const userTicketMatch = cleanUrl.match(/\/users\/(\d+)\/tickets$/)
  if (userTicketMatch && method === 'POST') {
    const id = parseInt(userTicketMatch[1], 10)
    const ttl = data?.ttl_minutes || 15
    const maxUses = data?.max_uses || 2
    const code = '7K9X2P'
    const expiresAt = Math.floor(Date.now() / 1000) + ttl * 60
    const portalUrl = `${window.location.protocol}//${window.location.host}/portal`
    return delay({
      code,
      user_id: id,
      remaining_uses: maxUses,
      expires_at: expiresAt,
      share_text: `【安全数据交换】\n提取码：${code}\n门户：${portalUrl}\n有效时间：${ttl}分钟（限${maxUses}次提取）`,
    })
  }

  if (cleanUrl.endsWith('/portal/claim') && method === 'POST') {
    const code = (data?.code || '').toUpperCase().trim()
    if (!code) throw new Error('提取码不能为空')
    const host = window.location.host
    const demoUser = state.users[0] || { email: 'demo@example.com', subToken: 'demo-sub-token' }
    return delay({
      user_email: demoUser.email,
      emergency_nodes: [
        `vless://11111111-2222-3333-4444-555555555555@${host.split(':')[0]}:443?encryption=none&security=reality&sni=www.example.com&fp=chrome&pbk=1111111111111111111111111111111111111111111&sid=12345678&type=tcp#%E6%80%A5%E6%95%91%E8%8A%82%E7%82%B9-01`,
        `vless://11111111-2222-3333-4444-555555555555@${host.split(':')[0]}:443?encryption=none&security=reality&sni=www.example.com&fp=chrome&pbk=1111111111111111111111111111111111111111111&sid=12345678&type=tcp#%E6%80%A5%E6%95%91%E8%8A%82%E7%82%B9-02`,
      ],
      subscription_url: `${window.location.protocol}//${host}/sub/${demoUser.subToken}`,
      remaining_uses: 1,
      expires_at: Math.floor(Date.now() / 1000) + 900,
    })
  }

  return null
}
