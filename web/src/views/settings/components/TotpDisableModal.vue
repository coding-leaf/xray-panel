<template>
  <Modal
    :model-value="modelValue"
    @update:model-value="$emit('update:modelValue', $event)"
    title="关闭 2FA 保护"
    size="sm"
  >
    <template #icon>
      <ShieldAlert class="w-4 h-4 text-rose-400" />
    </template>

    <p class="text-xs text-muted-foreground">
      关闭 2FA 后登录将只需密码，请输入管理员密码以确认操作：
    </p>

    <div class="space-y-3 text-xs">
      <div>
        <label class="block text-muted-foreground mb-1 font-medium">管理员密码</label>
        <input
          :value="password"
          @input="$emit('update:password', ($event.target as HTMLInputElement).value)"
          type="password"
          placeholder="••••••••"
          class="w-full bg-neutral-950 border border-border rounded-md px-2.5 py-1.5 text-foreground focus:outline-none focus:ring-1 focus:ring-ring"
        />
      </div>
      <div>
        <label class="block text-muted-foreground mb-1 font-medium">当前 6 位动态码 (必填)</label>
        <input
          :value="passcode"
          @input="$emit('update:passcode', ($event.target as HTMLInputElement).value)"
          type="text"
          maxlength="6"
          placeholder="6 位动态码"
          class="w-full bg-neutral-950 border border-border rounded-md px-2.5 py-1.5 text-foreground font-mono text-center tracking-widest focus:outline-none focus:ring-1 focus:ring-ring"
        />
      </div>
    </div>

    <template #footer>
      <Button variant="secondary" size="sm" @click="$emit('update:modelValue', false)">取消</Button>
      <Button
        variant="destructive"
        size="sm"
        :loading="disabling"
        :disabled="!password || passcode.length !== 6"
        @click="$emit('confirm')"
      >
        {{ disabling ? '关闭中...' : '确认关闭' }}
      </Button>
    </template>
  </Modal>
</template>

<script setup lang="ts">
import { ShieldAlert } from 'lucide-vue-next'
import Button from '../../../components/ui/Button.vue'
import Modal from '../../../components/ui/Modal.vue'

defineProps<{
  modelValue: boolean
  password: string
  passcode: string
  disabling: boolean
}>()

defineEmits<{
  (e: 'update:modelValue', value: boolean): void
  (e: 'update:password', value: string): void
  (e: 'update:passcode', value: string): void
  (e: 'confirm'): void
}>()
</script>
