<template>
  <div class="space-y-4">
    <!-- Header & On-Demand Controls -->
    <div
      class="flex flex-col lg:flex-row items-start lg:items-center justify-between gap-3 pb-2 border-b border-border/60"
    >
      <div>
        <div v-if="!embedded" class="flex items-center gap-2 flex-wrap">
          <h1 class="text-lg font-semibold text-foreground tracking-tight">远端节点按需日志</h1>
          <span
            class="px-2 py-0.5 rounded text-[10px] font-mono bg-sky-500/10 text-sky-300 border border-sky-500/30"
          >
            {{ node?.region ? `[${node.region}] ` : '' }}{{ node?.name || `节点 #${nodeId}` }}
          </span>
          <span
            v-if="node"
            class="px-2 py-0.5 rounded text-[10px] font-mono border"
            :class="
              node.online
                ? 'bg-emerald-500/10 text-emerald-400 border-emerald-500/20'
                : 'bg-amber-500/10 text-amber-400 border-amber-500/20'
            "
          >
            {{ node.online ? '在线' : '离线' }}
          </span>
        </div>
        <p class="text-xs text-muted-foreground" :class="{ 'mt-0.5': !embedded }">
          平时零流量消耗；点击「拉取日志」向节点下发一次性 journalctl 采集指令并实时回传
        </p>
      </div>

      <div class="flex flex-wrap items-center gap-2">
        <div class="bg-neutral-900 p-0.5 rounded-md border border-border flex">
          <button
            type="button"
            @click="$emit('update:service', 'xray')"
            class="px-2.5 py-1 rounded text-xs font-mono font-semibold transition-all"
            :class="
              service === 'xray'
                ? 'bg-neutral-800 text-cyan-300 shadow-sm'
                : 'text-muted-foreground hover:text-foreground'
            "
          >
            xray
          </button>
          <button
            type="button"
            @click="$emit('update:service', 'xray-agent')"
            class="px-2.5 py-1 rounded text-xs font-mono font-semibold transition-all"
            :class="
              service === 'xray-agent'
                ? 'bg-neutral-800 text-cyan-300 shadow-sm'
                : 'text-muted-foreground hover:text-foreground'
            "
          >
            xray-agent
          </button>
        </div>

        <select
          :value="lines"
          @change="$emit('update:lines', Number(($event.target as HTMLSelectElement).value))"
          aria-label="选择拉取日志行数"
          class="bg-neutral-950 text-foreground px-3 py-1.5 rounded-md border border-border text-xs font-mono focus:outline-none focus:ring-1 focus:ring-ring cursor-pointer"
        >
          <option :value="50">最近 50 行</option>
          <option :value="100">最近 100 行</option>
          <option :value="200">最近 200 行</option>
          <option :value="500">最近 500 行</option>
        </select>

        <button
          type="button"
          @click="$emit('fetch')"
          :disabled="loading"
          class="px-3 py-1.5 rounded-md text-xs font-semibold bg-sky-600 hover:bg-sky-500 text-white transition-colors flex items-center gap-1.5 disabled:opacity-60"
        >
          <RefreshCw class="w-3.5 h-3.5" :class="{ 'animate-spin': loading }" />
          <span>{{ loading ? '拉取中...' : '拉取日志' }}</span>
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
          :value="keyword"
          @input="$emit('update:keyword', ($event.target as HTMLInputElement).value)"
          type="text"
          placeholder="在已拉取的终端日志中过滤关键字..."
          class="w-full bg-transparent text-foreground focus:outline-none placeholder:text-muted-foreground font-mono text-xs"
        />
        <button
          v-if="keyword"
          type="button"
          aria-label="清除关键字"
          @click="$emit('update:keyword', '')"
          class="text-muted-foreground hover:text-foreground text-xs"
        >
          ✕
        </button>
      </div>

      <div class="flex flex-wrap items-center gap-2 shrink-0 text-xs font-mono">
        <span
          v-if="logResult && !logResult.pending && !logResult.error && !error"
          class="px-2 py-1 rounded border text-[11px]"
          :class="
            logResult.cached
              ? 'bg-neutral-900 border-border text-muted-foreground'
              : 'bg-emerald-500/10 border-emerald-500/30 text-emerald-300'
          "
        >
          {{ logResult.cached ? '缓存命中' : '实时采集' }}
          <template v-if="collectedTimeText"> · {{ collectedTimeText }}</template>
        </span>

        <button
          type="button"
          @click="$emit('update:sortOrder', sortOrder === 'desc' ? 'asc' : 'desc')"
          class="px-2.5 py-1.5 rounded-md text-xs border transition-colors flex items-center gap-1.5"
          :class="
            sortOrder === 'desc'
              ? 'bg-indigo-500/15 text-indigo-300 border-indigo-500/30 font-semibold'
              : 'bg-neutral-950 text-muted-foreground border-border hover:text-foreground'
          "
        >
          <ArrowUpDown class="w-3.5 h-3.5" />
          <span>{{ sortOrder === 'desc' ? '最新在顶' : '时间正序' }}</span>
        </button>

        <button
          type="button"
          @click="$emit('copy')"
          :disabled="!filteredLines.length"
          class="px-2.5 py-1.5 rounded-md text-xs border border-border bg-neutral-950 text-muted-foreground hover:text-foreground disabled:opacity-40 transition-colors flex items-center gap-1.5"
        >
          <Copy class="w-3.5 h-3.5" />
          <span>复制日志</span>
        </button>
      </div>
    </div>

    <!-- Loading Notice -->
    <div
      v-if="loading"
      class="p-3 rounded-lg bg-sky-500/10 border border-sky-500/30 text-sky-200 text-xs flex items-center gap-2.5 font-mono"
    >
      <RefreshCw class="w-4 h-4 text-sky-400 animate-spin shrink-0" />
      <span>正在向远端节点提交 {{ service }} 日志采集指令...</span>
    </div>

    <!-- Pending Polling Notice -->
    <div
      v-else-if="logResult?.pending"
      class="p-3 rounded-lg border text-xs flex flex-col sm:flex-row sm:items-center justify-between gap-2.5"
      :class="
        logResult.status === 'dispatched'
          ? 'bg-sky-500/10 border-sky-500/30 text-sky-200'
          : 'bg-amber-500/10 border-amber-500/30 text-amber-200'
      "
    >
      <div class="flex items-start gap-2">
        <RefreshCw
          class="w-4 h-4 shrink-0 mt-0.5 animate-spin"
          :class="logResult.status === 'dispatched' ? 'text-sky-400' : 'text-amber-400'"
        />
        <div class="space-y-0.5">
          <p class="font-semibold">
            {{
              logResult.status === 'dispatched'
                ? '远端节点正在采集日志...'
                : '等待远端节点下一次心跳领取（最多约 60s）...'
            }}
          </p>
          <p
            class="text-[11px] font-mono"
            :class="logResult.status === 'dispatched' ? 'text-sky-200/80' : 'text-amber-200/80'"
          >
            {{
              logResult.status === 'dispatched'
                ? '指令已下发至 Agent 执行，正在每 2s 自动轮询回传结果'
                : '指令已进入队列，节点将在下次心跳领取后立即回传，正在每 2s 自动轮询'
            }}
            <template v-if="logResult.commandId"> · {{ logResult.commandId }}</template>
          </p>
        </div>
      </div>
      <button
        type="button"
        @click="$emit('fetch')"
        class="px-3 py-1.5 rounded-md border text-xs font-semibold shrink-0 transition-colors"
        :class="
          logResult.status === 'dispatched'
            ? 'bg-sky-500/20 hover:bg-sky-500/30 text-sky-200 border-sky-500/40'
            : 'bg-amber-500/20 hover:bg-amber-500/30 text-amber-200 border-amber-500/40'
        "
      >
        重新拉取
      </button>
    </div>

    <!-- Error Notice -->
    <div
      v-if="error"
      class="p-3 rounded-lg bg-rose-500/10 border border-rose-500/30 text-rose-300 text-xs flex flex-col sm:flex-row sm:items-center justify-between gap-2.5 font-mono"
    >
      <div class="flex items-start gap-2">
        <AlertTriangle class="w-4 h-4 text-rose-400 shrink-0 mt-0.5" />
        <span>采集异常：{{ error }}</span>
      </div>
      <button
        type="button"
        @click="$emit('fetch')"
        class="px-3 py-1.5 rounded-md bg-rose-500/20 hover:bg-rose-500/30 text-rose-200 border border-rose-500/40 text-xs font-semibold font-sans shrink-0 transition-colors"
      >
        重试拉取
      </button>
    </div>

    <!-- Remote Terminal Log Box -->
    <TerminalLogBox
      :title="`journalctl -u ${service} -n ${lines}`"
      :count-label="`展示 ${filteredLines.length} 行`"
      :lines="filteredLines"
      font-size-class="text-[13px]"
    >
      <template #empty>
        <div class="space-y-2">
          <p v-if="!logResult">
            选择服务（xray / xray-agent）与行数后，点击右上角「拉取日志」按需采集远端节点日志
          </p>
          <p v-else-if="logResult.pending">
            {{
              logResult.status === 'dispatched'
                ? '远端节点正在采集日志...'
                : '等待远端节点下一次心跳领取（最多约 60s）...'
            }}
          </p>
          <p v-else>未返回匹配的日志记录</p>
        </div>
      </template>
    </TerminalLogBox>
  </div>
</template>

<script setup lang="ts">
import { AlertTriangle, ArrowUpDown, Copy, RefreshCw, Search } from 'lucide-vue-next'
import type { NodeItem, RemoteLogResponse } from '../../../api'
import TerminalLogBox, { type TerminalLogLine } from './TerminalLogBox.vue'

defineProps<{
  nodeId: number
  node: NodeItem | null
  embedded?: boolean
  service: 'xray' | 'xray-agent'
  lines: number
  loading: boolean
  error: string
  keyword: string
  sortOrder: 'asc' | 'desc'
  logResult: RemoteLogResponse | null
  collectedTimeText: string
  filteredLines: TerminalLogLine[]
}>()

defineEmits<{
  (e: 'update:service', value: 'xray' | 'xray-agent'): void
  (e: 'update:lines', value: number): void
  (e: 'update:keyword', value: string): void
  (e: 'update:sortOrder', value: 'asc' | 'desc'): void
  (e: 'fetch'): void
  (e: 'copy'): void
}>()
</script>
