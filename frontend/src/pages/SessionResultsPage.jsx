import { useEffect, useState } from 'react'
import { Link, useParams } from 'react-router'

import { api } from '../api/client'
import ConfirmDialog from '../components/ConfirmDialog'
import { Leaderboard } from '../components/live/LiveParts'

const dateFormat = new Intl.DateTimeFormat(undefined, { dateStyle: 'medium', timeStyle: 'short' })

/**
 * How a question's stored status reads on the results page (docs/states.md). `active` in an
 * ended session means the server stopped while the question was open: it was never scored.
 */
function questionBadge(question, sessionEnded) {
  switch (question.status) {
    case 'completed':
      return null
    case 'invalidated':
      return <span className="badge badge-warning">Invalidated, not scored</span>
    case 'active':
      return sessionEnded ? <span className="badge badge-error">Interrupted, not scored</span> : <span className="badge badge-info">Open now</span>
    default:
      return <span className="badge badge-ghost">Not played</span>
  }
}

/**
 * /sessions/:id: a session's results (GET /api/sessions/{id}), with Invalidate for each completed
 * question of an ended session (POST …/invalidate), which recalculates every score.
 */
export default function SessionResultsPage() {
  const { id } = useParams()
  const [detail, setDetail] = useState(null) // null while loading
  const [loadError, setLoadError] = useState(null) // ApiError
  const [toInvalidate, setToInvalidate] = useState(null) // the question whose dialog is open
  const [invalidating, setInvalidating] = useState(false)
  const [invalidateError, setInvalidateError] = useState('')

  useEffect(() => {
    let ignore = false // see QuizListPage: ignore a response that arrives after leaving the page
    api(`/sessions/${id}`)
      .then((d) => !ignore && setDetail(d))
      .catch((err) => !ignore && setLoadError(err))
    return () => {
      ignore = true
    }
  }, [id])

  async function confirmInvalidate() {
    setInvalidating(true)
    setInvalidateError('')
    try {
      // The response is the whole updated session: new question statuses and recalculated scores.
      setDetail(await api(`/sessions/${id}/questions/${toInvalidate.id}/invalidate`, { method: 'POST' }))
      setToInvalidate(null)
    } catch (err) {
      setInvalidateError(err.message)
    } finally {
      setInvalidating(false)
    }
  }

  if (loadError) {
    return (
      <div className="space-y-4">
        <div role="alert" className="alert alert-error alert-soft">
          <span>{loadError.status === 404 ? 'There is no such session.' : `Could not load the session: ${loadError.message}`}</span>
        </div>
        <Link to="/quizzes" className="btn">
          Back to quizzes
        </Link>
      </div>
    )
  }
  if (detail === null) {
    return (
      <div className="flex justify-center py-12">
        <span className="loading loading-spinner loading-lg" />
      </div>
    )
  }

  const ended = detail.status === 'ended'

  return (
    <div className="space-y-8">
      <header className="flex flex-wrap items-start justify-between gap-4">
        <div>
          <Link to="/quizzes" className="text-sm text-base-content/60 hover:underline">
            ← Quizzes
          </Link>
          <h1 className="text-3xl font-bold">{detail.quiz_title}</h1>
          <p className="text-sm text-base-content/60">
            Room <span className="font-mono">{detail.room_code}</span>
            {detail.started_at && <> · Started {dateFormat.format(new Date(detail.started_at))}</>}
            {detail.ended_at && <> · Ended {dateFormat.format(new Date(detail.ended_at))}</>}
          </p>
        </div>
        {ended ? (
          <span className="badge badge-lg">Ended</span>
        ) : (
          <Link to={`/host/sessions/${detail.id}`} className="btn btn-primary">
            Open live view
          </Link>
        )}
      </header>

      <Leaderboard entries={detail.leaderboard} title="Final results" />

      <section className="space-y-3">
        <h2 className="text-xl font-bold">Questions</h2>
        <ol className="space-y-3">
          {detail.questions.map((q) => (
            <li key={q.id} className="card bg-base-200">
              <div className="card-body py-4 gap-2">
                <div className="flex flex-wrap items-start justify-between gap-3">
                  <h3 className="font-semibold">
                    <span className="font-mono text-base-content/60">{q.position + 1}.</span> {q.text}
                  </h3>
                  {questionBadge(q, ended)}
                </div>
                <p className="text-sm">
                  Answer: <span className="text-success font-semibold">{q.options[q.correct_index]}</span>
                </p>
                <div className="flex flex-wrap items-center justify-between gap-3">
                  <p className="text-sm text-base-content/70">
                    <span className="font-mono">{q.answer_count}</span> answered ·{' '}
                    <span className="font-mono">{q.correct_count}</span> correct
                  </p>
                  {ended && q.status === 'completed' && (
                    <button
                      className="btn btn-sm btn-ghost text-warning"
                      onClick={() => {
                        setInvalidateError('')
                        setToInvalidate(q)
                      }}
                    >
                      Invalidate
                    </button>
                  )}
                </div>
              </div>
            </li>
          ))}
        </ol>
      </section>

      <ConfirmDialog
        open={toInvalidate !== null}
        title="Invalidate this question?"
        confirmLabel="Invalidate"
        busy={invalidating}
        onConfirm={confirmInvalidate}
        onCancel={() => !invalidating && setToInvalidate(null)}
      >
        <p>
          <strong>{toInvalidate?.text}</strong> will no longer count. Every player's score is recalculated without it. This cannot be
          undone.
        </p>
        {invalidateError && <p className="text-error mt-2">{invalidateError}</p>}
      </ConfirmDialog>
    </div>
  )
}
