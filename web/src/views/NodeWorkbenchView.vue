<template>
  <div class="space-y-4">
    <!-- Top Workbench Header -->
    <div class="rounded-lg border border-border bg-card p-3.5 sm:p-4 space-y-3">
      <div class="flex flex-col lg:flex-row lg:items-center justify-between gap-3">
        <!-- Breadcrumb + Quick Node Switcher -->
        <div class="flex flex-wrap items-center gap-2 min-w-0">
          <button
            type="button"
            class="inline-flex items-center gap-1.5 px-2.5 h-8 rounded-md border border-border bg-neutral-950 text-xs font-mono text-muted-foreground hover:text-foreground hover:bg-muted/40 transition-colors shrink-0"
            @click="goBackToNodes"
          >
            <ArrowLeft class="w-3.5 h-3.5" />
            <span>节点列表</span>
          </button>

          <span class="text-muted-foreground/60 text-xs font-mono select-none">/</span>

          <div class="flex items-center gap-2 min-w-0">
            <label :for="nodeSwitcherId" class="sr-only">快速切换工作台节点</label>
            <select
              :id="nodeSwitcherId"
              :value="switcherValue"
              class="h-8 max-w-[260px] sm:max-w-[320px] bg-neutral-950 border border-border text-foreground text-xs rounded-md px-2.5 font-mono focus:outline-none focus:ring-1 focus:ring-ring"
              @change="onNodeSwitch"
            >
              <option value="0">#0 — 本机 Master (主控)</option>
              <option v-for="n in nodesList" :key="n.id" :value="String(n.id)">
                #{{ n.id }} — {{ n.name }}{{ n.region ? ` (${n.region})` : ''
                }}{{ n.online ? '' : ' [离线]' }}
              </option>
              <option v-if="!hasSwitcherMatch && rawRouteId" :value="switcherValue" disabled>
                #{{ rawRouteId }} — 未知节点
              </option>
            </select>
          </div>

          <!-- Status / Sync Badges -->
          <div v-if="isMaster" class="flex items-center gap-1.5 flex-wrap">
            <Badge :variant="masterStatusBadge.variant" :dot="true" class="text-[10px]">
              {{ masterStatusBadge.label }}
            </Badge>
            <Badge variant="outline" class="text-[10px]"> Xray {{ masterXrayVersion }} </Badge>
            <Badge variant="success" class="text-[10px]">本地直管</Badge>
          </div>

          <div v-else-if="currentNode" class="flex items-center gap-1.5 flex-wrap">
            <Badge
              :variant="currentNode.online ? 'success' : 'secondary'"
              :dot="true"
              class="text-[10px]"
              :title="
                currentNode.lastSeenAt ? formatDateTime(currentNode.lastSeenAt) : '尚未收到心跳'
              "
            >
              {{ currentNode.online ? '在线' : '离线' }} ·
              {{ formatLastSeen(currentNode.lastSeenAt) }}
            </Badge>
            <Badge
              :variant="getDesiredStateBadge(currentNode.desiredState).variant"
              class="text-[10px]"
            >
              {{ getDesiredStateBadge(currentNode.desiredState).label }}
            </Badge>
            <Badge
              v-if="getAutoStateReasonBadge(currentNode.autoStateReason)"
              :variant="getAutoStateReasonBadge(currentNode.autoStateReason)!.variant"
              class="text-[10px]"
            >
              {{ getAutoStateReasonBadge(currentNode.autoStateReason)!.label }}
            </Badge>
            <Badge v-if="!currentNode.enabled" variant="secondary" class="text-[10px]">
              已停用
            </Badge>
            <Badge
              v-if="remoteSyncStatus === 'error'"
              variant="destructive"
              :dot="true"
              class="text-[10px]"
              :title="currentNode.lastSyncError || '配置同步失败'"
            >
              同步失败
            </Badge>
            <Badge
              v-else-if="remoteSyncStatus === 'synced'"
              variant="success"
              :dot="true"
              class="text-[10px]"
            >
              已同步
            </Badge>
            <Badge
              v-else
              variant="warning"
              :dot="true"
              dot-color="bg-amber-400 animate-pulse"
              class="text-[10px]"
            >
              待同步
            </Badge>
          </div>
        </div>

        <!-- Quick Actions -->
        <div class="flex flex-wrap items-center gap-1.5 shrink-0">
          <Button
            variant="secondary"
            size="sm"
            class="h-8 px-2.5 text-xs"
            :loading="headerRefreshing"
            @click="handleHeaderRefresh"
          >
            <RefreshCw class="w-3.5 h-3.5 mr-1.5" />
            <span>刷新</span>
          </Button>

          <!-- Master Quick Actions -->
          <template v-if="isMaster">
            <Button
              variant="outline"
              size="sm"
              class="h-8 px-2.5 text-xs"
              :loading="restartingCore"
              @click="handleRestartMasterCore"
            >
              <RotateCw class="w-3.5 h-3.5 mr-1.5 text-amber-400" />
              <span>重启本机核心</span>
            </Button>
          </template>

          <!-- Remote Node Quick Actions -->
          <template v-else-if="currentNode">
            <Button
              v-if="currentNode.desiredState === 'active'"
              variant="outline"
              size="sm"
              class="h-8 px-2.5 text-xs"
              :loading="togglingDrain"
              @click="handleToggleDrain"
            >
              <PauseCircle class="w-3.5 h-3.5 mr-1.5 text-amber-400" />
              <span>摘流排空</span>
            </Button>
            <Button
              v-else
              variant="outline"
              size="sm"
              class="h-8 px-2.5 text-xs"
              :loading="togglingDrain"
              @click="handleToggleDrain"
            >
              <PlayCircle class="w-3.5 h-3.5 mr-1.5 text-emerald-400" />
              <span>恢复活跃</span>
            </Button>

            <Button
              variant="outline"
              size="sm"
              class="h-8 px-2.5 text-xs"
              @click="openInstallScriptModal"
            >
              <Terminal class="w-3.5 h-3.5 mr-1.5 text-cyan-400" />
              <span>安装脚本 / Token</span>
            </Button>

            <Button variant="outline" size="sm" class="h-8 px-2.5 text-xs" @click="openEditDrawer">
              <Pencil class="w-3.5 h-3.5 mr-1.5" />
              <span>编辑</span>
            </Button>

            <Button
              variant="ghost"
              size="sm"
              class="h-8 px-2.5 text-xs text-rose-400 hover:text-rose-300 hover:bg-rose-500/10"
              @click="openDeleteNodeModal"
            >
              <Trash2 class="w-3.5 h-3.5 mr-1.5" />
              <span>删除</span>
            </Button>
          </template>
        </div>
      </div>

      <!-- Node Subtitle Metadata -->
      <div
        v-if="isMaster"
        class="text-[11px] font-mono text-muted-foreground flex flex-wrap items-center gap-x-3 gap-y-1 pt-1 border-t border-border/50"
      >
        <span>本机主控节点 (ID #0)</span>
        <span>·</span>
        <span>入站：{{ masterInboundCount }} 条</span>
        <span>·</span>
        <span>服务状态：{{ masterSubState }}</span>
      </div>
      <div
        v-else-if="currentNode"
        class="text-[11px] font-mono text-muted-foreground flex flex-wrap items-center gap-x-3 gap-y-1 pt-1 border-t border-border/50"
      >
        <span>接入地址：{{ currentNode.host }}</span>
        <span v-if="currentNode.region">· 地区：{{ currentNode.region }}</span>
        <span>· Agent {{ currentNode.agentVersion || '-' }}</span>
        <span>· Xray {{ currentNode.xrayVersion || '-' }}</span>
        <span v-if="currentNode.remark" class="truncate max-w-md" :title="currentNode.remark">
          · {{ currentNode.remark }}
        </span>
      </div>
    </div>

    <!-- Invalid Route ID Empty State -->
    <div
      v-if="!isValidRouteId"
      class="rounded-lg border border-border bg-card p-10 text-center space-y-3"
    >
      <AlertTriangle class="w-8 h-8 text-amber-400 mx-auto" />
      <div class="space-y-1">
        <h2 class="text-sm font-semibold text-foreground">节点标识无效</h2>
        <p class="text-xs text-muted-foreground font-mono">
          路由参数「{{ rawRouteId || '-' }}」不是合法的节点 ID（仅支持 0 或正整数）
        </p>
      </div>
      <div class="pt-1">
        <Button variant="secondary" size="sm" @click="goBackToNodes">
          <ArrowLeft class="w-3.5 h-3.5 mr-1.5" />
          <span>返回节点列表</span>
        </Button>
      </div>
    </div>

    <!-- Remote Node Loading State -->
    <div
      v-else-if="isRemote && !currentNode && (!nodesInitialized || nodesLoading)"
      class="rounded-lg border border-border bg-card p-10 text-center space-y-2.5"
    >
      <RefreshCw class="w-6 h-6 text-muted-foreground animate-spin mx-auto" />
      <p class="text-xs font-mono text-muted-foreground">
        正在加载节点 #{{ parsedNodeId }} 信息...
      </p>
    </div>

    <!-- Remote Node Not Found State -->
    <div
      v-else-if="isRemote && !currentNode"
      class="rounded-lg border border-border bg-card p-10 text-center space-y-3"
    >
      <Server class="w-8 h-8 text-neutral-500 mx-auto" />
      <div class="space-y-1">
        <h2 class="text-sm font-semibold text-foreground">未找到对应托管节点</h2>
        <p class="text-xs text-muted-foreground font-mono">
          节点 ID #{{ parsedNodeId }} 不存在，可能已被删除或尚未注册
        </p>
      </div>
      <div class="pt-1 flex items-center justify-center gap-2">
        <Button variant="secondary" size="sm" @click="goBackToNodes">
          <ArrowLeft class="w-3.5 h-3.5 mr-1.5" />
          <span>返回节点列表</span>
        </Button>
        <Button variant="outline" size="sm" @click="router.push('/nodes/0')">
          <span>前往本机 Master (#0)</span>
        </Button>
      </div>
    </div>

    <!-- Main Workbench Body (Tabs + Active Panel) -->
    <template v-else>
      <!-- 7-Tab Navigation Bar -->
      <div
        role="tablist"
        aria-label="节点工作台功能分区"
        class="flex items-center gap-1 overflow-x-auto border-b border-border pb-px"
      >
        <button
          v-for="tab in workbenchTabs"
          :key="tab.key"
          type="button"
          role="tab"
          :aria-selected="activeTab === tab.key"
          :class="[
            'inline-flex items-center gap-1.5 px-3 py-2 text-xs font-medium whitespace-nowrap border-b-2 transition-colors shrink-0',
            activeTab === tab.key
              ? 'border-foreground text-foreground bg-muted/25 rounded-t-md'
              : 'border-transparent text-muted-foreground hover:text-foreground hover:bg-muted/15 rounded-t-md',
          ]"
          @click="switchTab(tab.key)"
        >
          <component :is="tab.icon" class="w-3.5 h-3.5 shrink-0" />
          <span>{{ tab.label }}</span>
          <span
            v-if="tab.key === 'inbounds'"
            class="px-1.5 py-0 rounded bg-muted text-[10px] font-mono text-muted-foreground"
          >
            {{ isMaster ? masterInboundCount : (currentNode?.inboundCount ?? 0) }}
          </span>
        </button>
      </div>

      <!-- Tab 1: Overview & Ops -->
      <div v-if="activeTab === 'overview'" class="space-y-4">
        <!-- Master (ID 0) Overview -->
        <template v-if="isMaster">
          <!-- Master KPI Grid -->
          <div class="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-4 gap-3">
            <div class="rounded-lg border border-border bg-card p-4 space-y-2">
              <div
                class="flex items-center justify-between text-[11px] font-mono text-muted-foreground"
              >
                <span>本机核心状态</span>
                <Server class="w-3.5 h-3.5 text-emerald-400" />
              </div>
              <div class="flex items-center gap-2">
                <Badge :variant="masterStatusBadge.variant" :dot="true">
                  {{ masterStatusBadge.label }}
                </Badge>
                <span class="text-[11px] font-mono text-muted-foreground">{{
                  masterSubState
                }}</span>
              </div>
              <div class="text-[11px] font-mono text-muted-foreground">
                Xray {{ masterXrayVersion }}
              </div>
            </div>

            <div class="rounded-lg border border-border bg-card p-4 space-y-2">
              <div
                class="flex items-center justify-between text-[11px] font-mono text-muted-foreground"
              >
                <span>本机 CPU / 内存</span>
                <Cpu class="w-3.5 h-3.5 text-cyan-400" />
              </div>
              <div class="text-base font-semibold font-mono text-foreground">
                {{ masterCpuPercent.toFixed(1) }}%
                <span class="text-xs font-normal text-muted-foreground">CPU</span>
                <span class="mx-1.5 text-muted-foreground/50">/</span>
                {{ masterMemPercent.toFixed(1) }}%
                <span class="text-xs font-normal text-muted-foreground">MEM</span>
              </div>
              <div class="text-[11px] font-mono text-muted-foreground truncate">
                内存：{{ formatBytes(masterMemUsedBytes) }} / {{ formatBytes(masterMemTotalBytes) }}
              </div>
            </div>

            <div class="rounded-lg border border-border bg-card p-4 space-y-2">
              <div
                class="flex items-center justify-between text-[11px] font-mono text-muted-foreground"
              >
                <span>本机入站网关</span>
                <Layers class="w-3.5 h-3.5 text-cyan-400" />
              </div>
              <div class="flex items-baseline justify-between gap-2">
                <span class="text-xl font-semibold font-mono text-foreground">
                  {{ masterInboundCount }}
                </span>
                <button
                  type="button"
                  class="text-[11px] font-mono text-cyan-400 hover:text-cyan-300 transition-colors"
                  @click="switchTab('inbounds')"
                >
                  管理入站 →
                </button>
              </div>
              <div class="text-[11px] font-mono text-muted-foreground">
                ↑ {{ formatBytes(masterUpBytes) }} / ↓ {{ formatBytes(masterDownBytes) }}
              </div>
            </div>

            <div class="rounded-lg border border-border bg-card p-4 space-y-2">
              <div
                class="flex items-center justify-between text-[11px] font-mono text-muted-foreground"
              >
                <span>系统运行时长</span>
                <Activity class="w-3.5 h-3.5 text-indigo-400" />
              </div>
              <div class="text-base font-semibold font-mono text-foreground">
                {{ formatUptime(masterUptimeSeconds) }}
              </div>
              <div class="text-[11px] font-mono text-muted-foreground">
                磁盘占用：{{ masterDiskPercent.toFixed(1) }}%
              </div>
            </div>
          </div>

          <!-- Master Operations Cards -->
          <div class="grid grid-cols-1 lg:grid-cols-2 gap-4">
            <!-- Local Core Ops -->
            <div class="rounded-lg border border-border bg-card p-4 space-y-3">
              <div class="flex items-center justify-between gap-2">
                <div class="font-semibold text-xs text-foreground flex items-center gap-1.5">
                  <RotateCw class="w-3.5 h-3.5 text-amber-400" />
                  <span>本机 Xray 核心控制</span>
                </div>
                <Badge variant="outline" class="text-[10px]">Master #0</Badge>
              </div>
              <p class="text-[11px] text-muted-foreground leading-relaxed">
                本机 Master 节点的入站、出站、路由与 DNS
                变更会自动编译并热重载。如遇底层端口占用或核心异常，可手动触发一次全量平滑重启。
              </p>
              <div class="pt-1 flex flex-wrap items-center gap-2">
                <Button
                  variant="secondary"
                  size="sm"
                  :loading="restartingCore"
                  @click="handleRestartMasterCore"
                >
                  <RotateCw class="w-3.5 h-3.5 mr-1.5 text-amber-400" />
                  <span>{{ restartingCore ? '正在重启核心...' : '平滑重启本机 Xray 核心' }}</span>
                </Button>
                <Button variant="outline" size="sm" @click="switchTab('config')">
                  <FileCode2 class="w-3.5 h-3.5 mr-1.5" />
                  <span>查看配置与快照</span>
                </Button>
              </div>
            </div>

            <!-- Local GeoData Entry -> /settings -->
            <div class="rounded-lg border border-border bg-card p-4 space-y-3">
              <div class="flex items-center justify-between gap-2">
                <div class="font-semibold text-xs text-foreground flex items-center gap-1.5">
                  <Database class="w-3.5 h-3.5 text-cyan-400" />
                  <span>本机 GeoData 规则库维护</span>
                </div>
                <Badge variant="outline" class="text-[10px]">系统设置</Badge>
              </div>
              <p class="text-[11px] text-muted-foreground leading-relaxed">
                本机 Master 的 geoip.dat / geosite.dat
                路径配置与在线更新维护统一收口于「系统与审计」设置页的核心解耦配置区。
              </p>
              <div class="pt-1 flex flex-wrap items-center gap-2">
                <Button variant="secondary" size="sm" @click="router.push('/settings')">
                  <Settings class="w-3.5 h-3.5 mr-1.5 text-cyan-400" />
                  <span>前往系统设置维护 GeoData</span>
                </Button>
              </div>
            </div>
          </div>
        </template>

        <!-- Remote Node (ID > 0) Overview -->
        <template v-else-if="currentNode">
          <!-- Basic Info + Sync & Load Grid -->
          <div class="grid grid-cols-1 lg:grid-cols-2 gap-4">
            <!-- Card 1: Node Basic Info & Online Heartbeat -->
            <div class="rounded-lg border border-border bg-card p-4 space-y-3">
              <div class="flex items-center justify-between gap-2">
                <span class="text-xs font-semibold text-foreground flex items-center gap-1.5">
                  <Server class="w-3.5 h-3.5 text-cyan-400" />
                  <span>节点信息与在线心跳 (180s 口径)</span>
                </span>
                <Badge
                  :variant="currentNode.online ? 'success' : 'secondary'"
                  :dot="true"
                  class="text-[10px]"
                >
                  {{ currentNode.online ? '在线' : '离线' }} ·
                  {{ formatLastSeen(currentNode.lastSeenAt) }}
                </Badge>
              </div>

              <div class="flex items-center gap-1.5 flex-wrap">
                <Badge
                  :variant="currentNode.directSubEnabled === false ? 'warning' : 'success'"
                  class="text-[10px]"
                >
                  {{ currentNode.directSubEnabled === false ? '仅中转落地' : '直连开放' }}
                </Badge>
                <Badge
                  :variant="getDesiredStateBadge(currentNode.desiredState).variant"
                  class="text-[10px]"
                >
                  {{ getDesiredStateBadge(currentNode.desiredState).label }}
                </Badge>
                <Badge v-if="!currentNode.enabled" variant="secondary" class="text-[10px]">
                  已停用
                </Badge>
                <Badge
                  v-if="getAutoStateReasonBadge(currentNode.autoStateReason)"
                  :variant="getAutoStateReasonBadge(currentNode.autoStateReason)!.variant"
                  class="text-[10px]"
                >
                  {{ getAutoStateReasonBadge(currentNode.autoStateReason)!.label }}
                </Badge>
              </div>

              <div class="grid grid-cols-1 sm:grid-cols-2 gap-2 font-mono text-[11px]">
                <div class="p-2.5 rounded-md bg-neutral-950 border border-border/70">
                  <div class="text-[10px] text-muted-foreground">节点名称 / ID</div>
                  <div class="text-foreground mt-0.5 truncate" :title="currentNode.name">
                    {{ currentNode.name }} (#{{ currentNode.id }})
                  </div>
                </div>
                <div class="p-2.5 rounded-md bg-neutral-950 border border-border/70">
                  <div class="text-[10px] text-muted-foreground">公网 Host / 地区</div>
                  <div class="text-foreground mt-0.5 truncate" :title="currentNode.host">
                    {{ currentNode.host }}{{ currentNode.region ? ` · ${currentNode.region}` : '' }}
                  </div>
                </div>
                <div class="p-2.5 rounded-md bg-neutral-950 border border-border/70">
                  <div class="text-[10px] text-muted-foreground">Agent / Xray 版本</div>
                  <div class="text-foreground mt-0.5 truncate">
                    {{ currentNode.agentVersion || '-' }} / {{ currentNode.xrayVersion || '-' }}
                  </div>
                </div>
                <div class="p-2.5 rounded-md bg-neutral-950 border border-border/70">
                  <div class="text-[10px] text-muted-foreground">最近心跳上报</div>
                  <div class="text-foreground mt-0.5 truncate">
                    {{
                      currentNode.lastSeenAt ? formatDateTime(currentNode.lastSeenAt) : '从未上报'
                    }}
                  </div>
                </div>
              </div>

              <div
                v-if="currentNode.remark"
                class="text-[11px] text-muted-foreground font-mono pt-0.5"
              >
                备注：{{ currentNode.remark }}
              </div>
            </div>

            <!-- Card 2: Config Sync & CPU/Memory Load -->
            <div class="rounded-lg border border-border bg-card p-4 space-y-3">
              <div class="flex items-center justify-between gap-2">
                <span class="text-xs font-semibold text-foreground flex items-center gap-1.5">
                  <Cpu class="w-3.5 h-3.5 text-indigo-400" />
                  <span>系统负载与配置同步</span>
                </span>
                <Badge
                  v-if="remoteSyncStatus === 'error'"
                  variant="destructive"
                  :dot="true"
                  class="text-[10px]"
                >
                  同步失败
                </Badge>
                <Badge
                  v-else-if="remoteSyncStatus === 'synced'"
                  variant="success"
                  :dot="true"
                  class="text-[10px]"
                >
                  已同步
                </Badge>
                <Badge
                  v-else
                  variant="warning"
                  :dot="true"
                  dot-color="bg-amber-400 animate-pulse"
                  class="text-[10px]"
                >
                  待同步
                </Badge>
              </div>

              <!-- CPU / MEM Progress -->
              <div class="grid grid-cols-2 gap-3 font-mono text-[11px]">
                <div class="p-2.5 rounded-md bg-neutral-950 border border-border/70 space-y-1.5">
                  <div class="flex items-center justify-between">
                    <span class="text-[10px] text-muted-foreground">CPU 负载</span>
                    <span class="text-foreground font-semibold">
                      {{ (currentNode.cpuPercent || 0).toFixed(1) }}%
                    </span>
                  </div>
                  <div class="w-full h-1.5 rounded-full bg-neutral-800 overflow-hidden">
                    <div
                      class="h-full rounded-full bg-cyan-500 transition-all"
                      :style="{
                        width: `${Math.min(100, Math.max(0, currentNode.cpuPercent || 0))}%`,
                      }"
                    />
                  </div>
                </div>
                <div class="p-2.5 rounded-md bg-neutral-950 border border-border/70 space-y-1.5">
                  <div class="flex items-center justify-between">
                    <span class="text-[10px] text-muted-foreground">内存占用</span>
                    <span class="text-foreground font-semibold">
                      {{ (currentNode.memPercent || 0).toFixed(1) }}%
                    </span>
                  </div>
                  <div class="w-full h-1.5 rounded-full bg-neutral-800 overflow-hidden">
                    <div
                      class="h-full rounded-full bg-indigo-500 transition-all"
                      :style="{
                        width: `${Math.min(100, Math.max(0, currentNode.memPercent || 0))}%`,
                      }"
                    />
                  </div>
                </div>
              </div>

              <!-- Config Hashes & Custom Config Summary -->
              <div class="font-mono text-[11px] text-muted-foreground space-y-1">
                <div class="flex flex-wrap items-center gap-x-4 gap-y-1">
                  <span>
                    期望 Hash：<span class="text-foreground">{{
                      formatShortHash(currentNode.expectedConfigHash)
                    }}</span>
                  </span>
                  <span>
                    当前 Hash：<span class="text-foreground">{{
                      formatShortHash(currentNode.lastConfigHash)
                    }}</span>
                  </span>
                </div>
                <div class="flex items-center gap-1.5 flex-wrap pt-1">
                  <button
                    type="button"
                    class="inline-flex items-center gap-1 px-2 py-0.5 rounded border border-cyan-500/25 bg-cyan-500/10 text-cyan-300 hover:bg-cyan-500/20 text-[10px] font-mono transition-colors"
                    @click="switchTab('inbounds')"
                  >
                    <Layers class="w-3 h-3" />
                    <span>{{ currentNode.inboundCount ?? 0 }} 条关联入站</span>
                  </button>
                  <Badge
                    v-if="currentNode.hasCustomOutbounds"
                    variant="outline"
                    class="text-[10px] px-1.5 py-0 border-cyan-500/30 text-cyan-300 bg-cyan-500/5"
                  >
                    独立出站
                  </Badge>
                  <Badge
                    v-if="currentNode.hasCustomRouting"
                    variant="outline"
                    class="text-[10px] px-1.5 py-0 border-violet-500/30 text-violet-300 bg-violet-500/5"
                  >
                    独立路由
                  </Badge>
                  <Badge
                    v-if="currentNode.hasCustomDNS"
                    variant="outline"
                    class="text-[10px] px-1.5 py-0 border-amber-500/30 text-amber-300 bg-amber-500/5"
                  >
                    独立DNS
                  </Badge>
                </div>
              </div>

              <div
                v-if="currentNode.lastSyncError"
                class="p-2.5 rounded-md bg-rose-500/10 border border-rose-500/20 text-rose-300 font-mono text-[10px] break-all flex items-start gap-1.5"
              >
                <AlertTriangle class="w-3.5 h-3.5 text-rose-400 shrink-0 mt-0.5" />
                <span>{{ currentNode.lastSyncError }}</span>
              </div>
            </div>
          </div>

          <!-- Card 3: Cycle Traffic Quota & Operations -->
          <div class="rounded-lg border border-border bg-card p-4 space-y-3">
            <div class="flex items-center justify-between gap-2 flex-wrap">
              <div class="font-semibold text-xs text-foreground flex items-center gap-1.5">
                <Activity class="w-3.5 h-3.5 text-cyan-400" />
                <span>周期流量与配额监控</span>
              </div>
              <span class="text-[11px] font-mono text-muted-foreground">
                计费口径：{{ currentNode.trafficCountMode || 'both' }} · 系数
                {{ currentNode.trafficMultiplier > 0 ? currentNode.trafficMultiplier : 1 }}x ·
                {{
                  currentNode.billingResetDay > 0
                    ? `每月 ${currentNode.billingResetDay} 日重置`
                    : '手动重置'
                }}
              </span>
            </div>

            <div v-if="remoteQuotaStats?.hasLimit" class="space-y-1.5 font-mono">
              <div class="flex items-center justify-between text-[11px]">
                <span class="text-foreground">
                  周期已用 {{ formatBytes(remoteQuotaStats.usedBytes) }} /
                  {{ formatBytes(remoteQuotaStats.limitBytes) }}
                </span>
                <span :class="['font-semibold', remoteQuotaStats.textClass]">
                  {{ remoteQuotaStats.displayPct }}%
                </span>
              </div>
              <div class="w-full h-2 rounded-full bg-neutral-800 overflow-hidden">
                <div
                  :class="['h-full rounded-full transition-all', remoteQuotaStats.barClass]"
                  :style="{ width: `${remoteQuotaStats.barWidth}%` }"
                />
              </div>
              <div class="text-[10px] text-muted-foreground">
                预警 {{ currentNode.warnThresholdPct || 80 }}% / 摘流
                {{ currentNode.drainThresholdPct || 90 }}% / 熔断
                {{ currentNode.breakThresholdPct || 95 }}%
              </div>
            </div>
            <div v-else class="text-[11px] font-mono text-muted-foreground">
              本周期已计费流量：
              <span class="text-foreground font-semibold">{{
                formatBytes(remoteQuotaStats?.usedBytes || 0)
              }}</span>
              （未配置月上限）
            </div>

            <!-- Xray vs Physical NIC Comparison -->
            <div class="grid grid-cols-1 sm:grid-cols-2 gap-2.5 font-mono text-[11px]">
              <div class="p-2.5 rounded-md bg-neutral-950 border border-border/70 space-y-1">
                <div class="text-[10px] text-muted-foreground">本周期 Xray 精确统计</div>
                <div class="text-foreground">
                  ↑ {{ formatBytes(currentNode.cycleXrayUpBytes || 0) }} / ↓
                  {{ formatBytes(currentNode.cycleXrayDownBytes || 0) }}
                </div>
                <div class="text-[10px] text-muted-foreground">
                  历史累计：↑ {{ formatBytes(currentNode.xrayUpBytes || 0) }} / ↓
                  {{ formatBytes(currentNode.xrayDownBytes || 0) }}
                </div>
              </div>
              <div class="p-2.5 rounded-md bg-neutral-950 border border-border/70 space-y-1">
                <div class="text-[10px] text-muted-foreground">本周期物理网卡 (NIC) 统计</div>
                <div class="text-foreground">
                  ↑ {{ formatBytes(currentNode.cycleNicUpBytes || 0) }} / ↓
                  {{ formatBytes(currentNode.cycleNicDownBytes || 0) }}
                </div>
                <div class="text-[10px] text-muted-foreground">
                  历史累计：↑ {{ formatBytes(currentNode.nicUpBytes || 0) }} / ↓
                  {{ formatBytes(currentNode.nicDownBytes || 0) }}
                </div>
              </div>
            </div>

            <!-- Offline Physical NIC Accounting Note -->
            <div
              class="p-2.5 rounded-md bg-amber-500/5 border border-amber-500/20 text-amber-200/90 text-[11px] leading-relaxed"
            >
              <span class="font-semibold text-amber-300">离线流量口径说明：</span>
              当节点离线或 Xray gRPC 统计短暂不可用期间，Agent
              会使用物理网卡增量作为兜底统计口径（可能包含宿主机非 Xray
              外部流量）；恢复上线并重连后自动切回 Xray 精确统计口径。
            </div>

            <!-- Traffic & State Quick Actions -->
            <div class="pt-2 border-t border-border/60 flex flex-wrap items-center gap-2">
              <Button
                variant="secondary"
                size="sm"
                :loading="resettingId === currentNode.id"
                @click="handleResetCurrentTraffic"
              >
                <RotateCw class="w-3.5 h-3.5 mr-1.5 text-emerald-400" />
                <span>重置周期流量</span>
              </Button>

              <Button
                v-if="currentNode.desiredState === 'active'"
                variant="outline"
                size="sm"
                :loading="togglingDrain"
                @click="handleToggleDrain"
              >
                <PauseCircle class="w-3.5 h-3.5 mr-1.5 text-amber-400" />
                <span>摘流排空 (draining)</span>
              </Button>
              <Button
                v-else
                variant="outline"
                size="sm"
                :loading="togglingDrain"
                @click="handleToggleDrain"
              >
                <PlayCircle class="w-3.5 h-3.5 mr-1.5 text-emerald-400" />
                <span>恢复活跃 (active)</span>
              </Button>

              <Button variant="outline" size="sm" @click="toggleNodeEnabled(currentNode)">
                <span>{{ currentNode.enabled ? '停用节点' : '启用节点' }}</span>
              </Button>
            </div>
          </div>

          <!-- Remote GeoData & Deployment Cards -->
          <div class="grid grid-cols-1 lg:grid-cols-2 gap-4">
            <!-- Card 4: Remote GeoData Update -->
            <div class="rounded-lg border border-border bg-card p-4 space-y-3">
              <div class="flex flex-col sm:flex-row sm:items-center justify-between gap-2.5">
                <div class="space-y-0.5">
                  <div class="font-semibold text-xs text-foreground flex items-center gap-1.5">
                    <Database class="w-3.5 h-3.5 text-cyan-400" />
                    <span>远端 GeoData 规则库更新</span>
                  </div>
                  <p class="text-[11px] text-muted-foreground font-mono">
                    向该节点按需下发最新 geoip.dat / geosite.dat，校验体积并在重载失败时自动回滚。
                  </p>
                </div>
                <Button
                  variant="default"
                  size="sm"
                  :loading="geoUpdating"
                  :disabled="geoUpdating"
                  class="shrink-0"
                  @click="triggerRemoteGeoUpdate"
                >
                  <RotateCw class="w-3.5 h-3.5 mr-1.5" :class="{ 'animate-spin': geoUpdating }" />
                  <span>{{ geoUpdating ? '节点更新中...' : '下发 GeoData 更新' }}</span>
                </Button>
              </div>

              <div
                v-if="geoUpdating"
                class="p-2.5 bg-neutral-950 rounded-md border border-sky-500/30 text-sky-300 text-[11px] font-mono flex items-center gap-2"
              >
                <span class="w-1.5 h-1.5 rounded-full bg-sky-400 animate-ping shrink-0" />
                <span>
                  <template v-if="geoResult?.status === 'dispatched'">
                    远端节点「{{ currentNode.name }}」正在下载并校验 GeoData（含重载与回滚保护）...
                  </template>
                  <template v-else-if="geoResult?.status === 'queued'">
                    已入队 GeoData 更新指令，等待节点下一次心跳领取（最多约 60s）...
                  </template>
                  <template v-else>正在向节点下发 GeoData 更新指令...</template>
                  <template v-if="geoResult?.commandId">（{{ geoResult.commandId }}）</template>
                </span>
              </div>

              <div
                v-else-if="geoResult && geoResult.nodeId === currentNode.id"
                class="p-2.5 rounded-md border text-[11px] font-mono space-y-1"
                :class="
                  geoResult.error
                    ? 'bg-rose-500/10 border-rose-500/30 text-rose-300'
                    : geoResult.pending
                      ? 'bg-amber-500/10 border-amber-500/30 text-amber-300'
                      : 'bg-emerald-500/10 border-emerald-500/30 text-emerald-300'
                "
              >
                <div v-if="geoResult.error" class="break-all">更新失败：{{ geoResult.error }}</div>
                <div v-else-if="geoResult.pending">
                  节点正在后台执行 GeoData 更新，请稍后关注节点同步状态或运行日志。
                </div>
                <div v-else class="flex flex-wrap items-center justify-between gap-2">
                  <span>
                    更新完成 · GeoIP {{ ((geoResult.geoipSize || 0) / 1048576).toFixed(2) }} MB |
                    GeoSite {{ ((geoResult.geositeSize || 0) / 1048576).toFixed(2) }} MB | 耗时
                    {{ ((geoResult.durationMs || 0) / 1000).toFixed(1) }} s
                  </span>
                  <span v-if="geoResult.updatedAt" class="text-emerald-200/80">
                    {{ formatDateTime(geoResult.updatedAt) }}
                  </span>
                </div>
              </div>
            </div>

            <!-- Card 5: Agent Deployment Script & Token -->
            <div class="rounded-lg border border-border bg-card p-4 space-y-3">
              <div class="font-semibold text-xs text-foreground flex items-center gap-1.5">
                <Terminal class="w-3.5 h-3.5 text-amber-400" />
                <span>Agent 部署脚本与认证凭证</span>
              </div>
              <div class="grid grid-cols-1 sm:grid-cols-2 gap-2.5 font-mono text-[11px]">
                <div class="p-2.5 rounded-md bg-neutral-950 border border-border/70">
                  <div class="text-[10px] text-muted-foreground">节点接入地址</div>
                  <div class="text-foreground mt-0.5 truncate" :title="currentNode.host">
                    {{ currentNode.host }}
                  </div>
                </div>
                <div class="p-2.5 rounded-md bg-neutral-950 border border-border/70">
                  <div class="text-[10px] text-muted-foreground">当前 Token 前缀</div>
                  <div class="text-foreground mt-0.5">{{ currentNode.tokenPrefix || '-' }}*</div>
                </div>
              </div>
              <div class="flex flex-wrap items-center gap-2 pt-1">
                <Button variant="secondary" size="sm" @click="openInstallScriptModal">
                  <Terminal class="w-3.5 h-3.5 mr-1.5 text-cyan-400" />
                  <span>查看安装脚本</span>
                </Button>
                <Button variant="outline" size="sm" @click="handleRotateToken">
                  <KeyRound class="w-3.5 h-3.5 mr-1.5 text-amber-400" />
                  <span>轮换 Agent Token</span>
                </Button>
              </div>
            </div>
          </div>
        </template>
      </div>

      <!-- Tab 2: Inbounds -->
      <InboundsView
        v-else-if="activeTab === 'inbounds'"
        :key="`inbounds-${activeNodeIdNum}`"
        :node-id="activeNodeIdNum"
        :embedded="true"
        @inbounds-changed="onInboundsChanged"
      />

      <!-- Tab 3: Outbounds -->
      <OutboundsView
        v-else-if="activeTab === 'outbounds'"
        :key="`outbounds-${activeNodeIdNum}`"
        :node-id="activeNodeIdNum"
        :embedded="true"
      />

      <!-- Tab 4: Routing -->
      <RoutingView
        v-else-if="activeTab === 'routing'"
        :key="`routing-${activeNodeIdNum}`"
        :node-id="activeNodeIdNum"
        :embedded="true"
      />

      <!-- Tab 5: DNS -->
      <DNSView
        v-else-if="activeTab === 'dns'"
        :key="`dns-${activeNodeIdNum}`"
        :node-id="activeNodeIdNum"
        :embedded="true"
      />

      <!-- Tab 6: Config & Snapshots -->
      <ConfigView
        v-else-if="activeTab === 'config'"
        :key="`config-${activeNodeIdNum}`"
        :node-id="activeNodeIdNum"
        :embedded="true"
      />

      <!-- Tab 7: Logs -->
      <LogsView
        v-else-if="activeTab === 'logs'"
        :key="`logs-${activeNodeIdNum}`"
        :node-id="activeNodeIdNum"
        :embedded="true"
      />
    </template>

    <!-- Remote Node Edit Form Drawer -->
    <NodeFormDrawer
      v-if="showFormDrawer && currentNode"
      v-model="showFormDrawer"
      :is-editing="true"
      :initial-data="currentNode"
      @saved="onNodeSaved"
    />

    <!-- One-time Token & Install Script Modal -->
    <NodeTokenModal v-if="showTokenModal" v-model="showTokenModal" :modal-state="tokenModalState" />

    <!-- Smart Node Delete Confirmation Modal -->
    <NodeDeleteModal
      v-if="showDeleteModal && currentNode"
      v-model="showDeleteModal"
      :node="currentNode"
      @deleted="onNodeDeleted"
    />
  </div>
</template>

<script setup lang="ts">
import { ref, computed, watch, onMounted, onUnmounted, defineAsyncComponent } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import {
  Activity,
  AlertTriangle,
  ArrowLeft,
  ArrowUpRight,
  Cpu,
  Database,
  FileCode2,
  GitBranch,
  Globe,
  KeyRound,
  Layers,
  PauseCircle,
  Pencil,
  PlayCircle,
  RefreshCw,
  RotateCw,
  ScrollText,
  Server,
  Settings,
  Terminal,
  Trash2,
} from 'lucide-vue-next'
import Badge from '../components/ui/Badge.vue'
import Button from '../components/ui/Button.vue'
import api from '../api'
import {
  formatShortHash,
  getNodeCommandStatus,
  getNodeSyncStatus,
  type NodeItem,
  type RemoteGeoUpdateResult,
} from '../api/nodes'
import { formatBytes, formatDateTime } from '../utils/format'
import { toast } from '../utils/toast'
import { nextUid } from '../utils/uid'
import {
  formatLastSeen,
  getAutoStateReasonBadge,
  getDesiredStateBadge,
  getNodeQuotaStats,
  useNodes,
} from './nodes/composables/useNodes'
import type { NodeTokenModalState } from './nodes/types'

type WorkbenchTabKey = 'overview' | 'inbounds' | 'outbounds' | 'routing' | 'dns' | 'config' | 'logs'

const VALID_TABS: ReadonlySet<WorkbenchTabKey> = new Set([
  'overview',
  'inbounds',
  'outbounds',
  'routing',
  'dns',
  'config',
  'logs',
])

const workbenchTabs: Array<{ key: WorkbenchTabKey; label: string; icon: any }> = [
  { key: 'overview', label: '概览与运维', icon: Activity },
  { key: 'inbounds', label: '入站网关', icon: Layers },
  { key: 'outbounds', label: '出站出口', icon: ArrowUpRight },
  { key: 'routing', label: '路由分流', icon: GitBranch },
  { key: 'dns', label: 'DNS 设置', icon: Globe },
  { key: 'config', label: '配置与快照', icon: FileCode2 },
  { key: 'logs', label: '运行日志', icon: ScrollText },
]

// Lazy-loaded embedded workbench views (frozen contract: nodeId?: number; embedded?: boolean)
const InboundsView = defineAsyncComponent(() => import('./InboundsView.vue'))
const OutboundsView = defineAsyncComponent(() => import('./OutboundsView.vue'))
const RoutingView = defineAsyncComponent(() => import('./RoutingView.vue'))
const DNSView = defineAsyncComponent(() => import('./DNSView.vue'))
const ConfigView = defineAsyncComponent(() => import('./ConfigView.vue'))
const LogsView = defineAsyncComponent(() => import('./LogsView.vue'))

// Lazy-loaded node management modals/drawers
const NodeFormDrawer = defineAsyncComponent(() => import('./nodes/components/NodeFormDrawer.vue'))
const NodeTokenModal = defineAsyncComponent(() => import('./nodes/components/NodeTokenModal.vue'))
const NodeDeleteModal = defineAsyncComponent(() => import('./nodes/components/NodeDeleteModal.vue'))

const route = useRoute()
const router = useRouter()
const nodeSwitcherId = nextUid('workbench-node-select')

const {
  nodes: nodesList,
  loading: nodesLoading,
  resettingId,
  fetchNodes,
  refreshNodesNow,
  startListPolling,
  stopListPolling,
  toggleNodeEnabled,
  setNodeDesiredState,
  rotateToken,
  handleResetTraffic,
} = useNodes()

const nodesInitialized = ref(false)
const masterDashboard = ref<any>(null)
const masterLoading = ref(false)
const masterLoaded = ref(false)
const restartingCore = ref(false)
const togglingDrain = ref(false)

const showFormDrawer = ref(false)
const showTokenModal = ref(false)
const tokenModalState = ref<NodeTokenModalState | null>(null)
const showDeleteModal = ref(false)

let isUnmounted = false
let masterReqSeq = 0

// Remote GeoData polling state with monotonic seq protection
const geoUpdating = ref(false)
const geoResult = ref<RemoteGeoUpdateResult | null>(null)
let geoPollTimer: ReturnType<typeof setInterval> | null = null
let geoPollInFlight = false
let geoReqSeq = 0

// Route param & query parsing
const rawRouteId = computed(() => {
  const raw = route.params.id
  return (Array.isArray(raw) ? raw[0] : raw || '').trim()
})

const isValidRouteId = computed(() => /^\d+$/.test(rawRouteId.value))

const parsedNodeId = computed<number | null>(() => {
  if (!isValidRouteId.value) return null
  const num = Number(rawRouteId.value)
  return Number.isSafeInteger(num) && num >= 0 ? num : null
})

const activeNodeIdNum = computed<number>(() => parsedNodeId.value ?? 0)
const isMaster = computed(() => parsedNodeId.value === 0)
const isRemote = computed(() => parsedNodeId.value !== null && parsedNodeId.value > 0)

const currentNode = computed<NodeItem | null>(() => {
  if (!isRemote.value || parsedNodeId.value === null) return null
  return nodesList.value.find((n) => n.id === parsedNodeId.value) ?? null
})

const switcherValue = computed(() =>
  parsedNodeId.value !== null ? String(parsedNodeId.value) : rawRouteId.value
)

const hasSwitcherMatch = computed(() => {
  if (parsedNodeId.value === 0) return true
  if (parsedNodeId.value === null) return false
  return nodesList.value.some((n) => n.id === parsedNodeId.value)
})

const activeTab = computed<WorkbenchTabKey>(() => {
  const raw = Array.isArray(route.query.tab) ? route.query.tab[0] : route.query.tab
  const candidate = String(raw || '').trim() as WorkbenchTabKey
  return VALID_TABS.has(candidate) ? candidate : 'overview'
})

// Master metrics computed
const masterInbounds = computed<any[]>(() => {
  const list = masterDashboard.value?.inbounds
  if (!Array.isArray(list)) return []
  return list.filter((inb: any) => Number(inb?.nodeId || 0) === 0 && inb?.tag !== 'api')
})

const masterInboundCount = computed(() => masterInbounds.value.length)

const masterUpBytes = computed(() =>
  masterInbounds.value.reduce((sum, inb) => sum + Number(inb?.upBytes || 0), 0)
)

const masterDownBytes = computed(() =>
  masterInbounds.value.reduce((sum, inb) => sum + Number(inb?.downBytes || 0), 0)
)

const masterRunning = computed(() => {
  if (masterDashboard.value?.metrics?.xrayRunning !== undefined) {
    return Boolean(masterDashboard.value.metrics.xrayRunning)
  }
  return Boolean(masterDashboard.value?.service?.active)
})

const masterStatusBadge = computed(() => {
  if (!masterLoaded.value) {
    return { label: '检测中', variant: 'secondary' as const }
  }
  return masterRunning.value
    ? { label: 'Xray 运行中', variant: 'success' as const }
    : { label: '核心已停止', variant: 'destructive' as const }
})

const masterSubState = computed(() => masterDashboard.value?.service?.subState || 'running')
const masterXrayVersion = computed(() => masterDashboard.value?.metrics?.xrayVersion || '-')
const masterCpuPercent = computed(() =>
  Number(masterDashboard.value?.metrics?.cpuUsagePercent || 0)
)
const masterMemPercent = computed(() =>
  Number(masterDashboard.value?.metrics?.memoryUsagePercent || 0)
)
const masterMemUsedBytes = computed(() =>
  Number(masterDashboard.value?.metrics?.memoryUsedBytes || 0)
)
const masterMemTotalBytes = computed(() =>
  Number(masterDashboard.value?.metrics?.memoryTotalBytes || 0)
)
const masterDiskPercent = computed(() =>
  Number(masterDashboard.value?.metrics?.diskUsagePercent || 0)
)
const masterUptimeSeconds = computed(() =>
  Number(masterDashboard.value?.metrics?.uptimeSeconds || 0)
)

// Remote computed helpers
const remoteSyncStatus = computed(() => getNodeSyncStatus(currentNode.value))
const remoteQuotaStats = computed(() =>
  currentNode.value ? getNodeQuotaStats(currentNode.value) : null
)

const headerRefreshing = computed(() => (isMaster.value ? masterLoading.value : nodesLoading.value))

const formatUptime = (seconds: number): string => {
  if (!seconds || seconds <= 0) return '-'
  const days = Math.floor(seconds / 86400)
  const hours = Math.floor((seconds % 86400) / 3600)
  const mins = Math.floor((seconds % 3600) / 60)
  if (days > 0) return `${days}天 ${hours}小时 ${mins}分`
  return `${hours}小时 ${mins}分`
}

// Navigation helpers
const goBackToNodes = () => {
  router.push('/nodes')
}

const switchTab = (tab: WorkbenchTabKey) => {
  if (activeTab.value === tab && route.query.tab === tab) return
  router.replace({ query: { tab } })
}

const onNodeSwitch = (event: Event) => {
  const target = event.target as HTMLSelectElement | null
  if (!target) return
  const nextId = Number(target.value)
  if (!Number.isSafeInteger(nextId) || nextId < 0) return
  if (parsedNodeId.value === nextId) return
  router.push({
    path: `/nodes/${nextId}`,
    query: { tab: activeTab.value },
  })
}

// Data fetchers
const fetchMasterDashboard = async (silent = false) => {
  const seq = ++masterReqSeq
  if (!silent) {
    masterLoading.value = true
  }
  try {
    const res = await api.get('/dashboard')
    if (isUnmounted || seq !== masterReqSeq) return
    masterDashboard.value = res
    masterLoaded.value = true
  } catch (err: any) {
    if (isUnmounted || seq !== masterReqSeq) return
    masterLoaded.value = true
    if (!silent) {
      toast.error('获取本机 Master 状态失败：' + (err?.message || err))
    }
  } finally {
    if (!isUnmounted && seq === masterReqSeq) {
      masterLoading.value = false
    }
  }
}

const ensureNodesLoaded = async (silent = true) => {
  await fetchNodes(silent)
  if (!isUnmounted) {
    nodesInitialized.value = true
  }
}

const handleHeaderRefresh = async () => {
  if (isMaster.value) {
    await Promise.all([fetchMasterDashboard(false), ensureNodesLoaded(true)])
  } else {
    await ensureNodesLoaded(false)
  }
}

const onInboundsChanged = () => {
  if (isMaster.value) {
    void fetchMasterDashboard(true)
  } else {
    void refreshNodesNow()
  }
}

// Master core restart
const handleRestartMasterCore = async () => {
  if (restartingCore.value) return
  if (!confirm('确认全量重启本机 Master Xray 核心进程吗？（重启耗时约 1 秒）')) return
  restartingCore.value = true
  try {
    await api.post('/service/restart')
    await fetchMasterDashboard(true)
    toast.success('本机 Xray 核心已重启')
  } catch (err: any) {
    toast.error('重启本机核心失败：' + (err?.message || err))
  } finally {
    restartingCore.value = false
  }
}

// Remote node quick actions
const handleToggleDrain = async () => {
  const node = currentNode.value
  if (!node || togglingDrain.value) return
  const nextState = node.desiredState === 'active' ? 'draining' : 'active'
  togglingDrain.value = true
  try {
    await setNodeDesiredState(node, nextState)
  } finally {
    togglingDrain.value = false
  }
}

const handleResetCurrentTraffic = async () => {
  const node = currentNode.value
  if (!node) return
  await handleResetTraffic(node)
}

const openInstallScriptModal = () => {
  const node = currentNode.value
  if (!node) return
  tokenModalState.value = {
    nodeId: node.id,
    nodeName: node.name,
    tokenPrefix: node.tokenPrefix,
    mode: 'install',
  }
  showTokenModal.value = true
}

const handleRotateToken = async () => {
  const node = currentNode.value
  if (!node) return
  const res = await rotateToken(node)
  if (!res) return
  tokenModalState.value = {
    nodeId: res.nodeId,
    nodeName: node.name,
    token: res.token,
    tokenPrefix: res.tokenPrefix,
    mode: 'rotated',
  }
  showTokenModal.value = true
}

const openEditDrawer = () => {
  if (!currentNode.value) return
  showFormDrawer.value = true
}

const onNodeSaved = async () => {
  await refreshNodesNow()
}

const openDeleteNodeModal = () => {
  if (!currentNode.value) return
  showDeleteModal.value = true
}

const onNodeDeleted = async () => {
  showDeleteModal.value = false
  await refreshNodesNow()
  router.replace('/nodes')
}

// Remote GeoData update polling with monotonic sequence guard
const stopGeoPolling = () => {
  if (geoPollTimer) {
    clearInterval(geoPollTimer)
    geoPollTimer = null
  }
  geoPollInFlight = false
}

const resetGeoState = () => {
  stopGeoPolling()
  geoReqSeq++
  geoUpdating.value = false
  geoResult.value = null
}

const isCurrentRemoteTarget = (targetId: number): boolean => {
  return !isUnmounted && parsedNodeId.value === targetId
}

const startGeoPolling = (targetNodeId: number, commandId: string, reqSeq: number) => {
  stopGeoPolling()

  const pollOnce = async () => {
    if (!isCurrentRemoteTarget(targetNodeId) || reqSeq !== geoReqSeq) {
      stopGeoPolling()
      return
    }
    if (geoPollInFlight) return
    geoPollInFlight = true
    try {
      const snap = await getNodeCommandStatus(targetNodeId, commandId)
      if (!isCurrentRemoteTarget(targetNodeId) || reqSeq !== geoReqSeq) return
      if (snap.status === 'queued' || snap.status === 'dispatched') {
        geoResult.value = {
          nodeId: targetNodeId,
          pending: true,
          commandId: snap.id,
          status: snap.status,
        }
        return
      }
      stopGeoPolling()
      geoUpdating.value = false
      if (snap.status === 'succeeded') {
        const geoipSize = snap.geoResult?.geoipSize ?? 0
        const geositeSize = snap.geoResult?.geositeSize ?? 0
        const durationMs = snap.geoResult?.durationMs ?? 0
        const updatedAt = snap.geoResult?.updatedAt || snap.updatedAt
        geoResult.value = {
          nodeId: targetNodeId,
          pending: false,
          commandId: snap.id,
          status: 'succeeded',
          geoipSize,
          geositeSize,
          durationMs,
          updatedAt,
        }
        toast.success(
          `远端 GeoData 已更新（GeoIP ${(geoipSize / 1048576).toFixed(2)} MB / GeoSite ${(geositeSize / 1048576).toFixed(2)} MB，耗时 ${(durationMs / 1000).toFixed(1)} s）`
        )
        void refreshNodesNow()
        return
      }
      const errMsg =
        snap.error ||
        (snap.status === 'expired' ? 'GeoData 更新指令已超时过期，请重试' : '远端 GeoData 更新失败')
      geoResult.value = {
        nodeId: targetNodeId,
        pending: false,
        commandId: snap.id,
        status: snap.status,
        error: errMsg,
      }
      toast.error(`远端 GeoData 更新失败：${errMsg}`)
      void refreshNodesNow()
    } catch (err: any) {
      if (!isCurrentRemoteTarget(targetNodeId) || reqSeq !== geoReqSeq) return
      stopGeoPolling()
      geoUpdating.value = false
      const errMsg = String(err?.message || err || '查询更新状态失败')
      geoResult.value = {
        nodeId: targetNodeId,
        pending: false,
        commandId,
        status: 'failed',
        error: errMsg,
      }
      toast.error('远端 GeoData 更新失败：' + errMsg)
    } finally {
      geoPollInFlight = false
    }
  }

  geoPollTimer = setInterval(() => {
    void pollOnce()
  }, 2000)
}

const triggerRemoteGeoUpdate = async () => {
  const node = currentNode.value
  if (!node || geoUpdating.value) return
  if (
    !confirm(
      `确定向远端节点「${node.name}」按需下发 GeoData 更新吗？节点将校验文件体积并在重载失败时自动回滚。`
    )
  ) {
    return
  }
  stopGeoPolling()
  const reqSeq = ++geoReqSeq
  const targetNodeId = node.id
  geoUpdating.value = true
  geoResult.value = null
  try {
    const res = await api.post<RemoteGeoUpdateResult>(`/geodata/update?nodeId=${targetNodeId}`)
    if (!isCurrentRemoteTarget(targetNodeId) || reqSeq !== geoReqSeq) return
    geoResult.value = res
    if (res?.error) {
      geoUpdating.value = false
      toast.error(`远端 GeoData 更新失败：${res.error}`)
      void refreshNodesNow()
    } else if (res?.pending && res.commandId) {
      startGeoPolling(targetNodeId, res.commandId, reqSeq)
    } else if (res?.pending) {
      geoUpdating.value = false
      toast.warning('远端节点正在后台执行 GeoData 更新，请稍后关注节点状态')
      void refreshNodesNow()
    } else {
      geoUpdating.value = false
      toast.success(
        `远端 GeoData 已更新（GeoIP ${((res?.geoipSize || 0) / 1048576).toFixed(2)} MB / GeoSite ${((res?.geositeSize || 0) / 1048576).toFixed(2)} MB，耗时 ${((res?.durationMs || 0) / 1000).toFixed(1)} s）`
      )
      void refreshNodesNow()
    }
  } catch (err: any) {
    if (!isCurrentRemoteTarget(targetNodeId) || reqSeq !== geoReqSeq) return
    geoUpdating.value = false
    const errMsg = String(err?.message || err || '请求失败')
    geoResult.value = {
      nodeId: targetNodeId,
      pending: false,
      error: errMsg,
    }
    toast.error('远端 GeoData 更新失败：' + errMsg)
  }
}

// React to route nodeId changes cleanly
watch(
  parsedNodeId,
  (nextId) => {
    resetGeoState()
    showFormDrawer.value = false
    showDeleteModal.value = false
    if (nextId === 0) {
      void fetchMasterDashboard(false)
    } else if (nextId !== null && nextId > 0) {
      const exists = nodesList.value.some((n) => n.id === nextId)
      if (!exists) {
        void ensureNodesLoaded(true)
      }
    }
  },
  { immediate: true }
)

onMounted(() => {
  void ensureNodesLoaded(true)
  startListPolling()
})

onUnmounted(() => {
  isUnmounted = true
  masterReqSeq++
  resetGeoState()
  stopListPolling()
})
</script>
