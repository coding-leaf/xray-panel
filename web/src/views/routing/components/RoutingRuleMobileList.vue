<template>
  <RoutingRuleTable v-bind="{ ...$attrs, ...props }" mobile />
</template>

<script setup lang="ts">
import RoutingRuleTable, { type RoutingRuleTableProps } from './RoutingRuleTable.vue'

defineOptions({ inheritAttrs: false })
const props = defineProps<RoutingRuleTableProps>()
</script>
