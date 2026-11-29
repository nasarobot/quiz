import { useState } from 'react'
import { Link, useParams } from 'react-router'

import { getToken } from '../api/client'
import ConfirmDialog from '../components/ConfirmDialog'
import {
  Countdown,
  CountsBars,
  Leaderboard,
  Notice,
  OptionGrid,
  ReconnectingBanner,
  WaitingScreen,
} from '../components/live/LiveParts'
import { hostCommands, hostScreen, isReconnecting, questionLabel } from '../live/screens'
import { useLiveSession } from '../live/useLiveSession'
import { useNow } from '../live/useNow'

/**
 * /host/sessions/:id: the host's live view. The session ID is in the URL and the JWT in
 * localStorage, so a reload reconnects to the same session (docs/flows/disconnect-reconnect.md).
 */
export default function HostLivePage() {
  const { id } = useParams()
  // Bumped by "Use this tab" after another tab took over: a new key remounts HostSession, which
  // opens a fresh connection that in turn replaces the other tab's.
  const [attempt, setAttempt] = useState(0)
  return <HostSession key={attempt} sessionId={id} onTakeOver={() => setAttempt((a) => a + 1)} />
}

function HostSession({ sessionId, onTakeOver }) {
  const { state, command, dismissNotice } = useLiveSession({
    getIdentity: () => ({ type: 'host:auth', data: { token: getToken(), session_id: sessionId } }),
  })
  const screen = hostScreen(state)
  const now = useNow(screen === 'open')

  // Each command is sent once per step: the buttons stay disabled until the phase or question
  // changes. Without this a double-click on "Skip question" would skip two questions.
  const step = `${state.phase}:${state.question?.position}`
  const [sentAt, setSentAt] = useState(null)
  const [confirmEnd, setConfirmEnd] = useState(false)

  const allowed = sentAt === step ? [] : hostCommands(state)
  function send(type) {
    if (command(type)) setSentAt(step)
  }

  return (
    <>
      <ReconnectingBanner show={isReconnecting(state)} />
      <div className="space-y-6">
        <HostHeader state={state} allowed={allowed} onEnd={() => setConfirmEnd(true)} />
        <HostScreen screen={screen} state={state} now={now} allowed={allowed} send={send} onTakeOver={onTakeOver} />
      </div>

      <Notice message={state.notice} onDismiss={dismissNotice} />
      <ConfirmDialog
        open={confirmEnd && allowed.includes('host:end')}
        title="End the session?"
        confirmLabel="End session"
        onConfirm={() => {
          send('host:end')
          setConfirmEnd(false)
        }}
        onCancel={() => setConfirmEnd(false)}
      >
        <p>Everyone sees the final leaderboard and the game is over. This cannot be undone.</p>
      </ConfirmDialog>
    </>
  )
}

function HostHeader({ state, allowed, onEnd }) {
  // Hidden once this tab has lost the session (another tab took over, etc.): its counts would
  // be stale. At the normal end the header stays, above the final results.
  if (!state.session || (state.terminal && state.phase !== 'ended')) return null
  const connected = state.players.filter((p) => p.connected).length
  return (
    <div className="flex flex-wrap items-center justify-between gap-3">
      <div>
        <h1 className="text-2xl font-bold">{state.session.quiz_title}</h1>
        <p className="text-sm text-base-content/60">
          Room <span className="font-mono">{state.session.room_code}</span> ·{' '}
          {state.phase === 'ended' ? (
            // Every connection is closed at the end, so "connected" would be stale.
            <>
              <span className="font-mono">{state.players.length}</span> players
            </>
          ) : (
            <>
              <span className="font-mono">{connected}</span> of <span className="font-mono">{state.players.length}</span>{' '}
              players connected
            </>
          )}
        </p>
      </div>
      {/* On the last reveal the main button already ends the session. */}
      {allowed.includes('host:end') && !(state.phase === 'reveal' && state.question?.position === state.total - 1) && (
        <button className="btn btn-error btn-outline btn-sm" onClick={onEnd}>
          End session
        </button>
      )}
    </div>
  )
}

function HostScreen({ screen, state, now, allowed, send, onTakeOver }) {
  switch (screen) {
    case 'connecting':
      return <WaitingScreen title="Connecting…" />
    case 'gone':
      return <GoneScreen terminal={state.terminal} onTakeOver={onTakeOver} />
    case 'lobby':
      return <Lobby state={state} allowed={allowed} send={send} />
    case 'preview':
      return <Preview state={state} allowed={allowed} send={send} />
    case 'open':
      return <Open state={state} now={now} />
    case 'reveal':
      return <Reveal state={state} allowed={allowed} send={send} />
    case 'ended':
      return (
        <section className="space-y-6">
          <h2 className="text-3xl font-bold text-center">Game over</h2>
          <Leaderboard entries={state.leaderboard} title="Final results" />
          <div className="text-center">
            <Link to="/quizzes" className="btn btn-primary">
              Back to quizzes
            </Link>
          </div>
        </section>
      )
    default:
      return null
  }
}

function Lobby({ state, allowed, send }) {
  const code = state.session.room_code
  const joinUrl = `${window.location.origin}/play/${code}`
  return (
    <section className="grid gap-6 md:grid-cols-2">
      <div className="card bg-base-200">
        <div className="card-body items-center text-center">
          <p className="text-base-content/70">Join at {window.location.host}/play with code</p>
          <p className="font-mono text-6xl font-bold tracking-[0.2em] my-2">{code}</p>
          <button className="btn btn-ghost btn-sm" onClick={() => navigator.clipboard?.writeText(joinUrl)}>
            Copy join link
          </button>
          <button
            className="btn btn-primary btn-lg mt-4 w-full"
            disabled={!allowed.includes('host:start')}
            onClick={() => send('host:start')}
          >
            Start quiz
          </button>
          <p className="text-sm text-base-content/60">
            <span className="font-mono">{state.total}</span> {state.total === 1 ? 'question' : 'questions'}. Players can
            also join after the start.
          </p>
        </div>
      </div>
      <PlayerList players={state.players} />
    </section>
  )
}

function PlayerList({ players }) {
  return (
    <div className="card bg-base-200">
      <div className="card-body">
        <h2 className="card-title">
          Players <span className="badge">{players.length}</span>
        </h2>
        {players.length === 0 ? (
          <p className="text-base-content/60">Nobody yet. Share the code to let players join.</p>
        ) : (
          <ul className="list">
            {players.map((p) => (
              <li key={p.public_id} className="list-row items-center">
                <span
                  className={`status ${p.connected ? 'status-success' : 'status-neutral'}`}
                  aria-label={p.connected ? 'connected' : 'away'}
                />
                <span className={p.connected ? '' : 'text-base-content/50'}>{p.display_name}</span>
              </li>
            ))}
          </ul>
        )}
      </div>
    </div>
  )
}

function QuestionHeading({ state, children }) {
  return (
    <div className="flex items-start justify-between gap-4">
      <div>
        <p className="text-sm text-base-content/60">{questionLabel(state)}</p>
        <h2 className="text-2xl font-bold">{state.question.text}</h2>
      </div>
      {children}
    </div>
  )
}

function Preview({ state, allowed, send }) {
  return (
    <section className="space-y-6">
      <QuestionHeading state={state}>
        <span className="badge badge-lg font-mono">{state.question.time_limit_seconds}s</span>
      </QuestionHeading>
      <p className="text-sm text-base-content/60">Only you can see this. Players see "Get ready…".</p>
      <OptionGrid options={state.question.options} correctIndex={state.correctIndex} disabled />
      <div className="flex flex-wrap gap-3">
        <button className="btn btn-primary btn-lg" disabled={!allowed.includes('host:publish')} onClick={() => send('host:publish')}>
          Show to players
        </button>
        <button className="btn btn-ghost btn-lg" disabled={!allowed.includes('host:invalidate')} onClick={() => send('host:invalidate')}>
          Skip question
        </button>
      </div>
    </section>
  )
}

function Open({ state, now }) {
  const answered = (state.counts ?? []).reduce((sum, n) => sum + n, 0)
  return (
    <section className="space-y-6">
      <QuestionHeading state={state}>
        {state.deadline != null && <Countdown deadline={state.deadline} totalMs={state.durationMs} now={now} />}
      </QuestionHeading>
      <div className="stats bg-base-200">
        <div className="stat">
          <div className="stat-title">Answered</div>
          <div className="stat-value font-mono">
            {answered} / {state.players.length}
          </div>
        </div>
      </div>
      <CountsBars options={state.question.options} counts={state.counts} correctIndex={state.correctIndex} />
    </section>
  )
}

function Reveal({ state, allowed, send }) {
  const isLast = state.question.position === state.total - 1
  return (
    <section className="space-y-6">
      <QuestionHeading state={state} />
      <CountsBars options={state.question.options} counts={state.counts} correctIndex={state.correctIndex} />
      <Leaderboard entries={state.leaderboard} title="Top 10" />
      <div className="flex flex-wrap gap-3">
        {isLast ? (
          <button className="btn btn-primary btn-lg" disabled={!allowed.includes('host:end')} onClick={() => send('host:end')}>
            Finish and show results
          </button>
        ) : (
          <button className="btn btn-primary btn-lg" disabled={!allowed.includes('host:next')} onClick={() => send('host:next')}>
            Next question
          </button>
        )}
      </div>
    </section>
  )
}

function GoneScreen({ terminal, onTakeOver }) {
  if (terminal === 'session_replaced') {
    return (
      <WaitingScreen title="Opened in another tab" subtitle="This session is now controlled from another tab or window." spinner={false}>
        <button className="btn btn-primary" onClick={onTakeOver}>
          Use this tab instead
        </button>
      </WaitingScreen>
    )
  }
  const messages = {
    unauthorized: 'This session belongs to another account, or your login has expired.',
    session_not_found: 'There is no such session.',
    session_ended: 'This session has already ended.',
  }
  return (
    <WaitingScreen title="Can't open this session" subtitle={messages[terminal] ?? 'Reload the page to try again.'} spinner={false}>
      <Link to="/quizzes" className="btn btn-primary">
        Back to quizzes
      </Link>
    </WaitingScreen>
  )
}
