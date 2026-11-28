import { Link, useLocation } from 'react-router'

import { useAuth } from '../auth/AuthContext'
import AuthForm from '../components/AuthForm'

export default function LoginPage() {
  const { login } = useAuth()
  const location = useLocation()

  return (
    <AuthForm
      title="Log in"
      submitLabel="Log in"
      submit={login}
      footer={
        <>
          No account?{' '}
          {/* Pass the remembered destination along, so signing up returns there too. */}
          <Link to="/signup" state={location.state} className="link link-primary">
            Sign up
          </Link>
        </>
      }
    />
  )
}
