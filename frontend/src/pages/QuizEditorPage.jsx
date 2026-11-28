import { useEffect, useReducer, useRef, useState } from 'react'
import { Link, useNavigate, useParams } from 'react-router'

import { api } from '../api/client'
import FieldError from '../components/FieldError'
import QuestionCard from '../components/QuestionCard'
import { editorReducer, newQuizState, toQuizInput } from '../quiz/editorReducer'

// Actions that change which question/option sits at which index. Server errors are keyed by
// index ("questions[2].text"), so after one of these they'd point at the wrong field: clear them.
const RESHUFFLING_ACTIONS = new Set(['addQuestion', 'removeQuestion', 'moveQuestion', 'removeOption'])

/**
 * Create (/quizzes/new) or edit (/quizzes/:id/edit) a quiz. The whole quiz is saved at once with
 * one request (docs/rest-api.md → Quizzes); there is no autosave.
 */
export default function QuizEditorPage() {
  const { id } = useParams() // undefined on /quizzes/new
  const navigate = useNavigate()

  const [quiz, dispatch] = useReducer(editorReducer, undefined, newQuizState)
  const [loadStatus, setLoadStatus] = useState(id ? 'loading' : 'ready')
  const [errors, setErrors] = useState({})
  const [formError, setFormError] = useState('')
  const [saving, setSaving] = useState(false)
  const [justSaved, setJustSaved] = useState(false)

  // The ID of the quiz already in the editor. After creating a quiz the URL changes to its edit
  // page, which would trigger the load below; this skips fetching what we already have.
  // A ref is a value that survives re-renders but, unlike state, doesn't cause one when changed.
  const loadedId = useRef(null)

  // Load an existing quiz.
  useEffect(() => {
    if (!id || loadedId.current === id) return
    let ignore = false
    api(`/quizzes/${id}`)
      .then((saved) => {
        if (ignore) return
        loadedId.current = saved.id
        dispatch({ type: 'loaded', quiz: saved })
        setLoadStatus('ready')
      })
      .catch((err) => !ignore && setLoadStatus(err.status === 404 ? 'notFound' : 'error'))
    return () => {
      ignore = true
    }
  }, [id])

  // Warn before closing or reloading the tab with unsaved changes. Browsers show their own
  // generic message; the text can't be customised.
  useEffect(() => {
    if (!quiz.dirty) return
    const warn = (event) => event.preventDefault()
    window.addEventListener('beforeunload', warn)
    return () => window.removeEventListener('beforeunload', warn)
  }, [quiz.dirty])

  function edit(action) {
    if (RESHUFFLING_ACTIONS.has(action.type)) {
      setErrors({})
      setFormError('')
    }
    setJustSaved(false)
    dispatch(action)
  }

  async function save(event) {
    event.preventDefault()
    setSaving(true)
    setErrors({})
    setFormError('')
    try {
      const body = toQuizInput(quiz)
      const saved = id
        ? await api(`/quizzes/${id}`, { method: 'PUT', body })
        : await api('/quizzes', { method: 'POST', body })
      loadedId.current = saved.id
      dispatch({ type: 'loaded', quiz: saved })
      setJustSaved(true)
      if (!id) {
        // Now that the quiz exists, switch to its edit URL (replace: Back skips the "new" page).
        navigate(`/quizzes/${saved.id}/edit`, { replace: true })
      }
    } catch (err) {
      if (err.code === 'validation_failed') {
        setErrors(err.fields)
        setFormError('Some fields need fixing; they are marked below.')
      } else if (err.status === 404) {
        setLoadStatus('notFound') // deleted in the meantime (e.g. in another tab)
      } else {
        setFormError(err.message)
      }
    } finally {
      setSaving(false)
    }
  }

  if (loadStatus === 'loading') {
    return (
      <div className="flex justify-center py-12">
        <span className="loading loading-spinner loading-lg" />
      </div>
    )
  }

  if (loadStatus === 'notFound' || loadStatus === 'error') {
    return (
      <div role="alert" className="alert alert-error alert-soft">
        <span>{loadStatus === 'notFound' ? 'This quiz does not exist.' : 'Could not load the quiz.'}</span>
        <Link to="/quizzes" className="btn btn-sm">Back to quizzes</Link>
      </div>
    )
  }

  return (
    <form onSubmit={save} noValidate className="flex flex-col gap-4">
      <div className="flex items-center gap-3 flex-wrap">
        <Link to="/quizzes" className="btn btn-ghost btn-sm">← Quizzes</Link>
        <h1 className="text-2xl font-bold flex-1">{id ? 'Edit quiz' : 'New quiz'}</h1>
      </div>

      {formError && (
        <div role="alert" className="alert alert-error alert-soft">
          <span>{formError}</span>
        </div>
      )}

      <div>
        <input
          type="text"
          className={`input input-lg w-full font-display ${errors.title ? 'input-error' : ''}`}
          placeholder="Quiz title"
          aria-label="Quiz title"
          maxLength={200}
          value={quiz.title}
          onChange={(e) => edit({ type: 'setTitle', title: e.target.value })}
          autoFocus={!id}
        />
        <FieldError message={errors.title} />
      </div>

      {quiz.questions.map((question, index) => (
        <QuestionCard
          key={question.key}
          question={question}
          index={index}
          total={quiz.questions.length}
          errors={errors}
          dispatch={edit}
        />
      ))}
      <FieldError message={errors.questions} />

      <button type="button" className="btn btn-outline" onClick={() => edit({ type: 'addQuestion' })}>
        + Add question
      </button>

      {/* Stays visible at the bottom of the window while scrolling through long quizzes. */}
      <div className="sticky bottom-0 bg-base-100/90 backdrop-blur py-3 flex items-center justify-end gap-3 border-t border-base-300">
        <span className="text-sm text-base-content/60">
          {quiz.dirty ? 'Unsaved changes' : justSaved ? 'Saved' : ''}
        </span>
        <button type="submit" className="btn btn-primary" disabled={saving}>
          {saving && <span className="loading loading-spinner loading-sm" />}
          Save quiz
        </button>
      </div>
    </form>
  )
}
