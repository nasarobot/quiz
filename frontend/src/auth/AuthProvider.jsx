import { useCallback, useEffect, useMemo, useState } from 'react'

import { api, clearToken, getToken, setToken, setUnauthorizedHandler } from '../api/client'
import { AuthContext } from './AuthContext'

/**
 * Asks the server who the stored token belongs to. Resolves to the new auth state, or null after
 * a 401 (the unauthorized handler has already logged out).
 */
async function checkToken() {
  try {
    const user = await api('/auth/me')
    return { status: 'authenticated', user }
  } catch (err) {
    return err.status === 401 ? null : { status: 'error', user: null }
  }
}

/**
 * Holds who is logged in. On page load, a stored token is checked with GET /api/auth/me
 * (docs/rest-api.md); until that answers, status is 'loading'.
 *
 * 'error' means the check could not complete for a reason other than a bad token (e.g. the
 * backend is down). The token is kept, so a retry can succeed without logging in again.
 */
export default function AuthProvider({ children }) {
  const [state, setState] = useState(() =>
    getToken() ? { status: 'loading', user: null } : { status: 'anonymous', user: null },
  )

  const logout = useCallback(() => {
    clearToken()
    setState({ status: 'anonymous', user: null })
  }, [])

  // Any request rejected with 401 unauthorized logs the host out; RequireAuth then shows login.
  useEffect(() => {
    setUnauthorizedHandler(logout)
  }, [logout])

  // On page load, check a stored token. The initial state is already 'loading' in that case.
  // checkToken resolves to the new state (or null), which is applied once the answer arrives.
  useEffect(() => {
    if (getToken()) checkToken().then((next) => next && setState(next))
  }, [])

  // The Retry button on the "could not reach the server" screen.
  const retry = useCallback(() => {
    setState({ status: 'loading', user: null })
    checkToken().then((next) => next && setState(next))
  }, [])

  const authenticate = useCallback(async (path, email, password) => {
    const { token, user } = await api(path, { method: 'POST', body: { email, password } })
    setToken(token)
    setState({ status: 'authenticated', user })
  }, [])

  // useMemo keeps the same object between renders unless state changes, so components that
  // use the context don't re-render for no reason.
  const value = useMemo(
    () => ({
      ...state,
      login: (email, password) => authenticate('/auth/login', email, password),
      signup: (email, password) => authenticate('/auth/signup', email, password),
      logout,
      retry,
    }),
    [state, authenticate, logout, retry],
  )

  return <AuthContext.Provider value={value}>{children}</AuthContext.Provider>
}
