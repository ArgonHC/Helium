import { describe, expect, it } from 'vitest'
import { DecryptError, TAG_LENGTH, TRAILER_LENGTH, decryptFrame, encryptFrame, importMediaKey } from './frame'
import { deriveWrappingKey, generateIdentity, importPublicKey, randomMediaKey, safetyCode, unwrapMediaKey, wrapMediaKey } from './keys'

async function ring(index: number, raw = randomMediaKey()) {
  const key = await importMediaKey(raw)
  return { key, ring: { get: (i: number) => (i === index ? key : undefined) } }
}

function frame(len: number): ArrayBuffer {
  const b = new Uint8Array(len)
  for (let i = 0; i < len; i++) b[i] = i & 0xff
  return b.buffer
}

describe('frame encryption', () => {
  it('round-trips audio frames and keeps the TOC byte readable', async () => {
    const { key, ring: keys } = await ring(3)
    const plain = frame(80)
    const enc = await encryptFrame(plain, key, 3, 'audio', false)
    const bytes = new Uint8Array(enc)
    expect(bytes.length).toBe(80 + TAG_LENGTH + TRAILER_LENGTH)
    expect(bytes[0]).toBe(0)
    expect(bytes[bytes.length - 1]).toBe(3)
    expect(new Uint8Array(await decryptFrame(enc, keys, 'audio', false))).toEqual(new Uint8Array(plain))
  })

  it('keeps 10 bytes of VP8 keyframes and 3 of delta frames in the clear', async () => {
    const { key, ring: keys } = await ring(1)
    const plain = new Uint8Array(frame(200))
    const kf = new Uint8Array(await encryptFrame(plain.buffer, key, 1, 'video', true))
    expect(kf.subarray(0, 10)).toEqual(plain.subarray(0, 10))
    expect(kf.subarray(10, 20)).not.toEqual(plain.subarray(10, 20))
    const delta = new Uint8Array(await encryptFrame(plain.buffer, key, 1, 'video', false))
    expect(delta.subarray(0, 3)).toEqual(plain.subarray(0, 3))
    expect(new Uint8Array(await decryptFrame(kf.buffer, keys, 'video', true))).toEqual(plain)
    expect(new Uint8Array(await decryptFrame(delta.buffer, keys, 'video', false))).toEqual(plain)
  })

  it('handles frames shorter than the clear header', async () => {
    const { key, ring: keys } = await ring(0)
    const plain = new Uint8Array([7, 8])
    const enc = await encryptFrame(plain.buffer, key, 0, 'video', true)
    expect(new Uint8Array(await decryptFrame(enc, keys, 'video', true))).toEqual(plain)
  })

  it('rejects tampering, unknown keys and short input', async () => {
    const { key, ring: keys } = await ring(2)
    const enc = new Uint8Array(await encryptFrame(frame(50), key, 2, 'audio', false))
    const tampered = enc.slice()
    tampered[0] ^= 1
    await expect(decryptFrame(tampered.buffer, keys, 'audio', false)).rejects.toMatchObject({ reason: 'auth' })
    const other = enc.slice()
    other[other.length - 1] = 9
    await expect(decryptFrame(other.buffer, keys, 'audio', false)).rejects.toMatchObject({ reason: 'no_key' })
    await expect(decryptFrame(new Uint8Array(5).buffer, keys, 'audio', false)).rejects.toBeInstanceOf(DecryptError)
    const wrong = await ring(2)
    await expect(decryptFrame(enc.buffer, wrong.ring, 'audio', false)).rejects.toMatchObject({ reason: 'auth' })
  })
})

describe('key agreement', () => {
  it('wraps a media key that only the intended member can unwrap', async () => {
    const alice = await generateIdentity()
    const bob = await generateIdentity()
    const eve = await generateIdentity()
    const ch = 'channel-1'
    const aliceToBob = await deriveWrappingKey(alice.privateKey, await importPublicKey(bob.publicRaw), ch, 'alice', 'bob')
    const bobFromAlice = await deriveWrappingKey(bob.privateKey, await importPublicKey(alice.publicRaw), ch, 'bob', 'alice')
    const media = randomMediaKey()
    const wrapped = await wrapMediaKey(aliceToBob, 7, media)
    expect(await unwrapMediaKey(bobFromAlice, wrapped)).toEqual(media)

    const eveKey = await deriveWrappingKey(eve.privateKey, await importPublicKey(alice.publicRaw), ch, 'bob', 'alice')
    await expect(unwrapMediaKey(eveKey, wrapped)).rejects.toThrow()
    // The key index is authenticated.
    await expect(unwrapMediaKey(bobFromAlice, { ...wrapped, index: 8 })).rejects.toThrow()
    // Keys are bound to the channel.
    const otherChannel = await deriveWrappingKey(bob.privateKey, await importPublicKey(alice.publicRaw), 'channel-2', 'bob', 'alice')
    await expect(unwrapMediaKey(otherChannel, wrapped)).rejects.toThrow()
  })

  it('rejects malformed public keys', async () => {
    await expect(importPublicKey('AAAA')).rejects.toThrow()
  })

  it('derives the same safety code for every member', async () => {
    const a = await generateIdentity()
    const b = await generateIdentity()
    const one = await safetyCode([
      { userId: 'a', publicRaw: a.publicRaw },
      { userId: 'b', publicRaw: b.publicRaw },
    ])
    const two = await safetyCode([
      { userId: 'b', publicRaw: b.publicRaw },
      { userId: 'a', publicRaw: a.publicRaw },
    ])
    expect(one).toBe(two)
    expect(one).toMatch(/^\d{5}( \d{5}){5}$/)
    const c = await generateIdentity()
    const swapped = await safetyCode([
      { userId: 'a', publicRaw: a.publicRaw },
      { userId: 'b', publicRaw: c.publicRaw },
    ])
    expect(swapped).not.toBe(one)
  })
})
