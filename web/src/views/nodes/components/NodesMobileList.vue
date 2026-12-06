<template>
  <NodesDesktopTable v-bind="{ ...$attrs, ...props }" mobile />
</template>

<script setup lang="ts">
import NodesDesktopTable, { type NodesTableProps } from './NodesDesktopTable.vue'

defineOptions({ inheritAttrs: false })
const props = defineProps<NodesTableProps>()
</script>
