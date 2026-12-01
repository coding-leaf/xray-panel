<template>
  <div class="space-y-4">
    <!-- 5. 管理员密码修改 -->
    <div class="p-4 rounded-lg bg-card border border-border space-y-3">
      <h2
        class="text-xs font-semibold text-foreground uppercase tracking-wider font-mono flex items-center gap-1.5"
      >
        <Lock class="w-3.5 h-3.5 text-purple-400" />
        <span>⑤ 管理员密码安全修改</span>
      </h2>

      <form @submit.prevent="$emit('changePassword')" class="space-y-3 max-w-md text-xs">
        <div>
          <label class="block text-muted-foreground mb-1 font-medium">当前旧密码</label>
          <input
            :value="oldPassword"
            @input="$emit('update:oldPassword', ($event.target as HTMLInputElement).value)"
            type="password"
            required
            placeholder="••••••••"
            class="w-full bg-neutral-950 border border-border rounded-md px-2.5 py-1.5 text-foreground focus:outline-none focus:ring-1 focus:ring-ring"
          />
        </div>

        <div>
          <label class="block text-muted-foreground mb-1 font-medium">新密码</label>
          <input
            :value="newPassword"
            @input="$emit('update:newPassword', ($event.target as HTMLInputElement).value)"
            type="password"
            required
            minlength="8"
            maxlength="72"
            placeholder="8~72 位字符"
            class="w-full bg-neutral-950 border border-border rounded-md px-2.5 py-1.5 text-foreground focus:outline-none focus:ring-1 focus:ring-ring"
          />
          <p class="text-[10px] text-muted-foreground mt-1">密码长度须为 8~72 位字符</p>
        </div>

        <Button type="submit" variant="secondary" size="sm" :loading="changingPwd">
          {{ changingPwd ? '更新中...' : '修改管理员密码' }}
        </Button>
      </form>
    </div>

    <!-- 6. TOTP 双因素认证 (2FA) 安全加固 -->
    <div class="p-4 rounded-lg bg-card border border-border space-y-3">
      <div class="flex items-center justify-between">
        <h2
          class="text-xs font-semibold text-foreground uppercase tracking-wider font-mono flex items-center gap-1.5"
        >
          <ShieldCheck class="w-3.5 h-3.5 text-emerald-400" />
          <span>⑥ TOTP 双因素身份认证 (2FA)</span>
        </h2>
        <Badge :variant="totpEnabled ? 'default' : 'secondary'" class="text-[10px] font-mono">
          {{ totpEnabled ? '已启用 2FA 保护' : '未启用 2FA' }}
        </Badge>
      </div>

      <p class="text-xs text-muted-foreground">
        启用双因素认证后，每次登录除了需要输入密码外，还必须输入 Google Authenticator 或 1Password
        等应用生成的 6 位动态验证码，有效防范凭据泄露风险。
      </p>

      <div class="pt-1">
        <Button
          v-if="!totpEnabled"
          variant="default"
          size="sm"
          :loading="loading2FA"
          @click="$emit('startSetup2FA')"
        >
          <QrCode class="w-3.5 h-3.5 mr-1" />
          <span>{{ loading2FA ? '加载中...' : '扫码绑定并开启 2FA' }}</span>
        </Button>

        <Button v-else variant="destructive" size="sm" @click="$emit('openDisable2FA')">
          <ShieldAlert class="w-3.5 h-3.5 mr-1" />
          <span>关闭 2FA 双因素保护</span>
        </Button>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { Lock, QrCode, ShieldAlert, ShieldCheck } from 'lucide-vue-next'
import Badge from '../../../components/ui/Badge.vue'
import Button from '../../../components/ui/Button.vue'

defineProps<{
  oldPassword: string
  newPassword: string
  changingPwd: boolean
  totpEnabled: boolean
  loading2FA: boolean
}>()

defineEmits<{
  (e: 'update:oldPassword', value: string): void
  (e: 'update:newPassword', value: string): void
  (e: 'changePassword'): void
  (e: 'startSetup2FA'): void
  (e: 'openDisable2FA'): void
}>()
</script>
