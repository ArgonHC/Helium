// A sign-in for another Helium server starts on /federation/authorize. When
// the user first has to sign in here (password, single sign-on, second
// factor), the page is remembered for this tab and opened again afterwards.

const KEY = 'helium.federation.resume'
const MAX_AGE_MS = 10 * 60 * 1000

export const AUTHORIZE_PATH = '/federation/authorize'

export function rememberFederationResume(path: string): void {
  if (!path.startsWith(`${AUTHORIZE_PATH}?`)) return
  try {
    sessionStorage.setItem(KEY, JSON.stringify({ path, at: Date.now() }))
  } catch {
    // Storage unavailable (private mode): the user starts again on the other server.
  }
}

/** The remembered page, if it is recent; stale entries are dropped. */
export function pendingFederationResume(): string | null {
  try {
    const raw = sessionStorage.getItem(KEY)
    if (!raw) return null
    const v = JSON.parse(raw) as { path?: unknown; at?: unknown }
    if (typeof v.path === 'string' && v.path.startsWith(`${AUTHORIZE_PATH}?`) && typeof v.at === 'number' && Date.now() - v.at < MAX_AGE_MS) return v.path
    sessionStorage.removeItem(KEY)
  } catch {
    // Unreadable entry or storage unavailable.
  }
  return null
}

export function clearFederationResume(): void {
  try {
    sessionStorage.removeItem(KEY)
  } catch {
    // Storage unavailable.
  }
}
