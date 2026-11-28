import { Navigate, Outlet, useLocation } from 'react-router'

import { useAuth } from './AuthContext'

/**
 * Route guard: renders the nested routes (<Outlet />) only for a logged-in host. Otherwise sends
 * them to /login, remembering where they were going so login can send them back.
 */
export default function RequireAuth() {
  const { status, retry, logout } = useAuth()
  const location = useLocation()

  if (status === 'loading') {
    return (
      <div className="min-h-screen grid place-items-center">
        <span className="loading loading-spinner loading-lg" />
      </div>
    )
  }

  if (status === 'error') {
    return (
      <div className="min-h-screen grid place-items-center p-6">
        <div role="alert" className="alert alert-error max-w-md">
          <span>Could not reach the server.</span>
          <div className="flex gap-2">
            <button className="btn btn-sm" onClick={retry}>Retry</button>
            <button className="btn btn-sm btn-ghost" onClick={logout}>Log out</button>
          </div>
        </div>
      </div>
    )
  }

  if (status === 'anonymous') {
    return <Navigate to="/login" replace state={{ from: location.pathname }} />
  }

  return <Outlet />
}
