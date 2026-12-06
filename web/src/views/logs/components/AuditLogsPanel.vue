<template>
  <div class="space-y-3">
    <!-- Filters & Action Controls Bar -->
    <div
      class="p-3 rounded-lg bg-card border border-border flex flex-col xl:flex-row items-stretch xl:items-center justify-between gap-2.5"
    >
      <div
        class="flex items-center gap-2 flex-1 bg-neutral-950 px-2.5 py-1.5 rounded-md border border-border focus-within:ring-1 focus-within:ring-ring transition-colors"
      >
        <Search class="w-3.5 h-3.5 text-muted-foreground shrink-0" />
        <input
          v-model="searchKeyword"
          type="text"
          placeholder="搜索审计记录 (操作人、目标对象、动作或详情)..."
          class="w-full bg-transparent text-foreground focus:outline-none placeholder:text-muted-foreground font-mono text-xs"
          @keyup.enter="resetAndFetch"
        />
        <button
          v-if="searchKeyword"
          type="button"
          aria-label="清除搜索关键字"
          class="text-muted-foreground hover:text-foreground text-xs"
          @click="clearKeyword"
        >
          ✕
        </button>
      </div>

      <div class="flex flex-wrap items-center gap-2 shrink-0">
        <div class="flex items-center gap-1.5 text-xs">
          <ShieldCheck class="w-3.5 h-3.5 text-purple-400 shrink-0" />
          <Select
            v-model="selectedAction"
            :options="AUDIT_ACTION_OPTIONS"
            size="sm"
            aria-label="筛选审计动作类型"
            class="w-auto max-w-[180px] font-mono cursor-pointer"
            @change="resetAndFetch"
          />
        </div>

        <Select
          v-model="auditPageSize"
          :options="PAGE_SIZE_OPTIONS"
          size="sm"
          aria-label="选择每页条数"
          class="w-auto font-mono cursor-pointer"
          @change="resetAndFetch"
        />

        <button
          type="button"
          class="h-8 px-2.5 rounded-md text-xs border transition-all flex items-center gap-1.5 font-mono"
          :class="
            sortOrder === 'desc'
              ? 'bg-indigo-500/15 text-indigo-300 border-indigo-500/30 font-semibold'
              : 'bg-neutral-950 text-muted-foreground border-border hover:text-foreground'
          "
          :title="
            sortOrder === 'desc' ? '当前：最新记录在顶端 (倒序)' : '当前：旧记录在顶端 (正序)'
          "
          @click="sortOrder = sortOrder === 'desc' ? 'asc' : 'desc'"
        >
          <ArrowUpDown class="w-3.5 h-3.5" />
          <span>{{ sortOrder === 'desc' ? '最新在顶' : '正序排列' }}</span>
        </button>

        <button
          type="button"
          aria-label="刷新审计日志"
          :disabled="loading"
          class="h-8 w-8 inline-flex items-center justify-center rounded-md bg-neutral-950 hover:bg-neutral-900 text-muted-foreground hover:text-foreground border border-border transition-colors disabled:opacity-50"
          title="刷新审计日志"
          @click="fetchAuditLogs"
        >
          <RefreshCw class="w-3.5 h-3.5" :class="{ 'animate-spin': loading }" />
        </button>

        <button
          type="button"
          :disabled="clearing"
          class="h-8 px-2.5 rounded-md bg-rose-500/10 hover:bg-rose-500/20 text-rose-400 border border-rose-500/30 transition-all flex items-center gap-1 text-xs font-semibold disabled:opacity-50"
          title="清空审计记录"
          @click="handleClearAudit"
        >
          <RefreshCw v-if="clearing" class="w-3.5 h-3.5 animate-spin" />
          <Trash2 v-else class="w-3.5 h-3.5" />
          <span>{{ clearing ? '清空中...' : '清空审计' }}</span>
        </button>
      </div>
    </div>

    <LogStreamShell
      :is-desktop="isDesktop"
      :title="`管理审查日志 (共 ${auditTotal} 条记录)`"
      subtitle="全量运维变更跟踪 (SQLite WAL 存储)"
      dot-class="bg-purple-400"
      :columns="COLUMNS"
      :row-count="displayedAuditLogs.length"
      :empty-text="loading ? '正在加载管理审查日志...' : '暂无匹配的管理审查日志'"
    >
      <template #desktop-rows>
        <tr
          v-for="row in displayedAuditLogs"
          :key="row.id"
          class="hover:bg-neutral-900/60 transition-colors"
        >
          <td class="py-3 px-4 text-muted-foreground whitespace-nowrap">
            {{ formatDateTime(row.createdAt) }}
          </td>
          <td class="py-3 px-4 whitespace-nowrap">
            <span
              class="px-2 py-0.5 rounded bg-neutral-900 text-purple-300 border border-purple-500/20 font-semibold text-[11px]"
            >
              {{ row.operator || 'system' }}
            </span>
          </td>
          <td class="py-3 px-4 text-foreground/85 whitespace-nowrap">{{ row.clientIp || '-' }}</td>
          <td class="py-3 px-4 whitespace-nowrap">
            <span
              class="px-2 py-0.5 rounded-md text-[11px] font-bold border"
              :class="getAuditActionBadge(row.action)"
            >
              {{ row.action }}
            </span>
          </td>
          <td
            class="py-3 px-4 text-foreground font-medium whitespace-nowrap max-w-[150px] truncate"
            :title="row.target"
          >
            {{ row.target || '-' }}
          </td>
          <td class="py-3 px-4 text-center whitespace-nowrap">
            <span
              class="px-2 py-0.5 rounded text-[10px] font-semibold border"
              :class="getStatusBadgeClass(row.status)"
            >
              {{ row.status || 'SUCCESS' }}
            </span>
          </td>
          <td
            class="py-3 px-4 text-foreground/80 font-sans text-xs max-w-[280px] truncate"
            :title="row.details"
          >
            {{ row.details || '-' }}
          </td>
          <td class="py-3 px-4 text-center whitespace-nowrap">
            <button
              type="button"
              class="px-2.5 py-1 rounded-md text-[11px] bg-neutral-900 hover:bg-neutral-800 text-indigo-300 border border-border transition-colors inline-flex items-center gap-1 font-sans font-medium"
              @click="selectedAuditDetail = row"
            >
              <Eye class="w-3 h-3" />
              <span>详情</span>
            </button>
          </td>
        </tr>
      </template>

      <template #mobile-cards>
        <div
          v-for="row in displayedAuditLogs"
          :key="row.id"
          class="p-3 rounded-lg bg-card border border-border space-y-2 text-xs"
        >
          <div class="flex items-center justify-between text-[11px] font-mono">
            <span class="text-muted-foreground">{{ formatDateTime(row.createdAt) }}</span>
            <span
              class="px-2 py-0.5 rounded text-[10px] font-bold border"
              :class="getStatusBadgeClass(row.status)"
            >
              {{ row.status || 'SUCCESS' }}
            </span>
          </div>

          <div class="flex items-center justify-between gap-2 text-[11px] font-mono">
            <span class="text-purple-300 font-semibold truncate">
              {{ row.operator || 'system' }} ({{ row.clientIp || '-' }})
            </span>
            <span
              class="px-2 py-0.5 rounded text-[10px] font-bold border shrink-0"
              :class="getAuditActionBadge(row.action)"
            >
              {{ row.action }}
            </span>
          </div>

          <div class="text-foreground font-sans text-xs break-all">
            <span class="text-muted-foreground font-mono">对象：</span>
            <span class="font-semibold">{{ row.target || '-' }}</span>
          </div>

          <div
            class="text-muted-foreground font-sans text-xs bg-neutral-950 p-2 rounded-md border border-border break-all line-clamp-2"
          >
            {{ row.details || '-' }}
          </div>

          <div class="pt-1 flex justify-end">
            <button
              type="button"
              class="px-2.5 py-1 rounded-md text-xs bg-neutral-900 hover:bg-neutral-800 text-indigo-300 border border-border transition-colors flex items-center gap-1 font-sans"
              @click="selectedAuditDetail = row"
            >
              <Eye class="w-3.5 h-3.5" />
              <span>查看详情</span>
            </button>
          </div>
        </div>
      </template>
    </LogStreamShell>

    <!-- Unified Pagination Bar -->
    <div
      v-if="isDesktop || displayedAuditLogs.length"
      class="px-4 py-2.5 rounded-lg bg-card border border-border flex items-center justify-between text-xs font-mono"
    >
      <div class="text-muted-foreground">
        <span class="hidden sm:inline">共 {{ auditTotal }} 条记录，当前第 </span>
        <span>{{ auditPage }} / {{ auditTotalPages }} 页</span>
      </div>
      <div class="flex items-center gap-2">
        <button
          type="button"
          :disabled="auditPage <= 1 || loading"
          class="px-2.5 sm:px-3 py-1 sm:py-1.5 rounded-md border border-border bg-neutral-900 text-foreground/85 hover:text-foreground disabled:opacity-40 disabled:cursor-not-allowed transition-all flex items-center gap-1"
          @click="changeAuditPage(auditPage - 1)"
        >
          <ChevronLeft class="w-3.5 h-3.5" />
          <span>上一页</span>
        </button>
        <button
          type="button"
          :disabled="auditPage >= auditTotalPages || loading"
          class="px-2.5 sm:px-3 py-1 sm:py-1.5 rounded-md border border-border bg-neutral-900 text-foreground/85 hover:text-foreground disabled:opacity-40 disabled:cursor-not-allowed transition-all flex items-center gap-1"
          @click="changeAuditPage(auditPage + 1)"
        >
          <span>下一页</span>
          <ChevronRight class="w-3.5 h-3.5" />
        </button>
      </div>
    </div>

    <!-- Audit Log Detail Modal -->
    <Modal
      :model-value="Boolean(selectedAuditDetail)"
      :title="selectedAuditDetail ? `审查日志详细记录 #${selectedAuditDetail.id}` : ''"
      size="lg"
      @update:model-value="(val) => !val && (selectedAuditDetail = null)"
    >
      <template #icon>
        <ShieldCheck class="w-4 h-4 text-purple-400 shrink-0" />
      </template>

      <template v-if="selectedAuditDetail">
        <div class="grid grid-cols-2 sm:grid-cols-3 gap-3 text-xs font-mono">
          <div
            v-for="field in detailFields"
            :key="field.label"
            class="bg-neutral-950 p-3 rounded-lg border border-border"
          >
            <span class="text-muted-foreground block text-[11px] mb-1">{{ field.label }}</span>
            <span
              v-if="field.badgeClass"
              class="px-2 py-0.5 rounded text-[10px] font-bold border inline-block"
              :class="field.badgeClass"
            >
              {{ field.value }}
            </span>
            <span v-else :class="field.valueClass || 'text-foreground'">{{ field.value }}</span>
          </div>
        </div>

        <div class="space-y-1.5">
          <span class="text-xs font-semibold text-foreground/90">变更记录详情与载荷</span>
          <div
            class="bg-neutral-950 p-4 rounded-lg border border-border font-mono text-xs text-foreground/90 break-all whitespace-pre-wrap select-text max-h-[280px] overflow-y-auto leading-relaxed"
          >
            {{ selectedAuditDetail.details || '(无附加详情)' }}
          </div>
        </div>
      </template>

      <template #footer>
        <Button variant="default" size="sm" @click="selectedAuditDetail = null">关闭</Button>
      </template>
    </Modal>
  </div>
</template>

<script setup lang="ts">
import { ref, shallowRef, computed, onMounted, onUnmounted } from 'vue'
import {
  RefreshCw,
  Search,
  ArrowUpDown,
  ShieldCheck,
  Trash2,
  Eye,
  ChevronLeft,
  ChevronRight,
} from 'lucide-vue-next'
import { clearAuditLogs, getAuditLogs } from '../../../api'
import Button from '../../../components/ui/Button.vue'
import Modal from '../../../components/ui/Modal.vue'
import Select, { type SelectOption } from '../../../components/ui/Select.vue'
import { runConfirmedAction } from '../../../composables/useConfirmedAction'
import { useDesktopMedia } from '../../../composables/useDesktopMedia'
import { getErrorMessage } from '../../../utils/error'
import { formatDateTime } from '../../../utils/format'
import { toast } from '../../../utils/toast'
import LogStreamShell, { type LogColumn } from './LogStreamShell.vue'

interface AuditLogEntry {
  id: number
  createdAt: string
  operator?: string
  clientIp?: string
  action: string
  target?: string
  status?: string
  details?: string
}

const COLUMNS: LogColumn[] = [
  '操作时间',
  '操作人',
  '来源 IP',
  '动作类型',
  '目标对象',
  { label: '状态', cls: 'text-center' },
  '变更摘要',
  { label: '操作', cls: 'text-center' },
]

const PAGE_SIZE_OPTIONS: SelectOption[] = [20, 50, 100].map((v) => ({
  label: `${v} 条/页`,
  value: v,
}))

const AUDIT_ACTION_OPTIONS: SelectOption[] = [
  ['', '全部操作'],
  ['AUTH_LOGIN', '用户登录 (AUTH_LOGIN)'],
  ['AUTH_LOGOUT', '用户登出 (AUTH_LOGOUT)'],
  ['USER_CREATE', '创建用户 (USER_CREATE)'],
  ['USER_UPDATE', '更新用户 (USER_UPDATE)'],
  ['USER_DELETE', '删除用户 (USER_DELETE)'],
  ['USER_RESET_TRAFFIC', '重置流量 (USER_RESET_TRAFFIC)'],
  ['INBOUND_CREATE', '创建入站 (INBOUND_CREATE)'],
  ['INBOUND_UPDATE', '更新入站 (INBOUND_UPDATE)'],
  ['INBOUND_DELETE', '删除入站 (INBOUND_DELETE)'],
  ['OUTBOUND_CREATE', '创建出站 (OUTBOUND_CREATE)'],
  ['OUTBOUND_UPDATE', '更新出站 (OUTBOUND_UPDATE)'],
  ['OUTBOUND_DELETE', '删除出站 (OUTBOUND_DELETE)'],
  ['ROUTING_RULE_CREATE', '创建路由 (ROUTING_RULE_CREATE)'],
  ['ROUTING_RULE_UPDATE', '更新路由 (ROUTING_RULE_UPDATE)'],
  ['ROUTING_RULE_DELETE', '删除路由 (ROUTING_RULE_DELETE)'],
  ['CONFIG_UPDATE', '配置保存 (CONFIG_UPDATE)'],
  ['CONFIG_RELOAD', '配置重载 (CONFIG_RELOAD)'],
  ['SETTING_UPDATE', '更新设置 (SETTING_UPDATE)'],
  ['LOG_CLEAR', '清空日志 (LOG_CLEAR)'],
  ['AUDIT_CLEAR', '清空审计 (AUDIT_CLEAR)'],
].map(([value, label]) => ({ value, label }))

const ACTION_BADGE_RULES: Array<[string, string]> = [
  ['AUTH_', 'bg-blue-500/10 text-blue-300 border-blue-500/30'],
  ['USER_', 'bg-amber-500/10 text-amber-300 border-amber-500/30'],
  ['INBOUND_', 'bg-cyan-500/10 text-cyan-300 border-cyan-500/30'],
  ['OUTBOUND_', 'bg-indigo-500/10 text-indigo-300 border-indigo-500/30'],
  ['ROUTING_', 'bg-emerald-500/10 text-emerald-300 border-emerald-500/30'],
  ['CONFIG_', 'bg-purple-500/10 text-purple-300 border-purple-500/30'],
  ['SETTING_', 'bg-purple-500/10 text-purple-300 border-purple-500/30'],
  ['LOG_', 'bg-rose-500/10 text-rose-300 border-rose-500/30'],
  ['AUDIT_', 'bg-rose-500/10 text-rose-300 border-rose-500/30'],
]

const loading = ref(false)
const clearing = ref(false)
const sortOrder = ref<'desc' | 'asc'>('desc')
const searchKeyword = ref('')
const selectedAction = ref('')
const auditPage = ref(1)
const auditPageSize = ref(50)
const auditTotal = ref(0)
const auditTotalPages = computed(() =>
  Math.max(1, Math.ceil(auditTotal.value / auditPageSize.value))
)
const selectedAuditDetail = ref<AuditLogEntry | null>(null)
const auditEntries = shallowRef<AuditLogEntry[]>([])

let currentRequestId = 0
let isUnmounted = false

const { isDesktop } = useDesktopMedia()

const displayedAuditLogs = computed(() =>
  sortOrder.value === 'asc' ? [...auditEntries.value].reverse() : auditEntries.value
)

const getStatusBadgeClass = (status?: string) =>
  status === 'SUCCESS'
    ? 'bg-emerald-500/10 text-emerald-400 border-emerald-500/25'
    : 'bg-rose-500/10 text-rose-400 border-rose-500/25'

const getAuditActionBadge = (action: string) => {
  const upper = (action || '').toUpperCase()
  return (
    ACTION_BADGE_RULES.find(([prefix]) => upper.startsWith(prefix))?.[1] ||
    'bg-neutral-800 text-neutral-300 border-neutral-700'
  )
}

const detailFields = computed(() => {
  const row = selectedAuditDetail.value
  if (!row) return []
  return [
    { label: '操作时间', value: formatDateTime(row.createdAt) },
    {
      label: '操作人员',
      value: row.operator || 'system',
      valueClass: 'text-purple-300 font-semibold',
    },
    { label: '客户端 IP', value: row.clientIp || '-' },
    { label: '动作标识', value: row.action, badgeClass: getAuditActionBadge(row.action) },
    { label: '目标对象', value: row.target || '-', valueClass: 'text-foreground font-medium' },
    {
      label: '执行状态',
      value: row.status || 'SUCCESS',
      badgeClass: getStatusBadgeClass(row.status),
    },
  ]
})

const fetchAuditLogs = async () => {
  const requestId = ++currentRequestId
  loading.value = true
  try {
    const res = await getAuditLogs({
      page: auditPage.value,
      pageSize: auditPageSize.value,
      ...(selectedAction.value ? { action: selectedAction.value } : {}),
      ...(searchKeyword.value ? { keyword: searchKeyword.value } : {}),
    })
    if (isUnmounted || requestId !== currentRequestId) return
    if (res) {
      auditEntries.value = res.items || []
      auditTotal.value = res.total || 0
    }
  } catch (err) {
    if (isUnmounted || requestId !== currentRequestId) return
    console.error('Failed to fetch audit logs', err)
    toast.error('获取审计日志失败：' + getErrorMessage(err))
  } finally {
    if (!isUnmounted && requestId === currentRequestId) loading.value = false
  }
}

const resetAndFetch = () => {
  auditPage.value = 1
  fetchAuditLogs()
}

const clearKeyword = () => {
  searchKeyword.value = ''
  resetAndFetch()
}

const changeAuditPage = (page: number) => {
  if (page < 1 || page > auditTotalPages.value) return
  auditPage.value = page
  fetchAuditLogs()
}

const handleClearAudit = () =>
  runConfirmedAction({
    title: '确认清空管理审查日志',
    message:
      '确定要清空所有管理员操作审查日志吗？清空后历史操作痕迹将不可恢复，且该清空操作本身将被记入新的审计条目。',
    confirmText: '确认清空',
    variant: 'destructive',
    loading: clearing,
    action: () => clearAuditLogs(),
    successMessage: '操作审查记录已清空',
    errorPrefix: '清空失败',
    onSuccess: async () => {
      auditPage.value = 1
      await fetchAuditLogs()
    },
  })

onMounted(() => fetchAuditLogs())
onUnmounted(() => {
  isUnmounted = true
  currentRequestId++
})
</script>
