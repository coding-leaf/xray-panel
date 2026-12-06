<template>
  <div class="space-y-4">
    <!-- Top Action & Header -->
    <div
      class="flex flex-col sm:flex-row sm:items-center justify-between gap-3 pb-2 border-b border-border/60"
    >
      <div>
        <div class="flex items-center gap-2">
          <h1 class="text-lg font-semibold text-foreground tracking-tight">用户与多节点归属管理</h1>
          <Badge variant="outline" class="text-[10px]">
            {{ filteredUsers.length }} / {{ users.length }} 位用户
          </Badge>
          <Badge variant="success" :dot="true" class="text-[10px] hidden sm:inline-flex">
            gRPC 毫秒内存热生效
          </Badge>
        </div>
        <p class="text-xs text-muted-foreground mt-0.5">
          支持批量延期与流量重置、独立安全订阅 Token、每月周期自动重置与并发设备限制
        </p>
      </div>

      <Button variant="default" size="sm" @click="emit('add')">
        <Plus class="w-3.5 h-3.5 mr-1" />
        <span>添加用户</span>
      </Button>
    </div>

    <!-- Quick Stats Cards (KPI Metrics) -->
    <div class="grid grid-cols-2 sm:grid-cols-4 gap-2.5">
      <div
        v-for="card in kpiCards"
        :key="card.label"
        class="rounded-lg border border-border bg-card p-3 space-y-1"
      >
        <div class="flex items-center justify-between text-muted-foreground text-[11px]">
          <span>{{ card.label }}</span>
          <component :is="card.icon" class="w-3.5 h-3.5" :class="card.cls" />
        </div>
        <div class="text-base font-bold font-mono" :class="card.cls || 'text-foreground'">
          {{ card.value }}
        </div>
      </div>
    </div>

    <!-- Filter & Search Bar -->
    <div class="flex flex-col sm:flex-row items-stretch sm:items-center justify-between gap-2.5">
      <div class="flex flex-1 items-center gap-2 max-w-lg">
        <div class="relative w-full">
          <Search class="absolute left-2.5 top-2.5 w-3.5 h-3.5 text-muted-foreground" />
          <input
            :value="searchQuery"
            type="text"
            placeholder="搜索用户名 / 邮箱 / 备注 / UUID / Token / 节点..."
            class="w-full bg-neutral-950 border border-border text-foreground text-xs rounded-md pl-8 pr-3 h-8 placeholder:text-muted-foreground font-mono focus:outline-none focus:ring-1 focus:ring-ring"
            @input="emit('update:searchQuery', ($event.target as HTMLInputElement).value)"
          />
        </div>

        <Select
          :model-value="statusFilter"
          :options="STATUS_FILTER_OPTIONS"
          size="sm"
          aria-label="筛选用户状态"
          class="w-auto font-mono shrink-0"
          @update:model-value="emit('update:statusFilter', $event as StatusFilterType)"
        />
      </div>

      <div class="flex items-center justify-between sm:justify-end gap-2 text-xs">
        <label
          v-if="!isDesktop && filteredUsers.length > 0"
          class="flex items-center gap-1.5 text-muted-foreground cursor-pointer text-xs"
        >
          <input
            type="checkbox"
            :checked="isAllUsersSelected"
            class="rounded bg-neutral-900 border-border text-foreground focus:ring-0 cursor-pointer"
            @change="emit('toggle-select-all')"
          />
          <span>全选</span>
        </label>
        <span v-if="selectedUserIds.length > 0" class="text-muted-foreground font-mono">
          已选 {{ selectedUserIds.length }} 位
        </span>
      </div>
    </div>

    <!-- Batch Action Floating Bar -->
    <div
      v-if="selectedUserIds.length > 0"
      class="rounded-lg border border-border bg-card p-3 flex flex-wrap items-center justify-between gap-3 shadow-sm transition-all"
    >
      <div class="flex items-center gap-2 text-xs">
        <Badge variant="default" class="font-mono">
          已勾选 {{ selectedUserIds.length }} 位用户
        </Badge>
        <span class="text-muted-foreground hidden sm:inline">批量执行运维指令：</span>
      </div>

      <div class="flex flex-wrap items-center gap-1.5">
        <Button
          v-for="days in [30, 90, 365]"
          :key="days"
          variant="secondary"
          size="sm"
          class="text-xs font-mono"
          @click="emit('batch-renew', days)"
        >
          <CalendarPlus class="w-3.5 h-3.5 mr-1 text-emerald-400" />
          <span>+{{ days }}天</span>
        </Button>
        <Button
          variant="secondary"
          size="sm"
          class="text-xs font-mono"
          @click="emit('batch-reset-traffic')"
        >
          <RotateCcw class="w-3.5 h-3.5 mr-1 text-cyan-400" />
          <span>重置流量</span>
        </Button>
        <Button
          variant="secondary"
          size="sm"
          class="text-xs font-mono"
          @click="emit('batch-set-status', true)"
        >
          启用
        </Button>
        <Button
          variant="secondary"
          size="sm"
          class="text-xs font-mono"
          @click="emit('batch-set-status', false)"
        >
          停用
        </Button>
        <Button
          variant="destructive"
          size="sm"
          class="text-xs font-mono"
          @click="emit('batch-delete')"
        >
          <Trash2 class="w-3.5 h-3.5 mr-1" />
          <span>批量删除</span>
        </Button>
        <Button
          variant="ghost"
          size="sm"
          class="text-xs text-muted-foreground hover:text-foreground"
          @click="emit('clear-selection')"
        >
          取消
        </Button>
      </div>
    </div>

    <!-- Single-branch Responsive Table / Mobile Card Stream -->
    <component :is="isDesktop ? Table : 'div'" :class="isDesktop ? '' : 'space-y-2.5'">
      <TableHeader v-if="isDesktop">
        <TableRow class="hover:bg-transparent cursor-default">
          <TableHead class="w-10 text-center">
            <input
              type="checkbox"
              :checked="isAllUsersSelected"
              class="rounded bg-neutral-900 border-border text-foreground focus:ring-0 cursor-pointer"
              @change="emit('toggle-select-all')"
            />
          </TableHead>
          <TableHead v-for="col in TABLE_COLS" :key="col[0]" :class="col[1]">
            {{ col[0] }}
          </TableHead>
        </TableRow>
      </TableHeader>

      <component :is="isDesktop ? TableBody : 'div'" :class="isDesktop ? '' : 'space-y-2.5'">
        <UserRowShell
          v-for="(row, idx) in userDisplayRows"
          :key="row.user.id"
          :desktop="isDesktop"
          :selected="selectedIdSet.has(row.user.id)"
          :active="currentInspectorUserId === row.user.id"
          :cv-auto="idx >= (isDesktop ? 12 : 6)"
          @select="emit('inspect', row.user)"
        >
          <template #checkbox>
            <input
              type="checkbox"
              :checked="selectedIdSet.has(row.user.id)"
              class="rounded bg-neutral-900 border-border text-foreground focus:ring-0 cursor-pointer"
              @change="onUserCheck(row.user.id)"
            />
          </template>

          <template #identity>
            <div class="flex items-center gap-1.5" :class="isDesktop ? 'max-w-[220px]' : ''">
              <span
                class="font-mono font-medium text-foreground text-xs truncate"
                :title="row.user.email"
              >
                {{ row.user.email }}
              </span>
              <Badge
                v-if="row.flowBadge"
                variant="outline"
                class="text-[9px] px-1 py-0 font-mono shrink-0"
                :class="row.flowBadge.cls"
              >
                {{ row.flowBadge.label }}
              </Badge>
            </div>
            <div
              v-if="row.user.remark"
              class="text-[10px] text-neutral-300 truncate mt-0.5"
              :class="isDesktop ? 'max-w-[220px]' : ''"
              :title="row.user.remark"
            >
              {{ row.user.remark }}
            </div>
            <div
              class="text-[10px] text-muted-foreground font-mono flex items-center gap-1.5 mt-0.5"
            >
              <span v-if="row.user.ipLimit > 0" class="text-amber-400 font-semibold">
                限 {{ row.user.ipLimit }} IP
              </span>
              <span v-else>无 IP 限制</span>
              <span>•</span>
              <span
                class="truncate"
                :class="isDesktop ? 'max-w-[120px]' : 'max-w-[100px]'"
                :title="row.user.subToken || '未生成'"
              >
                Token: {{ row.tokenPreview }}
              </span>
            </div>
          </template>

          <template #tags>
            <div
              class="flex flex-wrap gap-1"
              :class="isDesktop ? 'max-w-[200px]' : 'justify-end min-w-0'"
            >
              <Badge
                v-for="tagItem in row.visibleTags"
                :key="tagItem.tag"
                variant="outline"
                class="text-[10px] px-1.5 py-0 font-mono"
              >
                <span>{{ tagItem.tag }}</span>
                <span v-if="tagItem.routesCount" class="text-cyan-400 font-bold ml-0.5">
                  ({{ tagItem.routesCount }}线)
                </span>
              </Badge>
              <Badge
                v-if="row.hiddenCount > 0"
                variant="secondary"
                class="text-[10px] px-1 py-0 font-mono"
                :title="row.hiddenTitle"
              >
                +{{ row.hiddenCount }}
              </Badge>
              <span v-if="!row.totalTagCount" class="text-[11px] text-muted-foreground font-mono">
                未分配节点
              </span>
            </div>
          </template>

          <template #quota>
            <div class="space-y-1">
              <div class="text-xs flex items-center justify-between">
                <span v-if="!isDesktop" class="text-muted-foreground text-[11px]">流量配额：</span>
                <div
                  class="flex items-center gap-1"
                  :class="isDesktop ? 'w-full justify-between' : ''"
                >
                  <span class="text-foreground">{{ row.usedText }}</span>
                  <span class="text-muted-foreground text-[11px]">/ {{ row.totalText }}</span>
                </div>
              </div>
              <div
                v-if="row.user.totalBytes > 0"
                class="w-full h-1.5 bg-neutral-900 rounded-full overflow-hidden border border-border/40"
                :class="isDesktop ? 'max-w-[140px]' : ''"
              >
                <div
                  class="h-full rounded-full transition-all"
                  :class="row.trafficBarClass"
                  :style="{ width: `${row.trafficPct}%` }"
                />
              </div>
            </div>
          </template>

          <template #expiry>
            <div :class="isDesktop ? '' : 'text-right'">
              <div
                :class="[
                  row.expired ? 'text-amber-400 font-semibold' : 'text-foreground',
                  isDesktop ? '' : 'inline',
                ]"
              >
                {{ row.expireText }}
                <span v-if="row.expired" class="text-[10px] text-rose-400 ml-1">(已到期)</span>
              </div>
              <span
                v-if="row.user.resetDay > 0"
                class="text-[10px] text-cyan-400/90"
                :class="isDesktop ? 'block mt-0.5' : 'ml-1.5'"
              >
                {{
                  isDesktop
                    ? `每月 ${row.user.resetDay} 日自动重置`
                    : `(每月${row.user.resetDay}日重置)`
                }}
              </span>
            </div>
          </template>

          <template #status>
            <UserLiveStatusCell
              :user="row.user"
              :speed="row.speed"
              :status-variant="row.statusVariant"
              :status-text="row.statusText"
              :unsuspending="unsuspendingUserId === row.user.id"
              :align="isDesktop ? 'left' : 'right'"
              @unsuspend="emit('unsuspend', $event)"
            />
          </template>

          <template #actions>
            <div v-if="isDesktop" class="flex items-center justify-end gap-1">
              <Button
                variant="ghost"
                size="icon"
                title="打开巡检抽屉"
                @click="emit('inspect', row.user)"
              >
                <SlidersHorizontal class="w-3.5 h-3.5" />
              </Button>
              <Button
                variant="ghost"
                size="icon"
                title="复制聚合订阅链接"
                @click="copyUserSub(row.user)"
              >
                <Copy class="w-3.5 h-3.5" />
              </Button>
              <Button
                variant="ghost"
                size="icon"
                title="二维码与安全提取码"
                @click="emit('share', row.user)"
              >
                <QrCode class="w-3.5 h-3.5" />
              </Button>
              <Button
                variant="ghost"
                size="icon"
                title="查看流量历史趋势"
                @click="emit('history', row.user)"
              >
                <BarChart2 class="w-3.5 h-3.5 text-cyan-400" />
              </Button>
              <Button
                variant="ghost"
                size="icon"
                title="编辑用户配置"
                @click="emit('edit', row.user)"
              >
                <Edit class="w-3.5 h-3.5" />
              </Button>
              <Button
                variant="ghost"
                size="icon"
                class="text-rose-400 hover:text-rose-300 hover:bg-rose-500/10"
                title="删除用户"
                @click="emit('delete', row.user.id)"
              >
                <Trash2 class="w-3.5 h-3.5" />
              </Button>
            </div>
            <template v-else>
              <div class="flex items-center gap-1">
                <Button
                  variant="outline"
                  size="sm"
                  class="h-7 px-2 text-[11px]"
                  @click="emit('inspect', row.user)"
                >
                  <SlidersHorizontal class="w-3 h-3 mr-1" />详情
                </Button>
                <Button
                  variant="secondary"
                  size="sm"
                  class="h-7 px-2 text-[11px]"
                  @click="emit('share', row.user)"
                >
                  <QrCode class="w-3 h-3 mr-1" />分享
                </Button>
                <Button
                  variant="ghost"
                  size="icon"
                  class="h-7 w-7 text-muted-foreground hover:text-foreground"
                  title="复制聚合订阅链接"
                  @click="copyUserSub(row.user)"
                >
                  <Copy class="w-3.5 h-3.5" />
                </Button>
                <Button
                  variant="ghost"
                  size="icon"
                  class="h-7 w-7 text-cyan-400 hover:text-cyan-300"
                  title="查看流量历史趋势"
                  @click="emit('history', row.user)"
                >
                  <BarChart2 class="w-3.5 h-3.5" />
                </Button>
              </div>
              <div class="flex items-center gap-1">
                <Button
                  variant="secondary"
                  size="sm"
                  class="h-7 px-2 text-[11px]"
                  @click="emit('edit', row.user)"
                >
                  <Edit class="w-3 h-3 mr-1" />编辑
                </Button>
                <Button
                  variant="ghost"
                  size="icon"
                  class="h-7 w-7 text-rose-400 hover:text-rose-300 hover:bg-rose-500/10"
                  title="删除用户"
                  @click="emit('delete', row.user.id)"
                >
                  <Trash2 class="w-3.5 h-3.5" />
                </Button>
              </div>
            </template>
          </template>
        </UserRowShell>

        <!-- Empty State -->
        <tr v-if="!filteredUsers.length && isDesktop" class="hover:bg-transparent">
          <td colspan="7" class="p-10 text-center text-muted-foreground">
            <Users class="w-8 h-8 text-neutral-600 mx-auto mb-1.5" />
            <p class="text-xs font-medium text-neutral-300">没有匹配的用户记录</p>
            <p class="text-[11px] text-muted-foreground mt-0.5">
              可尝试调整搜索关键字或筛选条件，或点击右上角添加新用户
            </p>
          </td>
        </tr>
        <div
          v-if="!filteredUsers.length && !isDesktop"
          class="p-8 text-center rounded-lg border border-border bg-neutral-950 text-muted-foreground"
        >
          <Users class="w-8 h-8 text-neutral-600 mx-auto mb-1.5" />
          <p class="text-xs font-medium text-neutral-300">没有匹配的用户记录</p>
          <p class="text-[11px] text-muted-foreground mt-0.5">
            可尝试调整搜索关键字或筛选条件，或点击右上角添加新用户
          </p>
        </div>
      </component>
    </component>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import {
  Plus,
  Search,
  Edit,
  Trash2,
  RotateCcw,
  Copy,
  BarChart2,
  CalendarPlus,
  QrCode,
  SlidersHorizontal,
  Users,
  Activity,
  Check,
  AlertCircle,
} from 'lucide-vue-next'
import { useDesktopMedia } from '../../../composables/useDesktopMedia'
import { copyText } from '../../../utils/clipboard'
import { formatBytes, formatDate } from '../../../utils/format'
import { UserSubscriptionService, type ParsedInboundMeta } from '../services/subscription'
import type { UserItem } from '../types'
import type { StatusFilterType, UserSpeedState } from '../composables/useUserList'

import Table from '../../../components/ui/Table.vue'
import TableHeader from '../../../components/ui/TableHeader.vue'
import TableBody from '../../../components/ui/TableBody.vue'
import TableHead from '../../../components/ui/TableHead.vue'
import TableRow from '../../../components/ui/TableRow.vue'
import Button from '../../../components/ui/Button.vue'
import Badge from '../../../components/ui/Badge.vue'
import Select, { type SelectOption } from '../../../components/ui/Select.vue'
import UserLiveStatusCell from './UserLiveStatusCell.vue'
import UserRowShell from './UserRowShell.vue'

interface Props {
  users: UserItem[]
  filteredUsers: UserItem[]
  selectedUserIds: number[]
  selectedUserIdSet?: Set<number>
  availableInbounds: any[]
  inboundMetaMap?: Map<string, ParsedInboundMeta>
  userSpeeds?: Record<string, UserSpeedState>
  currentInspectorUserId?: number | null
  unsuspendingUserId?: number | null
  onlineUsersCount: number
  enabledUsersCount: number
  attentionUsersCount: number
  isAllUsersSelected: boolean
  searchQuery: string
  statusFilter: StatusFilterType
  isUserExpired: (user: UserItem) => boolean
  getUserBadgeVariant: (
    user: UserItem
  ) => 'default' | 'secondary' | 'outline' | 'success' | 'warning' | 'destructive'
  getUserStatusText: (user: UserItem) => string
  getTrafficPercent: (user: UserItem) => number
  getTrafficProgressClass: (user: UserItem) => string
}

const props = defineProps<Props>()
const { isDesktop } = useDesktopMedia()

const emit = defineEmits<{
  (e: 'update:searchQuery', val: string): void
  (e: 'update:statusFilter', val: StatusFilterType): void
  (e: 'update:selectedUserIds', val: number[]): void
  (e: 'toggle-select-all'): void
  (e: 'clear-selection'): void
  (e: 'add'): void
  (e: 'inspect', user: UserItem): void
  (e: 'edit', user: UserItem): void
  (e: 'share', user: UserItem): void
  (e: 'history', user: UserItem): void
  (e: 'delete', id: number): void
  (e: 'unsuspend', id: number): void
  (e: 'batch-renew', days: number): void
  (e: 'batch-reset-traffic'): void
  (e: 'batch-set-status', enabled: boolean): void
  (e: 'batch-delete'): void
}>()

const STATUS_FILTER_OPTIONS: SelectOption[] = [
  ['all', '全部状态'],
  ['online', '在线传输'],
  ['suspended', '限流冷却中'],
  ['enabled', '已启用'],
  ['disabled', '已停用'],
  ['expired', '已到期'],
  ['overquota', '已超额'],
].map(([value, label]) => ({ value, label }))

const TABLE_COLS: Array<[string, string]> = [
  ['用户名 / 标识', 'min-w-[180px]'],
  ['授权入站节点', 'min-w-[140px]'],
  ['流量配额', 'min-w-[160px]'],
  ['有效期与重置', 'min-w-[130px]'],
  ['状态与实时速率', 'min-w-[120px]'],
  ['操作', 'text-right min-w-[170px]'],
]

const kpiCards = computed(() => [
  { label: '总用户数', value: props.users.length, icon: Users, cls: '' },
  { label: '在线传输', value: props.onlineUsersCount, icon: Activity, cls: 'text-emerald-400' },
  { label: '正常启用', value: props.enabledUsersCount, icon: Check, cls: 'text-foreground' },
  {
    label: '到期/超额/停用/限流',
    value: props.attentionUsersCount,
    icon: AlertCircle,
    cls: 'text-amber-400',
  },
])

const copyUserSub = (user: UserItem) => copyText(UserSubscriptionService.getDirectTokenSubUrl(user))
const selectedIdSet = computed(() => props.selectedUserIdSet ?? new Set(props.selectedUserIds))
const resolvedInboundMap = computed(
  () => props.inboundMetaMap ?? UserSubscriptionService.buildInboundMetaMap(props.availableInbounds)
)

const getFlowBadge = (flow?: string) => {
  if (!flow) return null
  if (flow === 'xtls-rprx-vision')
    return { label: 'Vision', cls: 'text-cyan-400 border-cyan-500/30' }
  if (flow === 'none') return { label: '无流控', cls: 'text-neutral-400 border-neutral-700' }
  return { label: flow, cls: '' }
}

const getUserSpeed = (user: UserItem): UserSpeedState => {
  const live = props.userSpeeds?.[user.email]
  if (live) return live
  const onlineIps = Array.isArray(user.onlineIps) ? user.onlineIps : []
  const onlineIpCount =
    typeof user.onlineIpCount === 'number' ? user.onlineIpCount : onlineIps.length
  return {
    upSpeed: user.upSpeed || 0,
    downSpeed: user.downSpeed || 0,
    isOnline: Boolean(user.isOnline || onlineIpCount > 0),
    onlineIpCount,
    onlineIps,
    suspendedUntil: Number(user.suspendedUntil) || 0,
  }
}

const userDisplayRows = computed(() => {
  const inbMap = resolvedInboundMap.value
  return props.filteredUsers.map((user) => {
    const tags = UserSubscriptionService.getNodeTags(user, inbMap)
    const hiddenCount = Math.max(0, tags.length - 3)
    return {
      user,
      visibleTags: tags.slice(0, 3).map((tag) => ({
        tag,
        routesCount: UserSubscriptionService.getSubRoutesCount(tag, inbMap, user),
      })),
      hiddenCount,
      hiddenTitle: hiddenCount > 0 ? tags.slice(3).join(', ') : '',
      totalTagCount: tags.length,
      flowBadge: getFlowBadge(user.flow),
      tokenPreview: user.subToken ? `${user.subToken.substring(0, 8)}...` : '未生成',
      usedText: formatBytes(user.upBytes + user.downBytes),
      totalText: user.totalBytes > 0 ? formatBytes(user.totalBytes) : '无限制',
      trafficPct: Math.min(100, props.getTrafficPercent(user)),
      trafficBarClass: props.getTrafficProgressClass(user),
      expired: props.isUserExpired(user),
      expireText: user.expireTime > 0 ? formatDate(user.expireTime) : '永久有效',
      speed: getUserSpeed(user),
      statusVariant: props.getUserBadgeVariant(user),
      statusText: props.getUserStatusText(user),
    }
  })
})

const onUserCheck = (userId: number) => {
  const next = new Set(selectedIdSet.value)
  if (next.has(userId)) next.delete(userId)
  else next.add(userId)
  emit('update:selectedUserIds', Array.from(next))
}
</script>
