import api from './index'
import type {
  MessageResponse,
  TrafficRecord,
  UserItem,
  UserShareData,
  UserSpeedItem,
} from './types'

export interface BatchDeleteUsersResponse {
  message: string
}

export interface BatchUsersResponse {
  message?: string
  count?: number
}

export interface UnsuspendUserResponse {
  message: string
  user: UserItem
}

export interface ResetUserTokenResponse {
  subToken?: string
  uuid?: string
}

export interface UserTicketPayload {
  ttl_minutes: number
  max_uses: number
}

export interface UserTicketResponse {
  code: string
  user_id: number
  remaining_uses: number
  expires_at: number
  share_text: string
}

export const getUsers = async (): Promise<UserItem[]> => {
  const res = await api.get<UserItem[]>('/users')
  return Array.isArray(res) ? res : []
}

export const getUserSpeeds = async (): Promise<Record<string, UserSpeedItem>> => {
  const res = await api.get<Record<string, UserSpeedItem>>('/users/speeds')
  return res && typeof res === 'object' ? res : {}
}

export const createUser = async (payload: Record<string, any>): Promise<UserItem> => {
  return api.post<UserItem>('/users', payload)
}

export const updateUser = async (id: number, payload: Record<string, any>): Promise<UserItem> => {
  return api.put<UserItem>(`/users/${id}`, payload)
}

export const deleteUser = async (id: number): Promise<MessageResponse> => {
  return api.delete<MessageResponse>(`/users/${id}`)
}

export const resetUserTraffic = async (id: number): Promise<MessageResponse> => {
  return api.post<MessageResponse>(`/users/${id}/reset-traffic`)
}

export const resetUserToken = async (id: number): Promise<ResetUserTokenResponse> => {
  return api.post<ResetUserTokenResponse>(`/users/${id}/reset-token`)
}

export const unsuspendUser = async (id: number): Promise<UnsuspendUserResponse> => {
  return api.post<UnsuspendUserResponse>(`/users/${id}/unsuspend`)
}

export const batchRenewUsers = async (ids: number[], days: number): Promise<BatchUsersResponse> => {
  return api.post<BatchUsersResponse>('/users/batch-renew', { ids, days })
}

export const batchResetUserTraffic = async (ids: number[]): Promise<BatchUsersResponse> => {
  return api.post<BatchUsersResponse>('/users/batch-reset-traffic', { ids })
}

export const batchUpdateUserStatus = async (
  ids: number[],
  enabled: boolean
): Promise<BatchUsersResponse> => {
  return api.post<BatchUsersResponse>('/users/batch-status', { ids, enabled })
}

export const batchDeleteUsers = async (ids: number[]): Promise<BatchDeleteUsersResponse> => {
  return api.post<BatchDeleteUsersResponse>('/users/batch-delete', { ids })
}

export const getUserShareLink = async (id: number): Promise<UserShareData> => {
  return api.get<UserShareData>(`/users/${id}/share`)
}

export const getUserTrafficHistory = async (id: number, days = 14): Promise<TrafficRecord[]> => {
  const res = await api.get<TrafficRecord[]>(`/users/${id}/traffic-history`, {
    params: { days },
  })
  return Array.isArray(res) ? res : []
}

export const createUserTicket = async (
  id: number,
  payload: UserTicketPayload
): Promise<UserTicketResponse> => {
  return api.post<UserTicketResponse>(`/users/${id}/tickets`, payload, { invalidateCache: false })
}
