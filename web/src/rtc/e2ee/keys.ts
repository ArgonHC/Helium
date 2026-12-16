// Key agreement for end-to-end encrypted voice channels: ephemeral ECDH
// P-256 key pairs, media key wrapping (ECDH → HKDF-SHA-256 → AES-GCM) and
// the safety code that members compare to detect injected keys.

import { base64ToBytes, bytesToBase64 } from '../../lib/base64'

const enc = new TextEncoder()

export interface Identity {
  privateKey: CryptoKey
  publicKey: CryptoKey
  /** Raw uncompressed public key, base64. */
  publicRaw: string
}

export async function generateIdentity(): Promise<Identity> {
  const pair = (await crypto.subtle.generateKey({ name: 'ECDH', namedCurve: 'P-256' }, false, ['deriveBits'])) as CryptoKeyPair
  const raw = new Uint8Array(await crypto.subtle.exportKey('raw', pair.publicKey))
  return { privateKey: pair.privateKey, publicKey: pair.publicKey, publicRaw: bytesToBase64(raw) }
}

export async function importPublicKey(rawBase64: string): Promise<CryptoKey> {
  const raw = base64ToBytes(rawBase64)
  if (raw.length !== 65 || raw[0] !== 4) throw new Error('invalid P-256 public key')
  return crypto.subtle.importKey('raw', raw, { name: 'ECDH', namedCurve: 'P-256' }, false, [])
}

/** Derives the pairwise AES-GCM wrapping key between two members. */
export async function deriveWrappingKey(
  privateKey: CryptoKey,
  peerPublic: CryptoKey,
  channelId: string,
  userA: string,
  userB: string,
): Promise<CryptoKey> {
  const shared = await crypto.subtle.deriveBits({ name: 'ECDH', public: peerPublic }, privateKey, 256)
  const ikm = await crypto.subtle.importKey('raw', shared, 'HKDF', false, ['deriveKey'])
  const [first, second] = [userA, userB].sort()
  return crypto.subtle.deriveKey(
    {
      name: 'HKDF',
      hash: 'SHA-256',
      salt: enc.encode(`helium-e2ee:${channelId}`),
      info: enc.encode(`helium-e2ee-wrap:${first}:${second}`),
    },
    ikm,
    { name: 'AES-GCM', length: 256 },
    false,
    ['encrypt', 'decrypt'],
  )
}

export interface WrappedKey {
  index: number
  iv: string
  ct: string
}

export async function wrapMediaKey(wrappingKey: CryptoKey, index: number, raw: Uint8Array<ArrayBuffer>): Promise<WrappedKey> {
  const iv = new Uint8Array(12)
  crypto.getRandomValues(iv)
  const ct = new Uint8Array(
    await crypto.subtle.encrypt({ name: 'AES-GCM', iv, additionalData: enc.encode(`key:${index}`) }, wrappingKey, raw),
  )
  return { index, iv: bytesToBase64(iv), ct: bytesToBase64(ct) }
}

export async function unwrapMediaKey(wrappingKey: CryptoKey, wrapped: WrappedKey): Promise<Uint8Array<ArrayBuffer>> {
  const plain = await crypto.subtle.decrypt(
    { name: 'AES-GCM', iv: base64ToBytes(wrapped.iv), additionalData: enc.encode(`key:${wrapped.index}`) },
    wrappingKey,
    base64ToBytes(wrapped.ct),
  )
  if (plain.byteLength !== 32) throw new Error('invalid media key length')
  return new Uint8Array(plain)
}

export function randomMediaKey(): Uint8Array<ArrayBuffer> {
  const key = new Uint8Array(32)
  crypto.getRandomValues(key)
  return key
}

/**
 * Safety code over all members' public keys: six groups of five digits.
 * Everyone in the channel sees the same code unless the server injected or
 * replaced a key.
 */
export async function safetyCode(members: { userId: string; publicRaw: string }[]): Promise<string> {
  const lines = members
    .map((m) => `${m.userId}:${m.publicRaw}`)
    .sort()
    .join('\n')
  const digest = new Uint8Array(await crypto.subtle.digest('SHA-256', enc.encode(lines)))
  const groups: string[] = []
  for (let g = 0; g < 6; g++) {
    let n = 0
    for (let i = 0; i < 5; i++) n = n * 256 + digest[g * 5 + i]
    groups.push(String(n % 100000).padStart(5, '0'))
  }
  return groups.join(' ')
}
