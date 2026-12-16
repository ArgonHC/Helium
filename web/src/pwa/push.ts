// Web Push subscription management (VAPID key from the server).

import { request } from '../api/http'
import { base64UrlToBytes } from '../lib/base64'

export type PushSupport = 'supported' | 'unsupported' | 'denied'

export function pushSupport(): PushSupport {
  if (typeof window === 'undefined' || !('serviceWorker' in navigator) || !('PushManager' in window) || !('Notification' in window)) {
    return 'unsupported'
  }
  return Notification.permission === 'denied' ? 'denied' : 'supported'
}

async function registration(): Promise<ServiceWorkerRegistration | null> {
  if (!('serviceWorker' in navigator)) return null
  return (await navigator.serviceWorker.getRegistration()) ?? null
}

/** Asks for permission (if needed) and registers this browser for push. */
export async function enablePush(): Promise<boolean> {
  if (pushSupport() !== 'supported') return false
  const permission = Notification.permission === 'granted' ? 'granted' : await Notification.requestPermission()
  if (permission !== 'granted') return false
  return syncPushSubscription()
}

/**
 * Makes sure the server knows this browser's subscription (after sign-in or
 * a subscription change). Does nothing without notification permission.
 */
export async function syncPushSubscription(): Promise<boolean> {
  if (pushSupport() !== 'supported' || Notification.permission !== 'granted') return false
  const reg = await registration()
  if (!reg) return false
  const { public_key } = await request<{ public_key: string }>('/api/push/key')
  const key = base64UrlToBytes(public_key)
  let sub = await reg.pushManager.getSubscription()
  if (sub) {
    const current = sub.options.applicationServerKey ? new Uint8Array(sub.options.applicationServerKey) : null
    if (!current || current.length !== key.length || current.some((b, i) => b !== key[i])) {
      await sub.unsubscribe()
      sub = null
    }
  }
  sub ??= await reg.pushManager.subscribe({ userVisibleOnly: true, applicationServerKey: key })
  const json = sub.toJSON()
  await request<void>('/api/push/subscriptions', {
    method: 'POST',
    body: { endpoint: json.endpoint, keys: { p256dh: json.keys?.p256dh, auth: json.keys?.auth } },
  })
  return true
}

/** Removes this browser's subscription (sign-out). */
export async function disablePush(): Promise<void> {
  const reg = await registration()
  const sub = await reg?.pushManager.getSubscription()
  if (!sub) return
  try {
    await request<void>('/api/push/subscriptions', { method: 'DELETE', body: { endpoint: sub.endpoint } })
  } finally {
    await sub.unsubscribe()
  }
}

/** Whether this browser currently holds a push subscription. */
export async function pushSubscribed(): Promise<boolean> {
  if (pushSupport() === 'unsupported') return false
  const reg = await registration()
  return !!(await reg?.pushManager.getSubscription())
}
