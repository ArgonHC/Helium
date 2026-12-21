// Pure helpers of the dashboard banner slider.

export type BannerTarget = { internal: true; to: string } | { internal: false; href: string }

/** Where a banner leads: a path inside the app or an external address. */
export function bannerTarget(link: string | null | undefined): BannerTarget | null {
  const v = link?.trim()
  if (!v) return null
  if (v.startsWith('/') && !v.startsWith('//')) return { internal: true, to: v }
  try {
    const u = new URL(v)
    if (u.protocol === 'https:' || u.protocol === 'http:') return { internal: false, href: u.href }
  } catch {
    // not a URL
  }
  return null
}

/** The slide index i wrapped into [0, count). */
export function wrapIndex(i: number, count: number): number {
  if (count <= 0) return 0
  return ((i % count) + count) % count
}

/** Accepts what the server accepts as banner link ("" = none). */
export function validBannerLink(link: string): boolean {
  const v = link.trim()
  if (!v) return true
  if (v.length > 2048 || /[\s\\]/.test(v)) return false
  if (v.startsWith('/')) return !v.startsWith('//')
  if (!/^https?:\/\//i.test(v)) return false
  try {
    const u = new URL(v)
    return u.host !== '' && !u.username && !u.password
  } catch {
    return false
  }
}
