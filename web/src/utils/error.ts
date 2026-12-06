export interface ApiErrorOptions {
  status?: number
  code?: string
  data?: unknown
}

export class ApiError extends Error {
  readonly status: number
  readonly code: string
  readonly data?: unknown

  constructor(message: string, options: ApiErrorOptions = {}) {
    super(message)
    this.name = 'ApiError'
    this.status = options.status ?? 0
    this.code = options.code ?? 'INTERNAL_ERROR'
    this.data = options.data
    Object.setPrototypeOf(this, new.target.prototype)
  }
}

export function isApiError(err: unknown): err is ApiError {
  return err instanceof ApiError
}

export function getErrorMessage(err: unknown, fallback = '操作失败'): string {
  if (typeof err === 'string') {
    const trimmed = err.trim()
    return trimmed || fallback
  }

  if (isApiError(err)) {
    const trimmed = err.message.trim()
    return trimmed || fallback
  }

  if (err && typeof err === 'object') {
    const record = err as Record<string, unknown>

    if (record.response && typeof record.response === 'object') {
      const data = (record.response as Record<string, unknown>).data
      if (data && typeof data === 'object') {
        const dataRecord = data as Record<string, unknown>
        if (typeof dataRecord.error === 'string' && dataRecord.error.trim()) {
          return dataRecord.error.trim()
        }
        if (typeof dataRecord.message === 'string' && dataRecord.message.trim()) {
          return dataRecord.message.trim()
        }
      } else if (typeof data === 'string' && data.trim()) {
        return data.trim()
      }
    }

    if (typeof record.error === 'string' && record.error.trim()) {
      return record.error.trim()
    }

    if (err instanceof Error && typeof err.message === 'string' && err.message.trim()) {
      return err.message.trim()
    }

    if (typeof record.message === 'string' && record.message.trim()) {
      return record.message.trim()
    }
  }

  return fallback
}
