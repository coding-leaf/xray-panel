import { onActivated, onDeactivated } from 'vue'

export function useKeepAliveRefresh(onRefresh: () => void | Promise<void>) {
  let isDeactivated = false

  onActivated(() => {
    if (!isDeactivated) return
    isDeactivated = false
    void onRefresh()
  })

  onDeactivated(() => {
    isDeactivated = true
  })
}
