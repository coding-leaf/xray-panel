import { delay, mockNodeCommands, parseMockNodeId, saveMockState } from '../state/storage'
import type { MockRequestContext } from '../state/types'

const READONLY_SETTINGS_KEYS = new Set([
  'xray_bin_path',
  'xray_config_path',
  'xray_service_name',
  'xray_geodata_dir',
  'legacy_path_keys',
  'backup_last_sent_at',
  'backup_last_error',
  'backup_last_size',
])

const MOCK_DB_PATH = '/var/lib/xray-panel/panel.db'
const MOCK_DB_SIZE_BYTES = 184320
const MOCK_MAX_VERIFY_BYTES = 10 * 1024 * 1024

function isTruthyFlag(val: unknown): boolean {
  return val === true || val === 'true' || val === '1'
}

function parseIntervalHours(raw: unknown): number {
  const num = Number(raw)
  return Number.isInteger(num) && num >= 1 && num <= 720 ? num : 24
}

function buildMockRestoreCommand(dbPath: string): string {
  return [
    'systemctl stop xray-panel',
    `cp ${dbPath} ${dbPath}.bak.$(date +%Y%m%d%H%M%S)`,
    `gzip -dc /path/to/xray-panel-backup.db.gz > ${dbPath}`,
    `rm -f ${dbPath}-wal ${dbPath}-shm`,
    `chmod 600 ${dbPath}`,
    'systemctl start xray-panel',
  ].join('\n')
}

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
      backup_tg_enabled: 'false',
      backup_tg_interval_hours: '24',
      backup_last_sent_at: '',
      backup_last_error: '',
      backup_last_size: '',
      ip_limit_auto_suspend: 'false',
      ip_limit_suspend_minutes: '10',
      ip_limit_alert_cooldown_minutes: '30',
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
        if (key === 'backup_tg_enabled') {
          nextSettings.backup_tg_enabled = isTruthyFlag(val) ? 'true' : 'false'
          continue
        }
        if (key === 'backup_tg_interval_hours') {
          const parsed = Number(String(val).trim())
          if (!Number.isInteger(parsed) || parsed < 1 || parsed > 720) {
            return Promise.reject('定时备份周期须为 1~720 之间的整数小时')
          }
          nextSettings.backup_tg_interval_hours = String(parsed)
          continue
        }
        if (key === 'ip_limit_auto_suspend') {
          nextSettings.ip_limit_auto_suspend = isTruthyFlag(val) ? 'true' : 'false'
          continue
        }
        if (key === 'ip_limit_suspend_minutes' || key === 'ip_limit_alert_cooldown_minutes') {
          const parsed = Number(String(val).trim())
          if (!Number.isInteger(parsed) || parsed < 1 || parsed > 1440) {
            return Promise.reject(
              key === 'ip_limit_suspend_minutes'
                ? '临时限流冷却时长须为 1~1440 之间的整数分钟'
                : '超限告警冷却时长须为 1~1440 之间的整数分钟'
            )
          }
          nextSettings[key] = String(parsed)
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

  if (cleanUrl.endsWith('/backup/status') && method === 'GET') {
    const rawSettings = state.settings || {}
    const telegramConfigured = Boolean(
      String(rawSettings.tg_bot_token || '').trim() &&
      String(rawSettings.tg_admin_chat_id || '').trim()
    )
    return delay({
      dbPath: MOCK_DB_PATH,
      dbSizeBytes: MOCK_DB_SIZE_BYTES,
      isMemory: false,
      telegramConfigured,
      scheduleEnabled: isTruthyFlag(rawSettings.backup_tg_enabled),
      intervalHours: parseIntervalHours(rawSettings.backup_tg_interval_hours),
      lastSentAt: String(rawSettings.backup_last_sent_at || ''),
      lastError: String(rawSettings.backup_last_error || ''),
      lastSizeBytes: Number(rawSettings.backup_last_size) || 0,
      restoreCommand: buildMockRestoreCommand(MOCK_DB_PATH),
    })
  }

  if (cleanUrl.endsWith('/backup/download') && method === 'GET') {
    const urlObj = new URL(url, 'http://localhost')
    const format = (urlObj.searchParams.get('format') || 'gz').toLowerCase() === 'db' ? 'db' : 'gz'
    if (format === 'db') {
      const header = 'SQLite format 3\0'
      const body = `${header}xray-panel demo snapshot generated at ${new Date().toISOString()}`
      return delay(new Blob([body], { type: 'application/octet-stream' }))
    }
    const gzipStub = new Uint8Array([
      0x1f, 0x8b, 0x08, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x03, 0x03, 0x00, 0x00, 0x00, 0x00,
      0x00, 0x00, 0x00, 0x00, 0x00,
    ])
    return delay(new Blob([gzipStub], { type: 'application/gzip' }))
  }

  if (cleanUrl.endsWith('/backup/telegram') && method === 'POST') {
    const rawSettings = state.settings || {}
    if (
      !String(rawSettings.tg_bot_token || '').trim() ||
      !String(rawSettings.tg_admin_chat_id || '').trim()
    ) {
      return Promise.reject('Telegram Bot Token 或管理员 Chat ID 未配置')
    }
    const now = new Date()
    const stamp = now.toISOString().replace(/[-:]/g, '').replace('T', '-').slice(0, 15)
    const fileName = `xray-panel-backup-${stamp}.db.gz`
    const sizeBytes = 64218
    const sentAt = now.toISOString()
    state.settings = {
      ...rawSettings,
      backup_last_sent_at: sentAt,
      backup_last_error: '',
      backup_last_size: String(sizeBytes),
    }
    saveMockState(state)
    return delay({
      message: '数据库热备已推送至 Telegram 管理员会话',
      fileName,
      sizeBytes,
      sentAt,
    })
  }

  if (cleanUrl.endsWith('/backup/verify') && method === 'POST') {
    const file =
      typeof FormData !== 'undefined' && data instanceof FormData ? data.get('file') : null
    if (!(file instanceof File) || file.size <= 0) {
      return Promise.reject('请上传有效的 SQLite 备份文件')
    }
    if (file.size > MOCK_MAX_VERIFY_BYTES) {
      return Promise.reject('备份文件超过 10 MB 上传限制')
    }
    const lowerName = file.name.toLowerCase()
    if (!lowerName.endsWith('.db') && !lowerName.endsWith('.gz')) {
      return Promise.reject('文件格式无效：仅支持 .db 或 .db.gz 备份文件')
    }
    const compressed = lowerName.endsWith('.gz')
    return delay({
      valid: true,
      compressed,
      rawSizeBytes: compressed ? Math.max(file.size * 3, MOCK_DB_SIZE_BYTES) : file.size,
      integrityCheck: 'ok',
      missingTables: [],
      tables: {
        users: Array.isArray(state.users) ? state.users.length : 0,
        inbounds: Array.isArray(state.inbounds) ? state.inbounds.length : 0,
        nodes: Array.isArray(state.nodes) ? state.nodes.length : 0,
        settings: Object.keys(state.settings || {}).length,
        adminUsers: 1,
        auditLogs: Array.isArray(state.auditLogs) ? state.auditLogs.length : 0,
      },
      restoreSteps: [
        '停止面板服务：systemctl stop xray-panel',
        `备份现役数据库：cp ${MOCK_DB_PATH} ${MOCK_DB_PATH}.bak.$(date +%Y%m%d%H%M%S)`,
        compressed
          ? `解压并覆盖数据库：gzip -dc ${file.name} > ${MOCK_DB_PATH}`
          : `复制并覆盖数据库：cp ${file.name} ${MOCK_DB_PATH}`,
        `清理 WAL/SHM 并收紧权限：rm -f ${MOCK_DB_PATH}-wal ${MOCK_DB_PATH}-shm && chmod 600 ${MOCK_DB_PATH}`,
        '重启面板并验证数据完整性：systemctl start xray-panel',
      ],
    })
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
