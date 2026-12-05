<template>
  <Modal
    :model-value="confirmState.open"
    :title="confirmState.title"
    :described-by="messageId"
    size="sm"
    z-index-class="z-[60]"
    @update:model-value="onModelUpdate"
  >
    <template #icon>
      <AlertTriangle
        v-if="confirmState.variant === 'destructive'"
        class="w-4 h-4 text-rose-400 shrink-0"
      />
      <AlertTriangle
        v-else-if="confirmState.variant === 'warning'"
        class="w-4 h-4 text-amber-400 shrink-0"
      />
      <HelpCircle v-else class="w-4 h-4 text-muted-foreground shrink-0" />
    </template>

    <p :id="messageId" class="text-xs text-neutral-300 leading-relaxed whitespace-pre-line">
      {{ confirmState.message }}
    </p>

    <template #footer>
      <Button
        type="button"
        variant="secondary"
        size="sm"
        :data-autofocus="confirmState.variant !== 'default' ? '' : undefined"
        @click="resolveConfirm(false)"
      >
        {{ confirmState.cancelText }}
      </Button>
      <Button
        type="button"
        :variant="confirmState.variant === 'destructive' ? 'destructive' : 'default'"
        size="sm"
        :data-autofocus="confirmState.variant === 'default' ? '' : undefined"
        @click="resolveConfirm(true)"
      >
        {{ confirmState.confirmText }}
      </Button>
    </template>
  </Modal>
</template>

<script setup lang="ts">
import { AlertTriangle, HelpCircle } from 'lucide-vue-next'
import Modal from './ui/Modal.vue'
import Button from './ui/Button.vue'
import { confirmState, resolveConfirm } from '../utils/confirm'
import { nextUid } from '../utils/uid'

const messageId = nextUid('confirm-message')

const onModelUpdate = (val: boolean) => {
  if (!val && confirmState.open) {
    resolveConfirm(false)
  }
}
</script>
