// Entry point for the app shells (mobile and desktop apps). In a browser
// every function here is a no-op and the shell modules are never loaded.

import { inMobileShell, shell } from './shell'
import type { AppNotification, AppPushState, HotkeyStatus, NotifyPermission, ShellInfo } from './types'

export { appInForeground, inAppShell, inMobileShell, onAppForeground, shell } from './shell'
export type { AppNotification, AppPushState, HotkeyStatus, NotifyPermission, ShellInfo, SystemHotkeys } from './types'

const mobile = inMobileShell ? import('./mobile') : null
const desktop = shell === 'desktop' ? import('./desktop') : null

/** Starts the integration with the app shell, if any. */
export function initNative(): void {
  mobile?.then((m) => m.init()).catch((err: unknown) => console.error('mobile app integration failed', err))
  desktop?.then((m) => m.init()).catch((err: unknown) => console.error('desktop app integration failed', err))
}

export async function shellInfo(): Promise<ShellInfo | null> {
  if (mobile) return (await mobile).shellInfo()
  if (desktop) return (await desktop).shellInfo()
  return null
}

/** Returns to the app's server picker. */
export async function changeServer(): Promise<void> {
  if (mobile) await (await mobile).changeServer()
  else if (desktop) await (await desktop).changeServer()
}

/**
 * Call before sending the page to another origin to sign in (identity
 * provider, home server). The apps otherwise open other sites in the browser.
 */
export async function beforeExternalNavigation(): Promise<void> {
  try {
    if (mobile) await (await mobile).beforeExternalNavigation()
    else if (desktop) await (await desktop).beforeExternalNavigation()
  } catch (err) {
    console.warn('app shell refused external navigation', err)
  }
}

/** Whether notifications go through the app instead of the browser. */
export const nativeNotifications = mobile !== null || desktop !== null

export async function notificationPermission(): Promise<NotifyPermission> {
  if (mobile) return (await mobile).notificationPermission()
  if (desktop) return (await desktop).notificationPermission()
  return typeof Notification === 'undefined' ? 'unsupported' : Notification.permission
}

export async function requestNotificationPermission(): Promise<NotifyPermission> {
  if (mobile) return (await mobile).requestNotificationPermission()
  if (desktop) return (await desktop).notificationPermission()
  return typeof Notification === 'undefined' ? 'unsupported' : Notification.requestPermission()
}

/** Shows a notification through the app; resolves false in a browser. */
export async function showAppNotification(n: AppNotification): Promise<boolean> {
  if (mobile) await (await mobile).notify(n)
  else if (desktop) await (await desktop).notify(n)
  else return false
  return true
}

// Native push (mobile apps only).

export async function appPushState(): Promise<AppPushState | null> {
  return mobile ? (await mobile).pushState() : null
}

export async function enableAppPush(): Promise<boolean> {
  return mobile ? (await mobile).enablePush() : false
}

export async function disableAppPush(): Promise<void> {
  if (mobile) await (await mobile).disablePush()
}

// Global hotkeys (desktop app only).

export async function hotkeyStatus(): Promise<HotkeyStatus | null> {
  return desktop ? (await desktop).hotkeyStatus() : null
}

/** macOS: asks for permission. Linux: lets the user choose the keys. */
export async function requestHotkeyPermission(): Promise<HotkeyStatus | null> {
  return desktop ? (await desktop).requestHotkeyPermission() : null
}
