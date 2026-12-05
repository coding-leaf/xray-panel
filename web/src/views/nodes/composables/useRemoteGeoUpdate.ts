import { ref, type Ref } from 'vue'
import api from '../../../api'
import type { NodeItem, RemoteGeoUpdateResult } from '../../../api/nodes'
import { useNodeCommandPoll } from '../../../composables/useNodeCommandPoll'
import { toast } from '../../../utils/toast'
import { confirmDialog } from '../../../utils/confirm'

export function useRemoteGeoUpdate(
  parsedNodeId: Ref<number | null>,
  refreshNodesNow: () => Promise<any>
) {
  const geoUpdating = ref(false)
  const geoResult = ref<RemoteGeoUpdateResult | null>(null)

  const geoPoll = useNodeCommandPoll({
    intervalMs: 2000,
    isTargetValid: (id) => parsedNodeId.value === id,
  })

  const resetGeoState = () => {
    geoPoll.cancel()
    geoUpdating.value = false
    geoResult.value = null
  }

  const triggerRemoteGeoUpdate = async (node: NodeItem | null) => {
    if (!node || geoUpdating.value) return
    const confirmed = await confirmDialog({
      title: '下发远端 GeoData 更新',
      message: `确定向远端节点「${node.name}」按需下发 GeoData 更新吗？节点将校验文件体积并在重载失败时自动回滚。`,
      confirmText: '确认下发',
      variant: 'default',
    })
    if (!confirmed) {
      return
    }
    const reqSeq = geoPoll.nextSeq()
    const targetNodeId = node.id
    geoUpdating.value = true
    geoResult.value = null
    try {
      const res = await api.post<RemoteGeoUpdateResult>(`/geodata/update?nodeId=${targetNodeId}`)
      if (geoPoll.isStale(reqSeq, targetNodeId)) return
      geoResult.value = res
      if (res?.error) {
        geoUpdating.value = false
        toast.error(`远端 GeoData 更新失败：${res.error}`)
        void refreshNodesNow()
      } else if (res?.pending && res.commandId) {
        geoPoll.startPoll({
          nodeId: targetNodeId,
          commandId: res.commandId,
          reqSeq,
          onProgress: (snap) => {
            geoResult.value = {
              nodeId: targetNodeId,
              pending: true,
              commandId: snap.id,
              status: snap.status,
            }
          },
          onSucceeded: (snap) => {
            geoUpdating.value = false
            const geoipSize = snap.geoResult?.geoipSize ?? 0
            const geositeSize = snap.geoResult?.geositeSize ?? 0
            const durationMs = snap.geoResult?.durationMs ?? 0
            geoResult.value = {
              nodeId: targetNodeId,
              pending: false,
              commandId: snap.id,
              status: 'succeeded',
              geoipSize,
              geositeSize,
              durationMs,
              updatedAt: snap.geoResult?.updatedAt || snap.updatedAt,
            }
            toast.success(
              `远端 GeoData 已更新（GeoIP ${(geoipSize / 1048576).toFixed(2)} MB / GeoSite ${(geositeSize / 1048576).toFixed(2)} MB，耗时 ${(durationMs / 1000).toFixed(1)} s）`
            )
            void refreshNodesNow()
          },
          onFailed: (snap) => {
            geoUpdating.value = false
            const errMsg =
              snap.error ||
              (snap.status === 'expired'
                ? 'GeoData 更新指令已超时过期，请重试'
                : '远端 GeoData 更新失败')
            geoResult.value = {
              nodeId: targetNodeId,
              pending: false,
              commandId: snap.id,
              status: snap.status,
              error: errMsg,
            }
            toast.error(`远端 GeoData 更新失败：${errMsg}`)
            void refreshNodesNow()
          },
          onError: (err: any, commandId) => {
            geoUpdating.value = false
            const errMsg = String(err?.message || err || '查询更新状态失败')
            geoResult.value = {
              nodeId: targetNodeId,
              pending: false,
              commandId,
              status: 'failed',
              error: errMsg,
            }
            toast.error('远端 GeoData 更新失败：' + errMsg)
          },
        })
      } else if (res?.pending) {
        geoUpdating.value = false
        toast.warning('远端节点正在后台执行 GeoData 更新，请稍后关注节点状态')
        void refreshNodesNow()
      } else {
        geoUpdating.value = false
        toast.success(
          `远端 GeoData 已更新（GeoIP ${((res?.geoipSize || 0) / 1048576).toFixed(2)} MB / GeoSite ${((res?.geositeSize || 0) / 1048576).toFixed(2)} MB，耗时 ${((res?.durationMs || 0) / 1000).toFixed(1)} s）`
        )
        void refreshNodesNow()
      }
    } catch (err: any) {
      if (geoPoll.isStale(reqSeq, targetNodeId)) return
      geoUpdating.value = false
      const errMsg = String(err?.message || err || '请求失败')
      geoResult.value = { nodeId: targetNodeId, pending: false, error: errMsg }
      toast.error('远端 GeoData 更新失败：' + errMsg)
    }
  }

  return {
    geoUpdating,
    geoResult,
    resetGeoState,
    triggerRemoteGeoUpdate,
  }
}
