// Which addresses the window may show (the same rules as in the Windows and
// macOS app, clients/desktop/src-tauri/src/main.rs).
'use strict'

/** Origin of the bundled server picker (clients/connect). */
const PICKER_SCHEME = 'helium'
const PICKER_ORIGIN = `${PICKER_SCHEME}://app`

/**
 * How long other sites may load in the window after the web app started a
 * sign-in with an identity provider or another Helium server.
 */
const SIGN_IN_FLOW_MS = 15 * 60_000

function parse(url) {
  try {
    return new URL(url)
  } catch {
    return null
  }
}

/** Origin of a URL. Node reports "null" for schemes it does not know. */
function originOf(url) {
  const u = parse(url)
  if (!u) return null
  if (u.protocol === `${PICKER_SCHEME}:`) return `${PICKER_SCHEME}://${u.host}`
  return u.origin === 'null' ? null : u.origin
}

function isPicker(url) {
  return originOf(url) === PICKER_ORIGIN
}

/** Normalizes a server address to an https origin, or returns null. */
function normalizeServer(input) {
  if (typeof input !== 'string') return null
  const u = parse(input.trim())
  if (!u || u.protocol !== 'https:' || !u.hostname || u.username || u.password) return null
  return u.origin
}

/** Whether a URL may be handed to the system's default applications. */
function isExternal(url) {
  const u = parse(url)
  return !!u && ['https:', 'http:', 'mailto:'].includes(u.protocol)
}

/**
 * Decides where a URL opens: in the "window", in the default "browser", or
 * not at all ("block"). The picker and the connected server stay in the
 * window (signed file links open in the browser), other sites only during a
 * sign-in.
 */
function navigationTarget(url, { server, signingIn }) {
  if (isPicker(url) || url === 'about:blank') return 'window'
  const u = parse(url)
  if (!u) return 'block'
  if (server && u.origin === server) return u.pathname.startsWith('/api/files/') ? 'browser' : 'window'
  if (signingIn && u.protocol === 'https:') return 'window'
  return isExternal(url) ? 'browser' : 'block'
}

module.exports = { PICKER_SCHEME, PICKER_ORIGIN, SIGN_IN_FLOW_MS, originOf, isPicker, normalizeServer, isExternal, navigationTarget }
