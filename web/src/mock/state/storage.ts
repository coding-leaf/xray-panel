import { DEFAULT_RAW_STATE } from './seed'
import type { MockNodeCommandRecord, MockState } from './types'

const STORAGE_KEY = 'xray_panel_demo_state_v4'

export const mockNodeCommands = new Map<string, MockNodeCommandRecord>()

export function delay<T>(data: T, ms = 120): Promise<T> {
  return new Promise((resolve) => setTimeout(() => resolve(data), ms))
}

export function loadMockState(): MockState {
  try {
    if (localStorage.getItem('xray_panel_demo_state_v1')) {
      localStorage.removeItem('xray_panel_demo_state_v1')
    }
    if (localStorage.getItem('xray_panel_demo_state_v2')) {
      localStorage.removeItem('xray_panel_demo_state_v2')
    }
    if (localStorage.getItem('xray_panel_demo_state_v3')) {
      localStorage.removeItem('xray_panel_demo_state_v3')
    }

    const raw = localStorage.getItem(STORAGE_KEY)
    if (raw) {
      const parsed = JSON.parse(raw)
      return {
        ...DEFAULT_RAW_STATE,
        ...parsed,
        settings: { ...DEFAULT_RAW_STATE.settings, ...(parsed.settings || {}) },
        geodata: { ...DEFAULT_RAW_STATE.geodata, ...(parsed.geodata || {}) },
        nodes: Array.isArray(parsed.nodes) ? parsed.nodes : DEFAULT_RAW_STATE.nodes,
        snapshots:
          parsed.snapshots && parsed.snapshots.length
            ? parsed.snapshots
            : DEFAULT_RAW_STATE.snapshots,
        auditLogs:
          parsed.auditLogs && parsed.auditLogs.length
            ? parsed.auditLogs
            : DEFAULT_RAW_STATE.auditLogs,
      }
    }
  } catch (e) {
    console.error('Failed to load mock state from localStorage', e)
  }
  saveMockState(DEFAULT_RAW_STATE)
  return JSON.parse(JSON.stringify(DEFAULT_RAW_STATE))
}

export function saveMockState(state: MockState): void {
  try {
    localStorage.setItem(STORAGE_KEY, JSON.stringify(state))
  } catch (e) {
    console.error('Failed to save mock state to localStorage', e)
  }
}

export function resetMockState(): MockState {
  const fresh = JSON.parse(JSON.stringify(DEFAULT_RAW_STATE))
  saveMockState(fresh)
  return fresh
}

export function parseMockNodeId(url: string): number {
  const urlObj = new URL(url, 'http://localhost')
  const raw = (urlObj.searchParams.get('nodeId') || '').trim()
  if (!raw) return 0
  const parsed = Number(raw)
  return Number.isInteger(parsed) && parsed > 0 ? parsed : 0
}

export function parseMockNodeJSON(raw: any): any {
  if (raw === undefined || raw === null) return null
  if (typeof raw === 'string') {
    const trimmed = raw.trim()
    if (!trimmed || trimmed === 'null') return null
    try {
      return JSON.parse(trimmed)
    } catch {
      return null
    }
  }
  return typeof raw === 'object' ? raw : null
}

export function parseMockNodeOutbounds(rawOutbounds: any): any[] {
  if (Array.isArray(rawOutbounds)) return rawOutbounds
  if (typeof rawOutbounds === 'string') {
    const trimmed = rawOutbounds.trim()
    if (!trimmed || trimmed === '[]' || trimmed === 'null') return []
    try {
      const parsed = JSON.parse(trimmed)
      return Array.isArray(parsed) ? parsed : []
    } catch {
      return []
    }
  }
  return []
}

export function getMockNodeOutbounds(node: any): any[] {
  const raw = node?.outboundsJson ?? node?.OutboundsJSON ?? node?.outbounds
  const parsed = parseMockNodeOutbounds(raw)
  if (parsed.length > 0) return parsed
  if (typeof raw === 'string' && raw.trim() === '[]') return []
  return [
    { tag: 'direct', protocol: 'freedom', settingsJson: '{}' },
    { tag: 'block', protocol: 'blackhole', settingsJson: '{}' },
  ]
}

export function getMockNodeRouting(node: any) {
  const raw = node?.routingJson ?? node?.RoutingJSON ?? node?.routing
  const parsed = parseMockNodeJSON(raw)
  if (parsed && typeof parsed === 'object' && !Array.isArray(parsed)) {
    return {
      ...parsed,
      domainStrategy: parsed.domainStrategy || 'IPIfNonMatch',
      rules: Array.isArray(parsed.rules) ? parsed.rules : [],
    }
  }
  return { domainStrategy: 'IPIfNonMatch', rules: [] }
}

export function getMockNodeDNS(node: any) {
  const raw = node?.dnsJson ?? node?.DNSJSON ?? node?.dns
  const parsed = parseMockNodeJSON(raw)
  if (parsed && typeof parsed === 'object' && !Array.isArray(parsed)) {
    return {
      ...parsed,
      servers:
        Array.isArray(parsed.servers) && parsed.servers.length > 0
          ? parsed.servers
          : ['https://1.1.1.1/dns-query', '8.8.8.8', 'localhost'],
      queryStrategy: parsed.queryStrategy || 'UseIP',
    }
  }
  return {
    servers: ['https://1.1.1.1/dns-query', '8.8.8.8', 'localhost'],
    queryStrategy: 'UseIP',
  }
}
