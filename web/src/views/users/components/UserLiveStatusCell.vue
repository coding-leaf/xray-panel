<template>
  <div class="space-y-1" :class="align === 'right' ? 'flex flex-col items-end' : ''">
    <div
      class="flex flex-wrap items-center gap-1.5"
      :class="align === 'right' ? 'justify-end' : ''"
    >
      <Badge :variant="statusVariant" :dot="true" class="text-[10px]">
        {{ statusText }}
      </Badge>

      <Badge
        v-if="showIpBadge"
        :variant="ipBadgeVariant"
        class="text-[10px] font-mono px-1.5 py-0"
        :title="ipBadgeTitle"
      >
        {{ ipBadgeText }}
      </Badge>
    </div>

    <div
      v-if="speed.isOnline && (speed.upSpeed > 0 || speed.downSpeed > 0)"
      class="text-[10px] font-mono text-cyan-400 flex items-center gap-1"
    >
      <span>↑{{ formatBytes(speed.upSpeed) }}/s</span>
      <span>↓{{ formatBytes(speed.downSpeed) }}/s</span>
    </div>

    <div v-if="isSuspended" @click.stop>
      <Button
        type="button"
        variant="outline"
        size="sm"
        class="h-6 px-2 text-[10px] border-amber-500/40 text-amber-300 hover:bg-amber-500/10 hover:text-amber-200"
        :loading="unsuspending"
        @click="emit('unsuspend', user.id)"
      >
        <ShieldCheck class="w-3 h-3 mr-1" aria-hidden="true" />
        <span>解除限流</span>
      </Button>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { ShieldCheck } from 'lucide-vue-next'
import Badge from '../../../components/ui/Badge.vue'
import Button from '../../../components/ui/Button.vue'
import { formatBytes } from '../../../utils/format'
import type { UserSpeedState } from '../composables/useUserList'
import type { UserItem } from '../types'

const props = withDefaults(
  defineProps<{
    user: UserItem
    speed: UserSpeedState
    statusVariant: 'default' | 'secondary' | 'outline' | 'success' | 'warning' | 'destructive'
    statusText: string
    unsuspending?: boolean
    align?: 'left' | 'right'
  }>(),
  {
    unsuspending: false,
    align: 'left',
  }
)

const emit = defineEmits<{
  (e: 'unsuspend', userId: number): void
}>()

const isOverLimit = computed(
  () => props.user.ipLimit > 0 && props.speed.onlineIpCount > props.user.ipLimit
)

const isSuspended = computed(() => props.user.enabled && props.speed.suspendedUntil > Date.now())

const showIpBadge = computed(() => props.user.ipLimit > 0 || props.speed.onlineIpCount > 0)

const ipBadgeText = computed(() => {
  if (props.user.ipLimit > 0) {
    return `${props.speed.onlineIpCount} / ${props.user.ipLimit} IP`
  }
  return `${props.speed.onlineIpCount} IP`
})

const ipBadgeVariant = computed(() => {
  if (isOverLimit.value) return 'destructive'
  if (props.speed.onlineIpCount > 0) return 'success'
  return 'secondary'
})

const ipBadgeTitle = computed(() => {
  if (props.speed.onlineIps.length > 0) {
    return `活跃 IP：${props.speed.onlineIps.join(', ')}`
  }
  return '当前无活跃连接 IP'
})
</script>
