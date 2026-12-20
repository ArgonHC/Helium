// Push notifications for the mobile apps (FCM for Android, APNs for iOS).

import { request } from './http'

export type PushPlatform = 'android' | 'ios'

/** Which app platforms the server can send push notifications to. */
export interface NativePushStatus {
  android: boolean
  ios: boolean
}

export function nativePushStatus(): Promise<NativePushStatus> {
  return request<NativePushStatus>('/api/push/native')
}

export function registerPushDevice(device: { platform: PushPlatform; token: string; sandbox: boolean }): Promise<void> {
  return request<void>('/api/push/devices', { method: 'POST', body: { ...device } })
}

export function unregisterPushDevice(token: string): Promise<void> {
  return request<void>('/api/push/devices', { method: 'DELETE', body: { token } })
}

// Administration (MANAGE_SERVER). Secrets are write-only.

export interface PushAdminView {
  fcm: { project_id: string; client_email: string } | null
  apns: { key_id: string; team_id: string; bundle_id: string } | null
  /** Registered app installations per platform. */
  devices: Partial<Record<PushPlatform, number>>
}

export interface PushAdminInput {
  /** Service account JSON from Firebase; an empty string removes it. */
  fcm_service_account?: string
  /** APNs authentication key; an empty private_key keeps the stored key. */
  apns?: { key_id: string; team_id: string; bundle_id: string; private_key: string }
  remove_apns?: boolean
}

export interface PushTestResult {
  devices: number
  sent: number
  errors: string[]
}

export function getPushAdmin(): Promise<PushAdminView> {
  return request<PushAdminView>('/api/admin/push')
}

export function updatePushAdmin(input: PushAdminInput): Promise<PushAdminView> {
  return request<PushAdminView>('/api/admin/push', { method: 'PUT', body: { ...input } })
}

export function sendTestPush(): Promise<PushTestResult> {
  return request<PushTestResult>('/api/admin/push/test', { method: 'POST', body: {} })
}
