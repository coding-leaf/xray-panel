import type { Ref } from 'vue'
import { confirmDialog, type ConfirmVariant } from '../utils/confirm'
import { getErrorMessage } from '../utils/error'
import { toast } from '../utils/toast'

export interface AsyncActionOptions<T = unknown> {
  action: () => T
  successMessage?: string | ((result: Awaited<T>) => string | undefined | void)
  errorPrefix?: string
  onSuccess?: (result: Awaited<T>) => void | Promise<void>
  loading?: Ref<boolean>
}

export interface ConfirmedActionOptions<T = unknown> extends AsyncActionOptions<T> {
  title: string
  message: string
  confirmText?: string
  cancelText?: string
  variant?: ConfirmVariant
}

const formatErrorPrefix = (prefix: string) => {
  const cleaned = prefix.trim().replace(/[：:]\s*$/, '')
  return cleaned || '操作失败'
}

export async function runAsyncAction<T = unknown>(
  options: AsyncActionOptions<T>
): Promise<boolean> {
  if (options.loading) {
    options.loading.value = true
  }
  try {
    const result = (await options.action()) as Awaited<T>
    const msg =
      typeof options.successMessage === 'function'
        ? options.successMessage(result)
        : options.successMessage
    if (msg) {
      toast.success(msg)
    }
    if (options.onSuccess) {
      await options.onSuccess(result)
    }
    return true
  } catch (err) {
    const prefix = formatErrorPrefix(options.errorPrefix || '操作失败')
    toast.error(`${prefix}：${getErrorMessage(err)}`)
    return false
  } finally {
    if (options.loading) {
      options.loading.value = false
    }
  }
}

export async function runConfirmedAction<T = unknown>(
  options: ConfirmedActionOptions<T>
): Promise<boolean> {
  const confirmed = await confirmDialog({
    title: options.title,
    message: options.message,
    confirmText: options.confirmText,
    cancelText: options.cancelText,
    variant: options.variant,
  })
  if (!confirmed) {
    return false
  }
  return runAsyncAction(options)
}
