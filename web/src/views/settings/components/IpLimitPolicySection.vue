<template>
  <div class="p-4 rounded-lg bg-card border border-border space-y-3">
    <div class="flex items-center justify-between gap-2">
      <h2
        class="text-xs font-semibold text-foreground uppercase tracking-wider font-mono flex items-center gap-1.5"
      >
        <ShieldAlert class="w-3.5 h-3.5 text-amber-400" aria-hidden="true" />
        <span>IP 并发超限治理策略</span>
      </h2>
      <Badge
        :variant="settings.ip_limit_auto_suspend ? 'warning' : 'outline'"
        class="text-[10px] font-mono"
      >
        {{ settings.ip_limit_auto_suspend ? '自动临时限流已开启' : '默认仅告警防误杀' }}
      </Badge>
    </div>

    <p class="text-xs text-muted-foreground">
      当用户跨节点去重后的实时在线 IP 数超过 <code>ipLimit</code>
      限额时，触发 Telegram
      超限告警；可选开启临时冷却限流，冷却期满自动恢复授权且不改动账号启用开关。
    </p>

    <div class="p-3 rounded-md bg-neutral-950 border border-border/80 space-y-3">
      <div class="space-y-1">
        <div class="flex items-center gap-2">
          <input
            :id="autoSuspendId"
            type="checkbox"
            name="ip_limit_auto_suspend"
            :checked="Boolean(settings.ip_limit_auto_suspend)"
            class="rounded bg-neutral-900 border-border text-foreground focus:ring-1 focus:ring-ring cursor-pointer h-4 w-4 accent-amber-500"
            @change="
              $emit('patch', 'ip_limit_auto_suspend', ($event.target as HTMLInputElement).checked)
            "
          />
          <label :for="autoSuspendId" class="text-xs font-medium text-foreground cursor-pointer">
            超限自动临时限流
          </label>
        </div>
        <p class="text-[10px] text-muted-foreground pl-6">
          默认仅发送 Telegram
          告警以防切换网络误杀；开启后超限将临时踢出并在冷却期满后自动恢复，也可在用户页一键「解除限流」。
        </p>
      </div>

      <div class="grid grid-cols-1 sm:grid-cols-2 gap-3 text-xs pt-2 border-t border-border/40">
        <div>
          <label :for="suspendMinId" class="block text-muted-foreground font-medium mb-1">
            临时限流冷却时长（分钟）
          </label>
          <input
            :id="suspendMinId"
            name="ip_limit_suspend_minutes"
            type="number"
            inputmode="numeric"
            min="1"
            max="1440"
            step="1"
            :value="settings.ip_limit_suspend_minutes"
            :aria-describedby="suspendInvalid ? suspendErrId : suspendHelpId"
            :aria-invalid="suspendInvalid ? 'true' : undefined"
            placeholder="10"
            class="w-full bg-neutral-900 border rounded-md px-2.5 py-1.5 text-foreground font-mono focus:outline-none focus:ring-1 focus:ring-ring"
            :class="suspendInvalid ? 'border-rose-500/70' : 'border-border'"
            @input="onSuspendInput"
            @blur="suspendTouched = !isValidMinutes(settings.ip_limit_suspend_minutes)"
          />
          <p
            v-if="suspendInvalid"
            :id="suspendErrId"
            role="alert"
            class="text-[10px] text-rose-400 mt-1"
          >
            请输入 1~1440 之间的整数分钟。
          </p>
          <p v-else :id="suspendHelpId" class="text-[10px] text-muted-foreground mt-1">
            合法范围 1~1440 分钟（默认 10 分钟），仅开启自动限流时生效。
          </p>
        </div>

        <div>
          <label :for="cooldownMinId" class="block text-muted-foreground font-medium mb-1">
            超限告警冷却时长（分钟）
          </label>
          <input
            :id="cooldownMinId"
            name="ip_limit_alert_cooldown_minutes"
            type="number"
            inputmode="numeric"
            min="1"
            max="1440"
            step="1"
            :value="settings.ip_limit_alert_cooldown_minutes"
            :aria-describedby="cooldownInvalid ? cooldownErrId : cooldownHelpId"
            :aria-invalid="cooldownInvalid ? 'true' : undefined"
            placeholder="30"
            class="w-full bg-neutral-900 border rounded-md px-2.5 py-1.5 text-foreground font-mono focus:outline-none focus:ring-1 focus:ring-ring"
            :class="cooldownInvalid ? 'border-rose-500/70' : 'border-border'"
            @input="onCooldownInput"
            @blur="cooldownTouched = !isValidMinutes(settings.ip_limit_alert_cooldown_minutes)"
          />
          <p
            v-if="cooldownInvalid"
            :id="cooldownErrId"
            role="alert"
            class="text-[10px] text-rose-400 mt-1"
          >
            请输入 1~1440 之间的整数分钟。
          </p>
          <p v-else :id="cooldownHelpId" class="text-[10px] text-muted-foreground mt-1">
            同一用户重复超限告警的静默冷却窗口（1~1440 分钟，默认 30 分钟）。
          </p>
        </div>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { ShieldAlert } from 'lucide-vue-next'
import Badge from '../../../components/ui/Badge.vue'
import { nextUid } from '../../../utils/uid'

const props = defineProps<{
  settings: any
}>()

const emit = defineEmits<{
  (e: 'patch', key: string, value: unknown): void
}>()

const autoSuspendId = nextUid('ip-limit-auto-suspend')
const suspendMinId = nextUid('ip-limit-suspend-min')
const suspendHelpId = nextUid('ip-limit-suspend-help')
const suspendErrId = nextUid('ip-limit-suspend-err')
const cooldownMinId = nextUid('ip-limit-cooldown-min')
const cooldownHelpId = nextUid('ip-limit-cooldown-help')
const cooldownErrId = nextUid('ip-limit-cooldown-err')

const suspendTouched = ref(false)
const cooldownTouched = ref(false)

const isValidMinutes = (raw: unknown): boolean => {
  if (raw === '' || raw === null || raw === undefined) return false
  const num = Number(raw)
  return Number.isInteger(num) && num >= 1 && num <= 1440
}

const suspendInvalid = computed(
  () => suspendTouched.value && !isValidMinutes(props.settings.ip_limit_suspend_minutes)
)
const cooldownInvalid = computed(
  () => cooldownTouched.value && !isValidMinutes(props.settings.ip_limit_alert_cooldown_minutes)
)

const onSuspendInput = (event: Event) => {
  const raw = (event.target as HTMLInputElement).value
  const parsed = raw.trim() === '' ? '' : Number(raw)
  emit('patch', 'ip_limit_suspend_minutes', parsed)
  if (suspendTouched.value && isValidMinutes(parsed)) {
    suspendTouched.value = false
  }
}

const onCooldownInput = (event: Event) => {
  const raw = (event.target as HTMLInputElement).value
  const parsed = raw.trim() === '' ? '' : Number(raw)
  emit('patch', 'ip_limit_alert_cooldown_minutes', parsed)
  if (cooldownTouched.value && isValidMinutes(parsed)) {
    cooldownTouched.value = false
  }
}
</script>
