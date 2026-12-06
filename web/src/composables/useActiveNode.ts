import { ref, computed, watch, onMounted, onUnmounted, getCurrentInstance } from 'vue'
import { getNodeSyncStatus, listNodes, type NodeItem } from '../api/nodes'
import { getErrorMessage } from '../utils/error'
import { toast } from '../utils/toast'
import { useVisibilityPoll } from './useVisibilityPoll'

const PENDING_SYNC_POLL_MS = 5000
const LIST_POLL_MS = 15000

export interface LoadNodesOptions {
  silent?: boolean
  rethrow?: boolean
}

const activeNodeId = ref<number>(0)
const nodesList = ref<NodeItem[]>([])
const nodesLoading = ref<boolean>(false)
const nodesError = ref<string>('')
const subscriberCount = ref<number>(0)
const listPollSubscribers = ref<number>(0)

let inflightLoad: Promise<{ list: NodeItem[]; err: unknown; failed: boolean }> | null = null
let loadSeq = 0

const activeNode = computed<NodeItem | null>(() => {
  if (activeNodeId.value <= 0) return null
  return nodesList.value.find((n) => n.id === activeNodeId.value) || null
})

const isRemoteNode = computed<boolean>(() => activeNodeId.value > 0)

const hasAuthToken = () =>
  typeof window === 'undefined' || Boolean(window.localStorage.getItem('token'))

const shouldPollPendingSync = computed<boolean>(() => {
  if (subscriberCount.value <= 0 || !hasAuthToken()) return false
  if (activeNodeId.value <= 0 || !activeNode.value) return false
  return getNodeSyncStatus(activeNode.value) === 'pending'
})

const shouldPollList = computed<boolean>(() => listPollSubscribers.value > 0 && hasAuthToken())

function setActiveNode(id: number) {
  const normalized = Number.isInteger(id) && id > 0 ? id : 0
  const changed = activeNodeId.value !== normalized
  activeNodeId.value = normalized
  if (changed && normalized > 0) {
    void refreshNodesNow()
  }
}

async function loadNodes(force = false, options?: LoadNodesOptions): Promise<NodeItem[]> {
  if (!hasAuthToken()) {
    return []
  }
  const rethrow = Boolean(options?.rethrow)
  if (!force && inflightLoad) {
    const res = await inflightLoad
    if (rethrow && res.failed) {
      throw res.err
    }
    return res.list
  }
  const silent = Boolean(options?.silent)
  const seq = ++loadSeq
  if (!silent) {
    nodesLoading.value = true
  }
  const request = listNodes()
    .then((list) => {
      if (seq === loadSeq) {
        nodesList.value = Array.isArray(list) ? list : []
        nodesError.value = ''
        if (activeNodeId.value > 0 && !nodesList.value.some((n) => n.id === activeNodeId.value)) {
          setActiveNode(0)
        }
      }
      return { list: nodesList.value, err: null as unknown, failed: false }
    })
    .catch((err) => {
      const msg = getErrorMessage(err, '加载节点列表失败')
      if (seq === loadSeq) {
        nodesError.value = msg
      }
      console.error('Failed to load nodes:', err)
      if (!silent && !rethrow) {
        toast.error('加载节点列表失败：' + msg)
      }
      return { list: nodesList.value, err, failed: true }
    })
    .finally(() => {
      if (seq === loadSeq) {
        nodesLoading.value = false
        inflightLoad = null
      }
    })
  inflightLoad = request
  const res = await request
  if (rethrow && res.failed) {
    throw res.err
  }
  return res.list
}

async function refreshNodesNow(): Promise<NodeItem[]> {
  return loadNodes(true, { silent: true })
}

const syncPoll = useVisibilityPoll(
  async () => {
    await refreshNodesNow()
  },
  {
    intervalMs: PENDING_SYNC_POLL_MS,
    canRun: () => shouldPollPendingSync.value,
    keepAlive: false,
  }
)

const listPoll = useVisibilityPoll(
  async () => {
    await refreshNodesNow()
  },
  {
    intervalMs: LIST_POLL_MS,
    canRun: () => shouldPollList.value && !shouldPollPendingSync.value,
    keepAlive: false,
  }
)

function startListPolling() {
  listPollSubscribers.value += 1
}

function stopListPolling() {
  listPollSubscribers.value = Math.max(0, listPollSubscribers.value - 1)
}

watch(
  shouldPollPendingSync,
  (active) => {
    if (active) {
      syncPoll.start()
    } else {
      syncPoll.stop()
    }
  },
  { immediate: true }
)

watch(
  shouldPollList,
  (active) => {
    if (active) {
      listPoll.start()
    } else {
      listPoll.stop()
    }
  },
  { immediate: true }
)

export function useActiveNode() {
  if (getCurrentInstance()) {
    onMounted(() => {
      subscriberCount.value += 1
    })

    onUnmounted(() => {
      subscriberCount.value = Math.max(0, subscriberCount.value - 1)
    })
  }

  return {
    activeNodeId,
    nodesList,
    nodesLoading,
    nodesError,
    activeNode,
    isRemoteNode,
    loadNodes,
    refreshNodesNow,
    setActiveNode,
    startListPolling,
    stopListPolling,
  }
}
