// Shared helpers for the end-to-end tests.

import { createHmac } from 'node:crypto'
import { expect, type BrowserContext, type Page } from '@playwright/test'

export const PASSWORD = process.env.HELIUM_E2E_PASSWORD ?? 'Correct-Horse-Battery-9'
/** An administrator without a second factor (the suite enrolls TOTP). */
export const ADMIN = process.env.HELIUM_E2E_ADMIN ?? 'admin'
/** A regular member. */
export const MEMBER = process.env.HELIUM_E2E_MEMBER ?? 'bob'

function base32Decode(input: string): Buffer {
  const alphabet = 'ABCDEFGHIJKLMNOPQRSTUVWXYZ234567'
  const clean = input.replace(/[\s=]/g, '').toUpperCase()
  let bits = 0
  let value = 0
  const out: number[] = []
  for (const ch of clean) {
    const idx = alphabet.indexOf(ch)
    if (idx < 0) throw new Error(`invalid base32 character ${ch}`)
    value = (value << 5) | idx
    bits += 5
    if (bits >= 8) {
      bits -= 8
      out.push((value >>> bits) & 0xff)
    }
  }
  return Buffer.from(out)
}

/** RFC 6238 TOTP (SHA-1, 6 digits, 30 s). */
export function totp(secret: string, step: number): string {
  const counter = Buffer.alloc(8)
  counter.writeBigUInt64BE(BigInt(step))
  const mac = createHmac('sha1', base32Decode(secret)).update(counter).digest()
  const offset = mac[mac.length - 1] & 0x0f
  const code = (mac.readUInt32BE(offset) & 0x7fffffff) % 1_000_000
  return code.toString().padStart(6, '0')
}

const usedSteps = new Set<number>()

/** Returns a code for a time step that was not used yet (the server rejects replays). */
export async function freshTotp(secret: string): Promise<string> {
  for (;;) {
    const step = Math.floor(Date.now() / 30_000)
    // Avoid codes that expire while the form is being submitted.
    const remaining = 30_000 - (Date.now() % 30_000)
    if (!usedSteps.has(step) && remaining > 3_000) {
      usedSteps.add(step)
      return totp(secret, step)
    }
    await new Promise((r) => setTimeout(r, Math.min(remaining + 250, 30_000)))
  }
}

export async function submitPassword(page: Page, username: string): Promise<void> {
  await page.goto('/login')
  await page.getByLabel('User name or e-mail').fill(username)
  await page.getByLabel('Password', { exact: true }).fill(PASSWORD)
  await page.getByRole('button', { name: 'Sign in', exact: true }).click()
}

/** Signs in, answering the TOTP challenge when a secret is given. */
export async function signIn(page: Page, username: string, totpSecret?: string): Promise<void> {
  await submitPassword(page, username)
  if (totpSecret) {
    await expect(page.getByRole('heading', { name: 'Two-factor authentication' })).toBeVisible()
    await page.getByLabel('Code from your authenticator app').fill(await freshTotp(totpSecret))
    await page.getByRole('button', { name: 'Verify' }).click()
  }
  await expect(page.getByRole('navigation', { name: 'Channels and direct messages' })).toBeVisible()
}

/**
 * Instruments the pages of a context: records Content Security Policy
 * violations and every RTCPeerConnection, and taps everything the app sends
 * to an AudioContext destination into an AnalyserNode, so tests can check
 * what the user would actually hear.
 */
export async function instrument(context: BrowserContext): Promise<void> {
  await context.addInitScript(() => {
    const w = window as unknown as {
      __heliumPCs: RTCPeerConnection[]
      __heliumOutputs: AnalyserNode[]
      __heliumCsp: string[]
    }
    w.__heliumPCs = []
    w.__heliumOutputs = []
    w.__heliumCsp = []
    document.addEventListener('securitypolicyviolation', (e) => {
      w.__heliumCsp.push(`${e.effectiveDirective} blocked ${e.blockedURI || 'inline'}`)
    })
    const Native = window.RTCPeerConnection
    class Tracked extends Native {
      constructor(config?: RTCConfiguration) {
        super(config)
        w.__heliumPCs.push(this)
      }
    }
    window.RTCPeerConnection = Tracked

    const taps = new WeakMap<BaseAudioContext, AnalyserNode>()
    const connect = AudioNode.prototype.connect as (this: AudioNode, ...args: unknown[]) => unknown
    AudioNode.prototype.connect = function (this: AudioNode, ...args: unknown[]) {
      const dest = args[0]
      if (dest instanceof AudioDestinationNode) {
        let tap = taps.get(this.context)
        if (!tap) {
          tap = this.context.createAnalyser()
          tap.fftSize = 2048
          taps.set(this.context, tap)
          w.__heliumOutputs.push(tap)
        }
        connect.call(this, tap)
      }
      return connect.apply(this, args)
    } as typeof AudioNode.prototype.connect
  })
}

/** Number of audio RTP packets received over all peer connections. */
export function inboundAudioPackets(page: Page): Promise<number> {
  return page.evaluate(async () => {
    const pcs = (window as unknown as { __heliumPCs?: RTCPeerConnection[] }).__heliumPCs ?? []
    let packets = 0
    for (const pc of pcs) {
      if (pc.connectionState === 'closed') continue
      const stats = await pc.getStats()
      stats.forEach((s: { type: string; kind?: string; packetsReceived?: number }) => {
        if (s.type === 'inbound-rtp' && s.kind === 'audio') packets += s.packetsReceived ?? 0
      })
    }
    return packets
  })
}

/** Loudest RMS level (dBFS) of the app's audio output over about one second. */
export function outputLevelDb(page: Page): Promise<number> {
  return page.evaluate(async () => {
    const taps = (window as unknown as { __heliumOutputs?: AnalyserNode[] }).__heliumOutputs ?? []
    let peak = 0
    for (let i = 0; i < 20; i++) {
      for (const tap of taps) {
        const buf = new Float32Array(tap.fftSize)
        tap.getFloatTimeDomainData(buf)
        let sum = 0
        for (const v of buf) sum += v * v
        peak = Math.max(peak, Math.sqrt(sum / buf.length))
      }
      await new Promise((r) => setTimeout(r, 50))
    }
    return peak > 0 ? 20 * Math.log10(peak) : -Infinity
  })
}

/** Content Security Policy violations reported in the page so far. */
export function cspViolations(page: Page): Promise<string[]> {
  return page.evaluate(() => (window as unknown as { __heliumCsp?: string[] }).__heliumCsp ?? [])
}
