// End-to-end encryption of encoded media frames (WebRTC Encoded Transform).
//
// Frame layout after encryption:
//
//   | clear header | AES-256-GCM ciphertext + 16 byte tag | IV (12) | key index (1) |
//
// The clear header stays readable for the SFU: one byte for Opus (TOC) and
// the VP8 payload header (10 bytes on keyframes, 3 otherwise), which the SFU
// needs for keyframe detection when switching simulcast layers. The header is
// authenticated as additional data. Only VP8 is used in E2EE channels.

export const IV_LENGTH = 12
export const TRAILER_LENGTH = IV_LENGTH + 1
export const TAG_LENGTH = 16

export type MediaKind = 'audio' | 'video'

/** Number of leading bytes left unencrypted. */
export function clearHeaderLength(kind: MediaKind, keyframe: boolean): number {
  if (kind === 'audio') return 1
  return keyframe ? 10 : 3
}

export interface KeyRing {
  get(index: number): CryptoKey | undefined
}

/** Encrypts `data` with `key`; returns the framed payload. */
export async function encryptFrame(
  data: ArrayBuffer,
  key: CryptoKey,
  keyIndex: number,
  kind: MediaKind,
  keyframe: boolean,
): Promise<ArrayBuffer> {
  const bytes = new Uint8Array(data)
  const headerLen = Math.min(clearHeaderLength(kind, keyframe), bytes.length)
  const header = bytes.subarray(0, headerLen)
  const iv = new Uint8Array(IV_LENGTH)
  crypto.getRandomValues(iv)
  const ciphertext = new Uint8Array(
    await crypto.subtle.encrypt(
      { name: 'AES-GCM', iv, additionalData: header, tagLength: TAG_LENGTH * 8 },
      key,
      bytes.subarray(headerLen),
    ),
  )
  const out = new Uint8Array(headerLen + ciphertext.length + TRAILER_LENGTH)
  out.set(header, 0)
  out.set(ciphertext, headerLen)
  out.set(iv, headerLen + ciphertext.length)
  out[out.length - 1] = keyIndex & 0xff
  return out.buffer
}

export class DecryptError extends Error {
  readonly reason: 'short' | 'no_key' | 'auth'

  constructor(reason: 'short' | 'no_key' | 'auth') {
    super(`e2ee decrypt failed: ${reason}`)
    this.reason = reason
  }
}

/** Decrypts a framed payload produced by encryptFrame. */
export async function decryptFrame(data: ArrayBuffer, keys: KeyRing, kind: MediaKind, keyframe: boolean): Promise<ArrayBuffer> {
  const bytes = new Uint8Array(data)
  if (bytes.length < TAG_LENGTH + TRAILER_LENGTH) throw new DecryptError('short')
  // Frames shorter than the clear header were sent entirely in the clear
  // part (followed by the tag of an empty ciphertext).
  const headerLen = Math.min(clearHeaderLength(kind, keyframe), bytes.length - TAG_LENGTH - TRAILER_LENGTH)
  const keyIndex = bytes[bytes.length - 1]
  const key = keys.get(keyIndex)
  if (!key) throw new DecryptError('no_key')
  const iv = bytes.subarray(bytes.length - TRAILER_LENGTH, bytes.length - 1)
  const header = bytes.subarray(0, headerLen)
  const ciphertext = bytes.subarray(headerLen, bytes.length - TRAILER_LENGTH)
  let plain: ArrayBuffer
  try {
    plain = await crypto.subtle.decrypt(
      { name: 'AES-GCM', iv, additionalData: header, tagLength: TAG_LENGTH * 8 },
      key,
      ciphertext,
    )
  } catch {
    throw new DecryptError('auth')
  }
  const out = new Uint8Array(headerLen + plain.byteLength)
  out.set(header, 0)
  out.set(new Uint8Array(plain), headerLen)
  return out.buffer
}

/** Imports a raw 256-bit media key for frame encryption. */
export function importMediaKey(raw: ArrayBuffer | Uint8Array<ArrayBuffer>): Promise<CryptoKey> {
  return crypto.subtle.importKey('raw', raw, { name: 'AES-GCM', length: 256 }, false, ['encrypt', 'decrypt'])
}
