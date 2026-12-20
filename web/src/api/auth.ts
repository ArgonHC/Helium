// /api/auth endpoints (sign-in, MFA, passkeys, registration).

import { beforeExternalNavigation } from '../native'
import { applySession, request } from './http'
import type { AuthConfig, InviteInfo, LoginResponse, PendingApprovalResponse, SessionResponse, Locale } from './types'
import { getAssertion, type JsonRequestOptions } from './webauthn'

export function getAuthConfig(): Promise<AuthConfig> {
  return request<AuthConfig>('/api/auth/config', { auth: false })
}

export async function login(loginName: string, password: string): Promise<LoginResponse> {
  const res = await request<LoginResponse>('/api/auth/login', {
    method: 'POST',
    auth: false,
    body: { login: loginName, password },
  })
  if (res.status === 'ok') applySession(res)
  return res
}

export async function verifyMfa(challenge: string, method: 'totp' | 'recovery_code', code: string): Promise<SessionResponse> {
  const res = await request<SessionResponse>('/api/auth/mfa/verify', {
    method: 'POST',
    auth: false,
    body: { challenge, method, code },
  })
  return applySession(res)
}

/** Completes an MFA challenge with a passkey. */
export async function verifyMfaPasskey(challenge: string, signal?: AbortSignal): Promise<SessionResponse> {
  const options = await request<JsonRequestOptions | { publicKey: JsonRequestOptions }>('/api/auth/mfa/passkey/begin', {
    method: 'POST',
    auth: false,
    body: { challenge },
  })
  const credential = await getAssertion(options, signal)
  const res = await request<SessionResponse>('/api/auth/mfa/passkey/finish', {
    method: 'POST',
    auth: false,
    body: { challenge, credential },
  })
  return applySession(res)
}

/** Passwordless sign-in with a discoverable passkey. */
export async function loginWithPasskey(signal?: AbortSignal): Promise<LoginResponse> {
  const begin = await request<{ ceremony_id: string; options: JsonRequestOptions | { publicKey: JsonRequestOptions } }>(
    '/api/auth/passkey/begin',
    { method: 'POST', auth: false, body: {} },
  )
  const credential = await getAssertion(begin.options, signal)
  const res = await request<LoginResponse>('/api/auth/passkey/finish', {
    method: 'POST',
    auth: false,
    body: { ceremony_id: begin.ceremony_id, credential },
  })
  if (res.status === 'ok') applySession(res)
  return res
}

export interface RegisterInput {
  username: string
  password: string
  email?: string
  display_name?: string
  invite_code?: string
  locale?: Locale
}

export async function register(input: RegisterInput): Promise<SessionResponse | PendingApprovalResponse> {
  const body: Record<string, unknown> = { username: input.username, password: input.password }
  if (input.email) body.email = input.email
  if (input.display_name) body.display_name = input.display_name
  if (input.invite_code) body.invite_code = input.invite_code
  if (input.locale) body.locale = input.locale
  const res = await request<SessionResponse | PendingApprovalResponse>('/api/auth/register', {
    method: 'POST',
    auth: false,
    body,
  })
  if (res.status === 'ok') applySession(res)
  return res
}

export function getInvite(code: string): Promise<InviteInfo> {
  return request<InviteInfo>(`/api/auth/invites/${encodeURIComponent(code)}`, { auth: false })
}

/** Starts the OIDC sign-in by navigating to the identity provider. */
export async function startOidc(): Promise<void> {
  await beforeExternalNavigation()
  window.location.assign('/api/auth/oidc/start')
}
