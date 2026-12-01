<template>
  <div class="flex flex-wrap items-center gap-1.5 font-mono text-[11px]">
    <span
      v-if="rule.domainMatcher"
      :class="[
        'px-1.5 py-0.5 rounded bg-neutral-800 text-cyan-300 border border-neutral-700',
        wrapClass,
      ]"
    >
      matcher: {{ rule.domainMatcher }}
    </span>
    <span
      v-if="rule.vlessRoute"
      :class="[
        'px-1.5 py-0.5 rounded bg-indigo-950/60 text-indigo-300 border border-indigo-800/50',
        wrapClass,
      ]"
    >
      vlessRoute: {{ rule.vlessRoute }}
    </span>
    <span
      v-if="rule.user?.length"
      :class="[
        'px-1.5 py-0.5 rounded bg-emerald-950/60 text-emerald-300 border border-emerald-800/50',
        wrapClass,
      ]"
    >
      用户：{{ rule.user.join(', ') }}
    </span>
    <span
      v-if="rule.domain?.length"
      :class="[
        'px-1.5 py-0.5 rounded bg-blue-950/60 text-blue-300 border border-blue-800/50',
        wrapClass,
      ]"
    >
      域名：{{ rule.domain.join(', ') }}
    </span>
    <span
      v-if="rule.ip?.length"
      :class="[
        'px-1.5 py-0.5 rounded bg-purple-950/60 text-purple-300 border border-purple-800/50',
        wrapClass,
      ]"
    >
      IP：{{ rule.ip.join(', ') }}
    </span>
    <span
      v-if="rule.source?.length"
      :class="[
        'px-1.5 py-0.5 rounded bg-teal-950/60 text-teal-300 border border-teal-800/50',
        wrapClass,
      ]"
    >
      源 IP：{{ rule.source.join(', ') }}
    </span>
    <span
      v-if="rule.sourcePort"
      class="px-1.5 py-0.5 rounded bg-teal-950/60 text-teal-300 border border-teal-800/50"
    >
      源端口：{{ rule.sourcePort }}
    </span>
    <span
      v-if="rule.protocol?.length"
      :class="[
        'px-1.5 py-0.5 rounded bg-amber-950/60 text-amber-300 border border-amber-800/50',
        wrapClass,
      ]"
    >
      协议：{{ rule.protocol.join(', ') }}
    </span>
    <span
      v-if="rule.port"
      class="px-1.5 py-0.5 rounded bg-rose-950/60 text-rose-300 border border-rose-800/50"
    >
      端口：{{ rule.port }}
    </span>
    <span
      v-if="rule.network"
      class="px-1.5 py-0.5 rounded bg-neutral-900 text-neutral-300 border border-border"
    >
      网络：{{ rule.network }}
    </span>
    <span v-if="!hasAnyCriteria" :class="['text-muted-foreground font-sans', emptyTextClass]">
      无额外限制 (匹配任意流量)
    </span>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import type { RoutingRule } from '../types'

const props = withDefaults(
  defineProps<{
    rule: RoutingRule
    mobile?: boolean
  }>(),
  {
    mobile: false,
  }
)

const wrapClass = computed(() => (props.mobile ? 'break-all' : ''))
const emptyTextClass = computed(() => (props.mobile ? 'text-[11px]' : 'text-xs'))

const hasAnyCriteria = computed(
  () =>
    Boolean(props.rule.domainMatcher) ||
    Boolean(props.rule.vlessRoute) ||
    Boolean(props.rule.user?.length) ||
    Boolean(props.rule.domain?.length) ||
    Boolean(props.rule.ip?.length) ||
    Boolean(props.rule.source?.length) ||
    Boolean(props.rule.sourcePort) ||
    Boolean(props.rule.protocol?.length) ||
    Boolean(props.rule.port) ||
    Boolean(props.rule.network)
)
</script>
