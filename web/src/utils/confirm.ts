import { reactive } from 'vue'

export type ConfirmVariant = 'default' | 'warning' | 'destructive'

export interface ConfirmOptions {
  title?: string
  message: string
  confirmText?: string
  cancelText?: string
  variant?: ConfirmVariant
}

export interface ConfirmState {
  open: boolean
  title: string
  message: string
  confirmText: string
  cancelText: string
  variant: ConfirmVariant
}

interface PendingConfirm {
  options: ConfirmOptions
  resolve: (value: boolean) => void
}

const DEFAULT_TITLES: Record<ConfirmVariant, string> = {
  default: '确认操作',
  warning: '操作确认',
  destructive: '确认危险操作',
}

export const confirmState = reactive<ConfirmState>({
  open: false,
  title: DEFAULT_TITLES.default,
  message: '',
  confirmText: '确认',
  cancelText: '取消',
  variant: 'default',
})

let activeResolve: ((value: boolean) => void) | null = null
const pendingQueue: PendingConfirm[] = []
let nextTimer: ReturnType<typeof setTimeout> | null = null

const openNext = () => {
  if (activeResolve || pendingQueue.length === 0) return
  const next = pendingQueue.shift()!
  const variant = next.options.variant || 'default'
  confirmState.title = next.options.title || DEFAULT_TITLES[variant]
  confirmState.message = next.options.message
  confirmState.confirmText = next.options.confirmText || '确认'
  confirmState.cancelText = next.options.cancelText || '取消'
  confirmState.variant = variant
  confirmState.open = true
  activeResolve = next.resolve
}

export const resolveConfirm = (accepted: boolean) => {
  const resolver = activeResolve
  activeResolve = null
  confirmState.open = false
  if (resolver) {
    resolver(accepted)
  }
  if (pendingQueue.length > 0 && !nextTimer) {
    nextTimer = setTimeout(() => {
      nextTimer = null
      openNext()
    }, 170)
  }
}

export const confirmDialog = (input: string | ConfirmOptions): Promise<boolean> => {
  const options: ConfirmOptions = typeof input === 'string' ? { message: input } : input
  return new Promise<boolean>((resolve) => {
    pendingQueue.push({ options, resolve })
    if (!activeResolve && !nextTimer) {
      openNext()
    }
  })
}
