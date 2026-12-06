import { createApp } from 'vue'
import App from './App.vue'
import router from './router'
import { getErrorMessage } from './utils/error'
import { toast } from './utils/toast'
import './style.css'

const ERROR_TOAST_MIN_INTERVAL_MS = 1500
const ERROR_TOAST_DEDUPE_WINDOW_MS = 4000
let lastErrorToastAt = 0
let lastErrorToastKey = ''

const isBenignRuntimeError = (err: unknown): boolean => {
  const msg = getErrorMessage(err, '')
  return /ResizeObserver loop/i.test(msg)
}

const notifyRuntimeError = (prefix: string, err: unknown) => {
  const message = getErrorMessage(err, '发生未知异常')
  const now = Date.now()
  const key = `${prefix}:${message}`
  if (key === lastErrorToastKey && now - lastErrorToastAt < ERROR_TOAST_DEDUPE_WINDOW_MS) {
    return
  }
  if (now - lastErrorToastAt < ERROR_TOAST_MIN_INTERVAL_MS) {
    return
  }
  lastErrorToastAt = now
  lastErrorToastKey = key
  toast.error(`${prefix}：${message}`)
}

const app = createApp(App)

app.config.errorHandler = (err, instance, info) => {
  if (isBenignRuntimeError(err)) return
  const componentName =
    (instance?.$options as { name?: string; __name?: string } | undefined)?.name ||
    (instance?.$options as { name?: string; __name?: string } | undefined)?.__name ||
    'anonymous'
  console.error('[Vue ErrorHandler]', {
    component: componentName,
    info,
    error: err,
  })
  notifyRuntimeError('页面运行异常', err)
}

window.addEventListener('error', (event) => {
  const rawErr = event.error ?? event.message
  if (!rawErr || isBenignRuntimeError(rawErr)) return
  console.error('[Window Error]', {
    message: event.message,
    filename: event.filename,
    lineno: event.lineno,
    colno: event.colno,
    error: event.error,
  })
  notifyRuntimeError('运行时异常', rawErr)
})

window.addEventListener('unhandledrejection', (event) => {
  if (isBenignRuntimeError(event.reason)) return
  console.error('[Unhandled Rejection]', event.reason)
  notifyRuntimeError('未处理的异步异常', event.reason)
})

app.use(router)
// Mount app shell immediately so dark layout/sidebar paints before lazy route chunks finish loading
app.mount('#app')
