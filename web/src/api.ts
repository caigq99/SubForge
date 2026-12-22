export interface AuthStatus {
  authenticated: boolean
  csrfToken?: string
}

let csrfToken: string | undefined
let onUnauthorized: (() => void) | undefined

export function setUnauthorizedHandler(handler: () => void) {
  onUnauthorized = handler
}

export async function refreshSession(): Promise<AuthStatus> {
  const response = await fetch('/api/auth/session', { credentials: 'include' })
  if (!response.ok) throw new Error('无法检查登录状态')
  const status = (await response.json()) as AuthStatus
  csrfToken = status.csrfToken
  return status
}

export async function apiFetch(input: RequestInfo | URL, init: RequestInit = {}): Promise<Response> {
  const method = (init.method ?? 'GET').toUpperCase()
  const headers = new Headers(init.headers)
  if (['POST', 'PUT', 'PATCH', 'DELETE'].includes(method) && !String(input).includes('/api/auth/login') && csrfToken) {
    headers.set('X-CSRF-Token', csrfToken)
  }
  const response = await fetch(input, { ...init, headers, credentials: 'include' })
  if (response.status === 401 && !String(input).includes('/api/auth/login')) {
    csrfToken = undefined
    onUnauthorized?.()
  }
  return response
}
