import api from './index'

export type BackupDownloadFormat = 'gz' | 'db'

export interface BackupStatus {
  dbPath: string
  dbSizeBytes: number
  isMemory: boolean
  telegramConfigured: boolean
  scheduleEnabled: boolean
  intervalHours: number
  lastSentAt: string
  lastError: string
  lastSizeBytes: number
  restoreCommand: string
}

export interface BackupDownloadResult {
  blob: Blob
  fileName: string
}

export interface BackupTelegramResult {
  message: string
  fileName: string
  sizeBytes: number
  sentAt: string
}

export interface BackupTableCounts {
  users: number
  inbounds: number
  nodes: number
  settings: number
  adminUsers: number
  auditLogs: number
}

export interface BackupVerifyResult {
  valid: boolean
  compressed: boolean
  rawSizeBytes: number
  integrityCheck: string
  missingTables: string[]
  tables: BackupTableCounts
  restoreSteps: string[]
}

export function extractDownloadFilename(
  contentDisposition: string | undefined,
  fallback: string
): string {
  if (!contentDisposition) return fallback
  const utf8Match = contentDisposition.match(/filename\*\s*=\s*UTF-8''([^;\s]+)/i)
  if (utf8Match?.[1]) {
    try {
      const decoded = decodeURIComponent(utf8Match[1]).replace(/[/\\]/g, '_').trim()
      if (decoded) return decoded
    } catch {
      // Ignore malformed URI sequences and fall back to plain filename parsing
    }
  }
  const plainMatch = contentDisposition.match(/filename\s*=\s*(?:"([^"]+)"|([^;\s]+))/i)
  const raw = (plainMatch?.[1] || plainMatch?.[2] || '').replace(/[/\\]/g, '_').trim()
  return raw || fallback
}

export const getBackupStatus = async (): Promise<BackupStatus> => {
  return api.get<BackupStatus>('/backup/status')
}

export const downloadDatabaseBackup = async (
  format: BackupDownloadFormat = 'gz'
): Promise<BackupDownloadResult> => {
  const safeFormat: BackupDownloadFormat = format === 'db' ? 'db' : 'gz'
  const fallbackName = safeFormat === 'db' ? 'xray-panel-backup.db' : 'xray-panel-backup.db.gz'
  const { blob, contentDisposition } = await api.getBlob(
    `/backup/download?format=${encodeURIComponent(safeFormat)}`,
    { timeout: 65000 }
  )
  return {
    blob,
    fileName: extractDownloadFilename(contentDisposition, fallbackName),
  }
}

export const sendDatabaseBackupToTelegram = async (): Promise<BackupTelegramResult> => {
  return api.post<BackupTelegramResult>('/backup/telegram', undefined, {
    timeout: 65000,
  })
}

export const verifyDatabaseBackup = async (file: File): Promise<BackupVerifyResult> => {
  const formData = new FormData()
  formData.append('file', file)
  return api.post<BackupVerifyResult>('/backup/verify', formData, {
    timeout: 65000,
    invalidateCache: false,
  })
}
