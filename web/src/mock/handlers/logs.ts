import { delay, mockNodeCommands, saveMockState } from '../state/storage'
import type { MockRequestContext } from '../state/types'

function buildAccessEntries(nowStr: string) {
  const mk = (
    from_ip: string,
    protocol: string,
    target: string,
    inbound_tag: string,
    outbound_tag: string,
    email: string,
    action = 'accepted'
  ) => {
    const route = `${inbound_tag} -> ${outbound_tag}`
    const emailPart = email ? ` email: ${email}` : ''
    return {
      time: nowStr,
      from_ip,
      protocol,
      target,
      route,
      inbound_tag,
      outbound_tag,
      email,
      action,
      raw: `${nowStr} ${from_ip} ${action} ${protocol}:${target} [${route}]${emailPart}`,
    }
  }
  return [
    mk(
      '192.168.1.100:54321',
      'tcp',
      'www.google.com:443',
      'vless-reality',
      'direct',
      'master@example.com'
    ),
    mk(
      '192.168.1.101:54322',
      'tcp',
      'api.openai.com:443',
      'vless-reality',
      'warp-out',
      'master@example.com'
    ),
    mk('192.168.1.102:54323', 'tcp', 'speedtest.net:443', 'vmess-ws', 'direct', 'test@example.com'),
    mk(
      '192.168.1.103:54324',
      'tcp',
      'hk-node.example.com:443',
      'vless-reality',
      'hk-landing',
      'master@example.com'
    ),
    mk('127.0.0.1:51234', 'tcp', '1.1.1.1:53', 'local', 'direct', ''),
    mk('127.0.0.1:51235', 'udp', '8.8.8.8:53', 'local', 'block', '', 'rejected'),
    mk('127.0.0.1:51236', 'tcp', 'example.com:443', 'local-other', 'direct', ''),
  ]
}

export function handleLogsMock({
  url,
  cleanUrl,
  method,
  state,
}: MockRequestContext): Promise<any> | null {
  if (cleanUrl.endsWith('/logs/clear') && method === 'POST') {
    state.logs = []
    if (!state.auditLogs) state.auditLogs = []
    const logType = url.includes('type=error') ? 'error' : 'access'
    state.auditLogs.unshift({
      id: Date.now(),
      createdAt: new Date().toISOString(),
      operator: 'admin',
      clientIp: '127.0.0.1',
      action: 'LOG_CLEAR',
      target: logType,
      details: '清空日志文件：' + logType,
      status: 'SUCCESS',
    })
    saveMockState(state)
    return delay({ success: true })
  }

  if (cleanUrl.endsWith('/logs') && method === 'GET') {
    const urlObj = new URL(url, 'http://localhost')
    const nodeId = Number(urlObj.searchParams.get('nodeId') || '0')
    if (nodeId > 0) {
      const service = urlObj.searchParams.get('service') === 'xray-agent' ? 'xray-agent' : 'xray'
      const lines = Math.max(1, Math.min(1000, Number(urlObj.searchParams.get('lines') || '100')))
      const commandId = `mock-cmd-log-${nodeId}-${Date.now()}`
      mockNodeCommands.set(commandId, {
        id: commandId,
        nodeId,
        type: 'log_tail',
        service,
        lines,
        createdAt: new Date().toISOString(),
        pollCount: 0,
      })
      return delay({
        nodeId,
        service,
        lines: [],
        cached: false,
        pending: true,
        commandId,
        status: 'queued',
      })
    }

    const logType = urlObj.searchParams.get('type') || 'access'
    const inbound = urlObj.searchParams.get('inbound') || ''
    const outbound = urlObj.searchParams.get('outbound') || ''
    const level = (urlObj.searchParams.get('level') || '').toUpperCase()
    const keyword = (urlObj.searchParams.get('keyword') || '').toLowerCase()
    const nowStr = new Date().toISOString().replace('T', ' ').substring(0, 19).replace(/-/g, '/')

    let access = buildAccessEntries(nowStr)
    if (inbound) access = access.filter((a) => a.inbound_tag === inbound)
    if (outbound) access = access.filter((a) => a.outbound_tag === outbound)
    if (keyword) {
      access = access.filter(
        (a) =>
          a.target.toLowerCase().includes(keyword) ||
          a.from_ip.includes(keyword) ||
          a.email.toLowerCase().includes(keyword) ||
          a.route.toLowerCase().includes(keyword)
      )
    }

    let errors = [
      {
        time: nowStr,
        level: 'WARN',
        module: 'proxy/vless',
        message: 'client flow is empty',
        smartTip: '客户端未配置 Vision 流控，或当前入站协议不为 TCP',
        raw: `${nowStr} [Warning] proxy/vless: client flow is empty`,
      },
      {
        time: nowStr,
        level: 'INFO',
        module: 'app/dispatcher',
        message: 'default route matched',
        smartTip: '',
        raw: `${nowStr} [Info] app/dispatcher: default route matched`,
      },
      {
        time: nowStr,
        level: 'ERROR',
        module: 'app/dns',
        message: 'dns-query failed: context canceled',
        smartTip: 'DoH 远端解析握手超时，建议优先使用 8.8.8.8 UDP DNS',
        raw: `${nowStr} [Error] app/dns: dns-query failed: context canceled`,
      },
    ]

    if (level) {
      const normLvl = level === 'WARNING' ? 'WARN' : level
      errors = errors.filter((e) => e.level === normLvl)
    }
    if (keyword) {
      errors = errors.filter(
        (e) =>
          e.message.toLowerCase().includes(keyword) ||
          e.module.toLowerCase().includes(keyword) ||
          (e.smartTip && e.smartTip.toLowerCase().includes(keyword))
      )
    }

    let extraLogs = (state.logs || []).slice()
    if (inbound) {
      const tag1 = `[${inbound} ->`
      const tag2 = `[${inbound}]`
      const tag3 = `[${inbound} >>`
      extraLogs = extraLogs.filter(
        (l: string) => l.includes(tag1) || l.includes(tag2) || l.includes(tag3)
      )
    }
    if (outbound) {
      const out1 = `-> ${outbound}]`
      const out2 = `>> ${outbound}]`
      const out3 = `[${outbound}]`
      extraLogs = extraLogs.filter(
        (l: string) => l.includes(out1) || l.includes(out2) || l.includes(out3)
      )
    }
    if (level) {
      const normLvl = level === 'WARN' ? 'warning' : level.toLowerCase()
      extraLogs = extraLogs.filter(
        (l: string) =>
          l.toLowerCase().includes(`[${normLvl}]`) ||
          l.toLowerCase().includes(`[${level.toLowerCase()}]`)
      )
    }

    const lines = logType === 'access' ? access.map((a) => a.raw) : errors.map((e) => e.raw)
    return delay({ access, errors, lines: [...lines, ...extraLogs] })
  }

  if (cleanUrl.endsWith('/audit-logs') && method === 'GET') {
    const urlObj = new URL(url, 'http://localhost')
    const page = parseInt(urlObj.searchParams.get('page') || '1', 10)
    const pageSize = parseInt(urlObj.searchParams.get('pageSize') || '50', 10)
    const action = urlObj.searchParams.get('action') || ''
    const operator = urlObj.searchParams.get('operator') || ''
    const keyword = (urlObj.searchParams.get('keyword') || '').toLowerCase()

    let list = (state.auditLogs || []).slice()
    if (action) list = list.filter((i: any) => i.action === action)
    if (operator) list = list.filter((i: any) => i.operator === operator)
    if (keyword) {
      list = list.filter(
        (i: any) =>
          (i.action && i.action.toLowerCase().includes(keyword)) ||
          (i.operator && i.operator.toLowerCase().includes(keyword)) ||
          (i.target && i.target.toLowerCase().includes(keyword)) ||
          (i.details && i.details.toLowerCase().includes(keyword))
      )
    }

    const total = list.length
    const start = (page - 1) * pageSize
    return delay({ items: list.slice(start, start + pageSize), total, page, pageSize })
  }

  if (cleanUrl.endsWith('/audit-logs') && method === 'DELETE') {
    state.auditLogs = [
      {
        id: Date.now(),
        createdAt: new Date().toISOString(),
        operator: 'admin',
        clientIp: '127.0.0.1',
        action: 'AUDIT_CLEAR',
        target: 'all',
        details: '管理员清空历史操作审查日志',
        status: 'SUCCESS',
      },
    ]
    saveMockState(state)
    return delay({ success: true })
  }

  return null
}
