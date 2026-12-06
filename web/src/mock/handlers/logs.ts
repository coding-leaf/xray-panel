import { delay, getQueryParams, mockNodeCommands, saveAndDelay } from '../state/storage'
import type { MockRequestContext } from '../state/types'

const SAMPLE_ACCESS_ROWS: Array<[string, string, string, string, string, string, string?]> = [
  [
    '192.168.1.100:54321',
    'tcp',
    'www.google.com:443',
    'vless-reality',
    'direct',
    'master@example.com',
  ],
  [
    '192.168.1.101:54322',
    'tcp',
    'api.openai.com:443',
    'vless-reality',
    'warp-out',
    'master@example.com',
  ],
  ['192.168.1.102:54323', 'tcp', 'speedtest.net:443', 'vmess-ws', 'direct', 'test@example.com'],
  [
    '192.168.1.103:54324',
    'tcp',
    'hk-node.example.com:443',
    'vless-reality',
    'hk-landing',
    'master@example.com',
  ],
  ['127.0.0.1:51234', 'tcp', '1.1.1.1:53', 'local', 'direct', ''],
  ['127.0.0.1:51235', 'udp', '8.8.8.8:53', 'local', 'block', '', 'rejected'],
  ['127.0.0.1:51236', 'tcp', 'example.com:443', 'local-other', 'direct', ''],
]

function buildAccessEntries(nowStr: string) {
  return SAMPLE_ACCESS_ROWS.map(
    ([from_ip, protocol, target, inbound_tag, outbound_tag, email, action = 'accepted']) => {
      const route = `${inbound_tag} -> ${outbound_tag}`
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
        raw: `${nowStr} ${from_ip} ${action} ${protocol}:${target} [${route}]${email ? ` email: ${email}` : ''}`,
      }
    }
  )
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
    return saveAndDelay(state, { message: 'logs cleared' })
  }

  if (cleanUrl.endsWith('/logs') && method === 'GET') {
    const qs = getQueryParams(url)
    const nodeId = Number(qs.get('nodeId') || '0')
    if (nodeId > 0) {
      const service = qs.get('service') === 'xray-agent' ? 'xray-agent' : 'xray'
      const lines = Math.max(1, Math.min(1000, Number(qs.get('lines') || '100')))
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

    const logType = qs.get('type') || 'access'
    const inbound = qs.get('inbound') || ''
    const outbound = qs.get('outbound') || ''
    const level = (qs.get('level') || '').toUpperCase()
    const keyword = (qs.get('keyword') || '').toLowerCase()
    const nowStr = new Date().toISOString().replace('T', ' ').substring(0, 19).replace(/-/g, '/')

    let access = buildAccessEntries(nowStr)
    if (inbound) access = access.filter((a) => a.inbound_tag === inbound)
    if (outbound) access = access.filter((a) => a.outbound_tag === outbound)
    if (keyword) {
      access = access.filter((a) =>
        [a.target, a.from_ip, a.email, a.route].some((v) => v.toLowerCase().includes(keyword))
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
      errors = errors.filter((e) =>
        [e.message, e.module, e.smartTip].some((v) => v && v.toLowerCase().includes(keyword))
      )
    }

    let extraLogs = (state.logs || []).slice()
    if (inbound) {
      extraLogs = extraLogs.filter((l: string) =>
        [`[${inbound} ->`, `[${inbound}]`, `[${inbound} >>`].some((m) => l.includes(m))
      )
    }
    if (outbound) {
      extraLogs = extraLogs.filter((l: string) =>
        [`-> ${outbound}]`, `>> ${outbound}]`, `[${outbound}]`].some((m) => l.includes(m))
      )
    }
    if (level) {
      const normLvl = level === 'WARN' ? 'warning' : level.toLowerCase()
      extraLogs = extraLogs.filter((l: string) => {
        const low = l.toLowerCase()
        return low.includes(`[${normLvl}]`) || low.includes(`[${level.toLowerCase()}]`)
      })
    }

    const lines = logType === 'access' ? access.map((a) => a.raw) : errors.map((e) => e.raw)
    return delay({ access, errors, lines: [...lines, ...extraLogs] })
  }

  if (cleanUrl.endsWith('/audit-logs') && method === 'GET') {
    const qs = getQueryParams(url)
    const page = parseInt(qs.get('page') || '1', 10)
    const pageSize = parseInt(qs.get('pageSize') || '50', 10)
    const action = qs.get('action') || ''
    const operator = qs.get('operator') || ''
    const keyword = (qs.get('keyword') || '').toLowerCase()

    let list = (state.auditLogs || []).slice()
    if (action) list = list.filter((i: any) => i.action === action)
    if (operator) list = list.filter((i: any) => i.operator === operator)
    if (keyword) {
      list = list.filter((i: any) =>
        [i.action, i.operator, i.target, i.details].some(
          (v) => v && String(v).toLowerCase().includes(keyword)
        )
      )
    }

    const start = (page - 1) * pageSize
    return delay({ items: list.slice(start, start + pageSize), total: list.length, page, pageSize })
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
    return saveAndDelay(state, { message: 'audit logs cleared' })
  }

  return null
}
