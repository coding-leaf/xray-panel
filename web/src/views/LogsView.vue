<template>
  <div class="space-y-4">
    <!-- Remote Node Mode Top Tabs (Node Logs vs Panel Audit) -->
    <div
      v-if="isEffectiveRemoteNode"
      class="flex flex-wrap items-center justify-between gap-2 pb-1 border-b border-border/40"
    >
      <div class="bg-neutral-900 p-0.5 rounded-md border border-border inline-flex">
        <button
          type="button"
          @click="switchType('access')"
          class="px-3 py-1 rounded text-xs font-semibold transition-all"
          :class="
            logType !== 'audit'
              ? 'bg-sky-500/15 text-sky-300 border border-sky-500/30'
              : 'text-muted-foreground hover:text-foreground'
          "
        >
          节点运行日志
        </button>
        <button
          type="button"
          @click="switchType('audit')"
          class="px-3 py-1 rounded text-xs font-semibold transition-all"
          :class="
            logType === 'audit'
              ? 'bg-purple-950/60 text-purple-300 border border-purple-800/50'
              : 'text-muted-foreground hover:text-foreground'
          "
        >
          面板审计日志
        </button>
      </div>
      <span class="text-[11px] font-mono text-muted-foreground">
        {{
          logType === 'audit'
            ? '全局面板运维审计（不随节点隔离）'
            : `查看节点：${effectiveNode?.name || `#${effectiveNodeId}`}`
        }}
      </span>
    </div>

    <!-- Remote Node On-Demand Logs Mode -->
    <div v-if="isEffectiveRemoteNode && logType !== 'audit'" class="space-y-4">
      <!-- Header & On-Demand Controls -->
      <div
        class="flex flex-col lg:flex-row items-start lg:items-center justify-between gap-3 pb-2 border-b border-border/60"
      >
        <div>
          <div class="flex items-center gap-2 flex-wrap">
            <h1 class="text-lg font-semibold text-foreground tracking-tight">远端节点按需日志</h1>
            <span
              class="px-2 py-0.5 rounded text-[10px] font-mono bg-sky-500/10 text-sky-300 border border-sky-500/30"
            >
              {{ effectiveNode?.region ? `[${effectiveNode.region}] ` : ''
              }}{{ effectiveNode?.name || `节点 #${effectiveNodeId}` }}
            </span>
            <span
              v-if="effectiveNode"
              class="px-2 py-0.5 rounded text-[10px] font-mono border"
              :class="
                effectiveNode.online
                  ? 'bg-emerald-500/10 text-emerald-400 border-emerald-500/20'
                  : 'bg-amber-500/10 text-amber-400 border-amber-500/20'
              "
            >
              {{ effectiveNode.online ? '在线' : '离线' }}
            </span>
          </div>
        <p class="text-xs text-muted-foreground mt-0.5">
          平时零流量消耗；点击「拉取日志」向节点下发一次性 journalctl 采集指令并实时回传
        </p>
      </div>

      <div class="flex flex-wrap items-center gap-2">
        <!-- Service Selector -->
        <div class="bg-neutral-900 p-0.5 rounded-md border border-border flex">
          <button
            type="button"
            @click="remoteService = 'xray'"
            class="px-2.5 py-1 rounded text-xs font-mono font-semibold transition-all"
            :class="
              remoteService === 'xray'
                ? 'bg-neutral-800 text-cyan-300 shadow-sm'
                : 'text-muted-foreground hover:text-foreground'
            "
          >
            xray
          </button>
          <button
            type="button"
            @click="remoteService = 'xray-agent'"
            class="px-2.5 py-1 rounded text-xs font-mono font-semibold transition-all"
            :class="
              remoteService === 'xray-agent'
                ? 'bg-neutral-800 text-cyan-300 shadow-sm'
                : 'text-muted-foreground hover:text-foreground'
            "
          >
            xray-agent
          </button>
        </div>

        <!-- Lines Selector -->
        <select
          v-model.number="remoteLines"
          aria-label="选择拉取日志行数"
          class="bg-neutral-950 text-foreground px-3 py-1.5 rounded-md border border-border text-xs font-mono focus:outline-none focus:ring-1 focus:ring-ring cursor-pointer"
        >
          <option :value="50">最近 50 行</option>
          <option :value="100">最近 100 行</option>
          <option :value="200">最近 200 行</option>
          <option :value="500">最近 500 行</option>
        </select>

        <!-- Fetch Button -->
        <button
          type="button"
          @click="fetchRemoteLogs"
          :disabled="remoteLoading"
          class="px-3 py-1.5 rounded-md text-xs font-semibold bg-sky-600 hover:bg-sky-500 text-white transition-colors flex items-center gap-1.5 disabled:opacity-60"
        >
          <RefreshCw class="w-3.5 h-3.5" :class="{ 'animate-spin': remoteLoading }" />
          <span>{{ remoteLoading ? '拉取中...' : '拉取日志' }}</span>
        </button>
      </div>
    </div>

    <!-- Local Terminal Filter & Metadata Bar -->
    <div
      class="p-3 rounded-lg bg-card border border-border flex flex-col md:flex-row items-stretch md:items-center justify-between gap-2.5"
    >
      <div
        class="flex items-center gap-2 flex-1 bg-neutral-950 px-2.5 py-1.5 rounded-md border border-border focus-within:ring-1 focus-within:ring-ring"
      >
        <Search class="w-3.5 h-3.5 text-muted-foreground shrink-0" />
        <input
          v-model="remoteKeyword"
          type="text"
          placeholder="在已拉取的终端日志中过滤关键字..."
          class="w-full bg-transparent text-foreground focus:outline-none placeholder:text-muted-foreground font-mono text-xs"
        />
        <button
          v-if="remoteKeyword"
          type="button"
          aria-label="清除关键字"
          @click="remoteKeyword = ''"
          class="text-muted-foreground hover:text-foreground text-xs"
        >
          ✕
        </button>
      </div>

      <div class="flex flex-wrap items-center gap-2 shrink-0 text-xs font-mono">
        <span
          v-if="
            remoteLogResult && !remoteLogResult.pending && !remoteLogResult.error && !remoteError
          "
          class="px-2 py-1 rounded border text-[11px]"
          :class="
            remoteLogResult.cached
              ? 'bg-neutral-900 border-border text-muted-foreground'
              : 'bg-emerald-500/10 border-emerald-500/30 text-emerald-300'
          "
        >
          {{ remoteLogResult.cached ? '缓存命中' : '实时采集' }}
          <template v-if="remoteCollectedTimeText"> · {{ remoteCollectedTimeText }}</template>
        </span>

        <button
          type="button"
          @click="remoteSortOrder = remoteSortOrder === 'desc' ? 'asc' : 'desc'"
          class="px-2.5 py-1.5 rounded-md text-xs border transition-colors flex items-center gap-1.5"
          :class="
            remoteSortOrder === 'desc'
              ? 'bg-indigo-500/15 text-indigo-300 border-indigo-500/30 font-semibold'
              : 'bg-neutral-950 text-muted-foreground border-border hover:text-foreground'
          "
        >
          <ArrowUpDown class="w-3.5 h-3.5" />
          <span>{{ remoteSortOrder === 'desc' ? '最新在顶' : '时间正序' }}</span>
        </button>

        <button
          type="button"
          @click="copyRemoteLogs"
          :disabled="!filteredRemoteLines.length"
          class="px-2.5 py-1.5 rounded-md text-xs border border-border bg-neutral-950 text-muted-foreground hover:text-foreground disabled:opacity-40 transition-colors flex items-center gap-1.5"
        >
          <Copy class="w-3.5 h-3.5" />
          <span>复制日志</span>
        </button>
      </div>
    </div>

    <!-- Loading Notice -->
    <div
      v-if="remoteLoading"
      class="p-3 rounded-lg bg-sky-500/10 border border-sky-500/30 text-sky-200 text-xs flex items-center gap-2.5 font-mono"
    >
      <RefreshCw class="w-4 h-4 text-sky-400 animate-spin shrink-0" />
      <span>正在向远端节点提交 {{ remoteService }} 日志采集指令...</span>
    </div>

    <!-- Pending Polling Notice -->
    <div
      v-else-if="remoteLogResult?.pending"
      class="p-3 rounded-lg border text-xs flex flex-col sm:flex-row sm:items-center justify-between gap-2.5"
      :class="
        remoteLogResult.status === 'dispatched'
          ? 'bg-sky-500/10 border-sky-500/30 text-sky-200'
          : 'bg-amber-500/10 border-amber-500/30 text-amber-200'
      "
    >
      <div class="flex items-start gap-2">
        <RefreshCw
          class="w-4 h-4 shrink-0 mt-0.5 animate-spin"
          :class="remoteLogResult.status === 'dispatched' ? 'text-sky-400' : 'text-amber-400'"
        />
        <div class="space-y-0.5">
          <p class="font-semibold">
            {{
              remoteLogResult.status === 'dispatched'
                ? '远端节点正在采集日志...'
                : '等待远端节点下一次心跳领取（最多约 60s）...'
            }}
          </p>
          <p
            class="text-[11px] font-mono"
            :class="
              remoteLogResult.status === 'dispatched' ? 'text-sky-200/80' : 'text-amber-200/80'
            "
          >
            {{
              remoteLogResult.status === 'dispatched'
                ? '指令已下发至 Agent 执行，正在每 2s 自动轮询回传结果'
                : '指令已进入队列，节点将在下次心跳领取后立即回传，正在每 2s 自动轮询'
            }}
            <template v-if="remoteLogResult.commandId">
              · {{ remoteLogResult.commandId }}
            </template>
          </p>
        </div>
      </div>
      <button
        type="button"
        @click="fetchRemoteLogs"
        class="px-3 py-1.5 rounded-md border text-xs font-semibold shrink-0 transition-colors"
        :class="
          remoteLogResult.status === 'dispatched'
            ? 'bg-sky-500/20 hover:bg-sky-500/30 text-sky-200 border-sky-500/40'
            : 'bg-amber-500/20 hover:bg-amber-500/30 text-amber-200 border-amber-500/40'
        "
      >
        重新拉取
      </button>
    </div>

    <!-- Error Notice -->
    <div
      v-if="remoteError"
      class="p-3 rounded-lg bg-rose-500/10 border border-rose-500/30 text-rose-300 text-xs flex flex-col sm:flex-row sm:items-center justify-between gap-2.5 font-mono"
    >
      <div class="flex items-start gap-2">
        <AlertTriangle class="w-4 h-4 text-rose-400 shrink-0 mt-0.5" />
        <span>采集异常：{{ remoteError }}</span>
      </div>
      <button
        type="button"
        @click="fetchRemoteLogs"
        class="px-3 py-1.5 rounded-md bg-rose-500/20 hover:bg-rose-500/30 text-rose-200 border border-rose-500/40 text-xs font-semibold font-sans shrink-0 transition-colors"
      >
        重试拉取
      </button>
    </div>

    <!-- Remote Terminal Log Box -->
    <div class="rounded-lg border border-border overflow-hidden bg-neutral-950">
      <div
        class="flex items-center justify-between px-3.5 py-2 bg-neutral-900 border-b border-border text-xs"
      >
        <div class="flex items-center gap-2">
          <span class="w-2.5 h-2.5 rounded-full bg-rose-500/80 inline-block"></span>
          <span class="w-2.5 h-2.5 rounded-full bg-amber-500/80 inline-block"></span>
          <span class="w-2.5 h-2.5 rounded-full bg-emerald-500/80 inline-block"></span>
          <span class="ml-2 font-mono text-foreground font-semibold">
            journalctl -u {{ remoteService }} -n {{ remoteLines }}
          </span>
        </div>
        <div class="text-muted-foreground font-mono text-xs">
          展示 {{ filteredRemoteLines.length }} 行
        </div>
      </div>

      <div
        class="h-[600px] overflow-y-auto p-4 sm:p-5 font-['JetBrains_Mono',monospace] text-[13px] leading-[1.7] select-text space-y-0.5 bg-neutral-950 text-foreground"
      >
        <div
          v-for="(item, idx) in filteredRemoteLines"
          :key="item._rowKey"
          class="py-0.5 px-2 rounded hover:bg-neutral-900 transition-colors flex items-start gap-3"
          :class="highlightLine(item.text)"
        >
          <span
            class="text-muted-foreground select-none shrink-0 w-10 text-right font-mono text-xs pt-0.5"
          >
            {{ Number(idx) + 1 }}
          </span>
          <span class="break-all whitespace-pre-wrap flex-1">{{ item.text }}</span>
        </div>

        <div
          v-if="!filteredRemoteLines.length"
          class="text-center text-muted-foreground py-24 font-sans text-xs space-y-2"
        >
          <p v-if="!remoteLogResult">
            选择服务（xray / xray-agent）与行数后，点击右上角「拉取日志」按需采集远端节点日志
          </p>
          <p v-else-if="remoteLogResult.pending">
            {{
              remoteLogResult.status === 'dispatched'
                ? '远端节点正在采集日志...'
                : '等待远端节点下一次心跳领取（最多约 60s）...'
            }}
          </p>
          <p v-else>未返回匹配的日志记录</p>
        </div>
      </div>
    </div>
  </div>

  <!-- Local Master Logs & Panel Audit Logs Mode -->
  <div v-else class="space-y-4">
    <!-- Header & Controls Bar -->
    <div
      class="flex flex-col lg:flex-row items-start lg:items-center justify-between gap-3 pb-2 border-b border-border/60"
    >
      <div>
        <div class="flex items-center gap-2">
          <h1 class="text-lg font-semibold text-foreground tracking-tight">
            {{ isEffectiveRemoteNode ? '面板审计日志' : '运行、访问与审计日志' }}
          </h1>
          <span
            class="text-[10px] px-2 py-0.5 rounded font-mono bg-neutral-900 text-cyan-400 border border-border"
          >
            {{ isEffectiveRemoteNode ? 'Panel Audit' : 'Lightweight Inspector' }}
          </span>
        </div>
        <p class="text-xs text-muted-foreground mt-0.5">
          {{
            isEffectiveRemoteNode
              ? '全站管理员操作审计轨迹与配置变更明细 (SQLite WAL 存储)'
              : '后端定块秒级解析 Xray 客户端访问流向、路由决策、错误诊断与管理审计轨迹'
          }}
        </p>
      </div>

      <div class="flex flex-wrap items-center gap-2">
        <!-- View Mode (Table / Terminal) - 仅在非审计模式下展示 -->
        <div
          v-if="logType !== 'audit'"
          class="bg-neutral-900 p-0.5 rounded-md border border-border flex"
        >
          <button
            type="button"
            @click="viewMode = 'table'"
            class="px-2.5 py-1 rounded text-xs font-semibold transition-all flex items-center gap-1.5"
            :class="
              viewMode === 'table'
                ? 'bg-neutral-800 text-foreground shadow-sm'
                : 'text-muted-foreground hover:text-foreground'
            "
          >
            <Table class="w-3.5 h-3.5" />
            <span>结构化表格</span>
          </button>
          <button
            type="button"
            @click="viewMode = 'terminal'"
            class="px-2.5 py-1 rounded text-xs font-semibold transition-all flex items-center gap-1.5"
            :class="
              viewMode === 'terminal'
                ? 'bg-neutral-800 text-foreground shadow-sm'
                : 'text-muted-foreground hover:text-foreground'
            "
          >
            <Terminal class="w-3.5 h-3.5" />
            <span>原始终端</span>
          </button>
        </div>

        <!-- Log Type (Access / Error / Audit) - Master Mode -->
        <div
          v-if="!isEffectiveRemoteNode"
          class="bg-neutral-900 p-0.5 rounded-md border border-border flex"
        >
          <button
            type="button"
            @click="switchType('access')"
            class="px-2.5 py-1 rounded text-xs font-semibold transition-all"
            :class="
              logType === 'access'
                ? 'bg-emerald-950/60 text-emerald-300 border border-emerald-800/50'
                : 'text-muted-foreground hover:text-foreground'
            "
          >
            访问 (Access)
          </button>
          <button
            type="button"
            @click="switchType('error')"
            class="px-2.5 py-1 rounded text-xs font-semibold transition-all"
            :class="
              logType === 'error'
                ? 'bg-rose-950/60 text-rose-300 border border-rose-800/50'
                : 'text-muted-foreground hover:text-foreground'
            "
          >
            错误 (Error)
          </button>
          <button
            type="button"
            @click="switchType('audit')"
            class="px-2.5 py-1 rounded text-xs font-semibold transition-all"
            :class="
              logType === 'audit'
                ? 'bg-purple-950/60 text-purple-300 border border-purple-800/50'
                : 'text-muted-foreground hover:text-foreground'
            "
          >
            审计 (Audit)
          </button>
        </div>

        <!-- Auto Refresh Toggle (默认关闭以保持零后台开销) -->
        <button
          v-if="!isEffectiveRemoteNode"
          type="button"
          @click="toggleAutoRefresh"
          class="px-2.5 py-1.5 rounded-md text-xs border transition-all flex items-center gap-1.5 font-mono"
          :class="
            autoRefresh
              ? 'bg-emerald-500/10 text-emerald-300 border-emerald-500/30 font-semibold'
              : 'bg-neutral-950 text-muted-foreground border-border'
          "
        >
          <span
            class="w-1.5 h-1.5 rounded-full"
            :class="autoRefresh ? 'bg-emerald-400 animate-ping' : 'bg-neutral-600'"
          ></span>
          <span>{{ autoRefresh ? '自动刷新 (5s)' : '按需加载' }}</span>
        </button>

        <!-- Refresh Button -->
        <button
          type="button"
          aria-label="手动刷新"
          @click="fetchLogs"
          :disabled="loading"
          class="p-1.5 rounded-md bg-neutral-950 hover:bg-neutral-900 text-muted-foreground hover:text-foreground border border-border transition-colors"
          title="手动刷新"
        >
          <RefreshCw class="w-3.5 h-3.5" :class="{ 'animate-spin': loading }" />
        </button>

        <!-- Clear Logs Button (Context-aware) -->
        <button
          type="button"
          @click="showClearModal = true"
          class="px-2.5 py-1.5 rounded-md bg-rose-500/10 hover:bg-rose-500/20 text-rose-400 border border-rose-500/30 transition-all flex items-center gap-1 text-xs font-semibold"
          :title="logType === 'audit' ? '清空审计记录' : '清空日志文件'"
        >
          <Trash2 class="w-3.5 h-3.5" />
          <span>{{ logType === 'audit' ? '清空审计' : '清空日志' }}</span>
        </button>
      </div>
    </div>

    <!-- Filters & Selectors Card -->
    <div
      class="p-3 rounded-lg bg-card border border-border flex flex-col md:flex-row items-stretch md:items-center justify-between gap-2.5"
    >
      <!-- Search Input -->
      <div
        class="flex items-center gap-2 flex-1 bg-neutral-950 px-2.5 py-1.5 rounded-md border border-border focus-within:ring-1 focus-within:ring-ring transition-colors"
      >
        <Search class="w-3.5 h-3.5 text-muted-foreground shrink-0" />
        <input
          v-model="searchKeyword"
          @keyup.enter="handleKeywordSearch"
          type="text"
          :placeholder="searchPlaceholder"
          class="w-full bg-transparent text-foreground focus:outline-none placeholder:text-muted-foreground font-mono text-xs"
        />
        <button
          v-if="searchKeyword"
          type="button"
          aria-label="清除搜索关键字"
          @click="clearKeyword"
          class="text-muted-foreground hover:text-foreground text-xs"
        >
          ✕
        </button>
      </div>

      <!-- Filters depending on type -->
      <div class="flex flex-wrap items-center gap-2 shrink-0">
        <!-- Inbound Dropdown Filter (Access Mode) -->
        <div
          v-if="logType === 'access'"
          class="flex items-center gap-1.5 bg-black/40 px-3 py-1.5 rounded-xl border border-gray-800 text-xs"
        >
          <Radio class="w-3.5 h-3.5 text-cyan-400 shrink-0" />
          <span class="text-gray-400 shrink-0">入站:</span>
          <select
            v-model="selectedInbound"
            @change="onInboundSelectChange"
            class="bg-transparent text-white font-mono font-medium focus:outline-none cursor-pointer pr-2 text-xs"
          >
            <option value="" class="bg-gray-900 text-gray-300">全部入站</option>
            <option
              v-for="tag in inboundOptions"
              :key="tag"
              :value="tag"
              class="bg-gray-900 text-cyan-300"
            >
              {{ tag }}
            </option>
          </select>
        </div>

        <!-- Outbound Dropdown Filter (Access Mode) -->
        <div
          v-if="logType === 'access'"
          class="flex items-center gap-1.5 bg-black/40 px-3 py-1.5 rounded-xl border border-gray-800 text-xs"
        >
          <Send class="w-3.5 h-3.5 text-emerald-400 shrink-0" />
          <span class="text-gray-400 shrink-0">出站:</span>
          <select
            v-model="selectedOutbound"
            @change="fetchLogs"
            class="bg-transparent text-white font-mono font-medium focus:outline-none cursor-pointer pr-2 text-xs"
          >
            <option value="" class="bg-gray-900 text-gray-300">全部出站</option>
            <option
              v-for="tag in outboundOptions"
              :key="tag"
              :value="tag"
              class="bg-gray-900 text-emerald-300"
            >
              {{ tag }}
            </option>
          </select>
        </div>

        <!-- User Dropdown Filter (Access Mode) -->
        <div
          v-if="logType === 'access'"
          class="flex items-center gap-1.5 bg-black/40 px-3 py-1.5 rounded-xl border border-gray-800 text-xs"
        >
          <User class="w-3.5 h-3.5 text-indigo-400 shrink-0" />
          <span class="text-gray-400 shrink-0">用户:</span>
          <select
            v-model="selectedUserEmail"
            class="bg-transparent text-white font-mono font-medium focus:outline-none cursor-pointer pr-2 text-xs"
          >
            <option value="" class="bg-gray-900 text-gray-300">全部用户</option>
            <option
              v-for="email in userOptions"
              :key="email"
              :value="email"
              class="bg-gray-900 text-indigo-300"
            >
              {{ email }}
            </option>
          </select>
        </div>

        <!-- Level Filter (Error Mode) -->
        <div
          v-else-if="logType === 'error'"
          class="flex items-center gap-1.5 bg-black/40 px-3 py-1.5 rounded-xl border border-gray-800 text-xs"
        >
          <ShieldAlert class="w-3.5 h-3.5 text-amber-400 shrink-0" />
          <span class="text-gray-400 shrink-0">级别:</span>
          <select
            v-model="selectedLevel"
            @change="fetchLogs"
            class="bg-transparent text-white font-mono font-medium focus:outline-none cursor-pointer pr-2 text-xs"
          >
            <option value="" class="bg-gray-900 text-gray-300">全部级别</option>
            <option value="ERROR" class="bg-gray-900 text-rose-400">仅 Error (错误)</option>
            <option value="WARN" class="bg-gray-900 text-amber-400">仅 Warn (警告)</option>
            <option value="INFO" class="bg-gray-900 text-cyan-400">仅 Info (信息)</option>
          </select>
        </div>

        <!-- Action Category Filter (Audit Mode) -->
        <div
          v-else-if="logType === 'audit'"
          class="flex items-center gap-1.5 bg-black/40 px-3 py-1.5 rounded-xl border border-gray-800 text-xs"
        >
          <ShieldCheck class="w-3.5 h-3.5 text-purple-400 shrink-0" />
          <span class="text-gray-400 shrink-0">动作:</span>
          <select
            v-model="selectedAction"
            @change="fetchLogs"
            class="bg-transparent text-white font-mono font-medium focus:outline-none cursor-pointer pr-2 text-xs max-w-[160px] truncate"
          >
            <option
              v-for="opt in auditActionOptions"
              :key="opt.value"
              :value="opt.value"
              class="bg-gray-900 text-gray-300"
            >
              {{ opt.label }}
            </option>
          </select>
        </div>

        <!-- Lines / PageSize Selector -->
        <select
          v-if="logType !== 'audit'"
          v-model="maxLines"
          @change="fetchLogs"
          class="bg-black/40 text-gray-300 px-3 py-2 rounded-xl border border-gray-800 text-xs font-mono focus:outline-none cursor-pointer"
        >
          <option :value="100">100 行</option>
          <option :value="200">200 行</option>
          <option :value="500">500 行</option>
          <option :value="1000">1000 行</option>
        </select>

        <select
          v-else
          v-model="auditPageSize"
          @change="fetchLogs"
          class="bg-black/40 text-gray-300 px-3 py-2 rounded-xl border border-gray-800 text-xs font-mono focus:outline-none cursor-pointer"
        >
          <option :value="20">20 条/页</option>
          <option :value="50">50 条/页</option>
          <option :value="100">100 条/页</option>
        </select>

        <!-- Sort Order (Desc / Asc) -->
        <button
          type="button"
          @click="toggleSortOrder"
          class="px-3 py-2 rounded-xl text-xs border transition-all flex items-center gap-1.5 shadow-sm font-mono"
          :class="
            sortOrder === 'desc'
              ? 'bg-indigo-500/15 text-indigo-300 border-indigo-500/30 font-semibold'
              : 'bg-gray-900/80 text-gray-400 border-gray-800'
          "
          :title="
            sortOrder === 'desc' ? '当前：最新记录在顶端 (倒序)' : '当前：旧记录在顶端 (正序)'
          "
        >
          <ArrowUpDown class="w-3.5 h-3.5" />
          <span>{{ sortOrder === 'desc' ? '最新在顶' : '正序排列' }}</span>
        </button>
      </div>
    </div>

    <!-- 1. Access Logs Structured View -->
    <div v-if="logType === 'access' && viewMode === 'table'" class="space-y-3">
      <!-- Desktop Access Table -->
      <div v-if="isDesktop" class="rounded-lg border border-border overflow-hidden bg-neutral-950">
        <div
          class="px-4 py-2.5 bg-neutral-900 border-b border-border flex items-center justify-between text-xs"
        >
          <div class="flex items-center gap-2 font-mono text-foreground font-semibold">
            <span class="w-2 h-2 rounded-full bg-emerald-400"></span>
            <span>结构化访问记录 (共 {{ filteredAccessLogs.length }} 条)</span>
          </div>
          <div class="flex items-center gap-2">
            <span
              v-if="selectedInbound"
              class="text-cyan-400 font-mono text-[11px] bg-neutral-950 px-2 py-0.5 rounded border border-border flex items-center gap-1"
            >
              入站节点：{{ selectedInbound }}
              <button
                type="button"
                aria-label="清除入站过滤"
                @click="clearInboundFilter"
                class="hover:text-white"
                title="清除入站过滤"
              >
                ✕
              </button>
            </span>
            <span
              v-if="selectedOutbound"
              class="text-emerald-400 font-mono text-[11px] bg-neutral-950 px-2 py-0.5 rounded border border-border flex items-center gap-1"
            >
              出站分流：{{ selectedOutbound }}
              <button
                type="button"
                aria-label="清除出站过滤"
                @click="clearOutboundFilter"
                class="hover:text-white"
                title="清除出站过滤"
              >
                ✕
              </button>
            </span>
            <span
              v-if="selectedUserEmail"
              class="text-indigo-400 font-mono text-[11px] bg-neutral-950 px-2 py-0.5 rounded border border-border flex items-center gap-1"
            >
              过滤用户：{{ selectedUserEmail }}
              <button
                type="button"
                aria-label="清除用户过滤"
                @click="selectedUserEmail = ''"
                class="hover:text-white"
                title="清除用户过滤"
              >
                ✕
              </button>
            </span>
          </div>
        </div>

        <div class="overflow-x-auto max-h-[620px] overflow-y-auto">
          <table class="w-full text-left text-xs border-collapse font-sans">
            <thead
              class="text-muted-foreground bg-neutral-900 border-b border-border sticky top-0 z-10 text-[11px] font-mono uppercase tracking-wider"
            >
              <tr>
                <th class="py-3 px-4">时间</th>
                <th class="py-3 px-4">用户 Email</th>
                <th class="py-3 px-4">客户端源</th>
                <th class="py-3 px-4">目标地址 / 端口</th>
                <th class="py-3 px-4">路由流向 (入站 → 出站)</th>
                <th class="py-3 px-4 text-center">状态</th>
              </tr>
            </thead>
            <tbody class="divide-y divide-gray-800/50 font-mono text-xs">
              <tr
                v-for="row in filteredAccessLogs"
                :key="row._rowKey"
                class="hover:bg-white/[0.03] transition-colors"
              >
                <td class="py-3 px-4 text-gray-400 whitespace-nowrap">{{ row.time }}</td>

                <!-- User Email -->
                <td class="py-3 px-4 whitespace-nowrap">
                  <span
                    v-if="row.email"
                    @click="selectedUserEmail = row.email"
                    class="px-2.5 py-1 rounded-lg text-[11px] font-semibold bg-indigo-500/10 text-indigo-300 border border-indigo-500/20 hover:bg-indigo-500/20 cursor-pointer transition-all inline-block"
                    title="点击以此用户过滤"
                  >
                    {{ row.email }}
                  </span>
                  <span v-else class="text-gray-500 text-[11px] italic">匿名 / 系统</span>
                </td>

                <!-- Client IP -->
                <td class="py-3 px-4 text-gray-300 whitespace-nowrap">{{ row.from_ip || '-' }}</td>

                <!-- Target Address -->
                <td class="py-3 px-4 text-white font-medium break-all max-w-[280px]">
                  <span class="text-cyan-400 font-semibold">{{ row.protocol || 'TCP' }}</span>
                  <span class="text-gray-500 mx-1">:</span>
                  <span class="text-gray-200">{{ row.target }}</span>
                </td>

                <!-- Routing Decision (Separated Inbound & Outbound) -->
                <td class="py-3 px-4 whitespace-nowrap">
                  <div v-if="row.inbound_tag || row.outbound_tag" class="flex items-center gap-1.5">
                    <span
                      v-if="row.inbound_tag"
                      @click="syncRouteQuery('access', row.inbound_tag)"
                      class="px-2 py-0.5 rounded text-[11px] font-bold font-mono bg-cyan-500/10 text-cyan-300 border border-cyan-500/30 hover:bg-cyan-500/20 cursor-pointer transition-all"
                      :title="'点击以此入站过滤：' + row.inbound_tag"
                    >
                      {{ row.inbound_tag }}
                    </span>
                    <span class="text-gray-500 text-xs">→</span>
                    <span
                      class="px-2 py-0.5 rounded text-[11px] font-bold font-mono border cursor-pointer hover:brightness-125 transition-all"
                      :class="getRouteBadgeClass(row.outbound_tag || row.route)"
                      @click="setFilterOutbound(row.outbound_tag || row.route)"
                      :title="'点击以此出站过滤：' + (row.outbound_tag || row.route || 'direct')"
                    >
                      {{ row.outbound_tag || row.route || 'direct' }}
                    </span>
                  </div>
                  <span
                    v-else
                    class="px-2.5 py-1 rounded-lg text-[11px] font-bold border cursor-pointer hover:brightness-125 transition-all"
                    :class="getRouteBadgeClass(row.route)"
                    @click="setFilterOutbound(row.route)"
                    :title="'点击以此出站过滤：' + (row.route || 'direct')"
                  >
                    {{ row.route || 'direct' }}
                  </span>
                </td>

                <!-- Action / Status -->
                <td class="py-3 px-4 text-center whitespace-nowrap">
                  <span
                    class="px-2 py-0.5 rounded text-[10px] font-semibold font-mono"
                    :class="
                      row.action === 'accepted'
                        ? 'bg-emerald-500/10 text-emerald-400 border border-emerald-500/20'
                        : 'bg-rose-500/10 text-rose-400 border border-rose-500/20'
                    "
                  >
                    {{ row.action || 'accepted' }}
                  </span>
                </td>
              </tr>

              <tr v-if="!filteredAccessLogs.length">
                <td colspan="6" class="text-center py-16 text-gray-500 font-sans text-xs">
                  暂无符合条件的访问记录
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </div>

      <!-- Mobile Access Log Stream -->
      <div v-else class="space-y-2">
        <div
          v-for="row in filteredAccessLogs"
          :key="row._rowKey"
          class="p-3 rounded-lg bg-card border border-border space-y-2 text-xs"
        >
          <div class="flex items-center justify-between text-[11px] font-mono">
            <span class="text-muted-foreground">{{ row.time }}</span>
            <span
              class="px-2 py-0.5 rounded text-[10px] font-bold"
              :class="
                row.action === 'accepted'
                  ? 'bg-emerald-500/15 text-emerald-400 border border-emerald-500/30'
                  : 'bg-rose-500/15 text-rose-400 border border-rose-500/30'
              "
            >
              {{ row.action || 'accepted' }}
            </span>
          </div>

          <div class="font-mono text-xs text-foreground break-all flex items-start gap-1">
            <span class="text-cyan-400 font-bold shrink-0">{{ row.protocol || 'TCP' }}</span>
            <span class="text-muted-foreground">:</span>
            <span class="text-foreground">{{ row.target }}</span>
          </div>

          <div
            class="flex items-center justify-between text-[11px] font-mono pt-1.5 border-t border-border/50"
          >
            <span class="text-indigo-300 font-medium truncate max-w-[140px]">{{
              row.email || '匿名'
            }}</span>
            <div
              v-if="row.inbound_tag || row.outbound_tag"
              class="flex items-center gap-1 shrink-0"
            >
              <span
                v-if="row.inbound_tag"
                @click="syncRouteQuery('access', row.inbound_tag)"
                class="px-1.5 py-0.5 rounded text-[10px] font-bold bg-neutral-900 text-cyan-300 border border-border cursor-pointer hover:bg-neutral-800 transition-all"
                :title="'点击以此入站过滤：' + row.inbound_tag"
              >
                {{ row.inbound_tag }}
              </span>
              <span class="text-muted-foreground text-[10px]">→</span>
              <span
                class="px-1.5 py-0.5 rounded text-[10px] font-bold border cursor-pointer hover:brightness-125 transition-all"
                :class="getRouteBadgeClass(row.outbound_tag || row.route)"
                @click="setFilterOutbound(row.outbound_tag || row.route)"
                :title="'点击以此出站过滤：' + (row.outbound_tag || row.route || 'direct')"
              >
                {{ row.outbound_tag || row.route || 'direct' }}
              </span>
            </div>
            <span
              v-else
              class="px-2 py-0.5 rounded text-[10px] font-bold border shrink-0 cursor-pointer hover:brightness-125 transition-all"
              :class="getRouteBadgeClass(row.route)"
              @click="setFilterOutbound(row.route)"
              :title="'点击以此出站过滤：' + (row.route || 'direct')"
            >
              {{ row.route || 'direct' }}
            </span>
          </div>
        </div>

        <div
          v-if="!filteredAccessLogs.length"
          class="text-center py-12 text-muted-foreground font-sans text-xs rounded-lg bg-card border border-border"
        >
          暂无符合条件的访问记录
        </div>
      </div>
    </div>

    <!-- 2. Error / Diagnostic Structured View -->
    <div v-else-if="logType === 'error' && viewMode === 'table'" class="space-y-3">
      <!-- Desktop Error Table -->
      <div v-if="isDesktop" class="rounded-lg border border-border overflow-hidden bg-neutral-950">
        <div
          class="px-4 py-2.5 bg-neutral-900 border-b border-border flex items-center justify-between text-xs"
        >
          <div class="flex items-center gap-2 font-mono text-foreground font-semibold">
            <span class="w-2 h-2 rounded-full bg-rose-400"></span>
            <span>结构化错误与诊断报告 (共 {{ filteredErrorLogs.length }} 条)</span>
          </div>
          <div class="text-muted-foreground font-mono text-[11px]">后端即时故障诊断</div>
        </div>

        <div class="overflow-x-auto max-h-[620px] overflow-y-auto">
          <table class="w-full text-left text-[13px] border-collapse font-sans">
            <thead
              class="text-muted-foreground bg-neutral-900 border-b border-border sticky top-0 z-10 text-xs font-semibold uppercase tracking-wider"
            >
              <tr>
                <th class="py-3 px-4">时间</th>
                <th class="py-3 px-4">级别</th>
                <th class="py-3 px-4">来源模块</th>
                <th class="py-3 px-4">错误原因与诊断详情</th>
              </tr>
            </thead>
            <tbody class="divide-y divide-gray-800/50 font-mono text-xs">
              <tr
                v-for="row in filteredErrorLogs"
                :key="row._rowKey"
                class="hover:bg-white/[0.03] transition-colors"
              >
                <!-- Time -->
                <td class="py-3 px-4 text-gray-400 whitespace-nowrap">{{ row.time }}</td>

                <!-- Level -->
                <td class="py-3 px-4 whitespace-nowrap">
                  <span
                    class="px-2.5 py-0.5 rounded text-[11px] font-bold border font-mono"
                    :class="getErrorLevelBadge(row.level)"
                  >
                    {{ row.level || 'ERROR' }}
                  </span>
                </td>

                <!-- Module -->
                <td class="py-3 px-4 whitespace-nowrap">
                  <span
                    class="px-2 py-0.5 rounded bg-gray-800/80 text-gray-300 border border-gray-700 text-[11px]"
                  >
                    {{ row.module || 'core' }}
                  </span>
                </td>

                <!-- Message & Diagnosis -->
                <td class="py-3 px-4 text-gray-200 break-all leading-relaxed font-sans text-xs">
                  <div class="flex items-start gap-2">
                    <span class="font-mono text-gray-300">{{ row.message }}</span>
                  </div>
                  <div
                    v-if="row.smartTip"
                    class="mt-1 text-[11px] text-amber-300/90 flex items-center gap-1 font-mono"
                  >
                    <span>💡 诊断建议：{{ row.smartTip }}</span>
                  </div>
                </td>
              </tr>

              <tr v-if="!filteredErrorLogs.length">
                <td colspan="4" class="text-center py-16 text-gray-500 font-sans text-xs">
                  暂无匹配的错误诊断日志 (系统运行平稳)
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </div>

      <!-- Mobile Error Log Stream -->
      <div v-else class="space-y-2">
        <div
          v-for="row in filteredErrorLogs"
          :key="row._rowKey"
          class="p-3 rounded-lg bg-card border border-border space-y-2 text-xs"
        >
          <div class="flex items-center justify-between text-[11px] font-mono">
            <span class="text-muted-foreground">{{ row.time }}</span>
            <span
              class="px-2 py-0.5 rounded text-[10px] font-bold border font-mono"
              :class="getErrorLevelBadge(row.level)"
            >
              {{ row.level || 'ERROR' }}
            </span>
          </div>

          <div class="text-[11px] font-mono text-muted-foreground flex items-center gap-1.5">
            <span
              class="px-1.5 py-0.5 rounded bg-neutral-900 text-neutral-300 border border-border text-[10px]"
              >{{ row.module || 'core' }}</span
            >
          </div>

          <div class="text-xs font-mono text-foreground break-all leading-relaxed">
            {{ row.message }}
          </div>

          <div
            v-if="row.smartTip"
            class="text-[11px] text-amber-300 bg-amber-950/40 p-2.5 rounded-md border border-amber-800/50 font-mono"
          >
            💡 {{ row.smartTip }}
          </div>
        </div>

        <div
          v-if="!filteredErrorLogs.length"
          class="text-center py-12 text-muted-foreground font-sans text-xs rounded-lg bg-card border border-border"
        >
          暂无匹配的错误诊断日志
        </div>
      </div>
    </div>

    <!-- 3. Audit Logs Structured View -->
    <div v-else-if="logType === 'audit'" class="space-y-3">
      <!-- Desktop Audit Table -->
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
            <tbody class="divide-y divide-gray-800/50 font-mono text-xs">
              <tr
                v-for="row in displayedAuditLogs"
                :key="row.id"
                class="hover:bg-white/[0.03] transition-colors"
              >
                <!-- Time -->
                <td class="py-3 px-4 text-gray-400 whitespace-nowrap">
                  {{ formatAuditTime(row.createdAt) }}
                </td>

                <!-- Operator -->
                <td class="py-3 px-4 whitespace-nowrap">
                  <span
                    class="px-2 py-0.5 rounded bg-gray-800/80 text-purple-300 border border-purple-500/20 font-semibold text-[11px]"
                  >
                    {{ row.operator || 'system' }}
                  </span>
                </td>

                <!-- IP -->
                <td class="py-3 px-4 text-gray-300 whitespace-nowrap">{{ row.clientIp || '-' }}</td>

                <!-- Action -->
                <td class="py-3 px-4 whitespace-nowrap">
                  <span
                    class="px-2.5 py-1 rounded-lg text-[11px] font-bold border"
                    :class="getAuditActionBadge(row.action)"
                  >
                    {{ row.action }}
                  </span>
                </td>

                <!-- Target -->
                <td
                  class="py-3 px-4 text-gray-200 font-medium whitespace-nowrap max-w-[150px] truncate"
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
                  class="py-3 px-4 text-gray-300 font-sans text-xs max-w-[280px] truncate"
                  :title="row.details"
                >
                  {{ row.details || '-' }}
                </td>

                <!-- Action / Detail Button -->
                <td class="py-3 px-4 text-center whitespace-nowrap">
                  <button
                    type="button"
                    @click="selectedAuditDetail = row"
                    class="px-2.5 py-1 rounded-lg text-[11px] bg-gray-800/80 hover:bg-gray-700 text-indigo-300 border border-gray-700 transition-colors inline-flex items-center gap-1 font-sans font-medium"
                  >
                    <Eye class="w-3 h-3" />
                    <span>详情</span>
                  </button>
                </td>
              </tr>

              <tr v-if="!displayedAuditLogs.length">
                <td colspan="8" class="text-center py-16 text-gray-500 font-sans text-xs">
                  暂无匹配的管理审查日志
                </td>
              </tr>
            </tbody>
          </table>
        </div>

        <!-- Audit Pagination Bar -->
        <div
          class="px-5 py-3 bg-gray-950/80 border-t border-gray-800 flex items-center justify-between text-xs font-mono"
        >
          <div class="text-gray-400">
            共 {{ auditTotal }} 条记录，当前第 {{ auditPage }} / {{ auditTotalPages }} 页
          </div>
          <div class="flex items-center gap-2">
            <button
              type="button"
              @click="changeAuditPage(auditPage - 1)"
              :disabled="auditPage <= 1"
              class="px-3 py-1.5 rounded-lg border border-gray-800 bg-gray-900 text-gray-300 hover:text-white disabled:opacity-40 disabled:cursor-not-allowed transition-all flex items-center gap-1"
            >
              <ChevronLeft class="w-3.5 h-3.5" />
              <span>上一页</span>
            </button>
            <button
              type="button"
              @click="changeAuditPage(auditPage + 1)"
              :disabled="auditPage >= auditTotalPages"
              class="px-3 py-1.5 rounded-lg border border-gray-800 bg-gray-900 text-gray-300 hover:text-white disabled:opacity-40 disabled:cursor-not-allowed transition-all flex items-center gap-1"
            >
              <span>下一页</span>
              <ChevronRight class="w-3.5 h-3.5" />
            </button>
          </div>
        </div>
      </div>

      <!-- Mobile Audit Log Stream -->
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

          <div class="flex items-center justify-between text-[11px] font-mono">
            <span class="text-purple-300 font-semibold"
              >{{ row.operator || 'system' }} ({{ row.clientIp || '-' }})</span
            >
            <span
              class="px-2 py-0.5 rounded text-[10px] font-bold border"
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
              @click="selectedAuditDetail = row"
              class="px-2.5 py-1 rounded-md text-xs bg-neutral-900 hover:bg-neutral-800 text-indigo-300 border border-border transition-colors flex items-center gap-1 font-sans"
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
          暂无匹配的管理审查日志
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
              @click="changeAuditPage(auditPage - 1)"
              :disabled="auditPage <= 1"
              class="px-2.5 py-1 rounded-md border border-border bg-neutral-900 text-foreground disabled:opacity-40"
            >
              上页
            </button>
            <button
              type="button"
              @click="changeAuditPage(auditPage + 1)"
              :disabled="auditPage >= auditTotalPages"
              class="px-2.5 py-1 rounded-md border border-border bg-neutral-900 text-foreground disabled:opacity-40"
            >
              下页
            </button>
          </div>
        </div>
      </div>
    </div>

    <!-- 4. Terminal High-Contrast Log View (Raw Mode) -->
    <div v-else class="rounded-lg border border-border overflow-hidden bg-neutral-950">
      <!-- Terminal Header -->
      <div
        class="flex items-center justify-between px-3.5 py-2 bg-neutral-900 border-b border-border text-xs"
      >
        <div class="flex items-center gap-2">
          <span class="w-2.5 h-2.5 rounded-full bg-rose-500/80 inline-block"></span>
          <span class="w-2.5 h-2.5 rounded-full bg-amber-500/80 inline-block"></span>
          <span class="w-2.5 h-2.5 rounded-full bg-emerald-500/80 inline-block"></span>
          <span class="ml-2 font-mono text-foreground font-semibold">
            {{ logType === 'access' ? 'xray-access.log' : 'xray-error.log' }}
          </span>
        </div>
        <div class="text-muted-foreground font-mono text-xs">
          展示最近 {{ filteredRawLines.length }} 行
        </div>
      </div>

      <!-- Terminal Output Box -->
      <div
        ref="logBox"
        class="h-[600px] overflow-y-auto p-4 sm:p-5 font-['JetBrains_Mono',monospace] text-[13.5px] leading-[1.7] select-text space-y-0.5 bg-neutral-950 text-foreground"
      >
        <div
          v-for="(item, idx) in filteredRawLines"
          :key="item._rowKey"
          class="py-0.5 px-2 rounded hover:bg-neutral-900 transition-colors flex items-start gap-3"
          :class="highlightLine(item.text)"
        >
          <span
            class="text-muted-foreground select-none shrink-0 w-10 text-right font-mono text-xs pt-0.5"
          >
            {{ Number(idx) + 1 }}
          </span>
          <span class="break-all whitespace-pre-wrap flex-1">{{ item.text }}</span>
        </div>

        <div
          v-if="!filteredRawLines.length"
          class="text-center text-muted-foreground py-24 font-sans text-xs"
        >
          暂无符合条件的日志记录
        </div>
      </div>
    </div>

    <!-- Clear Confirmation Modal -->
    <div
      v-if="showClearModal"
      class="fixed inset-0 z-50 bg-black/75 flex items-center justify-center p-4 animate-fade-in"
    >
      <div class="w-full max-w-md p-5 rounded-lg border border-border bg-card shadow-2xl space-y-4">
        <div class="flex items-center gap-3 text-rose-400">
          <div class="p-2 rounded-md bg-rose-500/10 border border-rose-500/20">
            <AlertTriangle class="w-5 h-5" />
          </div>
          <div>
            <h3 class="text-sm font-bold text-foreground">
              {{
                logType === 'audit'
                  ? '确认清空管理审查日志'
                  : `确认清空 ${logType === 'access' ? '访问' : '错误'} 日志`
              }}
            </h3>
            <p class="text-xs text-muted-foreground mt-0.5">高危维护操作，请谨慎确认</p>
          </div>
        </div>

        <div
          class="bg-rose-950/20 p-3 rounded-md border border-rose-800/40 text-xs text-rose-300 leading-relaxed font-sans"
        >
          <p v-if="logType === 'audit'">
            确定要清空所有管理员操作审查日志吗？清空后历史操作痕迹将不可恢复，且该清空操作本身将被记入新的审计条目。
          </p>
          <p v-else>
            确定要清空当前的
            <strong>xray-{{ logType }}.log</strong> 磁盘文件吗？已记录的数据将被截断置空且无法撤销。
          </p>
        </div>

        <div class="flex items-center justify-end gap-2.5 pt-2 border-t border-border">
          <button
            type="button"
            @click="showClearModal = false"
            :disabled="clearing"
            class="px-3.5 py-1.5 rounded-md text-xs font-semibold text-muted-foreground hover:text-foreground bg-neutral-900 border border-border transition-colors"
          >
            取消
          </button>
          <button
            type="button"
            @click="handleClearConfirm"
            :disabled="clearing"
            class="px-3.5 py-1.5 rounded-md text-xs font-semibold text-white bg-rose-600 hover:bg-rose-500 transition-all flex items-center gap-1.5 disabled:opacity-50"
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
      class="fixed inset-0 z-50 bg-black/75 flex items-center justify-center p-4 animate-fade-in"
    >
      <div
        class="w-full max-w-2xl p-5 rounded-lg border border-border bg-card shadow-2xl space-y-4 max-h-[90vh] flex flex-col"
      >
        <div class="flex items-center justify-between pb-2 border-b border-border">
          <div class="flex items-center gap-2">
            <ShieldCheck class="w-4 h-4 text-purple-400" />
            <h3 class="text-sm font-bold text-foreground">
              审查日志详细记录 #{{ selectedAuditDetail.id }}
            </h3>
          </div>
          <button
            type="button"
            aria-label="关闭"
            @click="selectedAuditDetail = null"
            class="p-1 rounded-md text-muted-foreground hover:text-foreground hover:bg-neutral-800 transition-colors"
          >
            <X class="w-4 h-4" />
          </button>
        </div>

        <div class="space-y-4 overflow-y-auto pr-1">
          <!-- Key Fields Grid -->
          <div class="grid grid-cols-2 sm:grid-cols-3 gap-3 text-xs font-mono">
            <div class="bg-black/40 p-3 rounded-xl border border-gray-800/80">
              <span class="text-gray-500 block text-[11px] mb-1">操作时间</span>
              <span class="text-gray-200">{{
                formatAuditTime(selectedAuditDetail.createdAt)
              }}</span>
            </div>
            <div class="bg-black/40 p-3 rounded-xl border border-gray-800/80">
              <span class="text-gray-500 block text-[11px] mb-1">操作人员</span>
              <span class="text-purple-300 font-semibold">{{
                selectedAuditDetail.operator || 'system'
              }}</span>
            </div>
            <div class="bg-black/40 p-3 rounded-xl border border-gray-800/80">
              <span class="text-gray-500 block text-[11px] mb-1">客户端 IP</span>
              <span class="text-gray-200">{{ selectedAuditDetail.clientIp || '-' }}</span>
            </div>
            <div class="bg-black/40 p-3 rounded-xl border border-gray-800/80">
              <span class="text-gray-500 block text-[11px] mb-1">动作标识</span>
              <span
                class="px-2 py-0.5 rounded text-[10px] font-bold border inline-block"
                :class="getAuditActionBadge(selectedAuditDetail.action)"
              >
                {{ selectedAuditDetail.action }}
              </span>
            </div>
            <div class="bg-black/40 p-3 rounded-xl border border-gray-800/80">
              <span class="text-gray-500 block text-[11px] mb-1">目标对象</span>
              <span class="text-white font-medium">{{ selectedAuditDetail.target || '-' }}</span>
            </div>
            <div class="bg-black/40 p-3 rounded-xl border border-gray-800/80">
              <span class="text-gray-500 block text-[11px] mb-1">执行状态</span>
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
            <span class="text-xs font-semibold text-gray-300">变更记录详情与载荷</span>
            <div
              class="bg-black/60 p-4 rounded-xl border border-gray-800 font-mono text-xs text-gray-200 break-all whitespace-pre-wrap select-text max-h-[280px] overflow-y-auto leading-relaxed"
            >
              {{ selectedAuditDetail.details || '(无附加详情)' }}
            </div>
          </div>
        </div>

        <div class="pt-3 border-t border-gray-800 flex justify-end">
          <button
            type="button"
            @click="selectedAuditDetail = null"
            class="px-4 py-2 rounded-xl text-xs font-semibold text-white bg-indigo-600 hover:bg-indigo-500 transition-colors shadow-md"
          >
            关闭
          </button>
        </div>
      </div>
    </div>
  </div>
  </div>
</template>

<script setup lang="ts">
import { ref, shallowRef, computed, watch, onMounted, onUnmounted } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import {
  RefreshCw,
  Search,
  Table,
  Terminal,
  User,
  ShieldAlert,
  ArrowUpDown,
  Radio,
  Send,
  ShieldCheck,
  Trash2,
  Eye,
  ChevronLeft,
  ChevronRight,
  X,
  AlertTriangle,
  Copy,
} from 'lucide-vue-next'
import api, { getNodeCommandStatus, type RemoteLogResponse } from '../api'
import { toast } from '../utils/toast'
import { copyText } from '../utils/clipboard'
import { useActiveNode } from '../composables/useActiveNode'

const route = useRoute()
const router = useRouter()
const { activeNodeId, activeNode, nodesList, loadNodes } = useActiveNode()

const parseQueryNodeId = (raw: unknown): number | null => {
  const val = Array.isArray(raw) ? raw[0] : raw
  if (typeof val !== 'string') return null
  const trimmed = val.trim()
  if (!/^\d+$/.test(trimmed)) return null
  const parsed = Number(trimmed)
  return Number.isInteger(parsed) && parsed >= 0 ? parsed : null
}

// 页内局部查看目标节点：优先使用 ?nodeId=，绝不覆盖全局 activeNodeId
const routeNodeId = computed<number | null>(() => parseQueryNodeId(route.query.nodeId))
const effectiveNodeId = computed<number>(() =>
  routeNodeId.value !== null ? routeNodeId.value : activeNodeId.value
)
const isEffectiveRemoteNode = computed<boolean>(() => effectiveNodeId.value > 0)
const effectiveNode = computed(() => {
  const nid = effectiveNodeId.value
  if (nid <= 0) return null
  return (
    nodesList.value.find((n) => n.id === nid) ||
    (activeNode.value?.id === nid ? activeNode.value : null)
  )
})

// 远端节点按需日志状态
const remoteService = ref<'xray' | 'xray-agent'>('xray')
const remoteLines = ref<number>(100)
const remoteLoading = ref(false)
const remoteError = ref('')
const remoteKeyword = ref('')
const remoteSortOrder = ref<'asc' | 'desc'>('asc')
const remoteLogResult = shallowRef<RemoteLogResponse | null>(null)
let remoteRequestSeq = 0
let remotePollTimer: ReturnType<typeof setInterval> | null = null
let remotePollInFlight = false

const viewMode = ref<'table' | 'terminal'>('table')
const logType = ref<'access' | 'error' | 'audit'>('access')
const autoRefresh = ref(false)
const loading = ref(false)
const clearing = ref(false)
const sortOrder = ref<'desc' | 'asc'>('desc')
const searchKeyword = ref('')
const selectedUserEmail = ref('')
const selectedInbound = ref('')
const selectedOutbound = ref('')
const selectedLevel = ref('')
const selectedAction = ref('')
const maxLines = ref(200)

let currentRequestId = 0
let isUnmounted = false

// 审计分页状态
const auditPage = ref(1)
const auditPageSize = ref(50)
const auditTotal = ref(0)
const auditTotalPages = computed(() =>
  Math.max(1, Math.ceil(auditTotal.value / auditPageSize.value))
)

// 弹窗状态
const showClearModal = ref(false)
const selectedAuditDetail = ref<any | null>(null)

// 使用 shallowRef 避免深层响应式开销
const rawAccessEntries = shallowRef<any[]>([])
const rawErrorEntries = shallowRef<any[]>([])
const rawLines = shallowRef<string[]>([])
const auditEntries = shallowRef<any[]>([])
const knownUsers = ref<any[]>([])
const knownInbounds = ref<any[]>([])
const knownOutbounds = ref<any[]>([])
let timer: ReturnType<typeof setInterval> | null = null
let pollInFlight = false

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

const searchPlaceholder = computed(() => {
  if (logType.value === 'access') return '快速搜索关键词 (如 IP、目标域名、分流出站)...'
  if (logType.value === 'error') return '快速搜索错误内容 (如 DNS, account, timeout, rejected)...'
  return '搜索审计记录 (操作人、目标对象、动作或详情)...'
})

const toggleSortOrder = () => {
  sortOrder.value = sortOrder.value === 'desc' ? 'asc' : 'desc'
}

const clearKeyword = () => {
  searchKeyword.value = ''
  if (logType.value === 'audit') {
    auditPage.value = 1
    fetchLogs()
  }
}

const handleKeywordSearch = () => {
  if (logType.value === 'audit') {
    auditPage.value = 1
    fetchLogs()
  }
}

const syncRouteQuery = (type: 'access' | 'error' | 'audit', inbound?: string) => {
  const currentType = (route.query.type as string) || 'access'
  const currentInbound = (route.query.inbound as string) || ''
  const targetType = type
  const targetInbound = type === 'access' ? inbound || '' : ''

  if (currentType === targetType && currentInbound === targetInbound) {
    fetchLogs()
    return
  }

  const nextQuery: Record<string, string> = {}
  if (routeNodeId.value !== null) {
    nextQuery.nodeId = String(routeNodeId.value)
  }
  if (targetType !== 'access') {
    nextQuery.type = targetType
  }
  if (targetType === 'access' && targetInbound) {
    nextQuery.inbound = targetInbound
  }
  router.push({ query: nextQuery })
}

const onInboundSelectChange = () => {
  syncRouteQuery('access', selectedInbound.value)
}

const clearInboundFilter = () => {
  selectedInbound.value = ''
  onInboundSelectChange()
}

const clearOutboundFilter = () => {
  selectedOutbound.value = ''
  fetchLogs()
}

const switchType = (type: 'access' | 'error' | 'audit') => {
  if (logType.value === type) return
  syncRouteQuery(type)
}

const fetchLogs = async () => {
  if (logType.value !== 'audit' && isEffectiveRemoteNode.value) return
  const requestId = ++currentRequestId
  loading.value = true
  try {
    if (logType.value === 'audit') {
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
    } else {
      const params = new URLSearchParams()
      params.append('type', logType.value)
      params.append('lines', maxLines.value.toString())
      if (logType.value === 'access') {
        if (selectedInbound.value) {
          params.append('inbound', selectedInbound.value)
        }
        if (selectedOutbound.value) {
          params.append('outbound', selectedOutbound.value)
        }
      } else if (logType.value === 'error') {
        if (selectedLevel.value) {
          params.append('level', selectedLevel.value)
        }
      }
      if (searchKeyword.value) {
        params.append('keyword', searchKeyword.value)
      }

      const res: any = await api.get(`/logs?${params.toString()}`)
      if (isUnmounted || requestId !== currentRequestId) return
      if (res) {
        rawAccessEntries.value = res.access || []
        rawErrorEntries.value = res.errors || []
        rawLines.value = res.lines || []
      }
    }
  } catch (err: any) {
    if (isUnmounted || requestId !== currentRequestId) return
    console.error('Failed to fetch logs', err)
    toast.error('获取日志失败：' + (err?.message || err))
  } finally {
    if (!isUnmounted && requestId === currentRequestId) {
      loading.value = false
    }
  }
}

watch(
  () => [route.query.type, route.query.inbound, route.query.nodeId],
  ([rawType, rawInbound], oldVal) => {
    const oldType = oldVal ? oldVal[0] : undefined
    const strType = typeof rawType === 'string' ? rawType : ''
    const validType: 'access' | 'error' | 'audit' =
      strType === 'error' || strType === 'audit' ? strType : 'access'

    logType.value = validType

    if (validType === 'access') {
      const tag = typeof rawInbound === 'string' ? rawInbound.trim() : ''
      const tagChanged = tag !== selectedInbound.value
      selectedInbound.value = tag
      if (tag && (tagChanged || oldType !== validType)) {
        selectedUserEmail.value = ''
        selectedOutbound.value = ''
        searchKeyword.value = ''
      }
      if (effectiveNodeId.value > 0 && tag) {
        remoteKeyword.value = tag
      }
    } else {
      selectedInbound.value = ''
      selectedOutbound.value = ''
    }

    rawAccessEntries.value = []
    rawErrorEntries.value = []
    rawLines.value = []
    if (validType === 'audit') {
      auditEntries.value = []
      auditPage.value = 1
      viewMode.value = 'table'
    }

    fetchLogs()
  },
  { immediate: true }
)

const fetchUsers = async () => {
  try {
    const uList: any = await api.get('/users')
    knownUsers.value = uList || []
  } catch (e) {
    console.error(e)
  }
}

const fetchInbounds = async () => {
  try {
    const inbounds: any = await api.get('/inbounds')
    knownInbounds.value = inbounds || []
  } catch (e) {
    console.error(e)
  }
}

const fetchOutbounds = async () => {
  try {
    const outbounds: any = await api.get('/outbounds')
    knownOutbounds.value = outbounds || []
  } catch (e) {
    console.error(e)
  }
}

const changeAuditPage = (page: number) => {
  if (page < 1 || page > auditTotalPages.value) return
  auditPage.value = page
  fetchLogs()
}

const pollLogs = async () => {
  if (pollInFlight || loading.value) return
  pollInFlight = true
  try {
    await fetchLogs()
  } finally {
    pollInFlight = false
  }
}

const toggleAutoRefresh = () => {
  autoRefresh.value = !autoRefresh.value
  if (autoRefresh.value) {
    if (timer) clearInterval(timer)
    timer = setInterval(pollLogs, 5000)
  } else if (timer) {
    clearInterval(timer)
    timer = null
  }
}

const handleClearConfirm = async () => {
  clearing.value = true
  try {
    if (logType.value === 'audit') {
      await api.delete('/audit-logs')
      toast.success('操作审查记录已清空')
    } else {
      await api.post(`/logs/clear?type=${logType.value}`)
      toast.success(`Xray ${logType.value === 'access' ? '访问' : '错误'}日志已清空`)
    }
    showClearModal.value = false
    await fetchLogs()
  } catch (err: any) {
    toast.error('清空失败：' + (err?.message || err))
  } finally {
    clearing.value = false
  }
}

// 收集所有已知与日志中解析出的 User Email
const userOptions = computed(() => {
  const emailSet = new Set<string>()
  for (const u of knownUsers.value) {
    if (u.email) emailSet.add(u.email)
  }
  for (const item of rawAccessEntries.value) {
    if (item.email) emailSet.add(item.email)
  }
  return Array.from(emailSet)
})

// 收集所有入站 Tag (已知入站 + 访问日志解析)
const inboundOptions = computed(() => {
  const tagSet = new Set<string>()
  if (selectedInbound.value) {
    tagSet.add(selectedInbound.value)
  }
  for (const inb of knownInbounds.value) {
    if (inb.tag) tagSet.add(inb.tag)
  }
  for (const item of rawAccessEntries.value) {
    if (item.inbound_tag) tagSet.add(item.inbound_tag)
  }
  return Array.from(tagSet)
})

// 收集所有出站 Tag (已知出站 + 访问日志解析)
const outboundOptions = computed(() => {
  const tagSet = new Set<string>()
  if (selectedOutbound.value) {
    tagSet.add(selectedOutbound.value)
  }
  for (const out of knownOutbounds.value) {
    if (out.tag) tagSet.add(out.tag)
  }
  for (const item of rawAccessEntries.value) {
    if (item.outbound_tag) tagSet.add(item.outbound_tag)
  }
  return Array.from(tagSet)
})

const setFilterOutbound = (tag: string) => {
  if (!tag) return
  selectedOutbound.value = tag
  fetchLogs()
}

const withStableKeys = <T extends Record<string, any>>(
  items: T[],
  getBaseKey: (item: T) => string
): (T & { _rowKey: string })[] => {
  const counts = new Map<string, number>()
  return items.map((item) => {
    const base = getBaseKey(item)
    const seq = counts.get(base) || 0
    counts.set(base, seq + 1)
    return { ...item, _rowKey: `${base}#${seq}` }
  })
}

const keyedAccessEntries = computed(() =>
  withStableKeys(
    rawAccessEntries.value,
    (item) =>
      item.raw ||
      `${item.time || ''}|${item.from_ip || ''}|${item.target || ''}|${item.inbound_tag || ''}|${item.outbound_tag || item.route || ''}|${item.email || ''}`
  )
)

const keyedErrorEntries = computed(() =>
  withStableKeys(
    rawErrorEntries.value,
    (item) =>
      item.raw ||
      `${item.time || ''}|${item.level || ''}|${item.module || ''}|${item.message || ''}`
  )
)

const keyedRawLines = computed(() => {
  if (!rawLines.value) return []
  const counts = new Map<string, number>()
  return rawLines.value.map((text: string) => {
    const seq = counts.get(text) || 0
    counts.set(text, seq + 1)
    return { text, _rowKey: `${text}#${seq}` }
  })
})

// 1. 结构化 Access 访问日志
const filteredAccessLogs = computed(() => {
  if (logType.value !== 'access') return []

  const kw = searchKeyword.value.toLowerCase()
  const filterEmail = selectedUserEmail.value.toLowerCase()
  const targetInbound = selectedInbound.value
  const targetOutbound = selectedOutbound.value

  const list = keyedAccessEntries.value.filter((item) => {
    if (filterEmail && (!item.email || !item.email.toLowerCase().includes(filterEmail))) {
      return false
    }
    if (targetInbound) {
      if (!item.inbound_tag || item.inbound_tag !== targetInbound) {
        return false
      }
    }
    if (targetOutbound) {
      if (!item.outbound_tag || item.outbound_tag !== targetOutbound) {
        return false
      }
    }
    if (kw) {
      const match =
        (item.target && item.target.toLowerCase().includes(kw)) ||
        (item.from_ip && item.from_ip.includes(kw)) ||
        (item.route && item.route.toLowerCase().includes(kw)) ||
        (item.inbound_tag && item.inbound_tag.toLowerCase().includes(kw)) ||
        (item.outbound_tag && item.outbound_tag.toLowerCase().includes(kw)) ||
        (item.email && item.email.toLowerCase().includes(kw))
      if (!match) return false
    }
    return true
  })

  return sortOrder.value === 'desc' ? [...list].reverse() : list
})

// 2. 结构化 Error 诊断日志
const filteredErrorLogs = computed(() => {
  if (logType.value !== 'error') return []

  const kw = searchKeyword.value.toLowerCase()
  const filterLvl = selectedLevel.value.toUpperCase()

  const list = keyedErrorEntries.value.filter((item) => {
    if (filterLvl && item.level !== filterLvl) {
      return false
    }
    if (kw) {
      const match =
        (item.message && item.message.toLowerCase().includes(kw)) ||
        (item.module && item.module.toLowerCase().includes(kw)) ||
        (item.smartTip && item.smartTip.toLowerCase().includes(kw))
      if (!match) return false
    }
    return true
  })

  return sortOrder.value === 'desc' ? [...list].reverse() : list
})

// 3. 结构化 Audit 审计日志展示
const displayedAuditLogs = computed(() => {
  if (logType.value !== 'audit') return []
  const list = auditEntries.value
  return sortOrder.value === 'asc' ? [...list].reverse() : list
})

// 4. 原始终端高亮筛选
const filteredRawLines = computed(() => {
  if (!keyedRawLines.value.length) return []
  const kw = searchKeyword.value.toLowerCase()
  const filterEmail = selectedUserEmail.value.toLowerCase()
  const targetInbound = selectedInbound.value
  const filterLvl = selectedLevel.value.toLowerCase()

  const list = keyedRawLines.value.filter(({ text: line }) => {
    const l = line.toLowerCase()
    if (kw && !l.includes(kw)) return false
    if (logType.value === 'access') {
      if (filterEmail && !l.includes(filterEmail)) return false
      if (targetInbound) {
        const tag1 = `[${targetInbound} ->`
        const tag2 = `[${targetInbound}]`
        const tag3 = `[${targetInbound} >>`
        if (!line.includes(tag1) && !line.includes(tag2) && !line.includes(tag3)) return false
      }
      if (selectedOutbound.value) {
        const out1 = `-> ${selectedOutbound.value}]`
        const out2 = `>> ${selectedOutbound.value}]`
        const out3 = `[${selectedOutbound.value}]`
        if (!line.includes(out1) && !line.includes(out2) && !line.includes(out3)) return false
      }
    }
    if (logType.value === 'error' && filterLvl && !l.includes(filterLvl)) return false
    return true
  })

  return sortOrder.value === 'desc' ? [...list].reverse() : list
})

const getRouteBadgeClass = (route: string) => {
  if (!route) return 'bg-gray-800 text-gray-400 border-gray-700'
  if (route.includes('warp')) return 'bg-cyan-500/10 text-cyan-300 border-cyan-500/30'
  if (route.includes('direct')) return 'bg-emerald-500/10 text-emerald-300 border-emerald-500/30'
  if (route.includes('block')) return 'bg-rose-500/10 text-rose-300 border-rose-500/30'
  return 'bg-indigo-500/10 text-indigo-300 border-indigo-500/30'
}

const getErrorLevelBadge = (level: string) => {
  const l = (level || '').toUpperCase()
  if (l.includes('ERROR')) return 'bg-rose-500/15 text-rose-400 border-rose-500/30'
  if (l.includes('WARN')) return 'bg-amber-500/15 text-amber-400 border-amber-500/30'
  if (l.includes('INFO')) return 'bg-cyan-500/15 text-cyan-400 border-cyan-500/30'
  return 'bg-gray-800 text-gray-300 border-gray-700'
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
  return 'bg-gray-800 text-gray-300 border-gray-700'
}

const formatAuditTime = (timeStr: string) => {
  if (!timeStr) return '-'
  try {
    const d = new Date(timeStr)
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

const highlightLine = (line: string) => {
  const lower = line.toLowerCase()
  if (lower.includes('warn') || lower.includes('[warning]')) return 'text-amber-300 bg-amber-500/5'
  if (
    lower.includes('error') ||
    lower.includes('[error]') ||
    lower.includes('failed') ||
    lower.includes('rejected')
  )
    return 'text-rose-300 bg-rose-500/10 font-bold'
  if (lower.includes('accepted')) return 'text-emerald-300'
  if (lower.includes('warp')) return 'text-cyan-300'
  if (lower.includes('doh')) return 'text-indigo-300'
  return 'text-gray-300'
}

const handleVisibilityChange = () => {
  if (document.hidden) {
    if (timer) {
      clearInterval(timer)
      timer = null
    }
  } else {
    if (autoRefresh.value) {
      pollLogs()
      if (!timer) {
        timer = setInterval(pollLogs, 5000)
      }
    }
  }
}

const stopRemotePolling = () => {
  if (remotePollTimer) {
    clearInterval(remotePollTimer)
    remotePollTimer = null
  }
  remotePollInFlight = false
}

const startRemotePolling = (nodeId: number, commandId: string, reqSeq: number) => {
  stopRemotePolling()
  const pollOnce = async () => {
    if (isUnmounted || reqSeq !== remoteRequestSeq || effectiveNodeId.value !== nodeId) {
      stopRemotePolling()
      return
    }
    if (remotePollInFlight) return
    remotePollInFlight = true
    try {
      const snap = await getNodeCommandStatus(nodeId, commandId)
      if (isUnmounted || reqSeq !== remoteRequestSeq || effectiveNodeId.value !== nodeId) {
        return
      }
      if (snap.status === 'queued' || snap.status === 'dispatched') {
        remoteLogResult.value = {
          nodeId,
          service: remoteLogResult.value?.service || remoteService.value,
          lines: remoteLogResult.value?.lines || [],
          cached: false,
          pending: true,
          commandId: snap.id,
          status: snap.status,
        }
        return
      }
      stopRemotePolling()
      if (snap.status === 'succeeded') {
        remoteError.value = ''
        remoteLogResult.value = {
          nodeId,
          service: snap.logResult?.service || remoteService.value,
          lines: Array.isArray(snap.logResult?.lines) ? snap.logResult.lines : [],
          cached: false,
          pending: false,
          commandId: snap.id,
          status: 'succeeded',
          collectedAt: snap.logResult?.collectedAt || snap.updatedAt,
        }
        return
      }
      const errMsg =
        snap.error ||
        (snap.status === 'expired' ? '采集指令已超时过期，请重新拉取' : '远端节点采集日志失败')
      remoteError.value = errMsg
      remoteLogResult.value = {
        nodeId,
        service: remoteLogResult.value?.service || remoteService.value,
        lines: [],
        cached: false,
        pending: false,
        commandId: snap.id,
        status: snap.status,
        error: errMsg,
      }
    } catch (err: any) {
      if (isUnmounted || reqSeq !== remoteRequestSeq || effectiveNodeId.value !== nodeId) {
        return
      }
      stopRemotePolling()
      const msg = typeof err === 'string' ? err : err?.message || '查询远端日志状态失败'
      remoteError.value = msg
      remoteLogResult.value = {
        nodeId,
        service: remoteLogResult.value?.service || remoteService.value,
        lines: [],
        cached: false,
        pending: false,
        commandId,
        status: 'failed',
        error: msg,
      }
      toast.error('查询远端日志状态失败：' + msg)
    } finally {
      remotePollInFlight = false
    }
  }

  remotePollTimer = setInterval(() => {
    void pollOnce()
  }, 2000)
}

const fetchRemoteLogs = async () => {
  const nodeId = effectiveNodeId.value
  if (nodeId <= 0) return
  stopRemotePolling()
  const reqSeq = ++remoteRequestSeq
  remoteLoading.value = true
  remoteError.value = ''
  try {
    const params = new URLSearchParams()
    params.append('nodeId', String(nodeId))
    params.append('service', remoteService.value)
    params.append('lines', String(remoteLines.value))
    params.append('refresh', 'true')

    const res = await api.get<RemoteLogResponse>(`/logs?${params.toString()}`)
    if (isUnmounted || reqSeq !== remoteRequestSeq || effectiveNodeId.value !== nodeId) return
    remoteLogResult.value = res || null
    if (res?.error) {
      remoteError.value = res.error
    } else if (res?.pending && res.commandId) {
      startRemotePolling(nodeId, res.commandId, reqSeq)
    }
  } catch (err: any) {
    if (isUnmounted || reqSeq !== remoteRequestSeq || effectiveNodeId.value !== nodeId) return
    const msg = typeof err === 'string' ? err : err?.message || '拉取远端日志失败'
    remoteError.value = msg
    toast.error('拉取远端日志失败：' + msg)
  } finally {
    if (!isUnmounted && reqSeq === remoteRequestSeq) {
      remoteLoading.value = false
    }
  }
}

const remoteCollectedTimeText = computed(() => {
  const raw = remoteLogResult.value?.collectedAt
  if (!raw) return ''
  try {
    const date = new Date(raw)
    if (Number.isNaN(date.getTime())) return ''
    return date.toLocaleTimeString('zh-CN', { hour12: false })
  } catch {
    return ''
  }
})

const filteredRemoteLines = computed(() => {
  const lines = remoteLogResult.value?.lines
  if (!Array.isArray(lines) || lines.length === 0) return []
  const kw = remoteKeyword.value.trim().toLowerCase()
  const counts = new Map<string, number>()
  const keyed = lines
    .filter((line) => !kw || line.toLowerCase().includes(kw))
    .map((text) => {
      const seq = counts.get(text) || 0
      counts.set(text, seq + 1)
      return { text, _rowKey: `${text}#${seq}` }
    })
  return remoteSortOrder.value === 'desc' ? [...keyed].reverse() : keyed
})

const copyRemoteLogs = () => {
  if (!filteredRemoteLines.value.length) return
  const text = filteredRemoteLines.value.map((item) => item.text).join('\n')
  copyText(text, '远端日志已复制')
}

watch(remoteService, () => {
  stopRemotePolling()
  remoteRequestSeq++
  remoteLoading.value = false
  remoteLogResult.value = null
  remoteError.value = ''
})

watch(activeNodeId, (newId, oldId) => {
  if (oldId !== undefined && newId !== oldId && route.query.nodeId !== undefined) {
    const nextQuery = { ...route.query }
    delete nextQuery.nodeId
    router.replace({ query: nextQuery })
  }
})

watch(effectiveNodeId, (newId, oldId) => {
  stopRemotePolling()
  remoteRequestSeq++
  remoteLoading.value = false
  remoteLogResult.value = null
  remoteError.value = ''
  const queryInbound = typeof route.query.inbound === 'string' ? route.query.inbound.trim() : ''
  remoteKeyword.value = newId > 0 && queryInbound ? queryInbound : ''
  if (newId > 0) {
    if (nodesList.value.length === 0) {
      void loadNodes(false, { silent: true })
    }
    if (timer) {
      clearInterval(timer)
      timer = null
    }
    autoRefresh.value = false
  } else if (oldId !== undefined && oldId > 0) {
    if (knownUsers.value.length === 0) fetchUsers()
    if (knownInbounds.value.length === 0) fetchInbounds()
    if (knownOutbounds.value.length === 0) fetchOutbounds()
    fetchLogs()
  }
})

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
  if (isEffectiveRemoteNode.value) {
    if (nodesList.value.length === 0) {
      void loadNodes(false, { silent: true })
    }
  } else {
    fetchUsers()
    fetchInbounds()
    fetchOutbounds()
  }
  document.addEventListener('visibilitychange', handleVisibilityChange)
})

onUnmounted(() => {
  isUnmounted = true
  remoteRequestSeq++
  stopRemotePolling()
  if (timer) {
    clearInterval(timer)
    timer = null
  }
  if (mediaQueryList) {
    if (typeof mediaQueryList.removeEventListener === 'function') {
      mediaQueryList.removeEventListener('change', handleMediaChange)
    } else if (typeof (mediaQueryList as any).removeListener === 'function') {
      ;(mediaQueryList as any).removeListener(handleMediaChange)
    }
    mediaQueryList = null
  }
  document.removeEventListener('visibilitychange', handleVisibilityChange)
})
</script>
