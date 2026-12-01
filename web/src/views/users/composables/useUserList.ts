import { ref, shallowRef, computed } from 'vue'
import api from '../../../api'
import { batchDeleteUsers as batchDeleteUsersApi } from '../../../api/users'
import { useActiveNode } from '../../../composables/useActiveNode'
import { toast } from '../../../utils/toast'
import type { UserItem } from '../types'
import { UserSubscriptionService } from '../services/subscription'

export type StatusFilterType = 'all' | 'online' | 'enabled' | 'disabled' | 'expired' | 'overquota'

export interface UserSpeedState {
  upSpeed: number
  downSpeed: number
  isOnline: boolean
}

export function useUserList() {
  const { loadNodes } = useActiveNode()
  const users = shallowRef<UserItem[]>([])
  const availableInbounds = shallowRef<any[]>([])
  const userSpeeds = shallowRef<Record<string, UserSpeedState>>({})
  const selectedUserIds = ref<number[]>([])
  const loading = ref(false)

  // Search & Filter
  const searchQuery = ref('')
  const statusFilter = ref<StatusFilterType>('all')

  const inboundMetaMap = computed(() =>
    UserSubscriptionService.buildInboundMetaMap(availableInbounds.value)
  )

  const selectedUserIdSet = computed(() => new Set(selectedUserIds.value))

  const isUserOnline = (user: UserItem): boolean => {
    const live = userSpeeds.value[user.email]
    return live ? live.isOnline : Boolean(user.isOnline)
  }

  // KPI Metrics
  const onlineUsersCount = computed(() => {
    let count = 0
    const speeds = userSpeeds.value
    for (const u of users.value) {
      if (speeds[u.email]?.isOnline) count++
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
      return expired || overquota || disabled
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
    if (isUserExpired(user)) return 'warning'
    if (isUserOverQuota(user)) return 'destructive'
    if (isUserOnline(user)) return 'success'
    return 'secondary'
  }

  const getUserStatusText = (user: UserItem): string => {
    if (!user.enabled) return '已停用'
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
    const speeds = filter === 'online' ? userSpeeds.value : null
    const inbMap = inboundMetaMap.value

    return users.value.filter((user) => {
      // 状态过滤
      if (filter === 'online' && !speeds?.[user.email]?.isOnline) return false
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
      const inboundMatch = UserSubscriptionService.getNodeTags(user, inbMap).some((tag) =>
        tag.toLowerCase().includes(query)
      )
      return emailMatch || uuidMatch || subTokenMatch || remarkMatch || inboundMatch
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
      const [uRes, inbRes]: any = await Promise.all([
        api.get('/users'),
        api.get('/inbounds'),
        loadNodes(),
      ])
      const list: UserItem[] = uRes || []
      users.value = list
      availableInbounds.value = inbRes || []

      const initialSpeeds: Record<string, UserSpeedState> = {}
      for (const u of list) {
        if (u.isOnline || u.upSpeed || u.downSpeed) {
          initialSpeeds[u.email] = {
            upSpeed: u.upSpeed || 0,
            downSpeed: u.downSpeed || 0,
            isOnline: Boolean(u.isOnline),
          }
        }
      }
      userSpeeds.value = initialSpeeds
    } catch (err) {
      console.error(err)
    } finally {
      loading.value = false
    }
  }

  let speedsInFlight = false

  const fetchSpeeds = async () => {
    if (document.hidden || speedsInFlight) return
    speedsInFlight = true
    try {
      const res: any = await api.get('/users/speeds')
      if (res && typeof res === 'object') {
        const next: Record<string, UserSpeedState> = {}
        for (const email of Object.keys(res)) {
          const s = res[email]
          if (s && (s.isOnline || s.upSpeed > 0 || s.downSpeed > 0)) {
            next[email] = {
              upSpeed: s.upSpeed || 0,
              downSpeed: s.downSpeed || 0,
              isOnline: Boolean(s.isOnline),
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
    if (!confirm(`确定为选中的 ${selectedUserIds.value.length} 位用户统一延期 ${days} 天吗？`))
      return
    try {
      await api.post('/users/batch-renew', {
        ids: selectedUserIds.value,
        days,
      })
      toast.success(`已为选中用户批量延期 ${days} 天`)
      selectedUserIds.value = []
      await fetchAll()
    } catch (err: any) {
      toast.error('批量延期失败：' + err)
    }
  }

  const batchRenewOne = async (userId: number, days: number) => {
    try {
      await api.post('/users/batch-renew', {
        ids: [userId],
        days,
      })
      toast.success(`已延期 ${days} 天`)
      await fetchAll()
    } catch (err: any) {
      toast.error('延期失败：' + err)
    }
  }

  const batchResetTraffic = async () => {
    if (!selectedUserIds.value.length) return
    if (!confirm(`确定重置选中的 ${selectedUserIds.value.length} 位用户的已用上下行流量吗？`))
      return
    try {
      await api.post('/users/batch-reset-traffic', {
        ids: selectedUserIds.value,
      })
      toast.success('已重置选中用户的已用流量')
      selectedUserIds.value = []
      await fetchAll()
    } catch (err: any) {
      toast.error('批量重置流量失败：' + err)
    }
  }

  const batchSetStatus = async (enabled: boolean) => {
    if (!selectedUserIds.value.length) return
    const action = enabled ? '启用' : '禁用'
    if (!confirm(`确定批量${action}选中的 ${selectedUserIds.value.length} 位用户吗？`)) return
    try {
      await api.post('/users/batch-status', {
        ids: selectedUserIds.value,
        enabled,
      })
      toast.success(`已批量${action}选中用户`)
      selectedUserIds.value = []
      await fetchAll()
    } catch (err: any) {
      toast.error(`批量${action}失败：` + err)
    }
  }

  const batchDeleteUsers = async () => {
    if (!selectedUserIds.value.length) return
    if (!confirm(`确定批量删除选中的 ${selectedUserIds.value.length} 位用户吗？此操作不可逆。`))
      return
    try {
      await batchDeleteUsersApi(selectedUserIds.value)
      toast.success('已批量删除选中用户')
      selectedUserIds.value = []
      await fetchAll()
    } catch (err: any) {
      toast.error('批量删除失败：' + err)
    }
  }

  const toggleUserEnabled = async (user: UserItem) => {
    try {
      await api.post('/users/batch-status', {
        ids: [user.id],
        enabled: !user.enabled,
      })
      toast.success(`用户已${!user.enabled ? '启用' : '停用'}`)
      await fetchAll()
    } catch (err: any) {
      toast.error('切换状态失败：' + err)
    }
  }

  const deleteUser = async (id: number) => {
    if (!confirm('确定删除该用户并将其从所有节点下线吗？')) return false
    try {
      await api.delete(`/users/${id}`)
      toast.success('用户已删除')
      await fetchAll()
      return true
    } catch (err: any) {
      toast.error('删除失败：' + err)
      return false
    }
  }

  const resetTraffic = async (id: number) => {
    if (!confirm('确定重置该用户的上下行流量吗？')) return
    try {
      await api.post(`/users/${id}/reset-traffic`)
      toast.success('用户已用流量已重置为 0')
      await fetchAll()
    } catch (err: any) {
      toast.error('重置失败：' + err)
    }
  }

  const resetUserSubToken = async (
    userId: number
  ): Promise<{ subToken?: string; uuid?: string } | null> => {
    if (
      !confirm('确定重置该用户的订阅与连接密钥吗？所有旧设备将立即断开连接，旧订阅链接也将失效。')
    )
      return null
    try {
      const res: any = await api.post(`/users/${userId}/reset-token`)
      toast.success('订阅与密钥已重置，旧设备已断开')
      await fetchAll()
      return res
    } catch (err: any) {
      toast.error('重置失败：' + err)
      return null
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
    searchQuery,
    statusFilter,
    filteredUsers,
    isAllUsersSelected,
    onlineUsersCount,
    enabledUsersCount,
    attentionUsersCount,
    isUserExpired,
    isUserOverQuota,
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
    deleteUser,
    resetTraffic,
    resetUserSubToken,
  }
}
