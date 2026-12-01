<template>
  <Modal
    :model-value="modelValue"
    @update:model-value="$emit('update:modelValue', $event)"
    title="绑定 Google 验证码 (2FA)"
    size="sm"
  >
    <template #icon>
      <QrCode class="w-4 h-4 text-emerald-400" />
    </template>

    <p class="text-[11px] text-muted-foreground">
      请使用手机 Authenticator 扫描下方二维码，或手动输入 Secret 密钥：
    </p>

    <div class="bg-white p-3 rounded-md w-fit mx-auto shadow-inner">
      <qrcode-vue :value="totpSetupData.otpauthUrl" :size="160" level="M" />
    </div>

    <div class="bg-neutral-950 border border-border rounded-md p-2 text-center">
      <span class="text-[10px] uppercase text-muted-foreground block mb-0.5 font-mono">
        Base32 Secret 密钥
      </span>
      <code class="text-xs font-mono font-bold text-emerald-400 select-all">
        {{ totpSetupData.secret }}
      </code>
    </div>

    <div class="space-y-1.5">
      <label class="block text-xs text-foreground font-medium">
        输入 App 生成的 6 位动态码确认：
      </label>
      <input
        :value="passcode"
        @input="$emit('update:passcode', ($event.target as HTMLInputElement).value)"
        type="text"
        maxlength="6"
        placeholder="例如：123456"
        class="w-full bg-neutral-950 border border-border rounded-md px-3 py-2 text-center text-sm font-mono text-foreground tracking-widest focus:outline-none focus:ring-1 focus:ring-ring"
      />
    </div>

    <template #footer>
      <Button variant="secondary" size="sm" @click="$emit('update:modelValue', false)">取消</Button>
      <Button
        variant="default"
        size="sm"
        :loading="enabling"
        :disabled="passcode.length !== 6"
        @click="$emit('confirm')"
      >
        {{ enabling ? '验证中...' : '确认开启 2FA' }}
      </Button>
    </template>
  </Modal>
</template>

<script setup lang="ts">
import { QrCode } from 'lucide-vue-next'
import QrcodeVue from 'qrcode.vue'
import Button from '../../../components/ui/Button.vue'
import Modal from '../../../components/ui/Modal.vue'

defineProps<{
  modelValue: boolean
  totpSetupData: { secret: string; otpauthUrl: string }
  passcode: string
  enabling: boolean
}>()

defineEmits<{
  (e: 'update:modelValue', value: boolean): void
  (e: 'update:passcode', value: string): void
  (e: 'confirm'): void
}>()
</script>
