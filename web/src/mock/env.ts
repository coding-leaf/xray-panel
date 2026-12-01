export function isMockMode(): boolean {
  const env = (import.meta as any).env || {}
  if (env.VITE_MOCK_MODE === 'true' || env.MODE === 'demo') {
    return true
  }
  if (typeof window === 'undefined') {
    return false
  }
  return (
    window.location.search.includes('mock=true') || window.location.hostname.includes('github.io')
  )
}
