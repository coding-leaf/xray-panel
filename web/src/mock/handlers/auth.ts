import { delay, saveMockState } from '../state/storage'
import type { MockRequestContext } from '../state/types'

export function handleAuthMock({
  cleanUrl,
  method,
  data,
  state,
}: MockRequestContext): Promise<any> | null {
  if (cleanUrl.endsWith('/auth/login') && method === 'POST') {
    return delay({
      token: 'demo-jwt-token-mock-mode',
      username: 'admin',
    })
  }

  if (cleanUrl.endsWith('/auth/info') && method === 'GET') {
    return delay({
      username: 'admin',
      totpEnabled: !!state.settings?.totpEnabled,
    })
  }

  if (cleanUrl.endsWith('/auth/change-password') && method === 'POST') {
    const newPwd = typeof data?.newPassword === 'string' ? data.newPassword : ''
    const byteLen = new TextEncoder().encode(newPwd).length
    if (newPwd.length < 8 || byteLen > 72) {
      return Promise.reject('新密码长度须为 8~72 位')
    }
    return delay({
      message: 'password updated successfully',
      token: localStorage.getItem('token') || 'mock-jwt-token',
    })
  }

  if (cleanUrl.endsWith('/auth/2fa/setup') && method === 'GET') {
    if (state.settings?.totpEnabled) {
      throw new Error('2fa is already enabled')
    }
    return delay({
      secret: 'JBSWY3DPEHPK3PXP',
      otpauthUrl: 'otpauth://totp/XrayPanel:admin?secret=JBSWY3DPEHPK3PXP&issuer=XrayPanel',
    })
  }

  if (cleanUrl.endsWith('/auth/2fa/enable') && method === 'POST') {
    if (state.settings?.totpEnabled) {
      throw new Error('2fa is already enabled')
    }
    if (!data?.passcode) {
      throw new Error('passcode is required')
    }
    if (!state.settings) state.settings = {}
    state.settings.totpEnabled = true
    saveMockState(state)
    return delay({
      message: '2fa enabled successfully',
      totpEnabled: true,
      token: localStorage.getItem('token') || 'mock-jwt-token',
    })
  }

  if (cleanUrl.endsWith('/auth/2fa/disable') && method === 'POST') {
    if (!state.settings) state.settings = {}
    state.settings.totpEnabled = false
    saveMockState(state)
    return delay({
      message: '2fa disabled successfully',
      totpEnabled: false,
      token: localStorage.getItem('token') || 'mock-jwt-token',
    })
  }

  return null
}
