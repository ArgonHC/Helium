// Detects whether the web app runs inside one of Helium's app shells: the
// mobile apps (clients/mobile, Capacitor) or the desktop app
// (clients/desktop, Tauri). The shells load this web app from the server,
// so the same build serves browsers and apps.

export type Shell = 'web' | 'android' | 'ios' | 'desktop'

interface CapacitorGlobal {
  isNativePlatform?: () => boolean
  getPlatform?: () => string
}

function detect(): Shell {
  if (typeof window === 'undefined') return 'web'
  const w = window as unknown as { Capacitor?: CapacitorGlobal; __TAURI_INTERNALS__?: unknown }
  const cap = w.Capacitor
  if (cap?.isNativePlatform?.()) {
    const platform = cap.getPlatform?.()
    if (platform === 'android' || platform === 'ios') return platform
  }
  if (w.__TAURI_INTERNALS__) return 'desktop'
  return 'web'
}

export const shell: Shell = detect()

/** True inside the mobile or desktop app. */
export const inAppShell = shell !== 'web'

/** True inside the Android or iOS app. */
export const inMobileShell = shell === 'android' || shell === 'ios'

let foreground = true
const foregroundListeners = new Set<(foreground: boolean) => void>()

/**
 * Whether the app is in the foreground. Browsers report this through the
 * page visibility; the Android WebView keeps the page "visible" while the
 * app is in the background, so the mobile shell reports it here.
 */
export function appInForeground(): boolean {
  return foreground
}

export function setAppForeground(value: boolean): void {
  if (foreground === value) return
  foreground = value
  for (const fn of foregroundListeners) fn(value)
}

export function onAppForeground(fn: (foreground: boolean) => void): () => void {
  foregroundListeners.add(fn)
  return () => foregroundListeners.delete(fn)
}
