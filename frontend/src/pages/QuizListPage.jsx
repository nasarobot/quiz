import { useEffect, useState } from 'react'
import { Link } from 'react-router'

import { api } from '../api/client'
import ConfirmDialog from '../components/ConfirmDialog'

const dateFormat = new Intl.DateTimeFormat(undefined, { dateStyle: 'medium', timeStyle: 'short' })

/** GET /api/quizzes: the host's quizzes, most recently updated first, with Edit and Delete. */
export default function QuizListPage() {
  const [quizzes, setQuizzes] = useState(null) // null while loading
  const [loadError, setLoadError] = useState('')
  const [toDelete, setToDelete] = useState(null) // the quiz whose delete dialog is open
  const [deleting, setDeleting] = useState(false)
  const [deleteError, setDeleteError] = useState('')

  useEffect(() => {
    // If the page is left before the response arrives, ignore it instead of updating a page
    // that's gone. (React's StrictMode also mounts twice in development, which this handles.)
    let ignore = false
    api('/quizzes')
      .then((list) => !ignore && setQuizzes(list))
      .catch((err) => !ignore && setLoadError(err.message))
    return () => {
      ignore = true
    }
  }, [])

  async function confirmDelete() {
    setDeleting(true)
    setDeleteError('')
    try {
      await api(`/quizzes/${toDelete.id}`, { method: 'DELETE' })
      setQuizzes((list) => list.filter((q) => q.id !== toDelete.id))
      setToDelete(null)
    } catch (err) {
      // 404: already deleted (e.g. in another tab), so just drop it from the list.
      if (err.status === 404) {
        setQuizzes((list) => list.filter((q) => q.id !== toDelete.id))
        setToDelete(null)
      } else {
        setDeleteError(err.message)
      }
    } finally {
      setDeleting(false)
    }
  }

  return (
    <>
      <div className="flex items-center justify-between gap-4 mb-6">
        <h1 className="text-3xl font-bold">Your quizzes</h1>
        <Link to="/quizzes/new" className="btn btn-primary">
          New quiz
        </Link>
      </div>

      {loadError && (
        <div role="alert" className="alert alert-error alert-soft">
          <span>Could not load quizzes: {loadError}</span>
        </div>
      )}

      {!loadError && quizzes === null && (
        <div className="flex justify-center py-12">
          <span className="loading loading-spinner loading-lg" />
        </div>
      )}

      {quizzes?.length === 0 && (
        <div className="card bg-base-200">
          <div className="card-body items-center text-center">
            <p className="text-lg">No quizzes yet.</p>
            <Link to="/quizzes/new" className="btn btn-primary btn-sm mt-2">
              Create your first quiz
            </Link>
          </div>
        </div>
      )}

      {quizzes?.length > 0 && (
        <ul className="flex flex-col gap-3">
          {quizzes.map((quiz) => (
            <li key={quiz.id} className="card bg-base-200">
              <div className="card-body flex-row flex-wrap items-center gap-4 py-4">
                <div className="flex-1 min-w-48">
                  <Link to={`/quizzes/${quiz.id}/edit`} className="font-display text-lg font-semibold hover:underline">
                    {quiz.title}
                  </Link>
                  <div className="text-sm text-base-content/60 flex flex-wrap gap-x-4">
                    <span>
                      <span className="font-mono">{quiz.question_count}</span>{' '}
                      {quiz.question_count === 1 ? 'question' : 'questions'}
                    </span>
                    <span>
                      {quiz.session_count === 0 ? (
                        'Not played yet'
                      ) : (
                        <>
                          Played <span className="font-mono">{quiz.session_count}</span>×
                        </>
                      )}
                    </span>
                    <span>Updated {dateFormat.format(new Date(quiz.updated_at))}</span>
                  </div>
                </div>
                <div className="flex gap-2">
                  <Link to={`/quizzes/${quiz.id}/edit`} className="btn btn-sm">
                    Edit
                  </Link>
                  <button
                    className="btn btn-sm btn-ghost text-error"
                    onClick={() => {
                      setDeleteError('')
                      setToDelete(quiz)
                    }}
                  >
                    Delete
                  </button>
                </div>
              </div>
            </li>
          ))}
        </ul>
      )}

      <ConfirmDialog
        open={toDelete !== null}
        title="Delete quiz?"
        confirmLabel="Delete"
        busy={deleting}
        onConfirm={confirmDelete}
        onCancel={() => !deleting && setToDelete(null)}
      >
        <p>
          <strong>{toDelete?.title}</strong> and its questions will be deleted. Results of past
          sessions are kept.
        </p>
        {deleteError && <p className="text-error mt-2">{deleteError}</p>}
      </ConfirmDialog>
    </>
  )
}
