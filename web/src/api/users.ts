import api from './index'
import type { UserItem } from '../views/users/types'

export interface BatchDeleteUsersResponse {
  message: string
}

export interface UnsuspendUserResponse {
  message: string
  user: UserItem
}

export const batchDeleteUsers = async (ids: number[]): Promise<BatchDeleteUsersResponse> => {
  return api.post<BatchDeleteUsersResponse>('/users/batch-delete', { ids })
}

export const unsuspendUser = async (id: number): Promise<UnsuspendUserResponse> => {
  return api.post<UnsuspendUserResponse>(`/users/${id}/unsuspend`)
}
