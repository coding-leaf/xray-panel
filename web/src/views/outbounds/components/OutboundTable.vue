<template>
  <div class="space-y-4">
    <!-- Top Action & Filter Header -->
    <div
      class="flex flex-col sm:flex-row sm:items-center justify-between gap-3 pb-2 border-b border-border/60"
    >
      <div>
        <div class="flex items-center gap-2">
          <h1 class="text-lg font-semibold text-foreground tracking-tight">
            出站代理管理 (Outbounds)
          </h1>
          <Badge variant="outline" class="text-[10px]">
            {{ outboundDisplayRows.length }} 个节点
          </Badge>
          <span
            class="px-2 py-0.5 rounded text-[10px] font-mono bg-amber-500/10 text-amber-400 border border-amber-500/20"
          >
            修改自动重启核心生效
          </span>
        </div>
        <p class="text-xs text-muted-foreground mt-0.5">
          配置直连、黑洞拦截、Cloudflare WARP (WireGuard) 与链式上游代理，保存后自动落盘并平滑应用
        </p>
      </div>

      <!-- Action Buttons -->
      <div class="flex items-center gap-2">
        <Button variant="default" size="sm" @click="emit('create')">
          <Plus class="w-3.5 h-3.5 mr-1" />
          <span>添加出站节点</span>
        </Button>
      </div>
    </div>

    <!-- Filter Bar -->
    <div class="flex flex-col sm:flex-row items-stretch sm:items-center justify-between gap-2.5">
      <div class="flex flex-1 items-center gap-2 max-w-md">
        <!-- Search Input -->
        <div class="relative w-full">
          <Search class="absolute left-2.5 top-2.5 w-3.5 h-3.5 text-muted-foreground" />
          <input
            v-model="searchQuery"
            type="text"
            placeholder="搜索节点 Tag / 协议 / 目标地址..."
            class="w-full bg-neutral-950 border border-border text-foreground text-xs rounded-md pl-8 pr-3 h-8 placeholder:text-muted-foreground font-mono focus:outline-none focus:ring-1 focus:ring-ring"
          />
        </div>

        <!-- Protocol Filter -->
        <select
          v-model="protocolFilter"
          class="h-8 bg-neutral-950 border border-border text-foreground text-xs rounded-md px-2.5 font-mono focus:outline-none focus:ring-1 focus:ring-ring shrink-0"
        >
          <option value="all">全部协议</option>
          <option value="freedom">freedom (直连)</option>
          <option value="wireguard">wireguard (WARP)</option>
          <option value="vless">vless</option>
          <option value="vmess">vmess</option>
          <option value="trojan">trojan</option>
          <option value="shadowsocks">shadowsocks</option>
          <option value="socks">socks</option>
          <option value="http">http</option>
          <option value="dns">dns</option>
          <option value="blackhole">blackhole (黑洞)</option>
        </select>
      </div>
    </div>

    <!-- Main Table View (Desktop, Single-branch DOM) -->
    <div
      v-if="isDesktop"
      class="relative w-full overflow-x-auto rounded-lg border border-border bg-neutral-950"
    >
      <table class="w-full caption-bottom text-xs border-collapse">
        <thead class="border-b border-border bg-neutral-900">
          <tr>
            <th
              class="h-9 px-3.5 text-left align-middle font-mono text-[11px] font-medium text-muted-foreground uppercase tracking-wider"
            >
              节点标识 (Tag)
            </th>
            <th
              class="h-9 px-3.5 text-left align-middle font-mono text-[11px] font-medium text-muted-foreground uppercase tracking-wider"
            >
              出站协议
            </th>
            <th
              class="h-9 px-3.5 text-left align-middle font-mono text-[11px] font-medium text-muted-foreground uppercase tracking-wider"
            >
              传输与安全
            </th>
            <th
              class="h-9 px-3.5 text-left align-middle font-mono text-[11px] font-medium text-muted-foreground uppercase tracking-wider"
            >
              目标端点 / 地址
            </th>
            <th
              class="h-9 px-3.5 text-left align-middle font-mono text-[11px] font-medium text-muted-foreground uppercase tracking-wider"
            >
              配置摘要
            </th>
            <th
              class="h-9 px-3.5 text-right align-middle font-mono text-[11px] font-medium text-muted-foreground uppercase tracking-wider"
            >
              操作
            </th>
          </tr>
        </thead>
        <tbody class="divide-y divide-border/40">
          <tr
            v-for="(row, idx) in outboundDisplayRows"
            :key="row.ob.tag"
            @click="emit('inspect', row.ob)"
            class="border-b border-border/30 transition-colors hover:bg-muted/30 cursor-pointer"
            :class="[{ 'bg-muted/20': selectedTag === row.ob.tag }, idx >= 12 ? 'cv-auto-row' : '']"
          >
            <!-- 1. Tag & Description -->
            <td class="p-3.5 align-middle">
              <div class="flex items-center gap-2">
                <span class="font-mono font-semibold text-foreground text-xs">{{
                  row.ob.tag
                }}</span>
                <span
                  v-if="row.isSystemDefault"
                  class="text-[10px] font-mono px-1 py-0.2 rounded bg-neutral-800 text-neutral-400 border border-neutral-700"
                >
                  系统默认
                </span>
              </div>
              <div class="text-[11px] text-muted-foreground mt-0.5 truncate max-w-[200px]">
                {{ row.usageDesc }}
              </div>
            </td>

            <!-- 2. Protocol -->
            <td class="p-3.5 align-middle">
              <Badge :variant="row.protocolBadgeVariant">
                {{ row.ob.protocol?.toUpperCase() }}
              </Badge>
            </td>

            <!-- 3. Network & Security -->
            <td class="p-3.5 align-middle font-mono">
              <div v-if="row.hasStreamOrLinkMeta" class="flex items-center gap-1.5 flex-wrap">
                <span
                  v-if="row.network"
                  class="px-1.5 py-0.5 rounded text-[10px] bg-neutral-900 border border-border text-neutral-300"
                >
                  {{ row.network.toUpperCase() }}
                </span>
                <span
                  v-if="row.security && row.security !== 'none'"
                  class="px-1.5 py-0.5 rounded text-[10px] bg-cyan-950/60 border border-cyan-800/50 text-cyan-300"
                >
                  {{ row.security.toUpperCase() }}
                </span>
                <span
                  v-if="row.hasMux"
                  class="px-1.5 py-0.5 rounded text-[10px] bg-purple-950/60 border border-purple-800/50 text-purple-300 font-semibold"
                  :title="'多路复用：' + row.muxSummary"
                >
                  MUX
                </span>
                <span
                  v-if="row.dialerProxy"
                  class="px-1.5 py-0.5 rounded text-[10px] bg-amber-950/60 border border-amber-800/50 text-amber-300 font-medium"
                  :title="'前置代理：' + row.dialerProxy"
                >
                  🔗 {{ row.dialerProxy }}
                </span>
                <span
                  v-if="row.ob.sendThrough"
                  class="px-1.5 py-0.5 rounded text-[10px] bg-blue-950/60 border border-blue-800/50 text-blue-300 font-mono"
                  :title="'出口源 IP: ' + row.ob.sendThrough"
                >
                  IP: {{ row.ob.sendThrough }}
                </span>
              </div>
              <span v-else class="text-neutral-500 text-[11px]">-</span>
            </td>

            <!-- 4. Target Endpoint / Host -->
            <td class="p-3.5 align-middle font-mono text-[11px] text-foreground">
              {{ row.targetEndpoint }}
            </td>

            <!-- 5. Settings Summary -->
            <td class="p-3.5 align-middle">
              <div
                class="text-[11px] font-mono text-muted-foreground max-w-[240px] truncate"
                :title="row.settingsSummary"
              >
                {{ row.settingsSummary }}
              </div>
            </td>

            <!-- 6. Actions -->
            <td class="p-3.5 align-middle text-right" @click.stop>
              <div class="flex items-center justify-end gap-1.5">
                <Button
                  variant="ghost"
                  size="sm"
                  class="h-7 px-2 text-xs"
                  @click="emit('inspect', row.ob)"
                  title="查看详情与参数"
                >
                  <Eye class="w-3.5 h-3.5" />
                </Button>
                <Button
                  variant="ghost"
                  size="sm"
                  class="h-7 px-2 text-xs text-brand-400 hover:text-brand-300"
                  @click="emit('edit', row.ob)"
                  title="编辑配置"
                >
                  <Edit3 class="w-3.5 h-3.5" />
                </Button>
                <Button
                  v-if="!row.isSystemDefault"
                  variant="ghost"
                  size="sm"
                  class="h-7 px-2 text-xs text-rose-400 hover:text-rose-300 hover:bg-rose-950/40"
                  @click="emit('delete', row.ob.tag)"
                  title="删除节点"
                >
                  <Trash2 class="w-3.5 h-3.5" />
                </Button>
              </div>
            </td>
          </tr>

          <!-- Empty State -->
          <tr v-if="outboundDisplayRows.length === 0">
            <td colspan="6" class="p-8 text-center text-muted-foreground">
              <p class="text-xs">未找到符合条件的出站节点</p>
            </td>
          </tr>
        </tbody>
      </table>
    </div>

    <!-- Mobile Card Stream View (< sm, Single-branch DOM) -->
    <div v-else class="space-y-2.5">
      <div
        v-for="(row, idx) in outboundDisplayRows"
        :key="row.ob.tag"
        @click="emit('inspect', row.ob)"
        class="rounded-lg border bg-neutral-950 p-3 space-y-2.5 transition-all cursor-pointer"
        :class="[
          selectedTag === row.ob.tag
            ? 'border-indigo-500/70 bg-indigo-500/5'
            : 'border-border hover:border-border/80',
          idx >= 6 ? 'cv-auto-card' : '',
        ]"
      >
        <!-- Card Top Bar: Tag + System Default Badge + Protocol Badge -->
        <div class="flex items-center justify-between gap-2 pb-2 border-b border-border/50">
          <div class="flex items-center gap-1.5 min-w-0">
            <span class="font-mono font-semibold text-foreground text-xs truncate">{{
              row.ob.tag
            }}</span>
            <span
              v-if="row.isSystemDefault"
              class="text-[10px] font-mono px-1 py-0.2 rounded bg-neutral-800 text-neutral-400 border border-neutral-700 shrink-0"
            >
              系统默认
            </span>
          </div>

          <Badge :variant="row.protocolBadgeVariant" class="shrink-0 text-[10px]">
            {{ row.ob.protocol?.toUpperCase() }}
          </Badge>
        </div>

        <!-- Usage Description -->
        <div class="text-[11px] text-muted-foreground truncate" :title="row.usageDesc">
          {{ row.usageDesc }}
        </div>

        <!-- Network & Security + Target Endpoint -->
        <div class="space-y-1.5 text-xs font-mono">
          <div class="flex items-center justify-between">
            <span class="text-muted-foreground text-[11px] shrink-0">目标端点:</span>
            <span
              class="text-foreground text-[11px] truncate ml-2 text-right"
              :title="row.targetEndpoint"
            >
              {{ row.targetEndpoint }}
            </span>
          </div>

          <div v-if="row.hasStreamOrLinkMeta" class="flex items-center justify-between">
            <span class="text-muted-foreground text-[11px]">传输与链路:</span>
            <div class="flex items-center gap-1.5 flex-wrap justify-end">
              <span
                v-if="row.network"
                class="px-1.5 py-0.5 rounded text-[10px] bg-neutral-900 border border-border text-neutral-300"
              >
                {{ row.network.toUpperCase() }}
              </span>
              <span
                v-if="row.security && row.security !== 'none'"
                class="px-1.5 py-0.5 rounded text-[10px] bg-cyan-950/60 border border-cyan-800/50 text-cyan-300"
              >
                {{ row.security.toUpperCase() }}
              </span>
              <span
                v-if="row.hasMux"
                class="px-1.5 py-0.5 rounded text-[10px] bg-purple-950/60 border border-purple-800/50 text-purple-300 font-semibold"
                :title="'多路复用：' + row.muxSummary"
              >
                MUX
              </span>
              <span
                v-if="row.dialerProxy"
                class="px-1.5 py-0.5 rounded text-[10px] bg-amber-950/60 border border-amber-800/50 text-amber-300 font-medium"
                :title="'前置代理：' + row.dialerProxy"
              >
                🔗 {{ row.dialerProxy }}
              </span>
              <span
                v-if="row.ob.sendThrough"
                class="px-1.5 py-0.5 rounded text-[10px] bg-blue-950/60 border border-blue-800/50 text-blue-300 font-mono"
                :title="'出口源 IP: ' + row.ob.sendThrough"
              >
                IP: {{ row.ob.sendThrough }}
              </span>
            </div>
          </div>

          <div
            v-if="row.settingsSummary"
            class="pt-1 border-t border-border/30 text-[11px] text-muted-foreground truncate"
            :title="row.settingsSummary"
          >
            {{ row.settingsSummary }}
          </div>
        </div>

        <!-- Card Action Buttons -->
        <div
          class="pt-2 border-t border-border/40 flex flex-wrap items-center justify-end gap-1.5"
          @click.stop
        >
          <Button
            variant="ghost"
            size="sm"
            class="h-7 px-2 text-xs"
            @click="emit('inspect', row.ob)"
            title="查看详情与参数"
          >
            <Eye class="w-3.5 h-3.5 mr-1" />
            <span>详情</span>
          </Button>
          <Button
            variant="secondary"
            size="sm"
            class="h-7 px-2 text-xs text-brand-400 hover:text-brand-300"
            @click="emit('edit', row.ob)"
            title="编辑配置"
          >
            <Edit3 class="w-3.5 h-3.5 mr-1" />
            <span>编辑</span>
          </Button>
          <Button
            v-if="!row.isSystemDefault"
            variant="ghost"
            size="sm"
            class="h-7 px-2 text-xs text-rose-400 hover:text-rose-300 hover:bg-rose-950/40"
            @click="emit('delete', row.ob.tag)"
            title="删除节点"
          >
            <Trash2 class="w-3.5 h-3.5 mr-1" />
            <span>删除</span>
          </Button>
        </div>
      </div>

      <!-- Empty State for Mobile -->
      <div
        v-if="outboundDisplayRows.length === 0"
        class="p-8 text-center rounded-lg border border-border bg-neutral-950 text-muted-foreground"
      >
        <p class="text-xs">未找到符合条件的出站节点</p>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { ref, computed } from 'vue'
import { Plus, Search, Edit3, Trash2, Eye } from 'lucide-vue-next'
import Button from '../../../components/ui/Button.vue'
import Badge from '../../../components/ui/Badge.vue'
import { useDesktopMedia } from '../../../composables/useDesktopMedia'
import type { OutboundItem } from '../types'
import {
  getProtocolBadgeVariant,
  getUsageDesc,
  getTargetEndpoint,
  getOutboundStreamInfo,
  formatSettingsSummary,
  parseMuxConfig,
  parseMuxSummary,
  parseDialerProxy,
} from '../types'

const props = defineProps<{
  outbounds: OutboundItem[]
  selectedTag?: string
}>()

const emit = defineEmits<{
  (e: 'inspect', ob: OutboundItem): void
  (e: 'edit', ob: OutboundItem): void
  (e: 'delete', tag: string): void
  (e: 'create'): void
}>()

const { isDesktop } = useDesktopMedia('(min-width: 640px)')
const searchQuery = ref('')
const protocolFilter = ref('all')

const parsedOutboundRows = computed(() =>
  props.outbounds.map((ob) => {
    const stream = getOutboundStreamInfo(ob)
    const hasMux = Boolean(parseMuxConfig(ob.mux))
    const dialerProxy = parseDialerProxy(ob.streamSettings)
    const targetEndpoint = getTargetEndpoint(ob)
    const settingsSummary = formatSettingsSummary(ob)
    return {
      ob,
      isSystemDefault: ob.tag === 'direct' || ob.tag === 'block',
      usageDesc: getUsageDesc(ob),
      protocolBadgeVariant: getProtocolBadgeVariant(ob.protocol),
      network: stream.network,
      security: stream.security,
      hasMux,
      muxSummary: hasMux ? parseMuxSummary(ob.mux) : '',
      dialerProxy,
      hasStreamOrLinkMeta: Boolean(
        stream.network || stream.security || hasMux || dialerProxy || ob.sendThrough
      ),
      targetEndpoint,
      settingsSummary,
      searchHaystack:
        `${ob.tag || ''} ${ob.protocol || ''} ${targetEndpoint} ${settingsSummary}`.toLowerCase(),
    }
  })
)

const outboundDisplayRows = computed(() => {
  const proto = protocolFilter.value.toLowerCase()
  const q = searchQuery.value.trim().toLowerCase()
  return parsedOutboundRows.value.filter((row) => {
    if (proto !== 'all' && row.ob.protocol?.toLowerCase() !== proto) {
      return false
    }
    if (!q) return true
    return row.searchHaystack.includes(q)
  })
})
</script>
