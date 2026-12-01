import { delay, mockNodeCommands, parseMockNodeId, saveMockState } from '../state/storage'
import type { MockRequestContext } from '../state/types'

const READONLY_SETTINGS_KEYS = new Set([
  'xray_bin_path',
  'xray_config_path',
  'xray_service_name',
  'xray_geodata_dir',
  'legacy_path_keys',
])

export function handleSettingsMock({
  url,
  cleanUrl,
  method,
  data,
  state,
}: MockRequestContext): Promise<any> | null {
  if (cleanUrl.endsWith('/settings') && method === 'GET') {
    const rawSettings = state.settings || {}
    return delay({
      ...rawSettings,
      tg_bot_token: rawSettings.tg_bot_token ? '********' : '',
    })
  }

  if (cleanUrl.endsWith('/settings') && method === 'POST') {
    const prevSettings = state.settings || {}
    const nextSettings: Record<string, any> = { ...prevSettings }
    if (data && typeof data === 'object') {
      for (const [key, val] of Object.entries(data)) {
        if (READONLY_SETTINGS_KEYS.has(key) || val === undefined || val === null) continue
        if (key === 'tg_bot_token') {
          if (val === '********') continue
          nextSettings.tg_bot_token = String(val).trim()
          continue
        }
        nextSettings[key] = val
      }
    }
    state.settings = nextSettings
    saveMockState(state)
    return delay({ success: true })
  }

  if (cleanUrl.endsWith('/settings/test-telegram') && method === 'POST') {
    if (!state.settings?.tg_bot_token || !state.settings?.tg_admin_chat_id) {
      return Promise.reject('请先配置 Bot Token 与管理员 Chat ID')
    }
    return delay({ success: true, message: 'Telegram 测试消息已发送至管理员客户端' })
  }

  if (cleanUrl.endsWith('/geodata/status') && method === 'GET') {
    return delay(
      state.geodata || {
        platform: 'Xray Core (gRPC Runtime)',
        geoipExists: true,
        geoipSize: 8941200,
        geositeExists: true,
        geositeSize: 23518400,
        targetDirectory: '/usr/local/share/xray',
      }
    )
  }

  if (cleanUrl.endsWith('/geodata/update') && method === 'POST') {
    const nodeId = parseMockNodeId(url)
    if (nodeId > 0) {
      const commandId = `mock-cmd-geo-${nodeId}-${Date.now()}`
      mockNodeCommands.set(commandId, {
        id: commandId,
        nodeId,
        type: 'geodata_update',
        createdAt: new Date().toISOString(),
        pollCount: 0,
      })
      return delay({
        nodeId,
        pending: true,
        commandId,
        status: 'queued',
      })
    }
    return delay({ success: true, message: 'GeoData 规则库更新任务已在后台启动' })
  }

  if (cleanUrl.endsWith('/geodata/progress') && method === 'GET') {
    return delay({
      isUpdating: false,
      percentage: 100,
      step: 'done',
      message: 'GeoData 规则库已更新并重载至 Xray-core 运行时',
      speedBps: 2450000,
    })
  }

  return null
}
