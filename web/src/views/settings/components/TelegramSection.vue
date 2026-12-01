<template>
  <div class="p-4 rounded-lg bg-card border border-border space-y-3">
    <div class="flex items-center justify-between">
      <h2
        class="text-xs font-semibold text-foreground uppercase tracking-wider font-mono flex items-center gap-1.5"
      >
        <Send class="w-3.5 h-3.5 text-indigo-400" />
        <span>④ Telegram 机器人运维与告警配置</span>
      </h2>
      <Button variant="secondary" size="sm" :loading="testing" @click="$emit('test')">
        <Send class="w-3 h-3 mr-1" />
        <span>{{ testing ? '发送中...' : '发送测试通知' }}</span>
      </Button>
    </div>

    <p class="text-xs text-muted-foreground">
      配置 Telegram Bot Token 与管理员 Chat ID，实时接收节点异常、流量超额、系统高负载告警，并支持在
      TG 中使用 <code>/status</code> 等指令。
    </p>

    <div class="grid grid-cols-1 sm:grid-cols-2 gap-3 text-xs">
      <div>
        <label class="block text-muted-foreground font-medium mb-1">
          Bot Token (从 @BotFather 获取)
        </label>
        <input
          :value="settings.tg_bot_token"
          @input="$emit('patch', 'tg_bot_token', ($event.target as HTMLInputElement).value)"
          type="password"
          autocomplete="new-password"
          placeholder="已配置时显示脱敏占位，留空保存可清空"
          class="w-full bg-neutral-950 border border-border rounded-md px-2.5 py-1.5 text-foreground font-mono focus:outline-none focus:ring-1 focus:ring-ring"
        />
        <p class="text-[10px] text-muted-foreground mt-1">
          已配置的 Token 返回脱敏占位 <code>********</code>，未改动则原样保留，清空后保存可清除
        </p>
      </div>

      <div>
        <label class="block text-muted-foreground font-medium mb-1">
          管理员 Chat ID (从 @userinfobot 获取)
        </label>
        <input
          :value="settings.tg_admin_chat_id"
          @input="$emit('patch', 'tg_admin_chat_id', ($event.target as HTMLInputElement).value)"
          type="text"
          placeholder="12345678"
          class="w-full bg-neutral-950 border border-border rounded-md px-2.5 py-1.5 text-foreground font-mono focus:outline-none focus:ring-1 focus:ring-ring"
        />
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { Send } from 'lucide-vue-next'
import Button from '../../../components/ui/Button.vue'

defineProps<{
  settings: any
  testing: boolean
}>()

defineEmits<{
  (e: 'test'): void
  (e: 'patch', key: string, value: unknown): void
}>()
</script>
