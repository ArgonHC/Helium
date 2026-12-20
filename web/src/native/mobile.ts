// Integration with the Android and iOS apps (clients/mobile). Loaded only
// inside the apps. It keeps voice channels and calls running in the
// background (the Android app starts a foreground service, the iOS app
// declares background audio), registers the device for native push
// notifications, shows notifications while connected, handles the Android
// back button and closes the connection while the app is in the background.

import { App } from '@capacitor/app'
import { registerPlugin, type PermissionState, type PluginListenerHandle } from '@capacitor/core'
import { LocalNotifications } from '@capacitor/local-notifications'
import { PushNotifications } from '@capacitor/push-notifications'
import { nativePushStatus, registerPushDevice, unregisterPushDevice, type PushPlatform } from '../api/nativePush'
import { pauseRealtime } from '../app/connection'
import { openPath } from '../app/notify'
import i18n from '../i18n'
import { useCalls } from '../stores/calls'
import { displayName, useRealtime } from '../stores/realtime'
import { onSessionTeardown, useSession } from '../stores/session'
import { useUi } from '../stores/ui'
import { useVoice } from '../stores/voice'
import { appInForeground, setAppForeground } from './shell'
import type { AppNotification, AppPushState, NotifyPermission, ShellInfo } from './types'

interface HeliumInfo {
  platform: PushPlatform
  version: string
  server: string | null
  /** The build can register for push (Firebase configuration on Android). */
  push: boolean
  /** iOS development builds use the APNs sandbox. */
  sandbox: boolean
}

interface HeliumPlugin {
  getInfo(): Promise<HeliumInfo>
  disconnect(): Promise<void>
  startVoice(options: { title: string; text: string; muted: boolean }): Promise<void>
  stopVoice(): Promise<void>
  allowExternalNavigation(): Promise<void>
  addListener(event: 'voiceAction', fn: (e: { action: string }) => void): Promise<PluginListenerHandle>
}

const Helium = registerPlugin<HeliumPlugin>('Helium')

let infoPromise: Promise<HeliumInfo> | null = null

function info(): Promise<HeliumInfo> {
  infoPromise ??= Helium.getInfo()
  return infoPromise
}

export async function shellInfo(): Promise<ShellInfo> {
  const i = await info()
  return { platform: i.platform, version: i.version, server: i.server }
}

/** Shows the server picker of the app. */
export function changeServer(): Promise<void> {
  return Helium.disconnect()
}

/** Sign-in with an identity provider or another Helium server leaves the server's origin. */
export function beforeExternalNavigation(): Promise<void> {
  return Helium.allowExternalNavigation()
}

/** Opens an app path from a notification; ignores anything that is not a local path. */
function openUrl(url: unknown): void {
  if (typeof url === 'string' && url.startsWith('/') && !url.startsWith('//')) openPath(url)
}

function permission(state: PermissionState): NotifyPermission {
  if (state === 'granted') return 'granted'
  if (state === 'denied') return 'denied'
  return 'default'
}

// ---------------------------------------------------------------------------
// Lifecycle: the connection closes a while after the app went to the
// background, unless a voice channel or call keeps it busy.

const PAUSE_AFTER_MS = 30_000
let pauseTimer: ReturnType<typeof setTimeout> | undefined

function busy(): boolean {
  const calls = useCalls.getState()
  return !!useVoice.getState().channelId || !!calls.call || calls.incoming.length > 0
}

function schedulePause(): void {
  clearTimeout(pauseTimer)
  if (appInForeground() || busy()) return
  pauseTimer = setTimeout(() => {
    if (!appInForeground() && !busy()) pauseRealtime(true)
  }, PAUSE_AFTER_MS)
}

// ---------------------------------------------------------------------------
// Voice in the background: the Android app shows an ongoing notification
// with mute and leave buttons while a voice channel or call is active.

let voiceKey = ''

function voiceNotification(): { title: string; text: string; muted: boolean } | null {
  const v = useVoice.getState()
  const rt = useRealtime.getState()
  if (v.channelId) {
    const muted = v.selfMute || v.selfDeaf
    const text = v.selfDeaf ? 'mobile.voiceDeafened' : v.selfMute ? 'mobile.voiceMuted' : 'mobile.voiceConnected'
    return {
      title: rt.channels[v.channelId]?.name ?? i18n.t('mobile.voiceTitle'),
      text: i18n.t(text, { server: rt.server?.name ?? 'Helium' }),
      muted,
    }
  }
  const call = useCalls.getState().call
  if (call) {
    return {
      title: i18n.t('mobile.callTitle', { name: displayName(rt.users[call.peerId]) }),
      text: i18n.t(call.muted ? 'mobile.voiceMuted' : 'mobile.callActive'),
      muted: call.muted,
    }
  }
  return null
}

function syncVoice(): void {
  const v = useVoice.getState()
  const call = useCalls.getState().call
  // The service is started again once connected: Android grants the
  // microphone type only after the microphone permission was given.
  const key = v.channelId
    ? `v:${v.channelId}:${v.phase === 'connected'}:${v.selfMute}:${v.selfDeaf}`
    : call
      ? `c:${call.callId}:${call.phase === 'connected'}:${call.muted}`
      : ''
  if (key === voiceKey) return
  voiceKey = key
  const n = voiceNotification()
  const done = n ? Helium.startVoice(n) : Helium.stopVoice()
  done.catch((err: unknown) => console.warn('voice notification failed', err))
  setAudioSession(!!n)
  if (!n) schedulePause()
}

/** iOS: keeps the audio session in play-and-record mode while in voice. */
function setAudioSession(active: boolean): void {
  const session = (navigator as Navigator & { audioSession?: { type: string } }).audioSession
  if (!session) return
  try {
    session.type = active ? 'play-and-record' : 'auto'
  } catch {
    // Older WebKit versions know the attribute but not every value.
  }
}

function voiceAction(action: string): void {
  const v = useVoice.getState()
  const calls = useCalls.getState()
  if (action === 'mute') {
    if (v.channelId) v.toggleMute()
    else if (calls.call) calls.toggleMute()
  } else if (action === 'leave') {
    if (v.channelId) void v.leave()
    else if (calls.call) void calls.hangup()
  }
}

// ---------------------------------------------------------------------------
// Push notifications. The device token belongs to the current session: the
// server forgets it on sign-out.

const PUSH_WANTED_KEY = 'helium.appPush'
const PUSH_TOKEN_KEY = 'helium.appPushToken'
const TOKEN_TIMEOUT_MS = 20_000

let tokenWaiters: { resolve: (token: string) => void; reject: (err: Error) => void }[] = []

function storageGet(key: string): string | null {
  try {
    return localStorage.getItem(key)
  } catch {
    return null
  }
}

function storageSet(key: string, value: string | null): void {
  try {
    if (value === null) localStorage.removeItem(key)
    else localStorage.setItem(key, value)
  } catch {
    // Storage disabled: push registration lasts for this session only.
  }
}

async function serverAccepts(platform: PushPlatform): Promise<boolean> {
  try {
    const status = await nativePushStatus()
    return status[platform]
  } catch {
    return false
  }
}

async function pushPermission(): Promise<NotifyPermission> {
  return permission((await PushNotifications.checkPermissions()).receive)
}

function requestToken(): Promise<string> {
  return new Promise((resolve, reject) => {
    const timer = setTimeout(() => {
      tokenWaiters = tokenWaiters.filter((w) => w !== waiter)
      reject(new Error('push registration timed out'))
    }, TOKEN_TIMEOUT_MS)
    const waiter = {
      resolve: (token: string) => {
        clearTimeout(timer)
        resolve(token)
      },
      reject: (err: Error) => {
        clearTimeout(timer)
        reject(err)
      },
    }
    tokenWaiters.push(waiter)
    PushNotifications.register().catch((err: unknown) => {
      tokenWaiters = tokenWaiters.filter((w) => w !== waiter)
      waiter.reject(err instanceof Error ? err : new Error(String(err)))
    })
  })
}

async function registerToken(token: string): Promise<void> {
  const i = await info()
  await registerPushDevice({ platform: i.platform, token, sandbox: i.sandbox })
  storageSet(PUSH_TOKEN_KEY, token)
}

export async function pushState(): Promise<AppPushState> {
  const i = await info()
  const [server, perm] = await Promise.all([serverAccepts(i.platform), i.push ? pushPermission() : Promise.resolve<NotifyPermission>('unsupported')])
  return { build: i.push, server, permission: perm, enabled: !!storageGet(PUSH_TOKEN_KEY) }
}

/** Asks for permission (if needed) and registers this device for push. */
export async function enablePush(): Promise<boolean> {
  const i = await info()
  if (!i.push) return false
  let state = (await PushNotifications.checkPermissions()).receive
  if (state !== 'granted' && state !== 'denied') state = (await PushNotifications.requestPermissions()).receive
  if (state !== 'granted') {
    storageSet(PUSH_WANTED_KEY, '0')
    return false
  }
  storageSet(PUSH_WANTED_KEY, '1')
  await registerToken(await requestToken())
  return true
}

export async function disablePush(): Promise<void> {
  storageSet(PUSH_WANTED_KEY, '0')
  const token = storageGet(PUSH_TOKEN_KEY)
  storageSet(PUSH_TOKEN_KEY, null)
  if (token) await unregisterPushDevice(token)
}

/**
 * Registers the device after sign-in. The first sign-in in the app asks for
 * permission once; later sign-ins register silently if it was granted.
 */
async function syncPush(): Promise<void> {
  const i = await info()
  const wanted = storageGet(PUSH_WANTED_KEY)
  if (!i.push || wanted === '0' || !(await serverAccepts(i.platform))) return
  if (wanted === null) {
    await enablePush()
    return
  }
  if ((await pushPermission()) !== 'granted') return
  await registerToken(await requestToken())
}

// ---------------------------------------------------------------------------
// Notifications while the app is connected (the server pushes only to
// devices without a connection).

/** Stable 31-bit id per tag, so a conversation keeps one notification. */
function notificationId(tag: string): number {
  let h = 0
  for (let i = 0; i < tag.length; i++) h = (Math.imul(h, 31) + tag.charCodeAt(i)) | 0
  return h & 0x7fffffff || 1
}

export async function notificationPermission(): Promise<NotifyPermission> {
  return permission((await LocalNotifications.checkPermissions()).display)
}

export async function requestNotificationPermission(): Promise<NotifyPermission> {
  return permission((await LocalNotifications.requestPermissions()).display)
}

export async function notify(n: AppNotification): Promise<void> {
  if ((await notificationPermission()) !== 'granted') return
  await LocalNotifications.schedule({
    notifications: [
      {
        id: notificationId(n.tag),
        title: n.title,
        body: n.body,
        channelId: 'messages',
        smallIcon: 'ic_stat_helium',
        iconColor: '#5B8CFF',
        threadIdentifier: n.tag,
        extra: { url: n.url },
      },
    ],
  })
}

// ---------------------------------------------------------------------------
// Android back button: closes the open dialog, menu or drawer first, then
// goes back in the history, then moves the app to the background.

function onBackButton(canGoBack: boolean): void {
  const active = document.activeElement
  if (active instanceof HTMLElement && active.closest('[role="dialog"], [role="menu"]')) {
    active.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', code: 'Escape', bubbles: true, cancelable: true }))
    return
  }
  const ui = useUi.getState()
  if (ui.sidebarOpen || ui.membersOpen) {
    ui.setSidebarOpen(false)
    ui.setMembersOpen(false)
    return
  }
  if (canGoBack) window.history.back()
  else void App.minimizeApp()
}

let initialized = false

export function init(): void {
  if (initialized) return
  initialized = true
  document.documentElement.dataset.shell = 'mobile'

  void App.addListener('appStateChange', ({ isActive }) => {
    setAppForeground(isActive)
    if (isActive) {
      clearTimeout(pauseTimer)
      pauseRealtime(false)
    } else {
      schedulePause()
    }
  })
  void App.addListener('backButton', ({ canGoBack }) => onBackButton(canGoBack))

  useVoice.subscribe(syncVoice)
  useCalls.subscribe(syncVoice)
  void Helium.addListener('voiceAction', ({ action }) => voiceAction(action))

  void LocalNotifications.addListener('localNotificationActionPerformed', (a) => openUrl((a.notification.extra as { url?: unknown } | undefined)?.url))
  void info().then((i) => {
    if (!i.push) return
    void PushNotifications.addListener('pushNotificationActionPerformed', (a) => openUrl((a.notification.data as { url?: unknown } | undefined)?.url))
    void PushNotifications.addListener('registration', ({ value }) => {
      const waiters = tokenWaiters
      tokenWaiters = []
      if (waiters.length > 0) {
        for (const w of waiters) w.resolve(value)
        return
      }
      // A rotated token (Android) while signed in.
      const current = storageGet(PUSH_TOKEN_KEY)
      if (current && current !== value && useSession.getState().status === 'authenticated') {
        registerToken(value).catch((err: unknown) => console.warn('push registration failed', err))
      }
    })
    void PushNotifications.addListener('registrationError', ({ error }) => {
      const waiters = tokenWaiters
      tokenWaiters = []
      for (const w of waiters) w.reject(new Error(error))
    })
  })

  const onSession = (status: string, prev: string | null) => {
    if (status === 'authenticated' && prev !== 'authenticated') {
      syncPush().catch((err: unknown) => console.warn('push registration failed', err))
    }
  }
  useSession.subscribe((s, prev) => onSession(s.status, prev.status))
  onSession(useSession.getState().status, null)

  onSessionTeardown(async () => {
    const token = storageGet(PUSH_TOKEN_KEY)
    storageSet(PUSH_TOKEN_KEY, null)
    if (token) await unregisterPushDevice(token).catch(() => undefined)
  })
}
