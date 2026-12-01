<template>
  <div class="space-y-3">
    <!-- Desktop Access Table -->
    <div v-if="isDesktop" class="rounded-lg border border-border overflow-hidden bg-neutral-950">
      <div
        class="px-4 py-2.5 bg-neutral-900 border-b border-border flex items-center justify-between text-xs"
      >
        <div class="flex items-center gap-2 font-mono text-foreground font-semibold">
          <span class="w-2 h-2 rounded-full bg-emerald-400"></span>
          <span>结构化访问记录 (共 {{ rows.length }} 条)</span>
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
              @click="$emit('clearInbound')"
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
              @click="$emit('clearOutbound')"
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
              @click="$emit('clearUser')"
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
              v-for="row in rows"
              :key="row._rowKey"
              class="hover:bg-white/[0.03] transition-colors"
            >
              <td class="py-3 px-4 text-gray-400 whitespace-nowrap">{{ row.time }}</td>
              <td class="py-3 px-4 whitespace-nowrap">
                <span
                  v-if="row.email"
                  @click="$emit('selectUser', row.email)"
                  class="px-2.5 py-1 rounded-lg text-[11px] font-semibold bg-indigo-500/10 text-indigo-300 border border-indigo-500/20 hover:bg-indigo-500/20 cursor-pointer transition-all inline-block"
                  title="点击以此用户过滤"
                >
                  {{ row.email }}
                </span>
                <span v-else class="text-gray-500 text-[11px] italic">匿名 / 系统</span>
              </td>
              <td class="py-3 px-4 text-gray-300 whitespace-nowrap">{{ row.from_ip || '-' }}</td>
              <td class="py-3 px-4 text-white font-medium break-all max-w-[280px]">
                <span class="text-cyan-400 font-semibold">{{ row.protocol || 'TCP' }}</span>
                <span class="text-gray-500 mx-1">:</span>
                <span class="text-gray-200">{{ row.target }}</span>
              </td>
              <td class="py-3 px-4 whitespace-nowrap">
                <div v-if="row.inbound_tag || row.outbound_tag" class="flex items-center gap-1.5">
                  <span
                    v-if="row.inbound_tag"
                    @click="$emit('selectInbound', row.inbound_tag)"
                    class="px-2 py-0.5 rounded text-[11px] font-bold font-mono bg-cyan-500/10 text-cyan-300 border border-cyan-500/30 hover:bg-cyan-500/20 cursor-pointer transition-all"
                    :title="'点击以此入站过滤：' + row.inbound_tag"
                  >
                    {{ row.inbound_tag }}
                  </span>
                  <span class="text-gray-500 text-xs">→</span>
                  <span
                    class="px-2 py-0.5 rounded text-[11px] font-bold font-mono border cursor-pointer hover:brightness-125 transition-all"
                    :class="getRouteBadgeClass(row.outbound_tag || row.route)"
                    @click="$emit('selectOutbound', row.outbound_tag || row.route)"
                    :title="'点击以此出站过滤：' + (row.outbound_tag || row.route || 'direct')"
                  >
                    {{ row.outbound_tag || row.route || 'direct' }}
                  </span>
                </div>
                <span
                  v-else
                  class="px-2.5 py-1 rounded-lg text-[11px] font-bold border cursor-pointer hover:brightness-125 transition-all"
                  :class="getRouteBadgeClass(row.route)"
                  @click="$emit('selectOutbound', row.route)"
                  :title="'点击以此出站过滤：' + (row.route || 'direct')"
                >
                  {{ row.route || 'direct' }}
                </span>
              </td>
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
            <tr v-if="!rows.length">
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
        v-for="row in rows"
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
          <span class="text-indigo-300 font-medium truncate max-w-[140px]">
            {{ row.email || '匿名' }}
          </span>
          <div v-if="row.inbound_tag || row.outbound_tag" class="flex items-center gap-1 shrink-0">
            <span
              v-if="row.inbound_tag"
              @click="$emit('selectInbound', row.inbound_tag)"
              class="px-1.5 py-0.5 rounded text-[10px] font-bold bg-neutral-900 text-cyan-300 border border-border cursor-pointer hover:bg-neutral-800 transition-all"
              :title="'点击以此入站过滤：' + row.inbound_tag"
            >
              {{ row.inbound_tag }}
            </span>
            <span class="text-muted-foreground text-[10px]">→</span>
            <span
              class="px-1.5 py-0.5 rounded text-[10px] font-bold border cursor-pointer hover:brightness-125 transition-all"
              :class="getRouteBadgeClass(row.outbound_tag || row.route)"
              @click="$emit('selectOutbound', row.outbound_tag || row.route)"
              :title="'点击以此出站过滤：' + (row.outbound_tag || row.route || 'direct')"
            >
              {{ row.outbound_tag || row.route || 'direct' }}
            </span>
          </div>
          <span
            v-else
            class="px-2 py-0.5 rounded text-[10px] font-bold border shrink-0 cursor-pointer hover:brightness-125 transition-all"
            :class="getRouteBadgeClass(row.route)"
            @click="$emit('selectOutbound', row.route)"
            :title="'点击以此出站过滤：' + (row.route || 'direct')"
          >
            {{ row.route || 'direct' }}
          </span>
        </div>
      </div>

      <div
        v-if="!rows.length"
        class="text-center py-12 text-muted-foreground font-sans text-xs rounded-lg bg-card border border-border"
      >
        暂无符合条件的访问记录
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
defineProps<{
  isDesktop: boolean
  rows: any[]
  selectedInbound: string
  selectedOutbound: string
  selectedUserEmail: string
}>()

defineEmits<{
  (e: 'clearInbound'): void
  (e: 'clearOutbound'): void
  (e: 'clearUser'): void
  (e: 'selectUser', email: string): void
  (e: 'selectInbound', tag: string): void
  (e: 'selectOutbound', tag: string): void
}>()

const getRouteBadgeClass = (route: string) => {
  if (!route) return 'bg-gray-800 text-gray-400 border-gray-700'
  if (route.includes('warp')) return 'bg-cyan-500/10 text-cyan-300 border-cyan-500/30'
  if (route.includes('direct')) return 'bg-emerald-500/10 text-emerald-300 border-emerald-500/30'
  if (route.includes('block')) return 'bg-rose-500/10 text-rose-300 border-rose-500/30'
  return 'bg-indigo-500/10 text-indigo-300 border-indigo-500/30'
}
</script>
