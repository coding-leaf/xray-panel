import { onUnmounted, ref } from 'vue'
import api from '../../../api'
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
  }

  const fetchGeoStatus = async () => {
    try {
      const res: any = await api.get('/geodata/status')
      if (!isUnmounted) {
        geodataStatus.value = res
      }
    } catch (err) {
      console.error(err)
    }
  }

  const pollGeoProgress = async () => {
    if (isUnmounted || progressInFlight) return
    progressInFlight = true
    try {
      const res: any = await api.get('/geodata/progress')
      if (isUnmounted) return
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
    } catch (e) {
      console.error('poll progress failed', e)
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
      await api.post('/geodata/update')
      if (isUnmounted) return
      progressTimer = setInterval(pollGeoProgress, 500)
    } catch (err: any) {
      if (!isUnmounted) {
        updatingGeo.value = false
        toast.error('触发更新失败：' + err)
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
