// Types shared by the app shell integrations (shell.ts, mobile.ts, desktop.ts).

import type { Shell } from './shell'

/** A notification shown by the operating system. */
export interface AppNotification {
  title: string
  body: string
  /** Notifications with the same tag replace each other (one per conversation). */
  tag: string
  /** App path opened when the notification is clicked. */
  url: string
}

export type NotifyPermission = 'granted' | 'denied' | 'default' | 'unsupported'

export interface ShellInfo {
  platform: Exclude<Shell, 'web'>
  /** Version of the app (not of the server). */
  version: string
  /** Origin of the Helium server the app is connected to. */
  server: string | null
}

/** Native push in the mobile apps. */
export interface AppPushState {
  /** The app was built with push support (Firebase configuration on Android). */
  build: boolean
  /** The server has credentials for this platform (admin, Integrations). */
  server: boolean
  permission: NotifyPermission
  /** This device is registered for the current session. */
  enabled: boolean
}

/** Global hotkeys of the desktop app. */
export interface HotkeyStatus {
  /** The platform can read keys globally. */
  supported: boolean
  /** macOS: Input Monitoring was granted; always true elsewhere. */
  permitted: boolean
  /**
   * Linux: the keys belong to the system's shortcut settings instead of
   * Helium's. Missing on Windows and macOS.
   */
  system?: SystemHotkeys
}

export interface SystemHotkeys {
  /** The app can open the system's settings for the keys. */
  configurable: boolean
  /** The user has confirmed the shortcuts in the system's dialog. */
  confirmed: boolean
  /** Keys as the system describes them, "" when none is set. */
  keys: { ptt: string; mute: string; deafen: string }
}
