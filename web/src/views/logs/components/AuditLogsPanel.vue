<template>
  <div class="space-y-3">
    <!-- Filters & Action Controls Bar -->
    <div
      class="p-3 rounded-lg bg-card border border-border flex flex-col xl:flex-row items-stretch xl:items-center justify-between gap-2.5"
    >
      <!-- Search Input -->
      <div
        class="flex items-center gap-2 flex-1 bg-neutral-950 px-2.5 py-1.5 rounded-md border border-border focus-within:ring-1 focus-within:ring-ring transition-colors"
      >
        <Search class="w-3.5 h-3.5 text-muted-foreground shrink-0" />
        <input
          v-model="searchKeyword"
          type="text"
          placeholder="搜索审计记录 (操作人、目标对象、动作或详情)..."
          class="w-full bg-transparent text-foreground focus:outline-none placeholder:text-muted-foreground font-mono text-xs"
          @keyup.enter="handleKeywordSearch"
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

      <!-- Filter Selectors & Actions -->
      <div class="flex flex-wrap items-center gap-2 shrink-0">
        <!-- Action Category Filter -->
        <div
          class="flex items-center gap-1.5 bg-neutral-950 px-2.5 py-1.5 rounded-md border border-border text-xs"
        >
          <ShieldCheck class="w-3.5 h-3.5 text-purple-400 shrink-0" />
          <span class="text-muted-foreground shrink-0">动作:</span>
          <select
            v-model="selectedAction"
            aria-label="筛选审计动作类型"
            class="bg-transparent text-foreground font-mono font-medium focus:outline-none cursor-pointer pr-2 text-xs max-w-[160px] truncate"
            @change="handleFilterChange"
          >
            <option
              v-for="opt in auditActionOptions"
              :key="opt.value"
              :value="opt.value"
              class="bg-neutral-900 text-foreground"
            >
              {{ opt.label }}
            </option>
          </select>
        </div>

        <!-- PageSize Selector -->
        <select
          v-model.number="auditPageSize"
          aria-label="选择每页条数"
          class="bg-neutral-950 text-foreground px-2.5 py-1.5 rounded-md border border-border text-xs font-mono focus:outline-none focus:ring-1 focus:ring-ring cursor-pointer"
          @change="handleFilterChange"
        >
          <option :value="20">20 条/页</option>
          <option :value="50">50 条/页</option>
          <option :value="100">100 条/页</option>
        </select>

        <!-- Sort Order (Desc / Asc) -->
        <button
          type="button"
          class="px-2.5 py-1.5 rounded-md text-xs border transition-all flex items-center gap-1.5 font-mono"
          :class="
            sortOrder === 'desc'
              ? 'bg-indigo-500/15 text-indigo-300 border-indigo-500/30 font-semibold'
              : 'bg-neutral-950 text-muted-foreground border-border hover:text-foreground'
          "
          :title="
            sortOrder === 'desc' ? '当前：最新记录在顶端 (倒序)' : '当前：旧记录在顶端 (正序)'
          "
          @click="toggleSortOrder"
        >
          <ArrowUpDown class="w-3.5 h-3.5" />
          <span>{{ sortOrder === 'desc' ? '最新在顶' : '正序排列' }}</span>
        </button>

        <!-- Refresh Button -->
        <button
          type="button"
          aria-label="刷新审计日志"
          :disabled="loading"
          class="p-1.5 rounded-md bg-neutral-950 hover:bg-neutral-900 text-muted-foreground hover:text-foreground border border-border transition-colors disabled:opacity-50"
          title="刷新审计日志"
          @click="fetchAuditLogs"
        >
          <RefreshCw class="w-3.5 h-3.5" :class="{ 'animate-spin': loading }" />
        </button>

        <!-- Clear Audit Button -->
        <button
          type="button"
          class="px-2.5 py-1.5 rounded-md bg-rose-500/10 hover:bg-rose-500/20 text-rose-400 border border-rose-500/30 transition-all flex items-center gap-1 text-xs font-semibold"
          title="清空审计记录"
          @click="showClearModal = true"
        >
          <Trash2 class="w-3.5 h-3.5" />
          <span>清空审计</span>
        </button>
      </div>
    </div>

    <!-- Desktop Audit Table (Single-Mount Responsive) -->
    <div v-if="isDesktop" class="rounded-lg border border-border overflow-hidden bg-neutral-950">
      <div
        class="px-4 py-2.5 bg-neutral-900 border-b border-border flex items-center justify-between text-xs"
      >
        <div class="flex items-center gap-2 font-mono text-foreground font-semibold">
          <span class="w-2 h-2 rounded-full bg-purple-400"></span>
          <span>管理审查日志 (共 {{ auditTotal }} 条记录)</span>
        </div>
        <div class="text-muted-foreground font-mono text-[11px]">
          全量运维变更跟踪 (SQLite WAL 存储)
        </div>
      </div>

      <div class="overflow-x-auto max-h-[620px] overflow-y-auto">
        <table class="w-full text-left text-[13px] border-collapse font-sans">
          <thead
            class="text-muted-foreground bg-neutral-900 border-b border-border sticky top-0 z-10 text-xs font-semibold uppercase tracking-wider"
          >
            <tr>
              <th class="py-3 px-4">操作时间</th>
              <th class="py-3 px-4">操作人</th>
              <th class="py-3 px-4">来源 IP</th>
              <th class="py-3 px-4">动作类型</th>
              <th class="py-3 px-4">目标对象</th>
              <th class="py-3 px-4 text-center">状态</th>
              <th class="py-3 px-4">变更摘要</th>
              <th class="py-3 px-4 text-center">操作</th>
            </tr>
          </thead>
          <tbody class="divide-y divide-border/50 font-mono text-xs">
            <tr
              v-for="row in displayedAuditLogs"
              :key="row.id"
              class="hover:bg-neutral-900/60 transition-colors"
            >
              <!-- Time -->
              <td class="py-3 px-4 text-muted-foreground whitespace-nowrap">
                {{ formatAuditTime(row.createdAt) }}
              </td>

              <!-- Operator -->
              <td class="py-3 px-4 whitespace-nowrap">
                <span
                  class="px-2 py-0.5 rounded bg-neutral-900 text-purple-300 border border-purple-500/20 font-semibold text-[11px]"
                >
                  {{ row.operator || 'system' }}
                </span>
              </td>

              <!-- IP -->
              <td class="py-3 px-4 text-foreground/85 whitespace-nowrap">
                {{ row.clientIp || '-' }}
              </td>

              <!-- Action -->
              <td class="py-3 px-4 whitespace-nowrap">
                <span
                  class="px-2 py-0.5 rounded-md text-[11px] font-bold border"
                  :class="getAuditActionBadge(row.action)"
                >
                  {{ row.action }}
                </span>
              </td>

              <!-- Target -->
              <td
                class="py-3 px-4 text-foreground font-medium whitespace-nowrap max-w-[150px] truncate"
                :title="row.target"
              >
                {{ row.target || '-' }}
              </td>

              <!-- Status -->
              <td class="py-3 px-4 text-center whitespace-nowrap">
                <span
                  class="px-2 py-0.5 rounded text-[10px] font-semibold"
                  :class="
                    row.status === 'SUCCESS'
                      ? 'bg-emerald-500/10 text-emerald-400 border border-emerald-500/20'
                      : 'bg-rose-500/10 text-rose-400 border border-rose-500/20'
                  "
                >
                  {{ row.status || 'SUCCESS' }}
                </span>
              </td>

              <!-- Details Preview -->
              <td
                class="py-3 px-4 text-foreground/80 font-sans text-xs max-w-[280px] truncate"
                :title="row.details"
              >
                {{ row.details || '-' }}
              </td>

              <!-- Action / Detail Button -->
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

            <tr v-if="!displayedAuditLogs.length">
              <td colspan="8" class="text-center py-16 text-muted-foreground font-sans text-xs">
                {{ loading ? '正在加载管理审查日志...' : '暂无匹配的管理审查日志' }}
              </td>
            </tr>
          </tbody>
        </table>
      </div>

      <!-- Audit Pagination Bar -->
      <div
        class="px-4 py-3 bg-neutral-900/70 border-t border-border flex items-center justify-between text-xs font-mono"
      >
        <div class="text-muted-foreground">
          共 {{ auditTotal }} 条记录，当前第 {{ auditPage }} / {{ auditTotalPages }} 页
        </div>
        <div class="flex items-center gap-2">
          <button
            type="button"
            :disabled="auditPage <= 1 || loading"
            class="px-3 py-1.5 rounded-md border border-border bg-neutral-900 text-foreground/85 hover:text-foreground disabled:opacity-40 disabled:cursor-not-allowed transition-all flex items-center gap-1"
            @click="changeAuditPage(auditPage - 1)"
          >
            <ChevronLeft class="w-3.5 h-3.5" />
            <span>上一页</span>
          </button>
          <button
            type="button"
            :disabled="auditPage >= auditTotalPages || loading"
            class="px-3 py-1.5 rounded-md border border-border bg-neutral-900 text-foreground/85 hover:text-foreground disabled:opacity-40 disabled:cursor-not-allowed transition-all flex items-center gap-1"
            @click="changeAuditPage(auditPage + 1)"
          >
            <span>下一页</span>
            <ChevronRight class="w-3.5 h-3.5" />
          </button>
        </div>
      </div>
    </div>

    <!-- Mobile Audit Log Stream (Single-Mount Responsive) -->
    <div v-else class="space-y-2">
      <div
        v-for="row in displayedAuditLogs"
        :key="row.id"
        class="p-3 rounded-lg bg-card border border-border space-y-2 text-xs"
      >
        <div class="flex items-center justify-between text-[11px] font-mono">
          <span class="text-muted-foreground">{{ formatAuditTime(row.createdAt) }}</span>
          <span
            class="px-2 py-0.5 rounded text-[10px] font-bold"
            :class="
              row.status === 'SUCCESS'
                ? 'bg-emerald-500/15 text-emerald-400 border border-emerald-500/30'
                : 'bg-rose-500/15 text-rose-400 border border-rose-500/30'
            "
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
          <span class="font-semibold text-foreground">{{ row.target || '-' }}</span>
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

      <div
        v-if="!displayedAuditLogs.length"
        class="text-center py-12 text-muted-foreground font-sans text-xs rounded-lg bg-card border border-border"
      >
        {{ loading ? '正在加载管理审查日志...' : '暂无匹配的管理审查日志' }}
      </div>

      <!-- Mobile Pagination -->
      <div
        v-if="displayedAuditLogs.length"
        class="flex items-center justify-between p-3 rounded-lg bg-card border border-border text-xs font-mono"
      >
        <span class="text-muted-foreground">{{ auditPage }} / {{ auditTotalPages }} 页</span>
        <div class="flex items-center gap-2">
          <button
            type="button"
            :disabled="auditPage <= 1 || loading"
            class="px-2.5 py-1 rounded-md border border-border bg-neutral-900 text-foreground disabled:opacity-40"
            @click="changeAuditPage(auditPage - 1)"
          >
            上页
          </button>
          <button
            type="button"
            :disabled="auditPage >= auditTotalPages || loading"
            class="px-2.5 py-1 rounded-md border border-border bg-neutral-900 text-foreground disabled:opacity-40"
            @click="changeAuditPage(auditPage + 1)"
          >
            下页
          </button>
        </div>
      </div>
    </div>

    <!-- Clear Confirmation Modal -->
    <div
      v-if="showClearModal"
      role="dialog"
      aria-modal="true"
      :aria-labelledby="clearModalTitleId"
      class="fixed inset-0 z-50 bg-black/75 flex items-center justify-center p-4 animate-fade-in"
      @click.self="!clearing && (showClearModal = false)"
    >
      <div class="w-full max-w-md p-5 rounded-lg border border-border bg-card shadow-2xl space-y-4">
        <div class="flex items-center gap-3 text-rose-400">
          <div class="p-2 rounded-md bg-rose-500/10 border border-rose-500/20">
            <AlertTriangle class="w-5 h-5" />
          </div>
          <div>
            <h3 :id="clearModalTitleId" class="text-sm font-bold text-foreground">
              确认清空管理审查日志
            </h3>
            <p class="text-xs text-muted-foreground mt-0.5">高危维护操作，请谨慎确认</p>
          </div>
        </div>

        <div
          class="bg-rose-950/20 p-3 rounded-md border border-rose-800/40 text-xs text-rose-300 leading-relaxed font-sans"
        >
          <p>
            确定要清空所有管理员操作审查日志吗？清空后历史操作痕迹将不可恢复，且该清空操作本身将被记入新的审计条目。
          </p>
        </div>

        <div
          class="flex items-center justify-end gap-2.5 pt-2 border-t border-border pb-[max(0.25rem,env(safe-area-inset-bottom))]"
        >
          <button
            type="button"
            :disabled="clearing"
            class="px-3.5 py-1.5 rounded-md text-xs font-semibold text-muted-foreground hover:text-foreground bg-neutral-900 border border-border transition-colors"
            @click="showClearModal = false"
          >
            取消
          </button>
          <button
            type="button"
            :disabled="clearing"
            class="px-3.5 py-1.5 rounded-md text-xs font-semibold text-white bg-rose-600 hover:bg-rose-500 transition-all flex items-center gap-1.5 disabled:opacity-50"
            @click="handleClearConfirm"
          >
            <RefreshCw v-if="clearing" class="w-3.5 h-3.5 animate-spin" />
            <Trash2 v-else class="w-3.5 h-3.5" />
            <span>{{ clearing ? '正在清空...' : '确认清空' }}</span>
          </button>
        </div>
      </div>
    </div>

    <!-- Audit Log Detail Modal -->
    <div
      v-if="selectedAuditDetail"
      role="dialog"
      aria-modal="true"
      :aria-labelledby="detailModalTitleId"
      class="fixed inset-0 z-50 bg-black/75 flex items-center justify-center p-4 animate-fade-in"
      @click.self="selectedAuditDetail = null"
    >
      <div
        class="w-full max-w-2xl p-5 rounded-lg border border-border bg-card shadow-2xl space-y-4 max-h-[90vh] flex flex-col"
      >
        <div class="flex items-center justify-between pb-2 border-b border-border">
          <div class="flex items-center gap-2">
            <ShieldCheck class="w-4 h-4 text-purple-400" />
            <h3 :id="detailModalTitleId" class="text-sm font-bold text-foreground">
              审查日志详细记录 #{{ selectedAuditDetail.id }}
            </h3>
          </div>
          <button
            type="button"
            aria-label="关闭"
            class="p-1 rounded-md text-muted-foreground hover:text-foreground hover:bg-neutral-800 transition-colors"
            @click="selectedAuditDetail = null"
          >
            <X class="w-4 h-4" />
          </button>
        </div>

        <div class="space-y-4 overflow-y-auto pr-1">
          <!-- Key Fields Grid -->
          <div class="grid grid-cols-2 sm:grid-cols-3 gap-3 text-xs font-mono">
            <div class="bg-neutral-950 p-3 rounded-lg border border-border">
              <span class="text-muted-foreground block text-[11px] mb-1">操作时间</span>
              <span class="text-foreground">{{
                formatAuditTime(selectedAuditDetail.createdAt)
              }}</span>
            </div>
            <div class="bg-neutral-950 p-3 rounded-lg border border-border">
              <span class="text-muted-foreground block text-[11px] mb-1">操作人员</span>
              <span class="text-purple-300 font-semibold">{{
                selectedAuditDetail.operator || 'system'
              }}</span>
            </div>
            <div class="bg-neutral-950 p-3 rounded-lg border border-border">
              <span class="text-muted-foreground block text-[11px] mb-1">客户端 IP</span>
              <span class="text-foreground">{{ selectedAuditDetail.clientIp || '-' }}</span>
            </div>
            <div class="bg-neutral-950 p-3 rounded-lg border border-border">
              <span class="text-muted-foreground block text-[11px] mb-1">动作标识</span>
              <span
                class="px-2 py-0.5 rounded text-[10px] font-bold border inline-block"
                :class="getAuditActionBadge(selectedAuditDetail.action)"
              >
                {{ selectedAuditDetail.action }}
              </span>
            </div>
            <div class="bg-neutral-950 p-3 rounded-lg border border-border">
              <span class="text-muted-foreground block text-[11px] mb-1">目标对象</span>
              <span class="text-foreground font-medium">{{
                selectedAuditDetail.target || '-'
              }}</span>
            </div>
            <div class="bg-neutral-950 p-3 rounded-lg border border-border">
              <span class="text-muted-foreground block text-[11px] mb-1">执行状态</span>
              <span
                class="px-2 py-0.5 rounded text-[10px] font-bold inline-block"
                :class="
                  selectedAuditDetail.status === 'SUCCESS'
                    ? 'bg-emerald-500/15 text-emerald-400 border border-emerald-500/30'
                    : 'bg-rose-500/15 text-rose-400 border border-rose-500/30'
                "
              >
                {{ selectedAuditDetail.status || 'SUCCESS' }}
              </span>
            </div>
          </div>

          <!-- Full Details Payload -->
          <div class="space-y-1.5">
            <span class="text-xs font-semibold text-foreground/90">变更记录详情与载荷</span>
            <div
              class="bg-neutral-950 p-4 rounded-lg border border-border font-mono text-xs text-foreground/90 break-all whitespace-pre-wrap select-text max-h-[280px] overflow-y-auto leading-relaxed"
            >
              {{ selectedAuditDetail.details || '(无附加详情)' }}
            </div>
          </div>
        </div>

        <div
          class="pt-3 border-t border-border flex justify-end pb-[max(0.25rem,env(safe-area-inset-bottom))]"
        >
          <button
            type="button"
            class="px-4 py-1.5 rounded-md text-xs font-semibold text-white bg-indigo-600 hover:bg-indigo-500 transition-colors"
            @click="selectedAuditDetail = null"
          >
            关闭
          </button>
        </div>
      </div>
    </div>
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
  X,
  AlertTriangle,
} from 'lucide-vue-next'
import api from '../../../api'
import { toast } from '../../../utils/toast'
import { nextUid } from '../../../utils/uid'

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

const clearModalTitleId = nextUid('audit-clear-modal')
const detailModalTitleId = nextUid('audit-detail-modal')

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

const showClearModal = ref(false)
const selectedAuditDetail = ref<AuditLogEntry | null>(null)
const auditEntries = shallowRef<AuditLogEntry[]>([])

let currentRequestId = 0
let isUnmounted = false

const DESKTOP_MEDIA_QUERY = '(min-width: 768px)'
const isDesktop = ref(
  typeof window !== 'undefined' && typeof window.matchMedia === 'function'
    ? window.matchMedia(DESKTOP_MEDIA_QUERY).matches
    : true
)
let mediaQueryList: MediaQueryList | null = null

const handleMediaChange = (e: MediaQueryListEvent) => {
  isDesktop.value = e.matches
}

const auditActionOptions = [
  { label: '全部操作', value: '' },
  { label: '用户登录 (AUTH_LOGIN)', value: 'AUTH_LOGIN' },
  { label: '用户登出 (AUTH_LOGOUT)', value: 'AUTH_LOGOUT' },
  { label: '创建用户 (USER_CREATE)', value: 'USER_CREATE' },
  { label: '更新用户 (USER_UPDATE)', value: 'USER_UPDATE' },
  { label: '删除用户 (USER_DELETE)', value: 'USER_DELETE' },
  { label: '重置流量 (USER_RESET_TRAFFIC)', value: 'USER_RESET_TRAFFIC' },
  { label: '创建入站 (INBOUND_CREATE)', value: 'INBOUND_CREATE' },
  { label: '更新入站 (INBOUND_UPDATE)', value: 'INBOUND_UPDATE' },
  { label: '删除入站 (INBOUND_DELETE)', value: 'INBOUND_DELETE' },
  { label: '创建出站 (OUTBOUND_CREATE)', value: 'OUTBOUND_CREATE' },
  { label: '更新出站 (OUTBOUND_UPDATE)', value: 'OUTBOUND_UPDATE' },
  { label: '删除出站 (OUTBOUND_DELETE)', value: 'OUTBOUND_DELETE' },
  { label: '创建路由 (ROUTING_RULE_CREATE)', value: 'ROUTING_RULE_CREATE' },
  { label: '更新路由 (ROUTING_RULE_UPDATE)', value: 'ROUTING_RULE_UPDATE' },
  { label: '删除路由 (ROUTING_RULE_DELETE)', value: 'ROUTING_RULE_DELETE' },
  { label: '配置保存 (CONFIG_UPDATE)', value: 'CONFIG_UPDATE' },
  { label: '配置重载 (CONFIG_RELOAD)', value: 'CONFIG_RELOAD' },
  { label: '更新设置 (SETTING_UPDATE)', value: 'SETTING_UPDATE' },
  { label: '清空日志 (LOG_CLEAR)', value: 'LOG_CLEAR' },
  { label: '清空审计 (AUDIT_CLEAR)', value: 'AUDIT_CLEAR' },
]

const displayedAuditLogs = computed(() => {
  const list = auditEntries.value
  return sortOrder.value === 'asc' ? [...list].reverse() : list
})

const toggleSortOrder = () => {
  sortOrder.value = sortOrder.value === 'desc' ? 'asc' : 'desc'
}

const fetchAuditLogs = async () => {
  const requestId = ++currentRequestId
  loading.value = true
  try {
    const params = new URLSearchParams()
    params.append('page', auditPage.value.toString())
    params.append('pageSize', auditPageSize.value.toString())
    if (selectedAction.value) {
      params.append('action', selectedAction.value)
    }
    if (searchKeyword.value) {
      params.append('keyword', searchKeyword.value)
    }

    const res: any = await api.get(`/audit-logs?${params.toString()}`)
    if (isUnmounted || requestId !== currentRequestId) return
    if (res) {
      auditEntries.value = res.items || []
      auditTotal.value = res.total || 0
    }
  } catch (err: any) {
    if (isUnmounted || requestId !== currentRequestId) return
    console.error('Failed to fetch audit logs', err)
    toast.error('获取审计日志失败：' + (err?.message || err))
  } finally {
    if (!isUnmounted && requestId === currentRequestId) {
      loading.value = false
    }
  }
}

const handleFilterChange = () => {
  auditPage.value = 1
  fetchAuditLogs()
}

const clearKeyword = () => {
  searchKeyword.value = ''
  auditPage.value = 1
  fetchAuditLogs()
}

const handleKeywordSearch = () => {
  auditPage.value = 1
  fetchAuditLogs()
}

const changeAuditPage = (page: number) => {
  if (page < 1 || page > auditTotalPages.value) return
  auditPage.value = page
  fetchAuditLogs()
}

const handleClearConfirm = async () => {
  clearing.value = true
  try {
    await api.delete('/audit-logs')
    toast.success('操作审查记录已清空')
    showClearModal.value = false
    auditPage.value = 1
    await fetchAuditLogs()
  } catch (err: any) {
    toast.error('清空失败：' + (err?.message || err))
  } finally {
    clearing.value = false
  }
}

const getAuditActionBadge = (action: string) => {
  const a = (action || '').toUpperCase()
  if (a.startsWith('AUTH_')) return 'bg-blue-500/10 text-blue-300 border-blue-500/30'
  if (a.startsWith('USER_')) return 'bg-amber-500/10 text-amber-300 border-amber-500/30'
  if (a.startsWith('INBOUND_')) return 'bg-cyan-500/10 text-cyan-300 border-cyan-500/30'
  if (a.startsWith('OUTBOUND_')) return 'bg-indigo-500/10 text-indigo-300 border-indigo-500/30'
  if (a.startsWith('ROUTING_')) return 'bg-emerald-500/10 text-emerald-300 border-emerald-500/30'
  if (a.startsWith('CONFIG_') || a.startsWith('SETTING_'))
    return 'bg-purple-500/10 text-purple-300 border-purple-500/30'
  if (a.startsWith('LOG_') || a.startsWith('AUDIT_'))
    return 'bg-rose-500/10 text-rose-300 border-rose-500/30'
  return 'bg-neutral-800 text-neutral-300 border-neutral-700'
}

const formatAuditTime = (timeStr: string) => {
  if (!timeStr) return '-'
  try {
    const d = new Date(timeStr)
    if (Number.isNaN(d.getTime())) return timeStr
    return d.toLocaleString('zh-CN', {
      hour12: false,
      year: 'numeric',
      month: '2-digit',
      day: '2-digit',
      hour: '2-digit',
      minute: '2-digit',
      second: '2-digit',
    })
  } catch {
    return timeStr
  }
}

onMounted(() => {
  if (typeof window !== 'undefined' && typeof window.matchMedia === 'function') {
    mediaQueryList = window.matchMedia(DESKTOP_MEDIA_QUERY)
    isDesktop.value = mediaQueryList.matches
    if (typeof mediaQueryList.addEventListener === 'function') {
      mediaQueryList.addEventListener('change', handleMediaChange)
    } else if (typeof (mediaQueryList as any).addListener === 'function') {
      ;(mediaQueryList as any).addListener(handleMediaChange)
    }
  }
  fetchAuditLogs()
})

onUnmounted(() => {
  isUnmounted = true
  currentRequestId++
  if (mediaQueryList) {
    if (typeof mediaQueryList.removeEventListener === 'function') {
      mediaQueryList.removeEventListener('change', handleMediaChange)
    } else if (typeof (mediaQueryList as any).removeListener === 'function') {
      ;(mediaQueryList as any).removeListener(handleMediaChange)
    }
    mediaQueryList = null
  }
})
</script>
