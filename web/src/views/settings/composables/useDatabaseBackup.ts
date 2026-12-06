import { ref } from 'vue'
import {
  downloadDatabaseBackup,
  getBackupStatus,
  sendDatabaseBackupToTelegram,
  verifyDatabaseBackup,
  type BackupDownloadFormat,
  type BackupStatus,
  type BackupVerifyResult,
} from '../../../api/backup'
import { formatBytes } from '../../../utils/format'
import { getErrorMessage } from '../../../utils/error'
import { toast } from '../../../utils/toast'

export const MAX_BACKUP_VERIFY_BYTES = 10 * 1024 * 1024

export function useDatabaseBackup() {
  const status = ref<BackupStatus | null>(null)
  const loadingStatus = ref(false)
  const statusError = ref('')
  const downloadingFormat = ref<BackupDownloadFormat | null>(null)
  const sendingTelegram = ref(false)
  const verifying = ref(false)
  const verifyResult = ref<BackupVerifyResult | null>(null)
  const verifyError = ref('')
  const verifiedFileName = ref('')

  let statusRequestSeq = 0

  const fetchBackupStatus = async (options?: { silent?: boolean }) => {
    const silent = Boolean(options && typeof options === 'object' && options.silent)
    const seq = ++statusRequestSeq
    loadingStatus.value = true
    statusError.value = ''
    try {
      const res = await getBackupStatus()
      if (seq === statusRequestSeq) {
        status.value = res
        statusError.value = ''
      }
    } catch (err) {
      if (seq === statusRequestSeq) {
        const msg = getErrorMessage(err)
        statusError.value = msg
        console.error(err)
        if (!silent) {
          toast.error('获取数据库备份状态失败：' + msg)
        }
      }
    } finally {
      if (seq === statusRequestSeq) {
        loadingStatus.value = false
      }
    }
  }

  const downloadBackup = async (format: BackupDownloadFormat) => {
    if (downloadingFormat.value) return
    downloadingFormat.value = format
    try {
      const { blob, fileName } = await downloadDatabaseBackup(format)
      const objectUrl = URL.createObjectURL(blob)
      const link = document.createElement('a')
      link.href = objectUrl
      link.download = fileName
      link.rel = 'noopener'
      document.body.appendChild(link)
      link.click()
      document.body.removeChild(link)
      window.setTimeout(() => URL.revokeObjectURL(objectUrl), 1000)
      toast.success(`数据库备份已开始下载：${fileName}`)
    } catch (err: any) {
      toast.error('下载备份失败：' + getErrorMessage(err))
    } finally {
      downloadingFormat.value = null
    }
  }

  const pushBackupToTelegram = async () => {
    if (sendingTelegram.value) return
    sendingTelegram.value = true
    try {
      const res = await sendDatabaseBackupToTelegram()
      toast.success(`热备已推送至 Telegram：${res.fileName} (${formatBytes(res.sizeBytes)})`)
      await fetchBackupStatus({ silent: true })
    } catch (err: any) {
      toast.error('推送 Telegram 失败：' + getErrorMessage(err))
      await fetchBackupStatus({ silent: true })
    } finally {
      sendingTelegram.value = false
    }
  }

  const verifyBackupFile = async (file: File | null) => {
    verifyError.value = ''
    if (!file) return

    if (file.size <= 0) {
      verifyResult.value = null
      verifiedFileName.value = file.name
      verifyError.value = '所选文件为空，请选择有效的 SQLite 备份文件'
      toast.warning(verifyError.value)
      return
    }

    if (file.size > MAX_BACKUP_VERIFY_BYTES) {
      verifyResult.value = null
      verifiedFileName.value = file.name
      verifyError.value = '文件体积超过 10 MB 校验上限，请在服务器本机使用 sqlite3 执行校验'
      toast.warning('文件体积超过 10 MB 校验上限')
      return
    }

    verifying.value = true
    verifiedFileName.value = file.name
    verifyResult.value = null
    try {
      const res = await verifyDatabaseBackup(file)
      verifyResult.value = res
      if (res.valid) {
        toast.success('备份文件完整性校验通过')
      } else {
        toast.warning('备份文件校验存在异常，请检查下方详情')
      }
    } catch (err: any) {
      verifyError.value = getErrorMessage(err, '备份校验失败')
      toast.error('校验失败：' + verifyError.value)
    } finally {
      verifying.value = false
    }
  }

  const clearVerifyResult = () => {
    verifyResult.value = null
    verifyError.value = ''
    verifiedFileName.value = ''
  }

  return {
    status,
    loadingStatus,
    statusError,
    downloadingFormat,
    sendingTelegram,
    verifying,
    verifyResult,
    verifyError,
    verifiedFileName,
    fetchBackupStatus,
    downloadBackup,
    pushBackupToTelegram,
    verifyBackupFile,
    clearVerifyResult,
  }
}
