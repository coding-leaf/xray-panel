<template>
  <select
    v-bind="$attrs"
    :value="modelValue"
    :disabled="disabled"
    :required="required"
    :class="[
      'w-full bg-neutral-950 border border-border text-foreground rounded-md transition-colors focus-visible:outline-none focus-visible:ring-1 focus-visible:ring-ring focus-visible:border-neutral-500 disabled:cursor-not-allowed disabled:opacity-50',
      sizeClasses[size],
      props.class,
    ]"
    @change="onChange"
  >
    <option v-if="placeholder" value="" disabled>{{ placeholder }}</option>
    <template v-if="options">
      <option
        v-for="opt in options"
        :key="String(opt.value)"
        :value="opt.value"
        :disabled="opt.disabled"
      >
        {{ opt.label }}
      </option>
    </template>
    <slot v-else />
  </select>
</template>

<script setup lang="ts">
defineOptions({
  inheritAttrs: false,
})

export interface SelectOption {
  label: string
  value: string | number
  disabled?: boolean
}

interface Props {
  modelValue?: string | number
  options?: SelectOption[]
  placeholder?: string
  disabled?: boolean
  required?: boolean
  size?: 'xs' | 'sm' | 'default'
  class?: string
}

const props = withDefaults(defineProps<Props>(), {
  modelValue: '',
  options: undefined,
  placeholder: '',
  disabled: false,
  required: false,
  size: 'default',
  class: '',
})

const emit = defineEmits<{
  (e: 'update:modelValue', value: string | number): void
  (e: 'change', value: string | number): void
}>()

const sizeClasses: Record<'xs' | 'sm' | 'default', string> = {
  xs: 'h-7 px-2 text-[11px]',
  sm: 'h-8 px-2.5 text-xs',
  default: 'h-9 px-3 text-xs',
}

const onChange = (event: Event) => {
  const raw = (event.target as HTMLSelectElement).value
  let emitted: string | number = raw
  if (props.options) {
    const matched = props.options.find((opt) => String(opt.value) === raw)
    if (matched !== undefined) {
      emitted = matched.value
    }
  } else if (typeof props.modelValue === 'number' && raw !== '' && !Number.isNaN(Number(raw))) {
    emitted = Number(raw)
  }
  emit('update:modelValue', emitted)
  emit('change', emitted)
}
</script>
