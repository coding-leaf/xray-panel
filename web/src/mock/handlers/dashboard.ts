import { delay } from '../state/storage'
import type { MockRequestContext } from '../state/types'

export function handleDashboardMock({
  cleanUrl,
  method,
  state,
}: MockRequestContext): Promise<any> | null {
  if (cleanUrl.endsWith('/dashboard') && method === 'GET') {
    const inboundTotalUp = state.inbounds
      .filter((i) => i.tag !== 'api')
      .reduce((acc, i) => acc + (i.upBytes || 0), 0)
    const inboundTotalDown = state.inbounds
      .filter((i) => i.tag !== 'api')
      .reduce((acc, i) => acc + (i.downBytes || 0), 0)
    const totalTraffic = inboundTotalUp + inboundTotalDown
    const activeUsers = state.users.filter((u) => u.isOnline).length
    const netUpSpeed = Math.round(1024 * (1200 + Math.random() * 300))
    const netDownSpeed = Math.round(1024 * (8450 + Math.random() * 1200))

    return delay({
      metrics: {
        cpuUsagePercent: Math.round(18 + Math.random() * 8),
        memoryUsagePercent: 37.5,
        memoryUsedBytes: 384 * 1024 * 1024,
        memoryTotalBytes: 1024 * 1024 * 1024,
        diskUsagePercent: 30.0,
        diskUsedBytes: 12 * 1024 * 1024 * 1024,
        diskTotalBytes: 40 * 1024 * 1024 * 1024,
        netUpSpeedBps: netUpSpeed,
        netDownSpeedBps: netDownSpeed,
        netTotalSent: 107374182400,
        netTotalRecv: 322122547200,
        uptimeSeconds: 48600,
        xrayRunning: true,
        xrayVersion: 'Xray 26.3.27 (gRPC Runtime) Linux/amd64',
      },
      service: {
        active: true,
        subState: 'running',
      },
      userCount: state.users.length,
      activeUsers,
      inbounds: state.inbounds,
      totalUp: inboundTotalUp,
      totalDown: inboundTotalDown,
      xrayStatus: {
        running: true,
        version: 'Xray 26.3.27 (gRPC Runtime) Linux/amd64',
        uptimeSecs: 48600,
        xrayPid: 12345,
      },
      hostStatus: {
        cpuPercent: Math.round(18 + Math.random() * 8),
        memUsedBytes: 384 * 1024 * 1024,
        memTotalBytes: 1024 * 1024 * 1024,
        diskUsedBytes: 12 * 1024 * 1024 * 1024,
        diskTotalBytes: 40 * 1024 * 1024 * 1024,
        netInSpeed: netUpSpeed,
        netOutSpeed: netDownSpeed,
      },
      stats: {
        totalUsers: state.users.length,
        onlineUsers: activeUsers,
        totalInbounds: state.inbounds.length,
        totalOutbounds: state.outbounds.length,
        totalTrafficBytes: totalTraffic,
      },
    })
  }

  if (cleanUrl.endsWith('/service/status') && method === 'GET') {
    return delay({
      active: true,
      subState: 'running',
      version: 'Xray 26.3.27 (gRPC Runtime) Linux/amd64',
      panelVersion: 'v2.6.7',
    })
  }

  if (cleanUrl.endsWith('/service/restart') && method === 'POST') {
    return delay({ success: true, message: 'Xray 核心已重启' })
  }

  return null
}
