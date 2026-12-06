import { getCurrentInstance, onUnmounted, ref, type Ref } from 'vue'
import { triggerAgentUpgrade, type AgentUpgradePayload, type NodeItem } from '../../../api/nodes'
import { useNodeCommandPoll } from '../../../composables/useNodeCommandPoll'
import { getErrorMessage } from '../../../utils/error'
import { toast } from '../../../utils/toast'
import type { AgentUpgradeViewState } from '../types'

const SHA256_HEX_RE = /^[0-9a-fA-F]{64}$/

function isValidHttpsUrl(raw: string): boolean {
  if (!raw || /[\s\r\n\t]/.test(raw)) return false
  try {
    const parsed = new URL(raw)
    return parsed.protocol === 'https:' && Boolean(parsed.hostname)
  } catch {
    return false
  }
}

export function useAgentUpgrade(
  parsedNodeId: Ref<number | null>,
  refreshNodesNow: () => Promise<any>
) {
  const upgrading = ref(false)
  const upgradeState = ref<AgentUpgradeViewState | null>(null)
  let followUpRefreshTimer: ReturnType<typeof setTimeout> | null = null

  const clearFollowUpTimer = () => {
    if (followUpRefreshTimer) {
      clearTimeout(followUpRefreshTimer)
      followUpRefreshTimer = null
    }
  }

  const upgradePoll = useNodeCommandPoll({
    intervalMs: 2000,
    isTargetValid: (id) => parsedNodeId.value === id,
  })

  const resetUpgradeState = () => {
    clearFollowUpTimer()
    upgradePoll.cancel()
    upgrading.value = false
    upgradeState.value = null
  }

  const startAgentUpgrade = async (node: NodeItem | null, rawPayload?: AgentUpgradePayload) => {
    if (!node || node.id <= 0 || upgrading.value) return

    const downloadUrl = (rawPayload?.downloadUrl || '').trim()
    const checksumsUrl = (rawPayload?.checksumsUrl || '').trim()
    const expectedSha256 = (rawPayload?.expectedSha256 || '').trim()
    const targetVersion = (rawPayload?.targetVersion || '').trim()

    if (downloadUrl && !isValidHttpsUrl(downloadUrl)) {
      toast.error('自定义下载地址必须为合法的 https:// URL')
      return
    }
    if (checksumsUrl && !isValidHttpsUrl(checksumsUrl)) {
      toast.error('自定义校验文件地址必须为合法的 https:// URL')
      return
    }
    if (expectedSha256 && !SHA256_HEX_RE.test(expectedSha256)) {
      toast.error('期望 SHA-256 必须为 64 位十六进制字符串')
      return
    }

    const payload: AgentUpgradePayload = {}
    if (downloadUrl) payload.downloadUrl = downloadUrl
    if (checksumsUrl) payload.checksumsUrl = checksumsUrl
    if (expectedSha256) payload.expectedSha256 = expectedSha256
    if (targetVersion) payload.targetVersion = targetVersion

    clearFollowUpTimer()
    const reqSeq = upgradePoll.nextSeq()
    const targetNodeId = node.id
    upgrading.value = true
    upgradeState.value = null

    try {
      const res = await triggerAgentUpgrade(targetNodeId, payload)
      if (upgradePoll.isStale(reqSeq, targetNodeId)) return

      upgradeState.value = {
        nodeId: targetNodeId,
        commandId: res.commandId,
        status: res.status || 'queued',
        message: res.message,
      }

      if (!res.commandId) {
        upgrading.value = false
        void refreshNodesNow()
        return
      }

      upgradePoll.startPoll({
        nodeId: targetNodeId,
        commandId: res.commandId,
        reqSeq,
        onProgress: (snap) => {
          upgradeState.value = {
            nodeId: targetNodeId,
            commandId: snap.id,
            status: snap.status,
            message: res.message,
            updatedAt: snap.updatedAt,
          }
        },
        onSucceeded: (snap) => {
          upgrading.value = false
          upgradeState.value = {
            nodeId: targetNodeId,
            commandId: snap.id,
            status: 'succeeded',
            previousVersion: snap.previousVersion || node.agentVersion || '-',
            newVersion: snap.newVersion || '-',
            appliedSha256: snap.appliedSha256 || '',
            restartScheduled: Boolean(snap.restartScheduled),
            updatedAt: snap.updatedAt,
          }
          const verText =
            snap.previousVersion || snap.newVersion
              ? `（${snap.previousVersion || '-'} → ${snap.newVersion || '-'}）`
              : ''
          toast.success(`远端 Agent 升级完成${verText}`)
          void refreshNodesNow()
          followUpRefreshTimer = setTimeout(() => {
            followUpRefreshTimer = null
            if (!upgradePoll.isStale(reqSeq, targetNodeId)) {
              void refreshNodesNow()
            }
          }, 3000)
        },
        onFailed: (snap) => {
          upgrading.value = false
          const errMsg =
            snap.error ||
            (snap.status === 'expired'
              ? 'Agent 升级指令已超时过期，请检查节点在线状态后重试'
              : '远端 Agent 升级失败')
          upgradeState.value = {
            nodeId: targetNodeId,
            commandId: snap.id,
            status: snap.status,
            error: errMsg,
            updatedAt: snap.updatedAt,
          }
          toast.error('远端 Agent 升级失败：' + errMsg)
          void refreshNodesNow()
        },
        onError: (err, commandId) => {
          upgrading.value = false
          const errMsg = getErrorMessage(err, '查询升级状态失败')
          upgradeState.value = {
            nodeId: targetNodeId,
            commandId,
            status: 'failed',
            error: errMsg,
          }
          toast.error('远端 Agent 升级失败：' + errMsg)
        },
      })
    } catch (err) {
      if (upgradePoll.isStale(reqSeq, targetNodeId)) return
      upgrading.value = false
      const errMsg = getErrorMessage(err, '请求失败')
      upgradeState.value = {
        nodeId: targetNodeId,
        commandId: '',
        status: 'failed',
        error: errMsg,
      }
      toast.error('下发 Agent 升级失败：' + errMsg)
    }
  }

  if (getCurrentInstance()) {
    onUnmounted(() => {
      clearFollowUpTimer()
    })
  }

  return {
    upgrading,
    upgradeState,
    resetUpgradeState,
    startAgentUpgrade,
  }
}
