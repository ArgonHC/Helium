// Which operating system the visitor uses, to offer the right installer.

export type System = 'windows' | 'macos' | 'linux' | 'android' | 'ios'

export const SYSTEMS: readonly System[] = ['windows', 'macos', 'linux', 'android', 'ios']

/** Returns null for systems without an own entry (ChromeOS, consoles …). */
export function detectSystem(nav: { userAgent: string; maxTouchPoints?: number }): System | null {
  const ua = nav.userAgent
  if (/Android/.test(ua)) return 'android'
  if (/iPhone|iPad|iPod/.test(ua)) return 'ios'
  if (/Windows NT/.test(ua)) return 'windows'
  // iPadOS pretends to be a Mac; no Mac has a touch screen.
  if (/Macintosh/.test(ua)) return (nav.maxTouchPoints ?? 0) > 1 ? 'ios' : 'macos'
  if (/Linux/.test(ua)) return 'linux'
  return null
}

/** All systems, the visitor's own first. */
export function orderSystems(own: System | null): System[] {
  return own ? [own, ...SYSTEMS.filter((s) => s !== own)] : [...SYSTEMS]
}
