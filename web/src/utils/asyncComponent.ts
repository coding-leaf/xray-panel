import { defineAsyncComponent, type AsyncComponentLoader, type Component } from 'vue'
import AsyncChunkError from '../components/AsyncChunkError.vue'

const CHUNK_ERROR_PATTERNS = [
  'Failed to fetch dynamically imported module',
  'Importing a module script failed',
  'ChunkLoadError',
  'Loading chunk',
  'Loading CSS chunk',
  'error loading dynamically imported module',
  'Failed to fetch',
  'NetworkError',
]

export function isChunkLoadError(err: unknown): boolean {
  const msg =
    err instanceof Error
      ? `${err.name} ${err.message}`
      : typeof err === 'string'
        ? err
        : String(err ?? '')
  return CHUNK_ERROR_PATTERNS.some((pattern) => msg.includes(pattern))
}

export function createAsyncComponent<T extends Component = any>(
  loader: AsyncComponentLoader<T>
): T {
  return defineAsyncComponent({
    loader,
    errorComponent: AsyncChunkError,
    timeout: 20000,
    onError(error, retry, fail, attempts) {
      if (attempts <= 1 && isChunkLoadError(error)) {
        retry()
      } else {
        fail()
      }
    },
  })
}
