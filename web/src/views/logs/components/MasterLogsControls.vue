<template>
  <div class="space-y-4">
    <!-- Header & Controls Bar -->
    <div
      class="flex flex-col lg:flex-row items-start lg:items-center justify-between gap-3 pb-2 border-b border-border/60"
    >
      <div>
        <div v-if="!embedded" class="flex items-center gap-2">
          <h1 class="text-lg font-semibold text-foreground tracking-tight">
            {{ isEffectiveRemoteNode ? '面板审计日志' : '运行、访问与审计日志' }}
          </h1>
          <span
            class="text-[10px] px-2 py-0.5 rounded font-mono bg-neutral-900 text-cyan-400 border border-border"
          >
            {{ isEffectiveRemoteNode ? 'Panel Audit' : 'Lightweight Inspector' }}
          </span>
        </div>
        <p class="text-xs text-muted-foreground" :class="{ 'mt-0.5': !embedded }">
          {{
            isEffectiveRemoteNode
              ? '全站管理员操作审计轨迹与配置变更明细 (SQLite WAL 存储)'
              : embedded
                ? '后端定块秒级解析本机 Xray 客户端访问流向、路由决策与错误诊断'
                : '后端定块秒级解析 Xray 客户端访问流向、路由决策、错误诊断与管理审计轨迹'
          }}
        </p>
      </div>

      <div class="flex flex-wrap items-center gap-2">
        <div
          v-if="logType !== 'audit'"
          class="bg-neutral-900 p-0.5 rounded-md border border-border flex"
        >
          <button
            type="button"
            @click="$emit('update:viewMode', 'table')"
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
            @click="$emit('update:viewMode', 'terminal')"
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

        <div
          v-if="!isEffectiveRemoteNode"
          class="bg-neutral-900 p-0.5 rounded-md border border-border flex"
        >
          <button
            type="button"
            @click="$emit('switchType', 'access')"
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
            @click="$emit('switchType', 'error')"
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
            v-if="!embedded"
            type="button"
            @click="$emit('switchType', 'audit')"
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

        <button
          v-if="!isEffectiveRemoteNode && logType !== 'audit'"
          type="button"
          @click="$emit('toggleAutoRefresh')"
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

        <button
          v-if="logType !== 'audit'"
          type="button"
          aria-label="手动刷新"
          @click="$emit('fetchLogs')"
          :disabled="loading"
          class="p-1.5 rounded-md bg-neutral-950 hover:bg-neutral-900 text-muted-foreground hover:text-foreground border border-border transition-colors"
          title="手动刷新"
        >
          <RefreshCw class="w-3.5 h-3.5" :class="{ 'animate-spin': loading }" />
        </button>

        <button
          v-if="logType !== 'audit'"
          type="button"
          @click="$emit('openClear')"
          class="px-2.5 py-1.5 rounded-md bg-rose-500/10 hover:bg-rose-500/20 text-rose-400 border border-rose-500/30 transition-all flex items-center gap-1 text-xs font-semibold"
          title="清空日志文件"
        >
          <Trash2 class="w-3.5 h-3.5" />
          <span>清空日志</span>
        </button>
      </div>
    </div>

    <!-- Filters & Selectors Card -->
    <div
      v-if="logType !== 'audit'"
      class="p-3 rounded-lg bg-card border border-border flex flex-col md:flex-row items-stretch md:items-center justify-between gap-2.5"
    >
      <div
        class="flex items-center gap-2 flex-1 bg-neutral-950 px-2.5 py-1.5 rounded-md border border-border focus-within:ring-1 focus-within:ring-ring transition-colors"
      >
        <Search class="w-3.5 h-3.5 text-muted-foreground shrink-0" />
        <input
          :value="searchKeyword"
          @input="$emit('update:searchKeyword', ($event.target as HTMLInputElement).value)"
          @keyup.enter="$emit('fetchLogs')"
          type="text"
          :placeholder="searchPlaceholder"
          class="w-full bg-transparent text-foreground focus:outline-none placeholder:text-muted-foreground font-mono text-xs"
        />
        <button
          v-if="searchKeyword"
          type="button"
          aria-label="清除搜索关键字"
          @click="$emit('clearKeyword')"
          class="text-muted-foreground hover:text-foreground text-xs"
        >
          ✕
        </button>
      </div>

      <div class="flex flex-wrap items-center gap-2 shrink-0">
        <div
          v-if="logType === 'access'"
          class="flex items-center gap-1.5 bg-black/40 px-3 py-1.5 rounded-xl border border-gray-800 text-xs"
        >
          <Radio class="w-3.5 h-3.5 text-cyan-400 shrink-0" />
          <span class="text-gray-400 shrink-0">入站:</span>
          <select
            :value="selectedInbound"
            @change="$emit('inboundChange', ($event.target as HTMLSelectElement).value)"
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

        <div
          v-if="logType === 'access'"
          class="flex items-center gap-1.5 bg-black/40 px-3 py-1.5 rounded-xl border border-gray-800 text-xs"
        >
          <Send class="w-3.5 h-3.5 text-emerald-400 shrink-0" />
          <span class="text-gray-400 shrink-0">出站:</span>
          <select
            :value="selectedOutbound"
            @change="$emit('outboundChange', ($event.target as HTMLSelectElement).value)"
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

        <div
          v-if="logType === 'access'"
          class="flex items-center gap-1.5 bg-black/40 px-3 py-1.5 rounded-xl border border-gray-800 text-xs"
        >
          <User class="w-3.5 h-3.5 text-indigo-400 shrink-0" />
          <span class="text-gray-400 shrink-0">用户:</span>
          <select
            :value="selectedUserEmail"
            @change="$emit('update:selectedUserEmail', ($event.target as HTMLSelectElement).value)"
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

        <div
          v-else-if="logType === 'error'"
          class="flex items-center gap-1.5 bg-black/40 px-3 py-1.5 rounded-xl border border-gray-800 text-xs"
        >
          <ShieldAlert class="w-3.5 h-3.5 text-amber-400 shrink-0" />
          <span class="text-gray-400 shrink-0">级别:</span>
          <select
            :value="selectedLevel"
            @change="$emit('levelChange', ($event.target as HTMLSelectElement).value)"
            class="bg-transparent text-white font-mono font-medium focus:outline-none cursor-pointer pr-2 text-xs"
          >
            <option value="" class="bg-gray-900 text-gray-300">全部级别</option>
            <option value="ERROR" class="bg-gray-900 text-rose-400">仅 Error (错误)</option>
            <option value="WARN" class="bg-gray-900 text-amber-400">仅 Warn (警告)</option>
            <option value="INFO" class="bg-gray-900 text-cyan-400">仅 Info (信息)</option>
          </select>
        </div>

        <select
          :value="maxLines"
          @change="$emit('maxLinesChange', Number(($event.target as HTMLSelectElement).value))"
          class="bg-black/40 text-gray-300 px-3 py-2 rounded-xl border border-gray-800 text-xs font-mono focus:outline-none cursor-pointer"
        >
          <option :value="100">100 行</option>
          <option :value="200">200 行</option>
          <option :value="500">500 行</option>
          <option :value="1000">1000 行</option>
        </select>

        <button
          type="button"
          @click="$emit('toggleSortOrder')"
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
  </div>
</template>

<script setup lang="ts">
import {
  ArrowUpDown,
  Radio,
  RefreshCw,
  Search,
  Send,
  ShieldAlert,
  Table,
  Terminal,
  Trash2,
  User,
} from 'lucide-vue-next'
import type { LogType } from '../composables/useMasterLogs'

defineProps<{
  embedded?: boolean
  isEffectiveRemoteNode: boolean
  viewMode: 'table' | 'terminal'
  logType: LogType
  autoRefresh: boolean
  loading: boolean
  sortOrder: 'desc' | 'asc'
  searchKeyword: string
  searchPlaceholder: string
  selectedInbound: string
  selectedOutbound: string
  selectedUserEmail: string
  selectedLevel: string
  maxLines: number
  inboundOptions: string[]
  outboundOptions: string[]
  userOptions: string[]
}>()

defineEmits<{
  (e: 'update:viewMode', value: 'table' | 'terminal'): void
  (e: 'update:searchKeyword', value: string): void
  (e: 'update:selectedUserEmail', value: string): void
  (e: 'switchType', type: LogType): void
  (e: 'toggleAutoRefresh'): void
  (e: 'fetchLogs'): void
  (e: 'openClear'): void
  (e: 'clearKeyword'): void
  (e: 'inboundChange', value: string): void
  (e: 'outboundChange', value: string): void
  (e: 'levelChange', value: string): void
  (e: 'maxLinesChange', value: number): void
  (e: 'toggleSortOrder'): void
}>()
</script>
