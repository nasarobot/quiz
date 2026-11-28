import { Link, useLocation } from 'react-router'

import { useAuth } from '../auth/AuthContext'
import AuthForm from '../components/AuthForm'

export default function SignupPage() {
  const { signup } = useAuth()
  const location = useLocation()

  return (
    <AuthForm
      title="Create account"
      submitLabel="Sign up"
      submit={signup}
      passwordHint="At least 8 characters."
      footer={
        <>
          Already have an account?{' '}
          <Link to="/login" state={location.state} className="link link-primary">
            Log in
          </Link>
        </>
      }
    />
  )
}
