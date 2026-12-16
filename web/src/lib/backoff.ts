// Exponential backoff with full jitter ("AWS style"): the n-th retry waits a
// random time between 0 and min(max, base * 2^n), but at least `min`.

export interface BackoffOptions {
  base: number
  max: number
  min?: number
  random?: () => number
}

export function backoffDelay(attempt: number, opts: BackoffOptions): number {
  const random = opts.random ?? Math.random
  const ceiling = Math.min(opts.max, opts.base * 2 ** Math.max(0, attempt))
  return Math.max(opts.min ?? 0, Math.round(random() * ceiling))
}
