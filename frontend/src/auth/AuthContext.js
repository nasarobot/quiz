import { createContext, useContext } from 'react'

// Shared login state, provided by <AuthProvider> (AuthProvider.jsx) at the top of the app.
// Kept in its own file so AuthProvider.jsx exports only a component (needed for Vite's fast
// refresh to keep state while editing).
export const AuthContext = createContext(null)

/**
 * Returns { status, user, login, signup, logout, retry }.
 * status: 'loading' | 'authenticated' | 'anonymous' | 'error'
 */
export function useAuth() {
  const auth = useContext(AuthContext)
  if (!auth) throw new Error('useAuth must be used inside <AuthProvider>')
  return auth
}
