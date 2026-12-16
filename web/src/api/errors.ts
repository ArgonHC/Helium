// RFC 9457 problem details returned by the server, as an Error subclass.

export interface Problem {
  type?: string
  title?: string
  status: number
  code: string
  detail?: string
  field?: string
  request_id?: string
  retry_after?: number
}

export class ApiError extends Error {
  readonly status: number
  readonly code: string
  readonly field?: string
  readonly detail?: string
  readonly requestId?: string
  readonly retryAfter?: number

  constructor(problem: Problem) {
    super(problem.detail || problem.title || problem.code)
    this.name = 'ApiError'
    this.status = problem.status
    this.code = problem.code
    this.field = problem.field
    this.detail = problem.detail
    this.requestId = problem.request_id
    this.retryAfter = problem.retry_after
  }
}

/** Error codes that mean the session is gone and the user must sign in again. */
export const SESSION_ENDED_CODES = new Set(['session_invalid', 'account_disabled', 'guest_expired', 'banned'])

export function isApiError(err: unknown, code?: string): err is ApiError {
  return err instanceof ApiError && (code === undefined || err.code === code)
}

/** Builds an ApiError from a non-2xx fetch response. */
export async function problemFromResponse(res: Response): Promise<ApiError> {
  let body: Partial<Problem> = {}
  const type = res.headers.get('Content-Type') ?? ''
  if (type.includes('json')) {
    try {
      body = (await res.json()) as Partial<Problem>
    } catch {
      body = {}
    }
  }
  const retryHeader = Number(res.headers.get('Retry-After'))
  return new ApiError({
    ...body,
    status: res.status,
    code: typeof body.code === 'string' && body.code ? body.code : codeForStatus(res.status),
    retry_after: body.retry_after ?? (Number.isFinite(retryHeader) && retryHeader > 0 ? retryHeader : undefined),
  })
}

/** Network failures (offline, DNS, TLS) are reported with this code. */
export function networkError(cause: unknown): ApiError {
  const err = new ApiError({ status: 0, code: 'network_error', detail: cause instanceof Error ? cause.message : String(cause) })
  return err
}

function codeForStatus(status: number): string {
  switch (status) {
    case 400:
      return 'bad_request'
    case 401:
      return 'unauthenticated'
    case 403:
      return 'forbidden'
    case 404:
      return 'not_found'
    case 409:
      return 'conflict'
    case 413:
      return 'file_too_large'
    case 429:
      return 'rate_limited'
    case 502:
    case 503:
    case 504:
      return 'server_unavailable'
    default:
      return status >= 500 ? 'server_error' : 'request_failed'
  }
}
