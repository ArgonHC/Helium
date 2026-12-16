import { describe, expect, it } from 'vitest'
import { bytesToBase64Url } from '../lib/base64'
import { credentialToJSON, toCreationOptions, toRequestOptions } from './webauthn'

const b64 = (s: string) => bytesToBase64Url(new TextEncoder().encode(s))

describe('WebAuthn option conversion', () => {
  it('decodes request options (with the publicKey envelope)', () => {
    const opts = toRequestOptions({
      publicKey: { challenge: b64('challenge'), rpId: 'example.com', allowCredentials: [{ type: 'public-key', id: b64('cred') }], userVerification: 'preferred' },
    })
    expect(new TextDecoder().decode(opts.challenge as Uint8Array)).toBe('challenge')
    expect(new TextDecoder().decode(opts.allowCredentials?.[0].id as Uint8Array)).toBe('cred')
    expect(opts.rpId).toBe('example.com')
  })

  it('decodes creation options', () => {
    const opts = toCreationOptions({
      challenge: b64('c'),
      rp: { id: 'example.com', name: 'Helium' },
      user: { id: b64('user-1'), name: 'alice', displayName: 'Alice' },
      pubKeyCredParams: [{ type: 'public-key', alg: -7 }],
      excludeCredentials: [{ type: 'public-key', id: b64('old') }],
    })
    expect(new TextDecoder().decode(opts.user.id as Uint8Array)).toBe('user-1')
    expect(opts.excludeCredentials).toHaveLength(1)
  })
})

describe('credentialToJSON', () => {
  const buf = (s: string) => new TextEncoder().encode(s).buffer

  it('serialises assertions', () => {
    const cred = {
      id: 'abc',
      rawId: buf('raw'),
      type: 'public-key',
      authenticatorAttachment: 'platform',
      getClientExtensionResults: () => ({}),
      response: { clientDataJSON: buf('cd'), authenticatorData: buf('ad'), signature: buf('sig'), userHandle: buf('uh') },
    } as unknown as PublicKeyCredential
    expect(credentialToJSON(cred)).toEqual({
      id: 'abc',
      rawId: b64('raw'),
      type: 'public-key',
      authenticatorAttachment: 'platform',
      clientExtensionResults: {},
      response: { clientDataJSON: b64('cd'), authenticatorData: b64('ad'), signature: b64('sig'), userHandle: b64('uh') },
    })
  })

  it('serialises attestations with transports', () => {
    const cred = {
      id: 'abc',
      rawId: buf('raw'),
      type: 'public-key',
      authenticatorAttachment: null,
      getClientExtensionResults: () => ({ credProps: { rk: true } }),
      response: { clientDataJSON: buf('cd'), attestationObject: buf('ao'), getTransports: () => ['internal'] },
    } as unknown as PublicKeyCredential
    const out = credentialToJSON(cred) as { response: Record<string, unknown>; authenticatorAttachment?: string }
    expect(out.response).toEqual({ clientDataJSON: b64('cd'), attestationObject: b64('ao'), transports: ['internal'] })
    expect(out.authenticatorAttachment).toBeUndefined()
  })
})
