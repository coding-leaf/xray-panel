import { computed, getCurrentInstance, onUnmounted, ref, shallowRef } from 'vue'
import api from '../api'

export interface UseMasterDashboardOptions {
  runningLabel?: string
  stoppedLabel?: string
  loadingLabel?: string
}

export interface FetchMasterDashboardOptions {
  silent?: boolean
  onError?: (err: unknown) => void
}

export function useMasterDashboard(options: UseMasterDashboardOptions = {}) {
  const runningLabel = options.runningLabel ?? '核心运行中'
  const stoppedLabel = options.stoppedLabel ?? '核心已停止'
  const loadingLabel = options.loadingLabel ?? '检测中'

  const masterDashboard = shallowRef<any>(null)
  const masterLoading = ref(false)
  const masterLoaded = ref(false)

  let reqSeq = 0
  let unmounted = false

  const masterInbounds = computed<any[]>(() => {
    const list = masterDashboard.value?.inbounds
    if (!Array.isArray(list)) return []
    return list.filter((inb: any) => Number(inb?.nodeId || 0) === 0 && inb?.tag !== 'api')
  })

  const masterInboundCount = computed(() => masterInbounds.value.length)

  const masterUpBytes = computed(() =>
    masterInbounds.value.reduce((sum, inb) => sum + Number(inb?.upBytes || 0), 0)
  )

  const masterDownBytes = computed(() =>
    masterInbounds.value.reduce((sum, inb) => sum + Number(inb?.downBytes || 0), 0)
  )

  const masterRunning = computed(() => {
    if (masterDashboard.value?.metrics?.xrayRunning !== undefined) {
      return Boolean(masterDashboard.value.metrics.xrayRunning)
    }
    return Boolean(masterDashboard.value?.service?.active)
  })

  const masterStatusBadge = computed(() => {
    if (!masterLoaded.value) {
      return { label: loadingLabel, variant: 'secondary' as const }
    }
    return masterRunning.value
      ? { label: runningLabel, variant: 'success' as const }
      : { label: stoppedLabel, variant: 'destructive' as const }
  })

  const masterSubState = computed(() => masterDashboard.value?.service?.subState || 'running')
  const masterXrayVersion = computed(() => masterDashboard.value?.metrics?.xrayVersion || '-')
  const masterCpuPercent = computed(() =>
    Number(masterDashboard.value?.metrics?.cpuUsagePercent || 0)
  )
  const masterMemPercent = computed(() =>
    Number(masterDashboard.value?.metrics?.memoryUsagePercent || 0)
  )
  const masterMemUsedBytes = computed(() =>
    Number(masterDashboard.value?.metrics?.memoryUsedBytes || 0)
  )
  const masterMemTotalBytes = computed(() =>
    Number(masterDashboard.value?.metrics?.memoryTotalBytes || 0)
  )
  const masterDiskPercent = computed(() =>
    Number(masterDashboard.value?.metrics?.diskUsagePercent || 0)
  )
  const masterUptimeSeconds = computed(() =>
    Number(masterDashboard.value?.metrics?.uptimeSeconds || 0)
  )

  const fetchMasterDashboard = async (fetchOptions: FetchMasterDashboardOptions = {}) => {
    const silent = Boolean(fetchOptions.silent)
    const seq = ++reqSeq
    if (!silent) {
      masterLoading.value = true
    }
    try {
      const res = await api.get('/dashboard')
      if (unmounted || seq !== reqSeq) return res
      masterDashboard.value = res
      masterLoaded.value = true
      return res
    } catch (err) {
      if (unmounted || seq !== reqSeq) return null
      masterLoaded.value = true
      fetchOptions.onError?.(err)
      return null
    } finally {
      if (!unmounted && seq === reqSeq && !silent) {
        masterLoading.value = false
      }
    }
  }

  if (getCurrentInstance()) {
    onUnmounted(() => {
      unmounted = true
      reqSeq += 1
    })
  }

  return {
    masterDashboard,
    masterLoading,
    masterLoaded,
    masterInbounds,
    masterInboundCount,
    masterUpBytes,
    masterDownBytes,
    masterRunning,
    masterStatusBadge,
    masterSubState,
    masterXrayVersion,
    masterCpuPercent,
    masterMemPercent,
    masterMemUsedBytes,
    masterMemTotalBytes,
    masterDiskPercent,
    masterUptimeSeconds,
    fetchMasterDashboard,
  }
}
