// Authentication state of this tab.

import { create } from 'zustand'
import { clearAccessToken, clientEvents, logout as apiLogout, refreshSession } from '../api/http'
import { getMe } from '../api/me'
import type { SelfUser } from '../api/types'
import { isApiError } from '../api/errors'

export type SessionStatus = 'loading' | 'anonymous' | 'authenticated'

interface SessionState {
  status: SessionStatus
  user: SelfUser | null
  permissions: number
  /** The token only allows enrolling a second factor. */
  mfaEnrollmentRequired: boolean
  /** Why the last session ended (translation key suffix), if it was not a sign-out. */
  endedReason: string | null
  /** Tries to resume a session from the refresh cookie. */
  bootstrap: () => Promise<void>
  /** Reloads the account (after profile or MFA changes). */
  reloadUser: () => Promise<void>
  setUser: (user: SelfUser) => void
  signOut: () => Promise<void>
  clearEndedReason: () => void
}

/** Tasks to run when the session ends (close sockets, leave voice, …). */
const teardownHooks = new Set<() => void | Promise<void>>()

export function onSessionTeardown(fn: () => void | Promise<void>): () => void {
  teardownHooks.add(fn)
  return () => teardownHooks.delete(fn)
}

async function runTeardown(): Promise<void> {
  for (const fn of [...teardownHooks]) {
    try {
      await fn()
    } catch (err) {
      console.error('session teardown failed', err)
    }
  }
}

export const useSession = create<SessionState>((set, get) => ({
  status: 'loading',
  user: null,
  permissions: 0,
  mfaEnrollmentRequired: false,
  endedReason: null,

  async bootstrap() {
    // OIDC sign-in ends at "/#sso=1"; the session cookie is already set.
    if (location.hash === '#sso=1') history.replaceState(null, '', location.pathname + location.search)
    try {
      await refreshSession()
      await get().reloadUser()
    } catch (err) {
      if (!isApiError(err) || err.status === 401 || err.status === 403) {
        set({ status: 'anonymous', user: null })
        return
      }
      // Offline or server unavailable: stay signed out but let the user retry.
      set({ status: 'anonymous', user: null, endedReason: err.code })
    }
  },

  async reloadUser() {
    const me = await getMe()
    set({
      status: 'authenticated',
      user: me.user,
      permissions: me.permissions,
      mfaEnrollmentRequired: me.mfa_enrollment_required,
      endedReason: null,
    })
  },

  setUser(user) {
    set({ user })
  },

  async signOut() {
    await runTeardown()
    try {
      await apiLogout()
    } catch {
      clearAccessToken()
    }
    set({ status: 'anonymous', user: null, permissions: 0, mfaEnrollmentRequired: false, endedReason: null })
  },

  clearEndedReason() {
    set({ endedReason: null })
  },
}))

// A new session (login, refresh) or the end of one, reported by the REST client.
// Sign-in pages call reloadUser() themselves to load permissions as well.
clientEvents.on('session', (s) => {
  if (useSession.getState().status !== 'authenticated') return
  useSession.setState({ user: s.user, mfaEnrollmentRequired: s.mfa_enrollment_required })
})

clientEvents.on('ended', ({ code }) => {
  clearAccessToken()
  const state = useSession.getState()
  if (state.status !== 'authenticated') return
  void runTeardown().then(() => {
    useSession.setState({ status: 'anonymous', user: null, permissions: 0, mfaEnrollmentRequired: false, endedReason: code })
  })
})
