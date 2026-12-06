import { computed, getCurrentInstance, onUnmounted, ref, shallowRef } from 'vue'
import { getDashboard } from '../api/dashboard'
import { getErrorMessage } from '../utils/error'
import { toast } from '../utils/toast'

export interface UseMasterDashboardOptions {
  runningLabel?: string
  stoppedLabel?: string
  loadingLabel?: string
}

export interface FetchMasterDashboardOptions {
  silent?: boolean
  force?: boolean
  onError?: (err: unknown) => void
}

// Shared module-level snapshot so switching Dashboard <-> Nodes <-> Workbench renders immediately
const sharedMasterDashboard = shallowRef<any>(null)
const sharedMasterLoaded = ref(false)
const sharedMasterError = ref('')
let sharedReqSeq = 0
let inflightDashboard: Promise<{ data: any; err: unknown; failed: boolean }> | null = null

export function clearMasterDashboardCache() {
  sharedReqSeq += 1
  sharedMasterDashboard.value = null
  sharedMasterLoaded.value = false
  sharedMasterError.value = ''
  inflightDashboard = null
}

export function useMasterDashboard(options: UseMasterDashboardOptions = {}) {
  const runningLabel = options.runningLabel ?? '核心运行中'
  const stoppedLabel = options.stoppedLabel ?? '核心已停止'
  const loadingLabel = options.loadingLabel ?? '检测中'

  const masterLoading = ref(false)
  let unmounted = false

  const masterInbounds = computed<any[]>(() => {
    const list = sharedMasterDashboard.value?.inbounds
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
    if (sharedMasterDashboard.value?.metrics?.xrayRunning !== undefined) {
      return Boolean(sharedMasterDashboard.value.metrics.xrayRunning)
    }
    return Boolean(sharedMasterDashboard.value?.service?.active)
  })

  const masterStatusBadge = computed(() => {
    if (sharedMasterError.value) {
      return { label: '状态获取失败', variant: 'secondary' as const }
    }
    if (!sharedMasterLoaded.value) {
      return { label: loadingLabel, variant: 'secondary' as const }
    }
    return masterRunning.value
      ? { label: runningLabel, variant: 'success' as const }
      : { label: stoppedLabel, variant: 'destructive' as const }
  })

  const masterSubState = computed(() => sharedMasterDashboard.value?.service?.subState || 'running')
  const masterXrayVersion = computed(() => sharedMasterDashboard.value?.metrics?.xrayVersion || '-')
  const masterCpuPercent = computed(() =>
    Number(sharedMasterDashboard.value?.metrics?.cpuUsagePercent || 0)
  )
  const masterMemPercent = computed(() =>
    Number(sharedMasterDashboard.value?.metrics?.memoryUsagePercent || 0)
  )
  const masterMemUsedBytes = computed(() =>
    Number(sharedMasterDashboard.value?.metrics?.memoryUsedBytes || 0)
  )
  const masterMemTotalBytes = computed(() =>
    Number(sharedMasterDashboard.value?.metrics?.memoryTotalBytes || 0)
  )
  const masterDiskPercent = computed(() =>
    Number(sharedMasterDashboard.value?.metrics?.diskUsagePercent || 0)
  )
  const masterUptimeSeconds = computed(() =>
    Number(sharedMasterDashboard.value?.metrics?.uptimeSeconds || 0)
  )

  const fetchMasterDashboard = async (fetchOptions: FetchMasterDashboardOptions = {}) => {
    const silent = Boolean(fetchOptions.silent)
    const force = Boolean(fetchOptions.force)

    if (!force && inflightDashboard) {
      if (!silent) masterLoading.value = true
      try {
        const res = await inflightDashboard
        if (!unmounted && res.failed) {
          if (fetchOptions.onError) {
            fetchOptions.onError(res.err)
          } else if (!silent) {
            toast.error('获取主控状态失败：' + getErrorMessage(res.err))
          }
        }
        return res.data
      } finally {
        if (!unmounted && !silent) masterLoading.value = false
      }
    }

    const seq = ++sharedReqSeq
    if (!silent) {
      masterLoading.value = true
    }

    const req = getDashboard({ force })
      .then((res) => {
        if (seq === sharedReqSeq) {
          sharedMasterDashboard.value = res
          sharedMasterLoaded.value = true
          sharedMasterError.value = ''
        }
        return { data: res, err: null as unknown, failed: false }
      })
      .catch((err) => {
        if (seq === sharedReqSeq) {
          sharedMasterError.value = getErrorMessage(err, '获取主控状态失败')
        }
        return { data: null, err, failed: true }
      })
      .finally(() => {
        if (seq === sharedReqSeq) {
          inflightDashboard = null
        }
      })

    inflightDashboard = req
    try {
      const res = await req
      if (!unmounted && res.failed) {
        if (fetchOptions.onError) {
          fetchOptions.onError(res.err)
        } else if (!silent) {
          toast.error('获取主控状态失败：' + getErrorMessage(res.err))
        }
      }
      return res.data
    } finally {
      if (!unmounted && !silent) {
        masterLoading.value = false
      }
    }
  }

  if (getCurrentInstance()) {
    onUnmounted(() => {
      unmounted = true
    })
  }

  return {
    masterDashboard: sharedMasterDashboard,
    masterLoading,
    masterLoaded: sharedMasterLoaded,
    masterError: sharedMasterError,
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
