import { Link } from 'react-router'

import { useAuth } from '../auth/AuthContext'

/**
 * Slim top bar for the public join page. Hosts are the minority here, so their link is small:
 * "Log in" when logged out, "My quizzes" when logged in, and nothing while the login check is
 * still running (so the button doesn't flicker from one to the other).
 */
export default function PublicHeader() {
  const { status } = useAuth()

  return (
    <header className="navbar px-4">
      <div className="flex-1">
        <Link to="/" className="font-display text-xl font-bold">
          Quiz
        </Link>
      </div>
      {status === 'authenticated' && (
        <Link to="/quizzes" className="btn btn-ghost btn-sm">
          My quizzes
        </Link>
      )}
      {(status === 'anonymous' || status === 'error') && (
        <Link to="/login" className="btn btn-outline btn-sm">
          Log in
        </Link>
      )}
    </header>
  )
}
