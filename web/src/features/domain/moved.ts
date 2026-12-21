// After a domain change the old address keeps working for a while; the
// server then reports the new address (auth config "moved_to") and the app
// continues there on the same path.

/** The address to continue at, or null when movedTo is not usable. */
export function movedTarget(movedTo: string | null | undefined, here: { origin: string; pathname: string; search: string; hash: string }): string | null {
  if (!movedTo) return null
  let target: URL
  try {
    target = new URL(movedTo)
  } catch {
    return null
  }
  if (target.protocol !== 'https:' || target.origin === here.origin) return null
  return target.origin + here.pathname + here.search + here.hash
}
