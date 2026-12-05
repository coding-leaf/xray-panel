<template>
  <Teleport to="body">
    <Transition name="drawer-slide" :duration="{ enter: 220, leave: 180 }" appear>
      <div v-if="modelValue" :class="['fixed inset-0 flex justify-end', zIndexClass]">
        <!-- Backdrop -->
        <div
          class="drawer-backdrop fixed inset-0 bg-black/65"
          @pointerdown.self="onBackdropPointerDown"
          @pointerup.self="onBackdropPointerUp"
          @pointercancel="backdropPointerDown = false"
        />

        <!-- Drawer Content Panel -->
        <div
          ref="panelRef"
          tabindex="-1"
          role="dialog"
          aria-modal="true"
          :aria-labelledby="title ? titleId : undefined"
          :class="[
            'drawer-panel relative z-10 h-full bg-neutral-950 border-l border-border flex flex-col shadow-2xl overflow-hidden focus:outline-none',
            widthClass,
          ]"
        >
          <!-- Header -->
          <div
            class="h-14 px-5 border-b border-border flex items-center justify-between shrink-0 bg-card"
          >
            <div class="min-w-0 pr-3">
              <h3
                :id="title ? titleId : undefined"
                class="text-sm font-semibold text-foreground truncate"
              >
                {{ title }}
              </h3>
              <p v-if="description" class="text-[11px] text-muted-foreground truncate mt-0.5">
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

          <!-- Body -->
          <div class="flex-1 overflow-y-auto overscroll-contain p-5 space-y-5">
            <slot />
          </div>

          <!-- Footer -->
          <div
            v-if="$slots.footer"
            class="p-4 pb-[max(1rem,env(safe-area-inset-bottom))] border-t border-border bg-card shrink-0 flex items-center justify-end gap-2.5"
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

interface Props {
  modelValue: boolean
  title?: string
  description?: string
  width?: string
  zIndexClass?: string
}

const props = withDefaults(defineProps<Props>(), {
  title: '',
  description: '',
  width: 'w-full sm:max-w-xl md:max-w-2xl',
  zIndexClass: 'z-50',
})

const overlayId = nextUid('drawer-overlay')
const titleId = nextUid('drawer-title')
const panelRef = ref<HTMLElement | null>(null)
let previousActiveElement: HTMLElement | null = null
let backdropPointerDown = false
let isActive = false

const widthClass = computed(() => props.width)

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
.drawer-slide-enter-active .drawer-backdrop {
  transition: opacity 0.22s ease-out;
}
.drawer-slide-leave-active .drawer-backdrop {
  transition: opacity 0.18s ease-in;
}
.drawer-slide-enter-from .drawer-backdrop,
.drawer-slide-leave-to .drawer-backdrop {
  opacity: 0;
}

.drawer-slide-enter-active .drawer-panel {
  transition:
    opacity 0.22s ease-out,
    transform 0.22s cubic-bezier(0.16, 1, 0.3, 1);
}
.drawer-slide-leave-active .drawer-panel {
  transition:
    opacity 0.18s ease-in,
    transform 0.18s ease-in;
}

@media (prefers-reduced-motion: no-preference) {
  .drawer-slide-enter-from .drawer-panel,
  .drawer-slide-leave-to .drawer-panel {
    transform: translateX(100%);
  }
}

@media (prefers-reduced-motion: reduce) {
  .drawer-slide-enter-from .drawer-panel,
  .drawer-slide-leave-to .drawer-panel {
    opacity: 0;
  }
  .drawer-slide-enter-active .drawer-backdrop,
  .drawer-slide-leave-active .drawer-backdrop,
  .drawer-slide-enter-active .drawer-panel,
  .drawer-slide-leave-active .drawer-panel {
    transition-duration: 0.1s;
  }
}
</style>
