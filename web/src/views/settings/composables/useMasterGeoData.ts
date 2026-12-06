import { onUnmounted, ref } from 'vue'
import { getGeoDataProgress, getGeoDataStatus, triggerGeoDataUpdate } from '../../../api'
import { getErrorMessage } from '../../../utils/error'
import { toast } from '../../../utils/toast'
import { confirmDialog } from '../../../utils/confirm'

export function useMasterGeoData() {
  const geodataStatus = ref<any>(null)
  const updatingGeo = ref(false)
  const geoProgress = ref<any>({
    isUpdating: false,
    percentage: 0,
    message: '',
    speedBps: 0,
  })

  let progressTimer: ReturnType<typeof setInterval> | null = null
  let resetPercentTimer: ReturnType<typeof setTimeout> | null = null
  let progressInFlight = false
  let consecutivePollErrors = 0
  let isUnmounted = false

  const stopGeoTimers = () => {
    if (progressTimer) {
      clearInterval(progressTimer)
      progressTimer = null
    }
    if (resetPercentTimer) {
      clearTimeout(resetPercentTimer)
      resetPercentTimer = null
    }
    progressInFlight = false
    consecutivePollErrors = 0
  }

  const fetchGeoStatus = async () => {
    try {
      const res = await getGeoDataStatus()
      if (!isUnmounted) {
        geodataStatus.value = res
      }
    } catch (err) {
      console.error(err)
      if (!isUnmounted) {
        toast.error('获取规则库状态失败：' + getErrorMessage(err))
      }
    }
  }

  const pollGeoProgress = async () => {
    if (isUnmounted || progressInFlight) return
    progressInFlight = true
    try {
      const res = await getGeoDataProgress()
      if (isUnmounted) return
      consecutivePollErrors = 0
      if (res) {
        geoProgress.value = res
        if (!res.isUpdating) {
          if (progressTimer) {
            clearInterval(progressTimer)
            progressTimer = null
          }
          updatingGeo.value = false
          if (res.step === 'done') {
            toast.success(res.message || 'GeoData 规则库已更新')
            await fetchGeoStatus()
            if (!isUnmounted) {
              if (resetPercentTimer) clearTimeout(resetPercentTimer)
              resetPercentTimer = setTimeout(() => {
                if (!isUnmounted) {
                  geoProgress.value.percentage = 0
                }
              }, 4000)
            }
          } else if (res.step === 'error') {
            toast.error(res.message || '更新规则库失败')
          }
        }
      }
    } catch (err) {
      console.error('poll progress failed', err)
      consecutivePollErrors += 1
      if (consecutivePollErrors >= 3) {
        if (progressTimer) {
          clearInterval(progressTimer)
          progressTimer = null
        }
        if (!isUnmounted) {
          updatingGeo.value = false
          geoProgress.value = {
            ...geoProgress.value,
            isUpdating: false,
            message: '获取更新进度失败',
          }
          toast.error('获取规则库更新进度失败：' + getErrorMessage(err))
        }
      }
    } finally {
      progressInFlight = false
    }
  }

  const updateGeoData = async () => {
    const confirmed = await confirmDialog({
      title: '更新 GeoIP / GeoSite 规则库',
      message:
        '确定在线更新本机 Master 的 GeoIP / GeoSite 规则库吗？更新完成后将自动重载 Xray 核心。',
      confirmText: '开始更新',
      variant: 'default',
    })
    if (!confirmed) {
      return
    }
    stopGeoTimers()
    updatingGeo.value = true
    geoProgress.value = { isUpdating: true, percentage: 5, message: '正在启动后台下载引擎...' }
    try {
      await triggerGeoDataUpdate()
      if (isUnmounted) return
      progressTimer = setInterval(pollGeoProgress, 500)
    } catch (err) {
      if (!isUnmounted) {
        updatingGeo.value = false
        toast.error('触发更新失败：' + getErrorMessage(err))
      }
    }
  }

  onUnmounted(() => {
    isUnmounted = true
    stopGeoTimers()
  })

  return {
    geodataStatus,
    updatingGeo,
    geoProgress,
    fetchGeoStatus,
    updateGeoData,
  }
}
