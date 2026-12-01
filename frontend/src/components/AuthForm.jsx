import { useState } from 'react'
import { Link, Navigate, useLocation, useNavigate } from 'react-router'

import { useAuth } from '../auth/AuthContext'
import FieldError from './FieldError'

/**
 * The email + password form shared by the login and signup pages.
 * submit(email, password) is auth.login or auth.signup.
 */
export default function AuthForm({ title, submitLabel, submit, passwordHint, footer }) {
  const { status } = useAuth()
  const navigate = useNavigate()
  const location = useLocation()

  const [email, setEmail] = useState('')
  const [password, setPassword] = useState('')
  const [fieldErrors, setFieldErrors] = useState({})
  const [formError, setFormError] = useState('')
  const [submitting, setSubmitting] = useState(false)

  // Where RequireAuth was sending the host before redirecting here.
  const destination = location.state?.from ?? '/quizzes'

  if (status === 'authenticated') {
    return <Navigate to={destination} replace />
  }

  async function handleSubmit(event) {
    event.preventDefault() // stop the browser's own form submission (a full page reload)
    setSubmitting(true)
    setFieldErrors({})
    setFormError('')
    try {
      await submit(email, password)
      navigate(destination, { replace: true })
    } catch (err) {
      if (err.code === 'validation_failed') setFieldErrors(err.fields)
      else setFormError(err.message)
      setSubmitting(false)
    }
  }

  return (
    <main className="min-h-screen grid place-items-center p-6">
      <form onSubmit={handleSubmit} className="card bg-base-200 w-full max-w-sm shadow-xl" noValidate>
        <div className="card-body">
          <h1 className="text-3xl font-bold mb-2">{title}</h1>

          {formError && (
            <div role="alert" className="alert alert-error alert-soft">
              <span>{formError}</span>
            </div>
          )}

          <fieldset className="fieldset">
            <legend className="fieldset-legend">Email</legend>
            <input
              type="email"
              className={`input w-full ${fieldErrors.email ? 'input-error' : ''}`}
              value={email}
              onChange={(e) => setEmail(e.target.value)}
              autoComplete="email"
              autoFocus
              required
            />
            <FieldError message={fieldErrors.email} />
          </fieldset>

          <fieldset className="fieldset">
            <legend className="fieldset-legend">Password</legend>
            <input
              type="password"
              className={`input w-full ${fieldErrors.password ? 'input-error' : ''}`}
              value={password}
              onChange={(e) => setPassword(e.target.value)}
              autoComplete={submitLabel === 'Sign up' ? 'new-password' : 'current-password'}
              required
            />
            {passwordHint && !fieldErrors.password && (
              <p className="text-base-content/60 text-sm mt-1">{passwordHint}</p>
            )}
            <FieldError message={fieldErrors.password} />
          </fieldset>

          <button type="submit" className="btn btn-primary mt-4" disabled={submitting}>
            {submitting && <span className="loading loading-spinner loading-sm" />}
            {submitLabel}
          </button>

          <p className="text-sm text-center mt-2">{footer}</p>
          <Link to="/" className="text-sm text-center text-base-content/60 hover:underline">
            ← Join a game instead
          </Link>
        </div>
      </form>
    </main>
  )
}
