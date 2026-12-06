import api from './index'

export interface LoginPayload {
  username: string
  password: string
  passcode?: string
}

export interface LoginResponse {
  token: string
  username: string
}

export interface AdminInfo {
  username: string
  totpEnabled: boolean
}

export interface ChangePasswordPayload {
  oldPassword: string
  newPassword: string
}

export interface AuthTokenResponse {
  message?: string
  token?: string
  totpEnabled?: boolean
}

export interface TotpSetupResponse {
  secret: string
  otpauthUrl: string
}

export interface Enable2FAPayload {
  passcode: string
}

export interface Disable2FAPayload {
  password: string
  passcode: string
}

export interface PortalClaimResponse {
  user_email: string
  emergency_nodes: string[]
  subscription_url: string
  remaining_uses: number
  expires_at: number
}

export const login = async (payload: LoginPayload): Promise<LoginResponse> => {
  return api.post<LoginResponse>('/auth/login', payload, { invalidateCache: false })
}

export const getAdminInfo = async (): Promise<AdminInfo> => {
  return api.get<AdminInfo>('/auth/info')
}

export const changePassword = async (
  payload: ChangePasswordPayload
): Promise<AuthTokenResponse> => {
  return api.post<AuthTokenResponse>('/auth/change-password', payload)
}

export const setup2FA = async (): Promise<TotpSetupResponse> => {
  return api.get<TotpSetupResponse>('/auth/2fa/setup')
}

export const enable2FA = async (payload: Enable2FAPayload): Promise<AuthTokenResponse> => {
  return api.post<AuthTokenResponse>('/auth/2fa/enable', payload)
}

export const disable2FA = async (payload: Disable2FAPayload): Promise<AuthTokenResponse> => {
  return api.post<AuthTokenResponse>('/auth/2fa/disable', payload)
}

export const claimPortalTicket = async (code: string): Promise<PortalClaimResponse> => {
  return api.post<PortalClaimResponse>('/portal/claim', { code }, { invalidateCache: false })
}
