import { Link, Outlet } from 'react-router'

import { useAuth } from '../auth/AuthContext'

/** Top bar for logged-in pages, with the page itself rendered below (<Outlet />). */
export default function Layout() {
  const { user } = useAuth()

  return (
    <div className="min-h-screen">
      <header className="navbar bg-base-200 px-4 shadow">
        <div className="flex-1">
          <Link to="/quizzes" className="font-display text-xl font-bold">
            Quiz
          </Link>
        </div>
        <div className="flex items-center gap-3">
          <span className="text-sm text-base-content/70 hidden sm:inline">{user?.email}</span>
          {/* /logout clears the session and lands on the join page (see auth/Logout.jsx). */}
          <Link to="/logout" className="btn btn-ghost btn-sm">
            Log out
          </Link>
        </div>
      </header>
      <main className="max-w-4xl mx-auto p-4 sm:p-6">
        <Outlet />
      </main>
    </div>
  )
}
