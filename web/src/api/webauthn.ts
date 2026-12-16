// Conversion between the server's JSON WebAuthn options (go-webauthn,
// base64url-encoded binary fields) and the browser's credential API.

import { base64UrlToBytes, bytesToBase64Url } from '../lib/base64'

interface JsonDescriptor {
  type: PublicKeyCredentialType
  id: string
  transports?: AuthenticatorTransport[]
}

export interface JsonRequestOptions {
  challenge: string
  timeout?: number
  rpId?: string
  allowCredentials?: JsonDescriptor[]
  userVerification?: UserVerificationRequirement
  extensions?: AuthenticationExtensionsClientInputs
}

export interface JsonCreationOptions {
  challenge: string
  rp: PublicKeyCredentialRpEntity
  user: { id: string; name: string; displayName: string }
  pubKeyCredParams: PublicKeyCredentialParameters[]
  timeout?: number
  excludeCredentials?: JsonDescriptor[]
  authenticatorSelection?: AuthenticatorSelectionCriteria
  attestation?: AttestationConveyancePreference
  extensions?: AuthenticationExtensionsClientInputs
}

/** Unwraps `{publicKey: …}` envelopes that go-webauthn produces. */
function unwrap<T>(options: T | { publicKey: T }): T {
  if (options && typeof options === 'object' && 'publicKey' in options) {
    return (options as { publicKey: T }).publicKey
  }
  return options as T
}

function descriptor(d: JsonDescriptor): PublicKeyCredentialDescriptor {
  return { type: d.type, id: base64UrlToBytes(d.id), transports: d.transports }
}

export function toRequestOptions(input: JsonRequestOptions | { publicKey: JsonRequestOptions }): PublicKeyCredentialRequestOptions {
  const o = unwrap(input)
  return {
    challenge: base64UrlToBytes(o.challenge),
    timeout: o.timeout,
    rpId: o.rpId,
    allowCredentials: o.allowCredentials?.map(descriptor),
    userVerification: o.userVerification,
    extensions: o.extensions,
  }
}

export function toCreationOptions(input: JsonCreationOptions | { publicKey: JsonCreationOptions }): PublicKeyCredentialCreationOptions {
  const o = unwrap(input)
  return {
    challenge: base64UrlToBytes(o.challenge),
    rp: o.rp,
    user: { id: base64UrlToBytes(o.user.id), name: o.user.name, displayName: o.user.displayName },
    pubKeyCredParams: o.pubKeyCredParams,
    timeout: o.timeout,
    excludeCredentials: o.excludeCredentials?.map(descriptor),
    authenticatorSelection: o.authenticatorSelection,
    attestation: o.attestation,
    extensions: o.extensions,
  }
}

/** Serialises a credential into the JSON shape go-webauthn parses. */
export function credentialToJSON(cred: PublicKeyCredential): Record<string, unknown> {
  const base = {
    id: cred.id,
    rawId: bytesToBase64Url(cred.rawId),
    type: cred.type,
    authenticatorAttachment: cred.authenticatorAttachment ?? undefined,
    clientExtensionResults: cred.getClientExtensionResults(),
  }
  const response = cred.response
  if ('attestationObject' in response) {
    const att = response as AuthenticatorAttestationResponse
    return {
      ...base,
      response: {
        clientDataJSON: bytesToBase64Url(att.clientDataJSON),
        attestationObject: bytesToBase64Url(att.attestationObject),
        transports: typeof att.getTransports === 'function' ? att.getTransports() : [],
      },
    }
  }
  const assertion = response as AuthenticatorAssertionResponse
  return {
    ...base,
    response: {
      clientDataJSON: bytesToBase64Url(assertion.clientDataJSON),
      authenticatorData: bytesToBase64Url(assertion.authenticatorData),
      signature: bytesToBase64Url(assertion.signature),
      userHandle: assertion.userHandle ? bytesToBase64Url(assertion.userHandle) : undefined,
    },
  }
}

export function passkeysSupported(): boolean {
  return typeof window !== 'undefined' && typeof window.PublicKeyCredential === 'function' && !!navigator.credentials
}

/** Runs navigator.credentials.get and returns the JSON assertion. */
export async function getAssertion(
  options: JsonRequestOptions | { publicKey: JsonRequestOptions },
  signal?: AbortSignal,
): Promise<Record<string, unknown>> {
  const cred = await navigator.credentials.get({ publicKey: toRequestOptions(options), signal })
  if (!cred) throw new DOMException('no credential returned', 'NotAllowedError')
  return credentialToJSON(cred as PublicKeyCredential)
}

/** Runs navigator.credentials.create and returns the JSON attestation. */
export async function createCredential(
  options: JsonCreationOptions | { publicKey: JsonCreationOptions },
  signal?: AbortSignal,
): Promise<Record<string, unknown>> {
  const cred = await navigator.credentials.create({ publicKey: toCreationOptions(options), signal })
  if (!cred) throw new DOMException('no credential returned', 'NotAllowedError')
  return credentialToJSON(cred as PublicKeyCredential)
}
