import { useEffect } from 'react'
import { Navigate } from 'react-router'

import { useAuth } from './AuthContext'

/**
 * /logout: clears the session, then goes to the join page.
 *
 * Logging out from a protected page directly does not work: navigate() runs as a low-priority
 * React transition while logout() updates auth state at once, so the protected page re-renders
 * logged out first and RequireAuth redirects to /login. This route is public, so the order of
 * the two updates no longer matters.
 */
export default function Logout() {
  const { logout } = useAuth()

  useEffect(() => {
    logout()
  }, [logout])

  return <Navigate to="/" replace />
}
