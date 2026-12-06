import axios from 'axios'
import { isMockMode } from '../mock/env'
import { ApiError, isApiError, type ApiErrorOptions } from '../utils/error'

export { ApiError, isApiError, type ApiErrorOptions }

let mockModulePromise: Promise<typeof import('../mock')> | null = null

const getMockHandler = async () => {
  if (!mockModulePromise) {
    mockModulePromise = import('../mock')
  }
  const mod = await mockModulePromise
  return mod.handleMockRequest
}

interface CacheEntry {
  data: unknown
  expiresAt: number
}

const MAX_CACHE_ENTRIES = 64
const getResponseCache = new Map<string, CacheEntry>()
const inflightGets = new Map<string, Promise<unknown>>()
let cacheEpoch = 0

const READ_ONLY_POST_PATHS = new Set([
  '/config/validate',
  '/settings/test-telegram',
  '/portal/claim',
  '/backup/verify',
  '/inbounds/reality-status/check',
])

const normalizeApiPath = (url: string): string => url.split('?')[0].replace(/\/+$/, '') || '/'

const shouldInvalidateCacheOnPost = (url: string, config?: any): boolean => {
  if (config?.invalidateCache === false) return false
  const pathOnly = normalizeApiPath(url)
  if (READ_ONLY_POST_PATHS.has(pathOnly)) return false
  if (/^\/admin\/nodes\/\d+\/probe-rtt$/.test(pathOnly)) return false
  return true
}

const cloneCachedValue = <T>(val: T): T => {
  if (val === null || val === undefined || typeof val !== 'object') {
    return val
  }
  if (typeof structuredClone === 'function') {
    try {
      return structuredClone(val)
    } catch {
      // Fallback below for non-cloneable values
    }
  }
  try {
    return JSON.parse(JSON.stringify(val)) as T
  } catch {
    return val
  }
}

const resolveGetCacheTTL = (url: string): number => {
  const pathOnly = normalizeApiPath(url)
  // Never cache real-time polling, logs, progress, commands, or sensitive one-time flows
  if (
    pathOnly === '/users/speeds' ||
    pathOnly === '/service/status' ||
    pathOnly.startsWith('/logs') ||
    pathOnly.startsWith('/audit-logs') ||
    pathOnly.startsWith('/geodata/progress') ||
    pathOnly.startsWith('/auth/2fa/') ||
    pathOnly.includes('/commands/') ||
    pathOnly.endsWith('/install-script') ||
    pathOnly.endsWith('/dependencies') ||
    pathOnly.endsWith('/share') ||
    pathOnly.endsWith('/traffic-history') ||
    pathOnly.endsWith('/reality-keypair') ||
    pathOnly.endsWith('/backup/download')
  ) {
    return 0
  }

  if (pathOnly === '/dashboard') return 2_500
  if (pathOnly === '/admin/nodes' || /^\/admin\/nodes\/\d+$/.test(pathOnly)) return 5_000
  if (pathOnly === '/users' || pathOnly === '/config/raw') return 10_000
  if (
    pathOnly === '/inbounds' ||
    pathOnly === '/outbounds' ||
    pathOnly === '/routing' ||
    pathOnly === '/dns'
  ) {
    return 15_000
  }
  if (pathOnly === '/settings' || pathOnly === '/backup/status') return 20_000
  if (
    pathOnly === '/inbounds/reality-status' ||
    pathOnly === '/geodata/status' ||
    pathOnly === '/auth/info'
  ) {
    return 30_000
  }
  return 0
}

const appendQueryParams = (url: string, params?: Record<string, unknown>): string => {
  if (!params || typeof params !== 'object') {
    return url
  }
  const entries = Object.entries(params)
    .filter(([, v]) => v !== undefined && v !== null)
    .sort(([a], [b]) => a.localeCompare(b))
  if (entries.length === 0) {
    return url
  }
  const qs = entries
    .map(([k, v]) => `${encodeURIComponent(k)}=${encodeURIComponent(String(v))}`)
    .join('&')
  return url.includes('?') ? `${url}&${qs}` : `${url}?${qs}`
}

const buildCacheKey = (url: string, config?: any): string | null => {
  if (config?.force === true || config?.cache === false || config?.signal) {
    return null
  }
  return appendQueryParams(url, config?.params)
}

const writeCacheEntry = (key: string, data: unknown, ttlMs: number) => {
  if (ttlMs <= 0) return
  if (getResponseCache.size >= MAX_CACHE_ENTRIES && !getResponseCache.has(key)) {
    const oldestKey = getResponseCache.keys().next().value
    if (oldestKey !== undefined) {
      getResponseCache.delete(oldestKey)
    }
  }
  getResponseCache.set(key, {
    data: cloneCachedValue(data),
    expiresAt: Date.now() + ttlMs,
  })
}

const invalidateCache = (prefix?: string) => {
  cacheEpoch += 1
  if (!prefix) {
    getResponseCache.clear()
    return
  }
  for (const key of getResponseCache.keys()) {
    if (key.startsWith(prefix)) {
      getResponseCache.delete(key)
    }
  }
}

const defaultErrorCodeByStatus = (status: number): string => {
  switch (status) {
    case 400:
      return 'INVALID_INPUT'
    case 401:
      return 'UNAUTHORIZED'
    case 403:
      return 'FORBIDDEN'
    case 404:
      return 'NOT_FOUND'
    case 409:
      return 'CONFLICT'
    case 429:
      return 'RATE_LIMITED'
    case 503:
      return 'SERVICE_UNAVAILABLE'
    default:
      return 'INTERNAL_ERROR'
  }
}

const instance = axios.create({
  baseURL: '/api',
  timeout: 30000,
})

instance.interceptors.request.use((config) => {
  const token = localStorage.getItem('token')
  if (token) {
    config.headers.Authorization = `Bearer ${token}`
  }
  return config
})

instance.interceptors.response.use(
  (response) => ((response.config as any)?.returnFullResponse ? response : response.data),
  async (error) => {
    if (isApiError(error)) {
      return Promise.reject(error)
    }

    const status = Number(error?.response?.status) || 0
    if (status === 401) {
      invalidateCache()
      localStorage.removeItem('token')
      if (window.location.pathname !== '/login' && window.location.pathname !== '/portal') {
        window.location.href = '/login'
      }
    }

    const rawData = error?.response?.data
    let parsedData: unknown = rawData
    let message = ''
    let code = ''

    if (typeof Blob !== 'undefined' && rawData instanceof Blob) {
      try {
        const text = await rawData.text()
        const parsed = JSON.parse(text)
        if (parsed && typeof parsed === 'object') {
          parsedData = parsed
          if (typeof parsed.error === 'string' && parsed.error.trim()) {
            message = parsed.error.trim()
          } else if (typeof parsed.message === 'string' && parsed.message.trim()) {
            message = parsed.message.trim()
          }
          if (typeof parsed.code === 'string' && parsed.code.trim()) {
            code = parsed.code.trim()
          }
        }
      } catch {
        // Fallback when blob body is not JSON
      }
    } else if (rawData && typeof rawData === 'object') {
      const record = rawData as Record<string, unknown>
      if (typeof record.error === 'string' && record.error.trim()) {
        message = record.error.trim()
      } else if (typeof record.message === 'string' && record.message.trim()) {
        message = record.message.trim()
      }
      if (typeof record.code === 'string' && record.code.trim()) {
        code = record.code.trim()
      }
    } else if (typeof rawData === 'string' && rawData.trim()) {
      message = rawData.trim()
    }

    if (!error?.response) {
      const errCode = String(error?.code || '')
      const rawMsg = String(error?.message || '')
      if (errCode === 'ECONNABORTED' || rawMsg.toLowerCase().includes('timeout')) {
        message = message || '请求超时，请检查网络连接后重试'
        code = code || 'TIMEOUT'
      } else if (errCode === 'ERR_CANCELED') {
        message = message || '请求已取消'
        code = code || 'CANCELED'
      } else {
        message = message || '网络连接失败，请检查服务是否正常'
        code = code || 'NETWORK_ERROR'
      }
    }

    if (!message) {
      message =
        typeof error?.message === 'string' && error.message.trim()
          ? error.message.trim()
          : '请求失败'
    }
    if (!code) {
      code = defaultErrorCodeByStatus(status)
    }

    return Promise.reject(new ApiError(message, { status, code, data: parsedData }))
  }
)

export interface BlobDownloadResponse {
  blob: Blob
  contentDisposition?: string
}

const api = {
  invalidateCache,
  get: async <T = any>(url: string, config?: any): Promise<T> => {
    const ttlMs = resolveGetCacheTTL(url)
    const cacheKey = buildCacheKey(url, config)

    if (cacheKey && ttlMs > 0) {
      const cached = getResponseCache.get(cacheKey)
      if (cached) {
        if (Date.now() < cached.expiresAt) {
          return cloneCachedValue(cached.data) as T
        }
        getResponseCache.delete(cacheKey)
      }
    }

    if (cacheKey && inflightGets.has(cacheKey)) {
      const shared = await inflightGets.get(cacheKey)
      return cloneCachedValue(shared) as T
    }

    const startEpoch = cacheEpoch
    const exec = async (): Promise<unknown> => {
      if (isMockMode()) {
        const handleMockRequest = await getMockHandler()
        return handleMockRequest(appendQueryParams(url, config?.params), 'GET')
      }
      return instance.get(url, config)
    }

    const reqPromise = exec()
    if (cacheKey) {
      inflightGets.set(cacheKey, reqPromise)
    }

    try {
      const result = await reqPromise
      if (cacheKey && ttlMs > 0 && cacheEpoch === startEpoch) {
        writeCacheEntry(cacheKey, result, ttlMs)
      }
      return (cacheKey ? cloneCachedValue(result) : result) as T
    } finally {
      if (cacheKey && inflightGets.get(cacheKey) === reqPromise) {
        inflightGets.delete(cacheKey)
      }
    }
  },
  getBlob: async (url: string, config?: any): Promise<BlobDownloadResponse> => {
    if (isMockMode()) {
      const handleMockRequest = await getMockHandler()
      const res = await handleMockRequest(appendQueryParams(url, config?.params), 'GET')
      if (typeof Blob !== 'undefined' && res instanceof Blob) {
        return { blob: res }
      }
      return res as BlobDownloadResponse
    }
    const response: any = await instance.get(url, {
      ...config,
      responseType: 'blob',
      returnFullResponse: true,
    })
    const headers = response?.headers || {}
    const contentDisposition =
      typeof headers.get === 'function'
        ? headers.get('content-disposition')
        : headers['content-disposition'] || headers['Content-Disposition']
    return {
      blob: response.data as Blob,
      contentDisposition: contentDisposition ? String(contentDisposition) : undefined,
    }
  },
  post: async <T = any>(url: string, data?: any, config?: any): Promise<T> => {
    try {
      if (isMockMode()) {
        const handleMockRequest = await getMockHandler()
        return (await handleMockRequest(appendQueryParams(url, config?.params), 'POST', data)) as T
      }
      return (await instance.post(url, data, config)) as T
    } finally {
      if (shouldInvalidateCacheOnPost(url, config)) {
        invalidateCache()
      }
    }
  },
  put: async <T = any>(url: string, data?: any, config?: any): Promise<T> => {
    try {
      if (isMockMode()) {
        const handleMockRequest = await getMockHandler()
        return (await handleMockRequest(appendQueryParams(url, config?.params), 'PUT', data)) as T
      }
      return (await instance.put(url, data, config)) as T
    } finally {
      invalidateCache()
    }
  },
  delete: async <T = any>(url: string, config?: any): Promise<T> => {
    try {
      if (isMockMode()) {
        const handleMockRequest = await getMockHandler()
        return (await handleMockRequest(appendQueryParams(url, config?.params), 'DELETE')) as T
      }
      return (await instance.delete(url, config)) as T
    } finally {
      invalidateCache()
    }
  },
}

export * from './types'
export * from './auth'
export * from './dashboard'
export * from './users'
export * from './inbounds'
export * from './reality'
export * from './outbounds'
export * from './routing'
export * from './dns'
export * from './config'
export * from './logs'
export * from './settings'
export * from './geodata'
export * from './nodes'
export * from './backup'
export default api
