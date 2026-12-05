<template>
  <div class="space-y-4">
    <!-- Header banner -->
    <div
      class="flex flex-col sm:flex-row items-start sm:items-center justify-between gap-3 pb-2 border-b border-border/60"
    >
      <div>
        <div class="flex items-center gap-2">
          <h1 class="text-lg font-semibold text-foreground tracking-tight">运行监控与仪表盘</h1>
          <Badge
            :variant="dashboard?.metrics?.xrayRunning ? 'default' : 'destructive'"
            class="text-[10px] font-mono flex items-center gap-1"
          >
            <span
              class="w-1.5 h-1.5 rounded-full"
              :class="
                dashboard?.metrics?.xrayRunning ? 'bg-emerald-400 animate-pulse' : 'bg-rose-400'
              "
            ></span>
            <span>Xray {{ dashboard?.metrics?.xrayRunning ? '运行中' : '已停止' }}</span>
          </Badge>
        </div>
        <p class="text-xs text-muted-foreground mt-0.5">
          实时系统资源负载、网络实时吞吐与 Xray 核心运行指标
        </p>
      </div>

      <div class="flex items-center gap-2">
        <Button
          variant="secondary"
          size="sm"
          :loading="refreshing"
          @click="refreshAll"
          title="刷新最新运行状态"
        >
          <RefreshCw class="w-3.5 h-3.5 mr-1" />
          <span>刷新</span>
        </Button>
      </div>
    </div>

    <!-- Reality 域名异常/临期告警横幅 -->
    <div
      v-if="realityAlertCount > 0"
      class="p-3 rounded-lg border text-xs flex flex-col sm:flex-row items-start sm:items-center justify-between gap-3"
      :class="
        realitySummary?.errorCount
          ? 'bg-rose-950/20 border-rose-800/40 text-rose-300'
          : 'bg-amber-950/20 border-amber-800/40 text-amber-300'
      "
    >
      <div class="flex items-center gap-2.5">
        <component
          :is="realitySummary?.errorCount ? AlertCircle : AlertTriangle"
          class="w-4 h-4 shrink-0"
          :class="realitySummary?.errorCount ? 'text-rose-400' : 'text-amber-400'"
        />
        <div>
          <p class="font-semibold text-xs">
            {{
              realitySummary?.errorCount
                ? 'REALITY 伪装域名存在异常风险'
                : 'REALITY 伪装域名临期或配置预警'
            }}
          </p>
          <p class="text-[11px] opacity-90 mt-0.5 font-mono">
            检测到 {{ realityAlertCount }} 个 REALITY 入站目标需关注，请及时检查并处理。
          </p>
        </div>
      </div>
      <router-link
        to="/inbounds"
        class="shrink-0 px-2.5 py-1 rounded-md font-mono text-xs transition-colors flex items-center gap-1 border"
        :class="
          realitySummary?.errorCount
            ? 'bg-rose-900/40 hover:bg-rose-900/60 text-rose-200 border-rose-700/50'
            : 'bg-amber-900/40 hover:bg-amber-900/60 text-amber-200 border-amber-700/50'
        "
      >
        <span>前往处理</span>
        <span>➔</span>
      </router-link>
    </div>

    <!-- Quick Stats 4 Grid Cards -->
    <div class="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-4 gap-3">
      <!-- CPU -->
      <div class="p-4 rounded-lg bg-card border border-border">
        <div class="flex items-center justify-between">
          <span class="text-xs font-medium text-muted-foreground">CPU 使用率</span>
          <Cpu class="w-4 h-4 text-cyan-400" />
        </div>
        <div class="mt-2.5 flex items-baseline gap-2">
          <span class="text-2xl font-mono font-bold text-foreground"
            >{{ dashboard?.metrics?.cpuUsagePercent?.toFixed(1) || 0 }}%</span
          >
        </div>
        <div class="mt-3 w-full bg-neutral-900 rounded-full h-1 overflow-hidden">
          <div
            class="bg-cyan-500 h-1 rounded-full transition-all duration-500"
            :style="{ width: `${Math.min(dashboard?.metrics?.cpuUsagePercent || 0, 100)}%` }"
          ></div>
        </div>
      </div>

      <!-- RAM -->
      <div class="p-4 rounded-lg bg-card border border-border">
        <div class="flex items-center justify-between">
          <span class="text-xs font-medium text-muted-foreground">内存占用</span>
          <Activity class="w-4 h-4 text-indigo-400" />
        </div>
        <div class="mt-2.5 flex items-baseline gap-2">
          <span class="text-2xl font-mono font-bold text-foreground"
            >{{ dashboard?.metrics?.memoryUsagePercent?.toFixed(1) || 0 }}%</span
          >
          <span class="text-[11px] text-muted-foreground font-mono truncate">
            {{ formatBytes(dashboard?.metrics?.memoryUsedBytes || 0) }} /
            {{ formatBytes(dashboard?.metrics?.memoryTotalBytes || 0) }}
          </span>
        </div>
        <div class="mt-3 w-full bg-neutral-900 rounded-full h-1 overflow-hidden">
          <div
            class="bg-indigo-500 h-1 rounded-full transition-all duration-500"
            :style="{ width: `${Math.min(dashboard?.metrics?.memoryUsagePercent || 0, 100)}%` }"
          ></div>
        </div>
      </div>

      <!-- Disk -->
      <div class="p-4 rounded-lg bg-card border border-border">
        <div class="flex items-center justify-between">
          <span class="text-xs font-medium text-muted-foreground">磁盘空间</span>
          <HardDrive class="w-4 h-4 text-amber-400" />
        </div>
        <div class="mt-2.5 flex items-baseline gap-2">
          <span class="text-2xl font-mono font-bold text-foreground"
            >{{ dashboard?.metrics?.diskUsagePercent?.toFixed(1) || 0 }}%</span
          >
          <span class="text-[11px] text-muted-foreground font-mono truncate">
            {{ formatBytes(dashboard?.metrics?.diskUsedBytes || 0) }} /
            {{ formatBytes(dashboard?.metrics?.diskTotalBytes || 0) }}
          </span>
        </div>
        <div class="mt-3 w-full bg-neutral-900 rounded-full h-1 overflow-hidden">
          <div
            class="bg-amber-500 h-1 rounded-full transition-all duration-500"
            :style="{ width: `${Math.min(dashboard?.metrics?.diskUsagePercent || 0, 100)}%` }"
          ></div>
        </div>
      </div>

      <!-- Active Users -->
      <div class="p-4 rounded-lg bg-card border border-border">
        <div class="flex items-center justify-between">
          <span class="text-xs font-medium text-muted-foreground">用户统计</span>
          <Users class="w-4 h-4 text-emerald-400" />
        </div>
        <div class="mt-2.5 flex items-baseline gap-2">
          <span class="text-2xl font-mono font-bold text-foreground">{{
            dashboard?.activeUsers || 0
          }}</span>
          <span class="text-[11px] text-muted-foreground font-mono"
            >/ {{ dashboard?.userCount || 0 }} 活跃中</span
          >
        </div>
        <div class="mt-3 text-[11px] text-muted-foreground font-mono">
          已配置节点:
          <span class="text-foreground font-semibold">{{ dashboard?.inbounds?.length || 0 }}</span>
          个
        </div>
      </div>
    </div>

    <!-- Cluster Nodes Health & Traffic Summary -->
    <div class="p-4 rounded-lg bg-card border border-border space-y-3">
      <div class="flex flex-wrap items-center justify-between gap-2">
        <div class="flex items-center gap-2 flex-wrap">
          <h2
            class="text-xs font-semibold text-foreground uppercase tracking-wider flex items-center gap-1.5"
          >
            <Globe class="w-3.5 h-3.5 text-cyan-400" />
            <span>集群节点健康与流量摘要</span>
          </h2>
          <Badge variant="outline" class="text-[10px] font-mono">
            共 {{ 1 + nodesList.length }} 个节点 · {{ onlineNodesCount }} 在线
          </Badge>
        </div>
        <router-link
          to="/nodes"
          class="text-[11px] text-cyan-400 hover:text-cyan-300 font-mono transition-colors"
        >
          管理全部节点 ➔
        </router-link>
      </div>

      <div class="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-3 xl:grid-cols-4 gap-2.5">
        <!-- Master Node (#0) -->
        <router-link
          to="/nodes/0"
          class="block p-3 rounded-md bg-neutral-900/60 border border-border/70 hover:border-cyan-500/40 hover:bg-neutral-900 transition-colors space-y-2"
        >
          <div class="flex items-center justify-between gap-2">
            <div class="flex items-center gap-1.5 min-w-0">
              <span
                class="w-2 h-2 rounded-full shrink-0"
                :class="dashboard?.metrics?.xrayRunning ? 'bg-emerald-400' : 'bg-rose-500'"
              />
              <span class="text-xs font-semibold text-foreground truncate">本机 Master</span>
              <span
                class="px-1 py-0.2 rounded text-[10px] font-mono bg-neutral-800 text-neutral-300 border border-border shrink-0"
              >
                #0
              </span>
            </div>
            <Badge
              :variant="dashboard?.metrics?.xrayRunning ? 'success' : 'destructive'"
              class="text-[10px] shrink-0"
            >
              {{ dashboard?.metrics?.xrayRunning ? '本机运行' : '核心停止' }}
            </Badge>
          </div>

          <div
            class="flex items-center justify-between text-[11px] font-mono text-muted-foreground"
          >
            <span>{{ masterInboundCount }} 条入站</span>
            <span class="truncate max-w-[120px]"
              >Xray {{ dashboard?.metrics?.xrayVersion || '-' }}</span
            >
          </div>

          <div class="space-y-1 font-mono text-[10px]">
            <div class="flex items-center justify-between text-neutral-300">
              <span>入站累计流量</span>
              <span>{{ formatBytes(masterTrafficUp + masterTrafficDown) }}</span>
            </div>
            <div class="text-muted-foreground flex items-center justify-between">
              <span>↑ {{ formatBytes(masterTrafficUp) }}</span>
              <span>↓ {{ formatBytes(masterTrafficDown) }}</span>
            </div>
          </div>
        </router-link>

        <!-- Remote Managed Nodes -->
        <router-link
          v-for="{ node, quota, syncBadge, desiredBadge } in nodeDisplayRows"
          :key="node.id"
          :to="`/nodes/${node.id}`"
          class="block p-3 rounded-md bg-neutral-900/60 border border-border/70 hover:border-cyan-500/40 hover:bg-neutral-900 transition-colors space-y-2"
        >
          <div class="flex items-center justify-between gap-2">
            <div class="flex items-center gap-1.5 min-w-0">
              <span
                class="w-2 h-2 rounded-full shrink-0"
                :class="node.online ? 'bg-emerald-400' : 'bg-neutral-500'"
              />
              <span class="text-xs font-semibold text-foreground truncate">{{ node.name }}</span>
              <span
                class="px-1 py-0.2 rounded text-[10px] font-mono bg-neutral-800 text-muted-foreground border border-border shrink-0"
              >
                #{{ node.id }}
              </span>
            </div>
            <Badge :variant="syncBadge.variant" class="text-[10px] shrink-0">
              {{ syncBadge.label }}
            </Badge>
          </div>

          <div
            class="flex items-center justify-between text-[11px] font-mono text-muted-foreground"
          >
            <span>{{ node.inboundCount ?? 0 }} 条入站</span>
            <span class="flex items-center gap-1">
              <span v-if="!node.enabled" class="text-rose-400">已停用</span>
              <span
                v-else-if="node.desiredState !== 'active'"
                :class="node.desiredState === 'circuit_broken' ? 'text-rose-400' : 'text-amber-400'"
              >
                {{ desiredBadge.label }}
              </span>
              <span v-else :class="node.online ? 'text-emerald-400' : 'text-neutral-500'">
                {{ node.online ? '在线' : '离线' }}
              </span>
            </span>
          </div>

          <div v-if="quota.hasLimit" class="space-y-1 font-mono text-[10px]">
            <div class="flex items-center justify-between gap-1 text-neutral-300">
              <span class="truncate">
                周期 {{ formatBytes(quota.usedBytes) }} /
                {{ formatBytes(quota.limitBytes) }}
              </span>
              <span :class="['font-semibold shrink-0', quota.textClass]">
                {{ quota.displayPct }}%
              </span>
            </div>
            <div class="w-full h-1.5 rounded-full bg-neutral-800 overflow-hidden">
              <div
                :class="['h-full rounded-full transition-all', quota.barClass]"
                :style="{ width: `${quota.barWidth}%` }"
              />
            </div>
          </div>
          <div v-else class="space-y-1 font-mono text-[10px]">
            <div class="flex items-center justify-between text-neutral-300">
              <span>周期已用</span>
              <span>{{ formatBytes(quota.usedBytes) }} · 不限</span>
            </div>
            <div class="text-muted-foreground flex items-center justify-between">
              <span>↑ {{ formatBytes(node.xrayUpBytes || 0) }}</span>
              <span>↓ {{ formatBytes(node.xrayDownBytes || 0) }}</span>
            </div>
          </div>
        </router-link>
      </div>
    </div>

    <!-- Network Bandwidth & Traffic Section -->
    <div class="grid grid-cols-1 lg:grid-cols-3 gap-4">
      <!-- Real-time Speed Card -->
      <div class="p-4 rounded-lg bg-card border border-border lg:col-span-2 space-y-4">
        <div class="flex items-center justify-between">
          <h2
            class="text-xs font-semibold text-foreground uppercase tracking-wider flex items-center gap-1.5"
          >
            <Zap class="w-3.5 h-3.5 text-cyan-400" />
            <span>实时网络速率与总吞吐量</span>
          </h2>
        </div>

        <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
          <div
            class="bg-neutral-900/60 border border-border/70 p-3 rounded-md flex items-center justify-between"
          >
            <div class="flex items-center gap-2.5">
              <div class="p-2 rounded bg-cyan-950/60 border border-cyan-800/40 text-cyan-400">
                <ArrowUpRight class="w-4 h-4" />
              </div>
              <div>
                <p class="text-[11px] text-muted-foreground font-medium">实时上行速率</p>
                <p class="text-lg font-mono font-bold text-foreground">
                  {{ formatSpeed(dashboard?.metrics?.netUpSpeedBps || 0) }}
                </p>
              </div>
            </div>
            <div class="text-right font-mono space-y-0.5">
              <div>
                <span class="text-[10px] text-muted-foreground">主机网卡累计：</span>
                <span class="text-xs text-foreground">{{
                  formatBytes(dashboard?.metrics?.netTotalSent ?? 0)
                }}</span>
              </div>
              <div>
                <span class="text-[10px] text-muted-foreground">现存入站累计：</span>
                <span class="text-xs text-cyan-400 font-semibold">{{
                  formatBytes(dashboard?.totalUp ?? 0)
                }}</span>
              </div>
            </div>
          </div>

          <div
            class="bg-neutral-900/60 border border-border/70 p-3 rounded-md flex items-center justify-between"
          >
            <div class="flex items-center gap-2.5">
              <div class="p-2 rounded bg-indigo-950/60 border border-indigo-800/40 text-indigo-400">
                <ArrowDownRight class="w-4 h-4" />
              </div>
              <div>
                <p class="text-[11px] text-muted-foreground font-medium">实时下行速率</p>
                <p class="text-lg font-mono font-bold text-foreground">
                  {{ formatSpeed(dashboard?.metrics?.netDownSpeedBps || 0) }}
                </p>
              </div>
            </div>
            <div class="text-right font-mono space-y-0.5">
              <div>
                <span class="text-[10px] text-muted-foreground">主机网卡累计：</span>
                <span class="text-xs text-foreground">{{
                  formatBytes(dashboard?.metrics?.netTotalRecv ?? 0)
                }}</span>
              </div>
              <div>
                <span class="text-[10px] text-muted-foreground">现存入站累计：</span>
                <span class="text-xs text-indigo-400 font-semibold">{{
                  formatBytes(dashboard?.totalDown ?? 0)
                }}</span>
              </div>
            </div>
          </div>
        </div>

        <!-- Inbound status table preview -->
        <div class="pt-2">
          <div class="flex items-center justify-between mb-2">
            <h3
              class="text-[11px] font-semibold text-muted-foreground uppercase tracking-wider font-mono"
            >
              入站节点概要
            </h3>
            <router-link
              to="/inbounds"
              class="text-[11px] text-brand-400 hover:text-brand-300 font-mono"
            >
              查看全部入站 ➔
            </router-link>
          </div>
          <div class="overflow-x-auto rounded-md border border-border bg-neutral-950">
            <table class="w-full text-left text-xs border-collapse min-w-[380px]">
              <thead
                class="text-muted-foreground bg-neutral-900 border-b border-border font-mono text-[11px]"
              >
                <tr>
                  <th class="py-2 px-3">标签 (Tag)</th>
                  <th class="py-2 px-3">端口</th>
                  <th class="py-2 px-3">协议</th>
                  <th class="py-2 px-3">状态</th>
                  <th class="py-2 px-3 text-right">总流量</th>
                </tr>
              </thead>
              <tbody class="divide-y divide-border/40 font-mono">
                <tr
                  v-for="inb in dashboard?.inbounds || []"
                  :key="inb.id"
                  class="hover:bg-muted/20 transition-colors"
                >
                  <td class="py-2 px-3 font-medium text-foreground">{{ inb.tag }}</td>
                  <td class="py-2 px-3 text-cyan-400">{{ inb.port }}</td>
                  <td class="py-2 px-3 uppercase text-muted-foreground">{{ inb.protocol }}</td>
                  <td class="py-2 px-3">
                    <span
                      class="px-1.5 py-0.5 rounded text-[10px] font-semibold bg-emerald-500/10 text-emerald-400 border border-emerald-500/20"
                    >
                      正常
                    </span>
                  </td>
                  <td class="py-2 px-3 text-right text-foreground">
                    {{ formatBytes(inb.upBytes + inb.downBytes) }}
                  </td>
                </tr>
                <tr v-if="!dashboard?.inbounds?.length">
                  <td colspan="5" class="py-4 text-center text-muted-foreground text-xs font-sans">
                    暂无入站节点
                  </td>
                </tr>
              </tbody>
            </table>
          </div>
        </div>
      </div>

      <!-- Service Info & Quick Ops -->
      <div class="p-4 rounded-lg bg-card border border-border space-y-4">
        <h2
          class="text-xs font-semibold text-foreground uppercase tracking-wider flex items-center gap-1.5"
        >
          <Server class="w-3.5 h-3.5 text-brand-400" />
          <span>服务与系统信息</span>
        </h2>

        <div class="space-y-2.5 text-xs font-mono">
          <div class="flex justify-between py-1.5 border-b border-border/50">
            <span class="text-muted-foreground">Xray 核心版本</span>
            <span class="text-foreground font-semibold">{{
              dashboard?.metrics?.xrayVersion || '未知'
            }}</span>
          </div>
          <div class="flex justify-between py-1.5 border-b border-border/50">
            <span class="text-muted-foreground">系统开机时长</span>
            <span class="text-foreground">{{
              formatUptime(dashboard?.metrics?.uptimeSeconds || 0)
            }}</span>
          </div>
          <div class="flex justify-between py-1.5 border-b border-border/50">
            <span class="text-muted-foreground">服务子状态</span>
            <span class="text-foreground">{{ dashboard?.service?.subState || 'running' }}</span>
          </div>
        </div>

        <div class="pt-2">
          <h3
            class="text-[11px] font-semibold text-muted-foreground uppercase tracking-wider mb-2 font-mono"
          >
            快捷运维指令
          </h3>
          <Button
            variant="secondary"
            size="sm"
            class="w-full justify-center"
            :loading="restarting"
            @click="restartXray"
          >
            <RefreshCw v-if="!restarting" class="w-3.5 h-3.5 mr-1.5" />
            <span>{{ restarting ? '正在平滑重启...' : '平滑重启 Xray 核心' }}</span>
          </Button>
        </div>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { ref, computed, onMounted, onUnmounted, onActivated, onDeactivated } from 'vue'

defineOptions({ name: 'DashboardView' })
import {
  Cpu,
  Activity,
  HardDrive,
  Users,
  Zap,
  ArrowUpRight,
  ArrowDownRight,
  Server,
  RefreshCw,
  AlertTriangle,
  AlertCircle,
  Globe,
} from 'lucide-vue-next'
import Button from '../components/ui/Button.vue'
import Badge from '../components/ui/Badge.vue'
import { toast } from '../utils/toast'
import { confirmDialog } from '../utils/confirm'
import { formatBytes } from '../utils/format'
import api from '../api'
import { getRealityStatus, type RealitySummaryStatus } from '../api/reality'
import { getNodeSyncStatus, type NodeItem } from '../api/nodes'
import { useActiveNode } from '../composables/useActiveNode'
import { useMasterDashboard } from '../composables/useMasterDashboard'
import { getDesiredStateBadge, getNodeQuotaStats } from './nodes/composables/useNodes'

const { nodesList, loadNodes, refreshNodesNow, startListPolling, stopListPolling } = useActiveNode()
const {
  masterDashboard: dashboard,
  masterLoading: refreshing,
  masterInboundCount,
  masterUpBytes: masterTrafficUp,
  masterDownBytes: masterTrafficDown,
  fetchMasterDashboard,
} = useMasterDashboard()

const REALITY_REFRESH_INTERVAL_MS = 60_000

const restarting = ref(false)
const realitySummary = ref<RealitySummaryStatus | null>(null)
let timer: ReturnType<typeof setInterval> | null = null
let dashboardPollInFlight = false
let lastRealityFetchAt = 0
let isUnmounted = false
let isDeactivated = false
let pollingActive = false

const onlineNodesCount = computed(() => {
  const masterOnline = dashboard.value?.metrics?.xrayRunning ? 1 : 0
  const remoteOnline = nodesList.value.filter((n) => n.online).length
  return masterOnline + remoteOnline
})

const getSyncBadge = (node: NodeItem) => {
  const status = getNodeSyncStatus(node)
  if (status === 'error') return { label: '同步失败', variant: 'destructive' as const }
  if (status === 'synced') return { label: '已同步', variant: 'success' as const }
  return { label: '待同步', variant: 'warning' as const }
}

const nodeDisplayRows = computed(() =>
  nodesList.value.map((node) => ({
    node,
    quota: getNodeQuotaStats(node),
    syncBadge: getSyncBadge(node),
    desiredBadge: getDesiredStateBadge(node.desiredState),
  }))
)

const realityAlertCount = computed(() => {
  if (!realitySummary.value) return 0
  return (realitySummary.value.errorCount || 0) + (realitySummary.value.warningCount || 0)
})

const fetchRealityAlerts = async () => {
  try {
    const rawRes: any = await getRealityStatus()
    if (isUnmounted) return
    lastRealityFetchAt = Date.now()
    realitySummary.value =
      rawRes?.data && typeof rawRes.data === 'object' && rawRes.data.totalChecked !== undefined
        ? rawRes.data
        : rawRes
  } catch {
    // 静默降级
  }
}

const fetchData = async (options?: {
  includeReality?: boolean
  showLoading?: boolean
  force?: boolean
}) => {
  const includeReality = options?.includeReality ?? true
  const showLoading = options?.showLoading ?? true
  const force = Boolean(options?.force)
  await Promise.all([
    fetchMasterDashboard({
      silent: !showLoading,
      force,
      onError: (err) => {
        if (!isUnmounted) {
          console.error(err)
        }
      },
    }),
    includeReality ? fetchRealityAlerts() : Promise.resolve(),
  ])
}

const refreshAll = async () => {
  api.invalidateCache('/dashboard')
  api.invalidateCache('/inbounds/reality-status')
  api.invalidateCache('/admin/nodes')
  await Promise.all([
    fetchData({ includeReality: true, showLoading: true, force: true }),
    refreshNodesNow(),
  ])
}

const pollDashboard = async (forceReality = false) => {
  if (dashboardPollInFlight || refreshing.value) return
  dashboardPollInFlight = true
  try {
    const shouldRefreshReality =
      forceReality || Date.now() - lastRealityFetchAt >= REALITY_REFRESH_INTERVAL_MS
    await fetchData({ includeReality: shouldRefreshReality, showLoading: false })
  } finally {
    dashboardPollInFlight = false
  }
}

const restartXray = async () => {
  const confirmed = await confirmDialog({
    title: '重启 Xray 核心',
    message: '确认全量重启 Xray 核心进程吗？（重启耗时约 1 秒）',
    confirmText: '确认重启',
    variant: 'warning',
  })
  if (!confirmed) return
  restarting.value = true
  try {
    await api.post('/service/restart')
    await fetchData()
    toast.success('Xray 核心已重启')
  } catch (err: any) {
    toast.error('重启失败：' + err)
  } finally {
    restarting.value = false
  }
}

const formatSpeed = (bps: number) => {
  return formatBytes(bps) + '/s'
}

const formatUptime = (seconds: number) => {
  const days = Math.floor(seconds / 86400)
  const hours = Math.floor((seconds % 86400) / 3600)
  const mins = Math.floor((seconds % 3600) / 60)
  if (days > 0) return `${days}天 ${hours}小时 ${mins}分`
  return `${hours}小时 ${mins}分`
}

const handleVisibilityChange = () => {
  if (isDeactivated || isUnmounted) return
  if (document.hidden) {
    if (timer) {
      clearInterval(timer)
      timer = null
    }
  } else {
    void pollDashboard(false)
    if (!timer) {
      timer = setInterval(() => {
        void pollDashboard(false)
      }, 4000)
    }
  }
}

const startDashboardPolling = () => {
  if (pollingActive) return
  pollingActive = true
  startListPolling()
  if (!timer && !document.hidden) {
    timer = setInterval(() => {
      void pollDashboard(false)
    }, 4000)
  }
  document.addEventListener('visibilitychange', handleVisibilityChange)
}

const stopDashboardPolling = () => {
  if (!pollingActive) return
  pollingActive = false
  stopListPolling()
  if (timer) {
    clearInterval(timer)
    timer = null
  }
  document.removeEventListener('visibilitychange', handleVisibilityChange)
}

onMounted(() => {
  void loadNodes()
  startDashboardPolling()
  void fetchData({ includeReality: true, showLoading: !dashboard.value })
})

onActivated(() => {
  if (!isDeactivated) return
  isDeactivated = false
  startDashboardPolling()
  void pollDashboard(false)
})

onDeactivated(() => {
  isDeactivated = true
  stopDashboardPolling()
})

onUnmounted(() => {
  isUnmounted = true
  stopDashboardPolling()
})
</script>
