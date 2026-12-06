import { ApiError } from '../../utils/error'
import { delay, mockConflict, mockInvalidInput, saveAndDelay } from '../state/storage'
import type { MockRequestContext } from '../state/types'

export function handleAuthMock({
  cleanUrl,
  method,
  data,
  state,
}: MockRequestContext): Promise<any> | null {
  if (cleanUrl.endsWith('/auth/login') && method === 'POST') {
    if (state.settings?.totpEnabled && !String(data?.passcode || '').trim()) {
      const msg = '2fa passcode is required'
      throw new ApiError(msg, {
        status: 401,
        code: 'UNAUTHORIZED',
        data: { error: msg, code: 'UNAUTHORIZED', require2fa: true },
      })
    }
    return delay({ token: 'demo-jwt-token-mock-mode', username: 'admin' })
  }

  if (cleanUrl.endsWith('/auth/info') && method === 'GET') {
    return delay({ username: 'admin', totpEnabled: !!state.settings?.totpEnabled })
  }

  if (cleanUrl.endsWith('/auth/change-password') && method === 'POST') {
    const newPwd = typeof data?.newPassword === 'string' ? data.newPassword : ''
    if (newPwd.length < 8 || new TextEncoder().encode(newPwd).length > 72) {
      mockInvalidInput('新密码长度须为 8~72 位')
    }
    return delay({
      message: 'password updated successfully',
      token: localStorage.getItem('token') || 'mock-jwt-token',
    })
  }

  if (cleanUrl.endsWith('/auth/2fa/setup') && method === 'GET') {
    if (state.settings?.totpEnabled) mockConflict('2fa is already enabled')
    return delay({
      secret: 'JBSWY3DPEHPK3PXP',
      otpauthUrl: 'otpauth://totp/XrayPanel:admin?secret=JBSWY3DPEHPK3PXP&issuer=XrayPanel',
    })
  }

  if (cleanUrl.endsWith('/auth/2fa/enable') && method === 'POST') {
    if (state.settings?.totpEnabled) mockConflict('2fa is already enabled')
    if (!data?.passcode) mockInvalidInput('passcode is required')
    state.settings = { ...(state.settings || {}), totpEnabled: true }
    return saveAndDelay(state, {
      message: '2fa enabled successfully',
      totpEnabled: true,
      token: localStorage.getItem('token') || 'mock-jwt-token',
    })
  }

  if (cleanUrl.endsWith('/auth/2fa/disable') && method === 'POST') {
    state.settings = { ...(state.settings || {}), totpEnabled: false }
    return saveAndDelay(state, {
      message: '2fa disabled successfully',
      totpEnabled: false,
      token: localStorage.getItem('token') || 'mock-jwt-token',
    })
  }

  return null
}
