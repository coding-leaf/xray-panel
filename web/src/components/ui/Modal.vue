<template>
  <Teleport to="body">
    <Transition name="modal-fade" :duration="{ enter: 200, leave: 150 }" appear>
      <div
        v-if="modelValue"
        :class="[
          'fixed inset-0 flex items-center justify-center p-3 sm:p-4 overflow-y-auto overscroll-contain',
          zIndexClass,
        ]"
      >
        <!-- Backdrop -->
        <div
          class="modal-backdrop fixed inset-0 bg-black/75"
          @pointerdown.self="onBackdropPointerDown"
          @pointerup.self="onBackdropPointerUp"
          @pointercancel="backdropPointerDown = false"
        />

        <!-- Modal Content Panel -->
        <div
          ref="panelRef"
          tabindex="-1"
          role="dialog"
          aria-modal="true"
          :aria-labelledby="title ? titleId : undefined"
          :aria-describedby="describedBy || undefined"
          :class="[
            'modal-panel relative z-10 w-full bg-neutral-950 border border-border rounded-lg shadow-2xl flex flex-col overflow-hidden max-h-[90vh] focus:outline-none',
            sizeClass,
          ]"
        >
          <!-- Header -->
          <slot name="header">
            <div
              v-if="title || $slots.header"
              class="h-14 px-5 border-b border-border flex items-center justify-between shrink-0 bg-card"
            >
              <div class="min-w-0 pr-3">
                <h3
                  :id="title ? titleId : undefined"
                  class="text-sm font-semibold text-foreground truncate flex items-center gap-2"
                >
                  <slot name="icon" />
                  <span>{{ title }}</span>
                </h3>
                <p
                  v-if="description"
                  class="text-[11px] text-muted-foreground truncate mt-0.5 font-mono"
                >
                  {{ description }}
                </p>
              </div>
              <button
                type="button"
                aria-label="关闭"
                @click="close"
                class="h-7 w-7 rounded-md text-muted-foreground hover:text-foreground hover:bg-muted/60 flex items-center justify-center transition-colors"
                title="关闭 (Esc)"
              >
                <X class="w-4 h-4" />
              </button>
            </div>
          </slot>

          <!-- Sub-header / Tabs Slot -->
          <slot name="sub-header" />

          <!-- Body -->
          <div class="flex-1 overflow-y-auto overscroll-contain p-5 space-y-4 text-xs">
            <slot />
          </div>

          <!-- Footer -->
          <div
            v-if="$slots.footer"
            class="p-3.5 pb-[max(0.875rem,env(safe-area-inset-bottom))] border-t border-border bg-card shrink-0 flex items-center justify-end gap-2.5"
          >
            <slot name="footer" />
          </div>
        </div>
      </div>
    </Transition>
  </Teleport>
</template>

<script setup lang="ts">
import { ref, computed, watch, nextTick, onMounted, onUnmounted } from 'vue'
import { X } from 'lucide-vue-next'
import { nextUid } from '../../utils/uid'
import { isTopOverlay, popOverlay, pushOverlay } from '../../utils/overlayStack'

interface ModalProps {
  modelValue: boolean
  title?: string
  description?: string
  describedBy?: string
  size?: 'sm' | 'md' | 'lg' | 'xl' | '2xl'
  zIndexClass?: string
}

const props = withDefaults(defineProps<ModalProps>(), {
  title: '',
  description: '',
  describedBy: '',
  size: 'md',
  zIndexClass: 'z-50',
})

const overlayId = nextUid('modal-overlay')
const titleId = nextUid('modal-title')
const panelRef = ref<HTMLElement | null>(null)
let previousActiveElement: HTMLElement | null = null
let backdropPointerDown = false
let isActive = false

const sizeMap: Record<NonNullable<ModalProps['size']>, string> = {
  sm: 'max-w-md',
  md: 'max-w-lg',
  lg: 'max-w-2xl',
  xl: 'max-w-4xl',
  '2xl': 'max-w-6xl',
}

const sizeClass = computed(() => sizeMap[props.size || 'md'])

const emit = defineEmits<{
  (e: 'update:modelValue', value: boolean): void
  (e: 'close'): void
}>()

const restoreFocus = () => {
  if (previousActiveElement && previousActiveElement.isConnected) {
    previousActiveElement.focus()
  }
  previousActiveElement = null
}

const close = () => {
  backdropPointerDown = false
  emit('update:modelValue', false)
  emit('close')
}

const onBackdropPointerDown = () => {
  backdropPointerDown = true
}

const onBackdropPointerUp = () => {
  if (backdropPointerDown) {
    close()
  }
  backdropPointerDown = false
}

const handleKeyDown = (e: KeyboardEvent) => {
  if (e.key === 'Escape' && props.modelValue && isTopOverlay(overlayId)) {
    close()
  }
}

watch(
  () => props.modelValue,
  (val) => {
    if (val && !isActive) {
      isActive = true
      backdropPointerDown = false
      previousActiveElement =
        typeof document !== 'undefined' && document.activeElement instanceof HTMLElement
          ? document.activeElement
          : null
      pushOverlay(overlayId)
      nextTick(() => {
        const autofocusEl = panelRef.value?.querySelector<HTMLElement>('[data-autofocus]')
        if (autofocusEl) {
          autofocusEl.focus()
        } else {
          panelRef.value?.focus()
        }
      })
    } else if (!val && isActive) {
      isActive = false
      backdropPointerDown = false
      popOverlay(overlayId)
      restoreFocus()
    }
  },
  { immediate: true }
)

onMounted(() => {
  window.addEventListener('keydown', handleKeyDown)
})

onUnmounted(() => {
  window.removeEventListener('keydown', handleKeyDown)
  if (isActive) {
    isActive = false
    popOverlay(overlayId)
    restoreFocus()
  }
})
</script>

<style scoped>
.modal-fade-enter-active .modal-backdrop {
  transition: opacity 0.2s ease-out;
}
.modal-fade-leave-active .modal-backdrop {
  transition: opacity 0.15s ease-in;
}
.modal-fade-enter-from .modal-backdrop,
.modal-fade-leave-to .modal-backdrop {
  opacity: 0;
}

.modal-fade-enter-active .modal-panel {
  transition:
    opacity 0.2s cubic-bezier(0.16, 1, 0.3, 1),
    transform 0.2s cubic-bezier(0.16, 1, 0.3, 1);
}
.modal-fade-leave-active .modal-panel {
  transition:
    opacity 0.15s ease-in,
    transform 0.15s ease-in;
}
.modal-fade-enter-from .modal-panel,
.modal-fade-leave-to .modal-panel {
  opacity: 0;
}

@media (prefers-reduced-motion: no-preference) {
  .modal-fade-enter-from .modal-panel {
    transform: scale(0.96) translateY(4px);
  }
  .modal-fade-leave-to .modal-panel {
    transform: scale(0.97) translateY(2px);
  }
}

@media (prefers-reduced-motion: reduce) {
  .modal-fade-enter-active .modal-backdrop,
  .modal-fade-leave-active .modal-backdrop,
  .modal-fade-enter-active .modal-panel,
  .modal-fade-leave-active .modal-panel {
    transition-duration: 0.1s;
  }
}
</style>
