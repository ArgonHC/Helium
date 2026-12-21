// Domain and HTTPS certificate of the server (/api/admin/domain,
// administrators only). The server manages the certificates and hands them
// to Caddy; a domain change restarts the server.

import { request } from './http'
import type { ISODate } from './types'

export type CertificateSource = 'letsencrypt' | 'self_signed' | 'custom'

export interface CertificateInfo {
  domain: string
  /** current: in use; previous: the domain before the last change (redirects); prepared: for a domain change. */
  role: 'current' | 'previous' | 'prepared'
  source: CertificateSource
  issuer: string
  names: string[]
  not_before: ISODate
  not_after: ISODate
  /** Browsers accept it without a warning. */
  trusted: boolean
  fingerprint_sha256: string
  /** The certificate (without key), to trust a self-signed one on devices. */
  certificate_pem: string
  created_at: ISODate
}

export interface CertificateProblem {
  code: string
  /** English text of the certificate authority. */
  detail?: string
}

export interface CertificateWarning {
  code: 'dns_mismatch' | 'untrusted' | 'expires_soon' | string
  values?: string[]
}

export type JobStep = 'dns' | 'proxy' | 'account' | 'challenge' | 'finalize'

export interface CertificateJob {
  id: string
  domain: string
  source: CertificateSource
  state: 'running' | 'succeeded' | 'failed'
  step?: JobStep
  error?: CertificateProblem
  warnings?: CertificateWarning[]
  certificate?: CertificateInfo
  started_at: ISODate
  finished_at?: ISODate
}

export interface RenewalState {
  last_attempt?: ISODate
  last_success?: ISODate
  last_error?: CertificateProblem
  failures: number
  next_attempt?: ISODate
}

export interface DomainStatus {
  domain: string
  public_url: string
  previous_domain?: string
  public_ip: string
  /** Source used and renewed for the current domain. */
  mode: CertificateSource
  acme_directory: string
  /** Not Let's Encrypt's production CA: its certificates are not trusted. */
  acme_test_ca: boolean
  certificates: CertificateInfo[]
  renewal?: RenewalState
  job?: CertificateJob
}

export interface DomainImpact {
  passkeys: number
  passkey_users: number
  federation_peers: number
  webhooks: number
  push_devices: number
}

export interface DomainOverview {
  status: DomainStatus
  /** HELIUM_DOMAIN in .env. */
  env_domain: string
  impact: DomainImpact
  /** Single sign-on is configured (its redirect URL changes). */
  oidc: boolean
}

export function getDomain(): Promise<DomainOverview> {
  return request<DomainOverview>('/api/admin/domain')
}

export interface CertificateRequest {
  domain: string
  source: CertificateSource
  certificate?: string
  private_key?: string
}

/** Let's Encrypt answers with a running job (poll getDomain), the others finish at once. */
export function issueCertificate(input: CertificateRequest): Promise<CertificateJob> {
  return request<CertificateJob>('/api/admin/domain/certificates', { method: 'POST', body: { ...input } })
}

export function deleteCertificate(domain: string): Promise<void> {
  return request(`/api/admin/domain/certificates/${encodeURIComponent(domain)}`, { method: 'DELETE' })
}

export interface SwitchResult {
  domain: string
  public_url: string
  restarting: boolean
}

/** Makes domain the server's domain; the server restarts. */
export function switchDomain(domain: string): Promise<SwitchResult> {
  return request<SwitchResult>('/api/admin/domain/switch', { method: 'POST', body: { domain } })
}
