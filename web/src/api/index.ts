import axios from 'axios'
import { isMockMode } from '../mock/env'

let mockModulePromise: Promise<typeof import('../mock')> | null = null

const getMockHandler = async () => {
  if (!mockModulePromise) {
    mockModulePromise = import('../mock')
  }
  const mod = await mockModulePromise
  return mod.handleMockRequest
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
    if (error.response && error.response.status === 401) {
      localStorage.removeItem('token')
      if (window.location.pathname !== '/login' && window.location.pathname !== '/portal') {
        window.location.href = '/login'
      }
    }
    const rawData = error.response?.data
    if (typeof Blob !== 'undefined' && rawData instanceof Blob) {
      try {
        const text = await rawData.text()
        const parsed = JSON.parse(text)
        if (parsed && typeof parsed.error === 'string' && parsed.error.trim()) {
          return Promise.reject(parsed.error)
        }
      } catch {
        // Fallback to default axios error handling when blob is not JSON
      }
    }
    return Promise.reject(rawData?.error || error.message)
  }
)

export interface BlobDownloadResponse {
  blob: Blob
  contentDisposition?: string
}

const api = {
  get: async <T = any>(url: string, config?: any): Promise<T> => {
    if (isMockMode()) {
      const handleMockRequest = await getMockHandler()
      return handleMockRequest(url, 'GET') as Promise<T>
    }
    return instance.get(url, config) as Promise<T>
  },
  getBlob: async (url: string, config?: any): Promise<BlobDownloadResponse> => {
    if (isMockMode()) {
      const handleMockRequest = await getMockHandler()
      const res = await handleMockRequest(url, 'GET')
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
    if (isMockMode()) {
      const handleMockRequest = await getMockHandler()
      return handleMockRequest(url, 'POST', data) as Promise<T>
    }
    return instance.post(url, data, config) as Promise<T>
  },
  put: async <T = any>(url: string, data?: any, config?: any): Promise<T> => {
    if (isMockMode()) {
      const handleMockRequest = await getMockHandler()
      return handleMockRequest(url, 'PUT', data) as Promise<T>
    }
    return instance.put(url, data, config) as Promise<T>
  },
  delete: async <T = any>(url: string, config?: any): Promise<T> => {
    if (isMockMode()) {
      const handleMockRequest = await getMockHandler()
      return handleMockRequest(url, 'DELETE') as Promise<T>
    }
    return instance.delete(url, config) as Promise<T>
  },
}

export * from './reality'
export * from './users'
export * from './nodes'
export * from './backup'
export default api
