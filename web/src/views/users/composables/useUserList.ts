import { ref, shallowRef, computed } from 'vue'
import {
  batchDeleteUsers as batchDeleteUsersApi,
  batchRenewUsers,
  batchResetUserTraffic,
  batchUpdateUserStatus,
  deleteUser as deleteUserApi,
  getInbounds,
  getUsers,
  getUserSpeeds,
  resetUserToken,
  resetUserTraffic,
  unsuspendUser as unsuspendUserApi,
} from '../../../api'
import { useActiveNode } from '../../../composables/useActiveNode'
import { runAsyncAction, runConfirmedAction } from '../../../composables/useConfirmedAction'
import { getErrorMessage } from '../../../utils/error'
import { toast } from '../../../utils/toast'
import type { UserItem } from '../types'
import { UserSubscriptionService } from '../services/subscription'

export type StatusFilterType =
  'all' | 'online' | 'suspended' | 'enabled' | 'disabled' | 'expired' | 'overquota'

export interface UserSpeedState {
  upSpeed: number
  downSpeed: number
  isOnline: boolean
  onlineIpCount: number
  onlineIps: string[]
  suspendedUntil: number
}

export function useUserList() {
  const { loadNodes } = useActiveNode()
  const users = shallowRef<UserItem[]>([])
  const availableInbounds = shallowRef<any[]>([])
  const userSpeeds = shallowRef<Record<string, UserSpeedState>>({})
  const selectedUserIds = ref<number[]>([])
  const loading = ref(false)
  const unsuspendingUserId = ref<number | null>(null)

  // Search & Filter
  const searchQuery = ref('')
  const statusFilter = ref<StatusFilterType>('all')

  const inboundMetaMap = computed(() =>
    UserSubscriptionService.buildInboundMetaMap(availableInbounds.value)
  )

  const selectedUserIdSet = computed(() => new Set(selectedUserIds.value))

  const getUserOnlineIps = (user: UserItem): string[] => {
    const live = userSpeeds.value[user.email]
    if (live) return live.onlineIps
    return Array.isArray(user.onlineIps) ? user.onlineIps : []
  }

  const getUserOnlineIpCount = (user: UserItem): number => {
    const live = userSpeeds.value[user.email]
    if (live) return live.onlineIpCount
    return typeof user.onlineIpCount === 'number'
      ? user.onlineIpCount
      : Array.isArray(user.onlineIps)
        ? user.onlineIps.length
        : 0
  }

  const getUserSuspendedUntil = (user: UserItem): number => {
    const live = userSpeeds.value[user.email]
    if (live !== undefined) return live.suspendedUntil
    return user.suspendedUntil || 0
  }

  const isUserSuspended = (user: UserItem, now = Date.now()): boolean => {
    return getUserSuspendedUntil(user) > now
  }

  const getSuspendRemainingMinutes = (user: UserItem, now = Date.now()): number => {
    const until = getUserSuspendedUntil(user)
    if (until <= now) return 0
    return Math.max(1, Math.ceil((until - now) / 60000))
  }

  const isUserOnline = (user: UserItem): boolean => {
    const live = userSpeeds.value[user.email]
    if (live) return Boolean(live.isOnline || live.onlineIpCount > 0)
    return Boolean(user.isOnline || (user.onlineIpCount || 0) > 0)
  }

  // KPI Metrics
  const onlineUsersCount = computed(() => {
    let count = 0
    for (const u of users.value) {
      if (isUserOnline(u)) count++
    }
    return count
  })
  const enabledUsersCount = computed(() => users.value.filter((u) => u.enabled).length)
  const attentionUsersCount = computed(() => {
    const now = Date.now()
    return users.value.filter((u) => {
      const expired = u.expireTime > 0 && u.expireTime < now
      const overquota = u.totalBytes > 0 && u.upBytes + u.downBytes >= u.totalBytes
      const disabled = !u.enabled
      const suspended = isUserSuspended(u, now)
      return expired || overquota || disabled || suspended
    }).length
  })

  // Status Checkers
  const isUserExpired = (user: UserItem): boolean => {
    return user.expireTime > 0 && user.expireTime < Date.now()
  }

  const isUserOverQuota = (user: UserItem): boolean => {
    return user.totalBytes > 0 && user.upBytes + user.downBytes >= user.totalBytes
  }

  const getUserBadgeVariant = (
    user: UserItem
  ): 'default' | 'secondary' | 'outline' | 'success' | 'warning' | 'destructive' => {
    if (!user.enabled) return 'destructive'
    if (isUserSuspended(user)) return 'warning'
    if (isUserExpired(user)) return 'warning'
    if (isUserOverQuota(user)) return 'destructive'
    if (isUserOnline(user)) return 'success'
    return 'secondary'
  }

  const getUserStatusText = (user: UserItem): string => {
    if (!user.enabled) return '已停用'
    if (isUserSuspended(user)) {
      return `限流冷却中 · 剩 ${getSuspendRemainingMinutes(user)} 分钟`
    }
    if (isUserExpired(user)) return '已到期'
    if (isUserOverQuota(user)) return '已超额'
    if (isUserOnline(user)) return '在线传输'
    return '正常运行'
  }

  const getTrafficPercent = (user?: UserItem | null): number => {
    if (!user || !user.totalBytes) return 0
    const used = user.upBytes + user.downBytes
    return (used / user.totalBytes) * 100
  }

  const getTrafficProgressClass = (user: UserItem): string => {
    const percent = getTrafficPercent(user)
    if (percent >= 90) return 'bg-rose-500'
    if (percent >= 75) return 'bg-amber-400'
    return 'bg-foreground'
  }

  // Filtered List
  const filteredUsers = computed(() => {
    const query = searchQuery.value.trim().toLowerCase()
    const now = Date.now()
    const filter = statusFilter.value
    const inbMap = inboundMetaMap.value

    return users.value.filter((user) => {
      // 状态过滤
      if (filter === 'online' && !isUserOnline(user)) return false
      if (filter === 'suspended' && !isUserSuspended(user, now)) return false
      if (filter === 'enabled' && !user.enabled) return false
      if (filter === 'disabled' && user.enabled) return false
      if (filter === 'expired') {
        const isExpired = user.expireTime > 0 && user.expireTime < now
        if (!isExpired) return false
      }
      if (filter === 'overquota') {
        const isOver = user.totalBytes > 0 && user.upBytes + user.downBytes >= user.totalBytes
        if (!isOver) return false
      }

      // 搜索过滤
      if (!query) return true
      const emailMatch = user.email?.toLowerCase().includes(query)
      const uuidMatch = user.uuid?.toLowerCase().includes(query)
      const subTokenMatch = user.subToken?.toLowerCase().includes(query)
      const remarkMatch = user.remark?.toLowerCase().includes(query)
      const ipMatch = getUserOnlineIps(user).some((ip) => ip.toLowerCase().includes(query))
      const inboundMatch = UserSubscriptionService.getNodeTags(user, inbMap).some((tag) =>
        tag.toLowerCase().includes(query)
      )
      return emailMatch || uuidMatch || subTokenMatch || remarkMatch || ipMatch || inboundMatch
    })
  })

  // Selection
  const isAllUsersSelected = computed(() => {
    if (!filteredUsers.value.length) return false
    const selected = selectedUserIdSet.value
    return filteredUsers.value.every((u) => selected.has(u.id))
  })

  const toggleSelectAllUsers = () => {
    if (isAllUsersSelected.value) {
      const currentIds = new Set(filteredUsers.value.map((u) => u.id))
      selectedUserIds.value = selectedUserIds.value.filter((id) => !currentIds.has(id))
    } else {
      const currentIds = new Set(selectedUserIds.value)
      for (const u of filteredUsers.value) {
        currentIds.add(u.id)
      }
      selectedUserIds.value = Array.from(currentIds)
    }
  }

  // API Methods
  const fetchAll = async () => {
    loading.value = true
    try {
      const [uRes, inbRes] = await Promise.all([getUsers(), getInbounds(), loadNodes()])
      const list: UserItem[] = uRes || []
      users.value = list
      availableInbounds.value = inbRes || []

      const initialSpeeds: Record<string, UserSpeedState> = {}
      for (const u of list) {
        const onlineIps = Array.isArray(u.onlineIps) ? u.onlineIps : []
        const onlineIpCount =
          typeof u.onlineIpCount === 'number' ? u.onlineIpCount : onlineIps.length
        const suspendedUntil = Number(u.suspendedUntil) || 0
        if (u.isOnline || u.upSpeed || u.downSpeed || onlineIpCount > 0 || suspendedUntil > 0) {
          initialSpeeds[u.email] = {
            upSpeed: u.upSpeed || 0,
            downSpeed: u.downSpeed || 0,
            isOnline: Boolean(u.isOnline || onlineIpCount > 0),
            onlineIpCount,
            onlineIps,
            suspendedUntil,
          }
        }
      }
      userSpeeds.value = initialSpeeds
    } catch (err) {
      console.error(err)
      toast.error('加载用户列表失败：' + getErrorMessage(err))
    } finally {
      loading.value = false
    }
  }

  let speedsInFlight = false

  const fetchSpeeds = async () => {
    if (document.hidden || speedsInFlight) return
    speedsInFlight = true
    try {
      const res = await getUserSpeeds()
      if (res && typeof res === 'object') {
        const next: Record<string, UserSpeedState> = {}
        for (const email of Object.keys(res)) {
          const s = res[email]
          if (s && typeof s === 'object') {
            const onlineIps = Array.isArray(s.onlineIps) ? s.onlineIps : []
            const onlineIpCount =
              typeof s.onlineIpCount === 'number' ? s.onlineIpCount : onlineIps.length
            const suspendedUntil = Number(s.suspendedUntil) || 0
            next[email] = {
              upSpeed: Number(s.upSpeed) || 0,
              downSpeed: Number(s.downSpeed) || 0,
              isOnline: Boolean(s.isOnline || onlineIpCount > 0),
              onlineIpCount,
              onlineIps,
              suspendedUntil,
            }
          }
        }
        userSpeeds.value = next
      }
    } catch {
      // 保证轮询稳定性
    } finally {
      speedsInFlight = false
    }
  }

  // Single / Batch Operations
  const batchRenew = async (days: number) => {
    if (!selectedUserIds.value.length) return
    await runConfirmedAction({
      title: '批量延期用户',
      message: `确定为选中的 ${selectedUserIds.value.length} 位用户统一延期 ${days} 天吗？`,
      confirmText: '确认延期',
      variant: 'default',
      action: () => batchRenewUsers(selectedUserIds.value, days),
      successMessage: `已为选中用户批量延期 ${days} 天`,
      errorPrefix: '批量延期失败',
      onSuccess: async () => {
        selectedUserIds.value = []
        await fetchAll()
      },
    })
  }

  const batchRenewOne = async (userId: number, days: number) => {
    await runAsyncAction({
      action: () => batchRenewUsers([userId], days),
      successMessage: `已延期 ${days} 天`,
      errorPrefix: '延期失败',
      onSuccess: fetchAll,
    })
  }

  const batchResetTraffic = async () => {
    if (!selectedUserIds.value.length) return
    await runConfirmedAction({
      title: '批量重置流量',
      message: `确定重置选中的 ${selectedUserIds.value.length} 位用户的已用上下行流量吗？`,
      confirmText: '确认重置',
      variant: 'warning',
      action: () => batchResetUserTraffic(selectedUserIds.value),
      successMessage: '已重置选中用户的已用流量',
      errorPrefix: '批量重置流量失败',
      onSuccess: async () => {
        selectedUserIds.value = []
        await fetchAll()
      },
    })
  }

  const batchSetStatus = async (enabled: boolean) => {
    if (!selectedUserIds.value.length) return
    const actionLabel = enabled ? '启用' : '禁用'
    await runConfirmedAction({
      title: `批量${actionLabel}用户`,
      message: `确定批量${actionLabel}选中的 ${selectedUserIds.value.length} 位用户吗？`,
      confirmText: `确认${actionLabel}`,
      variant: enabled ? 'default' : 'warning',
      action: () => batchUpdateUserStatus(selectedUserIds.value, enabled),
      successMessage: `已批量${actionLabel}选中用户`,
      errorPrefix: `批量${actionLabel}失败`,
      onSuccess: async () => {
        selectedUserIds.value = []
        await fetchAll()
      },
    })
  }

  const batchDeleteUsers = async () => {
    if (!selectedUserIds.value.length) return
    await runConfirmedAction({
      title: '批量删除用户',
      message: `确定批量删除选中的 ${selectedUserIds.value.length} 位用户吗？此操作不可逆。`,
      confirmText: '确认删除',
      variant: 'destructive',
      action: () => batchDeleteUsersApi(selectedUserIds.value),
      successMessage: '已批量删除选中用户',
      errorPrefix: '批量删除失败',
      onSuccess: async () => {
        selectedUserIds.value = []
        await fetchAll()
      },
    })
  }

  const toggleUserEnabled = async (user: UserItem) => {
    await runAsyncAction({
      action: () => batchUpdateUserStatus([user.id], !user.enabled),
      successMessage: `用户已${!user.enabled ? '启用' : '停用'}`,
      errorPrefix: '切换状态失败',
      onSuccess: fetchAll,
    })
  }

  const deleteUser = (id: number) =>
    runConfirmedAction({
      title: '删除用户',
      message: '确定删除该用户并将其从所有节点下线吗？',
      confirmText: '确认删除',
      variant: 'destructive',
      action: () => deleteUserApi(id),
      successMessage: '用户已删除',
      errorPrefix: '删除失败',
      onSuccess: fetchAll,
    })

  const resetTraffic = async (id: number) => {
    await runConfirmedAction({
      title: '重置用户流量',
      message: '确定重置该用户的上下行流量吗？',
      confirmText: '确认重置',
      variant: 'warning',
      action: () => resetUserTraffic(id),
      successMessage: '用户已用流量已重置为 0',
      errorPrefix: '重置失败',
      onSuccess: fetchAll,
    })
  }

  const resetUserSubToken = async (
    userId: number
  ): Promise<{ subToken?: string; uuid?: string } | null> => {
    let result: { subToken?: string; uuid?: string } | null = null
    const ok = await runConfirmedAction({
      title: '重置订阅与连接密钥',
      message: '确定重置该用户的订阅与连接密钥吗？所有旧设备将立即断开连接，旧订阅链接也将失效。',
      confirmText: '确认重置',
      variant: 'destructive',
      action: async () => {
        result = await resetUserToken(userId)
        return result
      },
      successMessage: '订阅与密钥已重置，旧设备已断开',
      errorPrefix: '重置失败',
      onSuccess: fetchAll,
    })
    return ok ? result : null
  }

  const unsuspendUser = async (userId: number) => {
    if (unsuspendingUserId.value === userId) return
    unsuspendingUserId.value = userId
    try {
      await runAsyncAction({
        action: () => unsuspendUserApi(userId),
        successMessage: '已解除用户限流冷却并恢复授权',
        errorPrefix: '解除限流失败',
        onSuccess: async () => {
          await fetchAll()
          await fetchSpeeds()
        },
      })
    } finally {
      unsuspendingUserId.value = null
    }
  }

  return {
    users,
    availableInbounds,
    inboundMetaMap,
    userSpeeds,
    selectedUserIds,
    selectedUserIdSet,
    loading,
    unsuspendingUserId,
    searchQuery,
    statusFilter,
    filteredUsers,
    isAllUsersSelected,
    onlineUsersCount,
    enabledUsersCount,
    attentionUsersCount,
    isUserExpired,
    isUserOverQuota,
    isUserSuspended,
    getUserSuspendedUntil,
    getSuspendRemainingMinutes,
    getUserOnlineIpCount,
    getUserOnlineIps,
    getUserBadgeVariant,
    getUserStatusText,
    getTrafficPercent,
    getTrafficProgressClass,
    toggleSelectAllUsers,
    fetchAll,
    fetchSpeeds,
    batchRenew,
    batchRenewOne,
    batchResetTraffic,
    batchSetStatus,
    batchDeleteUsers,
    toggleUserEnabled,
    unsuspendUser,
    deleteUser,
    resetTraffic,
    resetUserSubToken,
  }
}
