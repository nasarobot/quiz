// The one place the frontend talks to the REST API (docs/rest-api.md).
//
// - Adds the host token as "Authorization: Bearer <jwt>".
// - Turns error responses into ApiError, carrying the server's code, message and per-field errors.
// - On 401 unauthorized (missing/expired/invalid token) calls the handler AuthProvider registers,
//   which logs the host out (docs/rest-api.md → "On any 401, the frontend clears the token").

const TOKEN_KEY = 'quiz.token'

export function getToken() {
  return localStorage.getItem(TOKEN_KEY)
}

export function setToken(token) {
  localStorage.setItem(TOKEN_KEY, token)
}

export function clearToken() {
  localStorage.removeItem(TOKEN_KEY)
}

export class ApiError extends Error {
  /**
   * @param {number} status  HTTP status (0 when the server could not be reached)
   * @param {string} code    e.g. "validation_failed", "not_found"
   * @param {string} message human-readable message from the server
   * @param {Record<string, string>} fields per-field errors, e.g. {"questions[2].text": "..."}
   */
  constructor(status, code, message, fields = {}) {
    super(message)
    this.status = status
    this.code = code
    this.fields = fields
  }
}

let onUnauthorized = () => {}

/** Registers what to do when the server rejects the token (AuthProvider logs out). */
export function setUnauthorizedHandler(fn) {
  onUnauthorized = fn
}

/**
 * Calls the API. path is relative to /api, e.g. api('/quizzes') or
 * api('/quizzes', { method: 'POST', body: quiz }).
 * Resolves to the parsed JSON body (null for 204 No Content); rejects with ApiError.
 */
export async function api(path, { method = 'GET', body } = {}) {
  const headers = {}
  if (body !== undefined) headers['Content-Type'] = 'application/json'
  const token = getToken()
  if (token) headers.Authorization = `Bearer ${token}`

  let res
  try {
    res = await fetch(`/api${path}`, {
      method,
      headers,
      body: body === undefined ? undefined : JSON.stringify(body),
    })
  } catch {
    throw new ApiError(0, 'network', 'Cannot reach the server. Check your connection.')
  }

  if (res.status === 204) return null
  const data = await res.json().catch(() => null) // non-JSON body (e.g. a proxy error page)

  if (!res.ok) {
    const err = data?.error
    // "unauthorized" means the token is bad. Login's wrong-password error is a different code
    // (invalid_credentials) and must not trigger a logout.
    if (res.status === 401 && err?.code === 'unauthorized') onUnauthorized()
    throw new ApiError(
      res.status,
      err?.code ?? 'http_error',
      err?.message ?? `Request failed (HTTP ${res.status})`,
      err?.fields ?? {},
    )
  }
  return data
}
