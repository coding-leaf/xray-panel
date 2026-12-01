import type { UserItem } from '../types'

export interface ParsedSubRouteMeta {
  allowedUsersSet: Set<string> | null
}

export interface ParsedInboundMeta {
  tag: string
  protocol: string
  port?: number
  isVless: boolean
  enabledSubRoutes: ParsedSubRouteMeta[]
  raw: any
}

export type InboundMetaSource = any[] | Map<string, ParsedInboundMeta>

/**
 * 用户订阅辅助服务 (前端仅保留展示与标签过滤相关的必要辅助，所有真实节点链接由后端聚合订阅与分享 API 统一提供)
 */
export class UserSubscriptionService {
  /** 生成独立安全 Token 聚合订阅链接 */
  static getDirectTokenSubUrl(user?: UserItem | null): string {
    if (!user || !user.subToken) return ''
    return `${window.location.origin}/sub/${user.subToken}`
  }

  /** 将入站列表预解析为按 tag 索引的 Map，避免列表渲染期间重复构建 Set 与 JSON.parse */
  static buildInboundMetaMap(availableInbounds: any[] = []): Map<string, ParsedInboundMeta> {
    const map = new Map<string, ParsedInboundMeta>()
    if (!Array.isArray(availableInbounds)) return map
    for (const inb of availableInbounds) {
      const tag = typeof inb?.tag === 'string' ? inb.tag.trim() : ''
      if (!tag) continue
      const protocol = typeof inb.protocol === 'string' ? inb.protocol.toLowerCase() : ''
      const isVless = !protocol || protocol === 'vless'
      const enabledSubRoutes: ParsedSubRouteMeta[] = []
      if (isVless) {
        try {
          const srs = JSON.parse(inb.subRoutesJson || '[]')
          if (Array.isArray(srs)) {
            for (const s of srs) {
              if (!s || s.enabled === false) continue
              const allowedUsersSet =
                Array.isArray(s.allowedUsers) && s.allowedUsers.length > 0
                  ? new Set<string>(s.allowedUsers)
                  : null
              enabledSubRoutes.push({ allowedUsersSet })
            }
          }
        } catch {
          // 忽略异常 subRoutesJson
        }
      }
      map.set(tag, {
        tag,
        protocol,
        port: inb.port,
        isVless,
        enabledSubRoutes,
        raw: inb,
      })
    }
    return map
  }

  /** 解析用户授权的入站 Tags 列表，支持基于预解析 Map 或入站数组进行有效性校验 */
  static getNodeTags(user?: UserItem | null, availableInbounds: InboundMetaSource = []): string[] {
    if (!user) return []
    let tags: string[] = []
    if (user.inboundTags) {
      tags = user.inboundTags
        .split(',')
        .map((s: string) => s.trim())
        .filter(Boolean)
    } else if (user.inboundTag) {
      tags = [user.inboundTag]
    }

    if (availableInbounds instanceof Map) {
      if (availableInbounds.size > 0) {
        return tags.filter((t) => availableInbounds.has(t))
      }
      return tags
    }

    if (availableInbounds && availableInbounds.length > 0) {
      const validTags = new Set(availableInbounds.map((i: any) => i.tag))
      return tags.filter((t) => validTags.has(t))
    }
    return tags
  }

  /** 计算指定 Inbound 标签下用户可见的有效分流线路数量 */
  static getSubRoutesCount(
    tag: string,
    availableInbounds: InboundMetaSource = [],
    user?: UserItem | null
  ): number {
    if (availableInbounds instanceof Map) {
      const meta = availableInbounds.get(tag)
      if (!meta || !meta.isVless || meta.enabledSubRoutes.length === 0) return 0
      const email = user?.email || ''
      let count = 0
      for (const sr of meta.enabledSubRoutes) {
        if (!sr.allowedUsersSet || (email && sr.allowedUsersSet.has(email))) {
          count++
        }
      }
      return count
    }

    const inb = availableInbounds.find((i: any) => i.tag === tag)
    if (!inb) return 0
    const isVless = !inb.protocol || inb.protocol.toLowerCase() === 'vless'
    if (!isVless) return 0
    try {
      const srs = JSON.parse(inb.subRoutesJson || '[]')
      return srs.filter((s: any) => {
        if (s.enabled === false) return false
        if (user && s.allowedUsers && s.allowedUsers.length > 0) {
          return s.allowedUsers.includes(user.email)
        }
        return true
      }).length
    } catch {
      return 0
    }
  }
}
