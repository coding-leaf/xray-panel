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

      <Button variant="default" size="sm" @click="emit('create')">
        <Plus class="w-3.5 h-3.5 mr-1" />
        <span>添加出站节点</span>
      </Button>
    </div>

    <!-- Filter Bar -->
    <div class="flex flex-1 items-center gap-2 max-w-md">
      <div class="relative w-full">
        <Search class="absolute left-2.5 top-2.5 w-3.5 h-3.5 text-muted-foreground" />
        <input
          v-model="searchQuery"
          type="text"
          placeholder="搜索节点 Tag / 协议 / 目标地址..."
          class="w-full bg-neutral-950 border border-border text-foreground text-xs rounded-md pl-8 pr-3 h-8 placeholder:text-muted-foreground font-mono focus:outline-none focus:ring-1 focus:ring-ring"
        />
      </div>

      <Select
        v-model="protocolFilter"
        :options="PROTOCOL_OPTIONS"
        size="sm"
        aria-label="筛选出站协议"
        class="w-auto font-mono shrink-0"
      />
    </div>

    <!-- Single-branch Responsive Table / Mobile Card Stream -->
    <component :is="isDesktop ? Table : 'div'" :class="isDesktop ? '' : 'space-y-2.5'">
      <TableHeader v-if="isDesktop">
        <tr>
          <th
            v-for="(col, i) in TABLE_COLS"
            :key="col"
            class="h-9 px-3.5 align-middle font-mono text-[11px] font-medium text-muted-foreground uppercase tracking-wider"
            :class="i === TABLE_COLS.length - 1 ? 'text-right' : 'text-left'"
          >
            {{ col }}
          </th>
        </tr>
      </TableHeader>

      <component :is="isDesktop ? TableBody : 'div'" :class="isDesktop ? '' : 'space-y-2.5'">
        <OutboundRowShell
          v-for="(row, idx) in outboundDisplayRows"
          :key="row.ob.tag"
          :desktop="isDesktop"
          :active="selectedTag === row.ob.tag"
          :cv-auto="idx >= (isDesktop ? 12 : 6)"
          :has-meta="row.metaBadges.length > 0"
          @select="emit('inspect', row.ob)"
        >
          <template #tag>
            <div class="flex items-center gap-1.5 min-w-0">
              <span class="font-mono font-semibold text-foreground text-xs truncate">
                {{ row.ob.tag }}
              </span>
              <span
                v-if="row.isSystemDefault"
                class="text-[10px] font-mono px-1 py-0.2 rounded bg-neutral-800 text-neutral-400 border border-neutral-700 shrink-0"
              >
                系统默认
              </span>
            </div>
            <div
              class="text-[11px] text-muted-foreground mt-0.5 truncate"
              :class="isDesktop ? 'max-w-[200px]' : ''"
              :title="row.usageDesc"
            >
              {{ row.usageDesc }}
            </div>
          </template>

          <template #protocol>
            <Badge :variant="row.protocolBadgeVariant" class="text-[10px]">
              {{ row.ob.protocol?.toUpperCase() }}
            </Badge>
          </template>

          <template #meta>
            <div
              v-if="row.metaBadges.length"
              class="flex items-center gap-1.5 flex-wrap"
              :class="isDesktop ? '' : 'justify-end'"
            >
              <span
                v-for="badge in row.metaBadges"
                :key="badge.text"
                class="px-1.5 py-0.5 rounded text-[10px] border"
                :class="badge.cls"
                :title="badge.title"
              >
                {{ badge.text }}
              </span>
            </div>
            <span v-else-if="isDesktop" class="text-neutral-500 text-[11px]">-</span>
          </template>

          <template #target>
            <span
              :class="isDesktop ? '' : 'text-foreground text-[11px] truncate ml-2 text-right'"
              :title="row.targetEndpoint"
            >
              {{ row.targetEndpoint }}
            </span>
          </template>

          <template #summary>
            <div
              v-if="isDesktop || row.settingsSummary"
              class="text-[11px] font-mono text-muted-foreground truncate"
              :class="isDesktop ? 'max-w-[240px]' : 'pt-1 border-t border-border/30'"
              :title="row.settingsSummary"
            >
              {{ row.settingsSummary }}
            </div>
          </template>

          <template #actions>
            <div class="flex items-center justify-end gap-1.5">
              <Button
                variant="ghost"
                size="sm"
                class="h-7 px-2 text-xs"
                title="查看详情与参数"
                @click="emit('inspect', row.ob)"
              >
                <Eye class="w-3.5 h-3.5" :class="isDesktop ? '' : 'mr-1'" />
                <span v-if="!isDesktop">详情</span>
              </Button>
              <Button
                :variant="isDesktop ? 'ghost' : 'secondary'"
                size="sm"
                class="h-7 px-2 text-xs text-brand-400 hover:text-brand-300"
                title="编辑配置"
                @click="emit('edit', row.ob)"
              >
                <Edit3 class="w-3.5 h-3.5" :class="isDesktop ? '' : 'mr-1'" />
                <span v-if="!isDesktop">编辑</span>
              </Button>
              <Button
                v-if="!row.isSystemDefault"
                variant="ghost"
                size="sm"
                class="h-7 px-2 text-xs text-rose-400 hover:text-rose-300 hover:bg-rose-950/40"
                title="删除节点"
                @click="emit('delete', row.ob.tag)"
              >
                <Trash2 class="w-3.5 h-3.5" :class="isDesktop ? '' : 'mr-1'" />
                <span v-if="!isDesktop">删除</span>
              </Button>
            </div>
          </template>
        </OutboundRowShell>

        <tr v-if="!outboundDisplayRows.length && isDesktop">
          <td colspan="6" class="p-8 text-center text-muted-foreground text-xs">
            未找到符合条件的出站节点
          </td>
        </tr>
        <div
          v-if="!outboundDisplayRows.length && !isDesktop"
          class="p-8 text-center rounded-lg border border-border bg-neutral-950 text-muted-foreground text-xs"
        >
          未找到符合条件的出站节点
        </div>
      </component>
    </component>
  </div>
</template>

<script setup lang="ts">
import { ref, computed } from 'vue'
import { Plus, Search, Edit3, Trash2, Eye } from 'lucide-vue-next'
import Badge from '../../../components/ui/Badge.vue'
import Button from '../../../components/ui/Button.vue'
import Select, { type SelectOption } from '../../../components/ui/Select.vue'
import Table from '../../../components/ui/Table.vue'
import TableBody from '../../../components/ui/TableBody.vue'
import TableHeader from '../../../components/ui/TableHeader.vue'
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
import OutboundRowShell from './OutboundRowShell.vue'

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

const PROTOCOL_OPTIONS: SelectOption[] = [
  ['all', '全部协议'],
  ['freedom', 'freedom (直连)'],
  ['wireguard', 'wireguard (WARP)'],
  ['vless', 'vless'],
  ['vmess', 'vmess'],
  ['trojan', 'trojan'],
  ['shadowsocks', 'shadowsocks'],
  ['socks', 'socks'],
  ['http', 'http'],
  ['dns', 'dns'],
  ['blackhole', 'blackhole (黑洞)'],
].map(([value, label]) => ({ value, label }))

const TABLE_COLS = [
  '节点标识 (Tag)',
  '出站协议',
  '传输与安全',
  '目标端点 / 地址',
  '配置摘要',
  '操作',
]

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

    const metaBadges: Array<{ text: string; cls: string; title?: string }> = []
    if (stream.network) {
      metaBadges.push({
        text: stream.network.toUpperCase(),
        cls: 'bg-neutral-900 border-border text-neutral-300',
      })
    }
    if (stream.security && stream.security !== 'none') {
      metaBadges.push({
        text: stream.security.toUpperCase(),
        cls: 'bg-cyan-950/60 border-cyan-800/50 text-cyan-300',
      })
    }
    if (hasMux) {
      metaBadges.push({
        text: 'MUX',
        cls: 'bg-purple-950/60 border-purple-800/50 text-purple-300 font-semibold',
        title: '多路复用：' + parseMuxSummary(ob.mux),
      })
    }
    if (dialerProxy) {
      metaBadges.push({
        text: `🔗 ${dialerProxy}`,
        cls: 'bg-amber-950/60 border-amber-800/50 text-amber-300 font-medium',
        title: '前置代理：' + dialerProxy,
      })
    }
    if (ob.sendThrough) {
      metaBadges.push({
        text: `IP: ${ob.sendThrough}`,
        cls: 'bg-blue-950/60 border-blue-800/50 text-blue-300 font-mono',
        title: '出口源 IP：' + ob.sendThrough,
      })
    }

    return {
      ob,
      isSystemDefault: ob.tag === 'direct' || ob.tag === 'block',
      usageDesc: getUsageDesc(ob),
      protocolBadgeVariant: getProtocolBadgeVariant(ob.protocol),
      metaBadges,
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
  return parsedOutboundRows.value.filter(
    (row) =>
      (proto === 'all' || row.ob.protocol?.toLowerCase() === proto) &&
      (!q || row.searchHaystack.includes(q))
  )
})
</script>
