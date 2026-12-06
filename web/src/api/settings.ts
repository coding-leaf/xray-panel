import api from './index'
import type { MessageResponse } from './types'

export type SystemSettingsMap = Record<string, any>

export const getSettings = async (): Promise<SystemSettingsMap> => {
  return api.get<SystemSettingsMap>('/settings')
}

export const saveSettings = async (payload: SystemSettingsMap): Promise<MessageResponse> => {
  return api.post<MessageResponse>('/settings', payload)
}

export const testTelegram = async (): Promise<MessageResponse> => {
  return api.post<MessageResponse>('/settings/test-telegram', undefined, {
    invalidateCache: false,
  })
}
