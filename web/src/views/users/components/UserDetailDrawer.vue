<template>
  <Drawer
    :model-value="modelValue"
    @update:model-value="emit('update:modelValue', $event)"
    :title="`用户巡检：${user?.email || ''}`"
    :description="`UUID：${user?.uuid || '未分配'} · 独立 Token 聚合订阅${user?.remark ? ' · 备注：' + user.remark : ''}`"
    width="w-full sm:max-w-xl md:max-w-2xl"
  >
    <div v-if="user" class="space-y-4 text-xs">
      <!-- 1. Quick Action & Status Header Card -->
      <div class="rounded-lg border border-border bg-card p-4 space-y-3">
        <div class="flex items-center justify-between border-b border-border/60 pb-2">
          <span class="font-mono font-semibold text-foreground text-xs uppercase tracking-wider"
            >实时状态与快捷操作</span
          >
          <div class="flex items-center gap-1.5">
            <Badge :variant="getUserBadgeVariant(user)" :dot="true">
              {{ getUserStatusText(user) }}
            </Badge>
            <Badge v-if="user.isOnline" variant="success" class="text-[10px]">
              ↑{{ formatBytes(user.upSpeed || 0) }}/s ↓{{ formatBytes(user.downSpeed || 0) }}/s
            </Badge>
          </div>
        </div>

        <div class="grid grid-cols-2 sm:grid-cols-4 gap-2 pt-1">
          <Button
            variant="outline"
            size="sm"
            @click="copyText(UserSubscriptionService.getDirectTokenSubUrl(user))"
            class="w-full justify-center"
          >
            <Copy class="w-3.5 h-3.5 mr-1" />
            <span>复制订阅</span>
          </Button>
          <Button
            variant="outline"
            size="sm"
            @click="emit('share', user)"
            class="w-full justify-center"
          >
            <QrCode class="w-3.5 h-3.5 mr-1" />
            <span>二维码/凭据</span>
          </Button>
          <Button
            variant="outline"
            size="sm"
            @click="emit('history', user)"
            class="w-full justify-center"
          >
            <BarChart2 class="w-3.5 h-3.5 mr-1 text-cyan-400" />
            <span>流量趋势</span>
          </Button>
          <Button
            variant="outline"
            size="sm"
            @click="emit('toggle-enabled', user)"
            :class="user.enabled ? 'hover:text-rose-400' : 'hover:text-emerald-400'"
            class="w-full justify-center"
          >
            <span>{{ user.enabled ? '停用账号' : '启用账号' }}</span>
          </Button>
        </div>

        <div v-if="user.remark" class="pt-2 border-t border-border/40 flex items-start gap-2">
          <span class="text-[10px] text-muted-foreground uppercase font-mono shrink-0 pt-0.5"
            >用户备注:</span
          >
          <span class="text-xs text-foreground font-medium select-all">{{ user.remark }}</span>
        </div>
      </div>

      <!-- 1.5 Real-time Online IPs & Device Limit -->
      <div class="rounded-lg border border-border bg-card p-4 space-y-3">
        <div
          class="flex flex-wrap items-center justify-between gap-2 border-b border-border/60 pb-2"
        >
          <span
            class="font-mono font-semibold text-foreground text-xs uppercase tracking-wider flex items-center gap-1.5"
          >
            <Globe class="w-3.5 h-3.5 text-cyan-400" aria-hidden="true" />
            <span>实时在线 IP 与设备限制</span>
          </span>
          <Badge :variant="ipCountBadgeVariant" :dot="true" class="text-[10px] font-mono">
            {{
              user.ipLimit > 0
                ? `${onlineIpCount} / ${user.ipLimit} IP`
                : `${onlineIpCount} IP · 无上限`
            }}
          </Badge>
        </div>

        <div
          v-if="isSuspended"
          role="alert"
          class="p-2.5 rounded-md bg-amber-500/10 border border-amber-500/30 flex flex-col sm:flex-row sm:items-center justify-between gap-2"
        >
          <div class="space-y-0.5 text-[11px] text-amber-200/90">
            <p class="font-medium text-amber-200">
              当前处于 IP 超限临时冷却 · 剩余约 {{ suspendRemainingMinutes }} 分钟
            </p>
            <p class="text-[10px] font-mono text-amber-200/75">
              预计自动恢复时间：{{ formatDateTime(suspendedUntil) }}
            </p>
          </div>
          <Button
            type="button"
            variant="secondary"
            size="sm"
            class="shrink-0 border-amber-500/40 text-amber-200 hover:bg-amber-500/20"
            :loading="unsuspending"
            @click="emit('unsuspend', user.id)"
          >
            <ShieldCheck class="w-3.5 h-3.5 mr-1" aria-hidden="true" />
            <span>解除限流</span>
          </Button>
        </div>

        <div v-if="onlineIps.length > 0" class="flex flex-wrap gap-1.5">
          <button
            v-for="ip in onlineIps"
            :key="ip"
            type="button"
            class="inline-flex items-center gap-1 px-2 py-0.5 rounded bg-neutral-950 border border-border hover:border-cyan-500/40 text-[11px] font-mono text-foreground transition-colors"
            title="点击复制 IP 地址"
            @click="copyText(ip, '已复制活跃 IP 地址')"
          >
            <span>{{ ip }}</span>
          </button>
        </div>
        <p v-else class="text-[11px] text-muted-foreground font-mono">
          当前无活跃连接 IP（多节点去重统计，最多展示 64 条）
        </p>
      </div>

      <!-- 2. Quota & Bandwidth Diagnostics -->
      <div class="rounded-lg border border-border bg-card p-4 space-y-3">
        <div class="flex items-center justify-between border-b border-border/60 pb-2">
          <span class="font-mono font-semibold text-foreground text-xs uppercase tracking-wider"
            >流量配额与消耗</span
          >
          <Button
            variant="ghost"
            size="sm"
            class="h-6 text-[11px] px-2 text-cyan-400"
            @click="emit('reset-traffic', user.id)"
          >
            <RotateCcw class="w-3 h-3 mr-1" /> 重置流量
          </Button>
        </div>

        <div class="grid grid-cols-2 sm:grid-cols-4 gap-3 font-mono">
          <div>
            <div class="text-[10px] text-muted-foreground uppercase">已用总计</div>
            <div class="text-sm font-semibold text-foreground mt-0.5">
              {{ formatBytes(user.upBytes + user.downBytes) }}
            </div>
          </div>
          <div>
            <div class="text-[10px] text-muted-foreground uppercase">配额限额</div>
            <div class="text-sm font-semibold text-foreground mt-0.5">
              {{ user.totalBytes > 0 ? formatBytes(user.totalBytes) : '无限制' }}
            </div>
          </div>
          <div>
            <div class="text-[10px] text-muted-foreground uppercase">上行上传</div>
            <div class="text-sm font-semibold text-emerald-400 mt-0.5">
              {{ formatBytes(user.upBytes) }}
            </div>
          </div>
          <div>
            <div class="text-[10px] text-muted-foreground uppercase">下行下载</div>
            <div class="text-sm font-semibold text-cyan-400 mt-0.5">
              {{ formatBytes(user.downBytes) }}
            </div>
          </div>
        </div>

        <div v-if="user.totalBytes > 0" class="space-y-1.5 pt-1">
          <div class="flex items-center justify-between text-[11px] font-mono">
            <span class="text-muted-foreground">配额使用率</span>
            <span
              :class="getTrafficPercent(user) > 90 ? 'text-rose-400 font-bold' : 'text-foreground'"
            >
              {{ getTrafficPercent(user).toFixed(1) }}%
            </span>
          </div>
          <div
            class="w-full h-2 bg-neutral-900 rounded-full overflow-hidden border border-border/40"
          >
            <div
              class="h-full rounded-full transition-all"
              :class="getTrafficProgressClass(user)"
              :style="{ width: `${Math.min(100, getTrafficPercent(user))}%` }"
            />
          </div>
        </div>
      </div>

      <!-- 3. Lifecycle & Cycle Settings -->
      <div class="rounded-lg border border-border bg-card p-4 space-y-3">
        <div class="flex items-center justify-between border-b border-border/60 pb-2">
          <span class="font-mono font-semibold text-foreground text-xs uppercase tracking-wider"
            >有效期与重置周期</span
          >
          <div class="flex items-center gap-1">
            <Button
              variant="ghost"
              size="sm"
              class="h-6 text-[11px] px-2 text-emerald-400"
              @click="emit('renew-one', user.id, 30)"
            >
              +30天
            </Button>
            <Button
              variant="ghost"
              size="sm"
              class="h-6 text-[11px] px-2 text-emerald-400"
              @click="emit('renew-one', user.id, 90)"
            >
              +90天
            </Button>
          </div>
        </div>

        <div class="grid grid-cols-2 sm:grid-cols-3 gap-3 font-mono">
          <div>
            <div class="text-[10px] text-muted-foreground uppercase">账号到期日</div>
            <div class="text-xs font-semibold text-foreground mt-0.5">
              {{ user.expireTime > 0 ? formatDate(user.expireTime) : '永久有效' }}
            </div>
          </div>
          <div>
            <div class="text-[10px] text-muted-foreground uppercase">每月自动重置</div>
            <div class="text-xs font-semibold text-cyan-400 mt-0.5">
              {{ user.resetDay > 0 ? `每月 ${user.resetDay} 日` : '不自动重置' }}
            </div>
          </div>
          <div>
            <div class="text-[10px] text-muted-foreground uppercase">并发设备限额</div>
            <div class="text-xs font-semibold text-foreground mt-0.5">
              {{ user.ipLimit > 0 ? `限制 ${user.ipLimit} IP` : '无限制' }}
            </div>
          </div>
        </div>
      </div>

      <!-- 4. Security & Credentials -->
      <div class="rounded-lg border border-border bg-card p-4 space-y-3">
        <div class="flex items-center justify-between border-b border-border/60 pb-2">
          <span class="font-mono font-semibold text-foreground text-xs uppercase tracking-wider"
            >认证凭据与密钥</span
          >
          <Button
            variant="ghost"
            size="sm"
            class="h-6 text-[11px] px-2 text-rose-400"
            @click="emit('reset-token', user.id)"
          >
            <RotateCcw class="w-3 h-3 mr-1" /> 重置 Token/密钥
          </Button>
        </div>

        <div class="space-y-2.5 font-mono">
          <div>
            <label class="text-[10px] text-muted-foreground uppercase block mb-1"
              >UUID / 密码</label
            >
            <div class="flex items-center gap-1.5">
              <input
                :value="user.uuid"
                readonly
                class="flex-1 bg-neutral-950 border border-border rounded-md px-2.5 py-1 text-xs text-foreground font-mono select-all focus:outline-none"
              />
              <Button
                variant="secondary"
                size="sm"
                class="h-7 px-2"
                @click="copyText(user.uuid || '')"
              >
                <Copy class="w-3 h-3" />
              </Button>
            </div>
          </div>

          <div>
            <label class="text-[10px] text-muted-foreground uppercase block mb-1"
              >订阅安全 Token</label
            >
            <div class="flex items-center gap-1.5">
              <input
                :value="user.subToken || '未生成'"
                readonly
                class="flex-1 bg-neutral-950 border border-border rounded-md px-2.5 py-1 text-xs text-foreground font-mono select-all focus:outline-none"
              />
              <Button
                v-if="user.subToken"
                variant="secondary"
                size="sm"
                class="h-7 px-2"
                @click="copyText(user.subToken)"
              >
                <Copy class="w-3 h-3" />
              </Button>
            </div>
          </div>

          <div>
            <label class="text-[10px] text-muted-foreground uppercase block mb-1"
              >通用聚合订阅 URL</label
            >
            <div class="flex items-center gap-1.5">
              <input
                :value="UserSubscriptionService.getDirectTokenSubUrl(user)"
                readonly
                class="flex-1 bg-neutral-950 border border-border rounded-md px-2.5 py-1 text-xs text-foreground font-mono select-all focus:outline-none"
              />
              <Button
                variant="secondary"
                size="sm"
                class="h-7 px-2"
                @click="copyText(UserSubscriptionService.getDirectTokenSubUrl(user))"
              >
                <Copy class="w-3 h-3" />
              </Button>
            </div>
          </div>

          <div>
            <label class="text-[10px] text-muted-foreground uppercase block mb-1"
              >流控策略 (Flow)</label
            >
            <div class="flex items-center gap-2">
              <Badge
                v-if="user.flow === 'xtls-rprx-vision'"
                variant="outline"
                class="text-xs text-cyan-400 border-cyan-500/30 font-mono"
              >
                xtls-rprx-vision (强制启用 Vision)
              </Badge>
              <Badge
                v-else-if="user.flow === 'none'"
                variant="outline"
                class="text-xs text-neutral-400 border-neutral-700 font-mono"
              >
                none (显式禁用流控)
              </Badge>
              <Badge v-else-if="user.flow" variant="outline" class="text-xs font-mono">
                {{ user.flow }}
              </Badge>
              <span v-else class="text-xs text-muted-foreground font-mono"> 跟随节点默认策略 </span>
            </div>
          </div>
        </div>
      </div>

      <!-- 5. Associated Inbounds Matrix -->
      <div class="rounded-lg border border-border bg-card p-4 space-y-3">
        <div class="flex items-center justify-between border-b border-border/60 pb-2">
          <span class="font-mono font-semibold text-foreground text-xs uppercase tracking-wider">
            已授权入站网关 ({{ getNodeTags(user).length }})
          </span>
          <Button
            variant="ghost"
            size="sm"
            class="h-6 text-[11px] px-2 text-foreground"
            @click="emit('edit', user)"
          >
            <Edit class="w-3 h-3 mr-1" /> 变更授权节点
          </Button>
        </div>

        <div class="grid grid-cols-1 sm:grid-cols-2 gap-2">
          <div
            v-for="tag in getNodeTags(user)"
            :key="tag"
            class="p-2.5 rounded-md border border-border bg-neutral-950 font-mono flex items-center justify-between"
          >
            <div class="min-w-0 pr-2">
              <div class="text-xs font-semibold text-foreground truncate">{{ tag }}</div>
              <div class="text-[10px] text-muted-foreground mt-0.5">
                <span v-if="getInboundMeta(tag)"
                  >{{ getInboundMeta(tag)?.protocol?.toUpperCase() }} :{{
                    getInboundMeta(tag)?.port
                  }}</span
                >
                <span v-else>自定义接入点</span>
                <span v-if="getSubRoutesCount(tag, user)" class="text-cyan-400 font-bold ml-1.5"
                  >({{ getSubRoutesCount(tag, user) }}条线路)</span
                >
              </div>
            </div>
            <Badge variant="outline" class="text-[10px] shrink-0 font-mono"> 已授权 </Badge>
          </div>
          <div
            v-if="!getNodeTags(user).length"
            class="col-span-2 text-center py-4 text-muted-foreground text-xs font-mono"
          >
            暂未绑定入站节点，请点击编辑进行关联
          </div>
        </div>
      </div>
    </div>

    <template #footer>
      <div v-if="user" class="flex items-center justify-between w-full">
        <Button variant="destructive" size="sm" @click="emit('delete', user.id)">
          <Trash2 class="w-3.5 h-3.5 mr-1" />
          <span>删除用户</span>
        </Button>
        <div class="flex items-center gap-2">
          <Button variant="outline" size="sm" @click="emit('update:modelValue', false)">
            关闭
          </Button>
          <Button variant="default" size="sm" @click="emit('edit', user)">
            <Edit class="w-3.5 h-3.5 mr-1" />
            <span>编辑配置</span>
          </Button>
        </div>
      </div>
    </template>
  </Drawer>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import {
  Copy,
  QrCode,
  BarChart2,
  RotateCcw,
  Edit,
  Trash2,
  Globe,
  ShieldCheck,
} from 'lucide-vue-next'
import { copyText } from '../../../utils/clipboard'
import { formatBytes, formatDate, formatDateTime } from '../../../utils/format'
import { UserSubscriptionService } from '../services/subscription'
import type { UserItem } from '../types'

import Drawer from '../../../components/ui/Drawer.vue'
import Button from '../../../components/ui/Button.vue'
import Badge from '../../../components/ui/Badge.vue'

interface Props {
  modelValue: boolean
  user?: UserItem | null
  availableInbounds: any[]
  unsuspending?: boolean
  getUserBadgeVariant: (
    user: UserItem
  ) => 'default' | 'secondary' | 'outline' | 'success' | 'warning' | 'destructive'
  getUserStatusText: (user: UserItem) => string
  getTrafficPercent: (user: UserItem) => number
  getTrafficProgressClass: (user: UserItem) => string
}

const props = defineProps<Props>()

const emit = defineEmits<{
  (e: 'update:modelValue', val: boolean): void
  (e: 'edit', user: UserItem): void
  (e: 'delete', id: number): void
  (e: 'share', user: UserItem): void
  (e: 'history', user: UserItem): void
  (e: 'toggle-enabled', user: UserItem): void
  (e: 'unsuspend', id: number): void
  (e: 'reset-traffic', id: number): void
  (e: 'renew-one', id: number, days: number): void
  (e: 'reset-token', id: number): void
}>()

const onlineIps = computed(() => (Array.isArray(props.user?.onlineIps) ? props.user.onlineIps : []))

const onlineIpCount = computed(() => {
  if (!props.user) return 0
  return typeof props.user.onlineIpCount === 'number'
    ? props.user.onlineIpCount
    : onlineIps.value.length
})

const suspendedUntil = computed(() => Number(props.user?.suspendedUntil) || 0)

const isSuspended = computed(
  () => Boolean(props.user?.enabled) && suspendedUntil.value > Date.now()
)

const suspendRemainingMinutes = computed(() => {
  const diff = suspendedUntil.value - Date.now()
  if (diff <= 0) return 0
  return Math.max(1, Math.ceil(diff / 60000))
})

const ipCountBadgeVariant = computed(() => {
  if (!props.user) return 'secondary'
  if (props.user.ipLimit > 0 && onlineIpCount.value > props.user.ipLimit) return 'destructive'
  if (onlineIpCount.value > 0) return 'success'
  return 'secondary'
})

const getNodeTags = (user: UserItem): string[] => {
  return UserSubscriptionService.getNodeTags(user, props.availableInbounds)
}

const getInboundMeta = (tag: string) => {
  return props.availableInbounds.find((i: any) => i.tag === tag)
}

const getSubRoutesCount = (tag: string, user?: UserItem | null): number => {
  return UserSubscriptionService.getSubRoutesCount(tag, props.availableInbounds, user)
}
</script>
