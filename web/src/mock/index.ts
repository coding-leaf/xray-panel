import { ApiError } from '../utils/error'
import { isMockMode } from './env'
import { loadMockState, resetMockState } from './state/storage'
import type { MockHandler, MockRequestContext } from './state/types'
import { handleAuthMock } from './handlers/auth'
import { handleDashboardMock } from './handlers/dashboard'
import { handleInboundsMock } from './handlers/inbounds'
import { handleOutboundsMock } from './handlers/outbounds'
import { handleRoutingMock } from './handlers/routing'
import { handleUsersMock } from './handlers/users'
import { handleLogsMock } from './handlers/logs'
import { handleConfigMock } from './handlers/config'
import { handleSettingsMock } from './handlers/settings'
import { handleNodesMock } from './handlers/nodes'

export { isMockMode, resetMockState }

const MOCK_HANDLERS: MockHandler[] = [
  handleAuthMock,
  handleDashboardMock,
  handleInboundsMock,
  handleOutboundsMock,
  handleRoutingMock,
  handleUsersMock,
  handleLogsMock,
  handleConfigMock,
  handleSettingsMock,
  handleNodesMock,
]

export async function handleMockRequest(url: string, method: string, data?: any): Promise<any> {
  const ctx: MockRequestContext = {
    url,
    cleanUrl: url.split('?')[0],
    method,
    data,
    state: loadMockState(),
  }

  for (const handler of MOCK_HANDLERS) {
    const response = handler(ctx)
    if (response !== null) {
      return response
    }
  }

  throw new ApiError('route not found', { status: 404, code: 'NOT_FOUND' })
}
