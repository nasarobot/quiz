import { useRef, useState } from 'react'
import { Link, useLocation, useParams } from 'react-router'

import JoinFields from '../components/live/JoinFields'
import {
  Countdown,
  CountsBars,
  Leaderboard,
  Notice,
  OptionGrid,
  ReconnectingBanner,
  WaitingScreen,
} from '../components/live/LiveParts'
import { validateJoin } from '../live/joinForm'
import { clearPlayer, loadPlayer, savePlayer } from '../live/playerStorage'
import {
  canAnswer,
  hostAwayDuringQuestion,
  isReconnecting,
  playerScreen,
  questionLabel,
  waitingForHost,
} from '../live/screens'
import { useLiveSession } from '../live/useLiveSession'
import { useNow } from '../live/useNow'

/**
 * /play/:roomCode. Decides how this browser takes part (docs/ws-protocol.md → How a player's
 * browser chooses join or rejoin):
 * - a saved seat for this room → rejoin with its private_id,
 * - else a name passed from /play → join with it,
 * - else ask for a name first (e.g. someone opened a shared link).
 */
export default function PlayerLivePage() {
  const roomCode = useParams().roomCode.toUpperCase()
  const location = useLocation()

  const [displayName, setDisplayName] = useState(location.state?.displayName ?? '')
  const [needsName, setNeedsName] = useState(() => !loadPlayer(roomCode) && !location.state?.displayName)
  const [formNotice, setFormNotice] = useState('')
  // Bumped to start a brand-new connection (React remounts a component whose key changes).
  const [attempt, setAttempt] = useState(0)

  if (needsName) {
    return (
      <NameForm
        roomCode={roomCode}
        notice={formNotice}
        onSubmit={(name) => {
          setDisplayName(name)
          setNeedsName(false)
          setAttempt((a) => a + 1)
        }}
      />
    )
  }

  return (
    <PlayerSession
      key={attempt}
      roomCode={roomCode}
      displayName={displayName}
      onStaleSeat={() => {
        // The saved seat is not in this session (e.g. the room code now belongs to a new game):
        // forget it and join fresh (docs/ws-protocol.md → join or rejoin).
        clearPlayer(roomCode)
        setFormNotice('Your earlier place in this room is gone. Enter a name to join.')
        setNeedsName(true)
      }}
    />
  )
}

function NameForm({ roomCode, notice, onSubmit }) {
  const [name, setName] = useState('')
  const [errors, setErrors] = useState({})

  function handleSubmit(event) {
    event.preventDefault()
    const found = validateJoin(roomCode, name, true)
    setErrors(found)
    if (Object.keys(found).length === 0) onSubmit(name.trim())
  }

  return (
    <main className="min-h-screen grid place-items-center p-6">
      <form onSubmit={handleSubmit} className="card bg-base-200 w-full max-w-sm shadow-xl" noValidate>
        <div className="card-body">
          <h1 className="text-3xl font-bold">Join game</h1>
          <p className="font-mono text-xl tracking-[0.3em]">{roomCode}</p>
          {notice && (
            <div role="alert" className="alert alert-info alert-soft">
              <span>{notice}</span>
            </div>
          )}
          {errors.roomCode && (
            <div role="alert" className="alert alert-error alert-soft">
              <span>{errors.roomCode}</span>
            </div>
          )}
          <JoinFields
            displayName={name}
            setDisplayName={setName}
            errors={errors}
            showRoomCode={false}
          />
          <button type="submit" className="btn btn-primary btn-lg mt-4">
            Join
          </button>
        </div>
      </form>
    </main>
  )
}

function PlayerSession({ roomCode, displayName, onStaleSeat }) {
  // Whether the identity just sent was a rejoin, so a session_not_found can be told apart:
  // a stale saved seat (join again) versus a wrong room code (nothing to join).
  const usedRejoin = useRef(false)

  const { state, answer, dismissNotice } = useLiveSession({
    getIdentity: () => {
      // Read on every (re)connect: after session:joined the next reconnect must rejoin.
      const saved = loadPlayer(roomCode)
      usedRejoin.current = saved != null
      return saved
        ? { type: 'player:rejoin', data: { room_code: roomCode, private_id: saved.private_id } }
        : { type: 'player:join', data: { room_code: roomCode, display_name: displayName } }
    },
    onMessage: (msg) => {
      if (msg.type === 'session:joined') savePlayer(roomCode, msg.data) // save right away
      if (msg.type === 'session:ended') clearPlayer(roomCode) // nothing left to rejoin
      if (msg.type === 'error' && msg.data.code === 'session_ended') clearPlayer(roomCode)
      if (msg.type === 'error' && msg.data.code === 'session_not_found' && usedRejoin.current) onStaleSeat()
    },
  })

  const screen = playerScreen(state)
  const now = useNow(screen === 'question' || screen === 'answered')

  return (
    <div className="min-h-screen">
      <ReconnectingBanner show={isReconnecting(state)} />
      <PlayerHeader state={state} roomCode={roomCode} />
      <main className="max-w-2xl mx-auto p-4 sm:p-6">
        <PlayerScreen screen={screen} state={state} roomCode={roomCode} now={now} answer={answer} />
      </main>
      <Notice message={state.notice} onDismiss={dismissNotice} />
    </div>
  )
}

function PlayerHeader({ state, roomCode }) {
  return (
    <header className="navbar bg-base-200 px-4 gap-2">
      <div className="flex-1 min-w-0">
        <span className="font-display font-bold truncate">{state.session?.quiz_title ?? 'Quiz'}</span>
        <span className="font-mono text-sm text-base-content/60 ml-3">{roomCode}</span>
      </div>
      {hostAwayDuringQuestion(state) && <span className="badge badge-warning">Host disconnected</span>}
      {state.you && (
        <div className="text-right text-sm">
          <div className="truncate max-w-32">{state.you.display_name}</div>
          <div className="font-mono text-base-content/70">{state.you.score} pts</div>
        </div>
      )}
    </header>
  )
}

/** The "who's waiting for what" line under waiting screens. */
function hostHint(state, normal) {
  return waitingForHost(state) ? 'Waiting for the host to reconnect…' : normal
}

function PlayerScreen({ screen, state, roomCode, now, answer }) {
  switch (screen) {
    case 'connecting':
      return <WaitingScreen title="Connecting…" />

    case 'gone':
      return <GoneScreen terminal={state.terminal} roomCode={roomCode} />

    case 'lobby':
      return <WaitingScreen title="You're in!" subtitle={hostHint(state, 'Waiting for the host to start')} />

    case 'get_ready':
      return (
        <WaitingScreen title="Get ready…" subtitle={questionLabel(state)}>
          {waitingForHost(state) && <p className="text-warning">Waiting for the host to reconnect…</p>}
        </WaitingScreen>
      )

    case 'question':
    case 'answered':
      return <QuestionScreen state={state} now={now} answer={answer} />

    case 'reveal':
      return <RevealScreen state={state} />

    case 'ended':
      return <EndedScreen state={state} />

    default:
      return null
  }
}

function QuestionScreen({ state, now, answer }) {
  const { question } = state
  const enabled = canAnswer(state, now)
  const timeUp = state.deadline != null && now >= state.deadline

  let status = null
  if (state.answerPending) status = 'Sending your answer…'
  else if (state.answeredIndex != null) status = 'Answer received. Waiting for results…'
  else if (timeUp) status = "Time's up! Waiting for results…"

  return (
    <section className="space-y-6">
      <div className="flex items-center justify-between gap-4">
        <div>
          <p className="text-sm text-base-content/60">{questionLabel(state)}</p>
          <h1 className="text-2xl font-bold">{question.text}</h1>
        </div>
        {state.deadline != null && <Countdown deadline={state.deadline} totalMs={state.durationMs} now={now} />}
      </div>
      <OptionGrid
        options={question.options}
        selected={state.answeredIndex}
        disabled={!enabled}
        onPick={(i) => answer(question.position, i)}
      />
      {status && <p className="text-center text-base-content/70">{status}</p>}
    </section>
  )
}

function RevealScreen({ state }) {
  const { question, result, you } = state
  return (
    <section className="space-y-6">
      <div>
        <p className="text-sm text-base-content/60">{questionLabel(state)}</p>
        <h1 className="text-2xl font-bold">{question.text}</h1>
      </div>

      {result && <ResultStats result={result} />}

      <OptionGrid options={question.options} selected={result?.selected_index ?? null} correctIndex={state.correctIndex} disabled />
      <CountsBars options={question.options} counts={state.counts} correctIndex={state.correctIndex} />
      <Leaderboard entries={state.leaderboard} highlightId={you?.public_id} title="Top 10" />

      <div className="divider" />
      <p className="text-center text-base-content/70 flex items-center justify-center gap-2">
        {hostHint(state, 'Waiting for next question')}
        <span className="loading loading-dots loading-sm" />
      </p>
    </section>
  )
}

function ResultStats({ result }) {
  return (
    <div className="space-y-2">
      <span className={`badge badge-lg ${result.is_correct ? 'badge-success' : 'badge-error'}`}>
        {result.selected_index == null ? 'No answer' : result.is_correct ? 'Correct!' : 'Wrong'}
      </span>
      <div className="stats stats-horizontal bg-base-200 w-full">
        <div className="stat">
          <div className="stat-title">Points</div>
          <div className="stat-value font-mono text-2xl">+{result.points_gained}</div>
        </div>
        <div className="stat">
          <div className="stat-title">Score</div>
          <div className="stat-value font-mono text-2xl">{result.score}</div>
        </div>
        <div className="stat">
          <div className="stat-title">Rank</div>
          <div className="stat-value font-mono text-2xl">#{result.rank}</div>
        </div>
      </div>
    </div>
  )
}

function EndedScreen({ state }) {
  const me = state.leaderboard.find((e) => e.public_id === state.you?.public_id)
  return (
    <section className="space-y-6">
      <div className="text-center space-y-2">
        <h1 className="text-4xl font-bold">Game over</h1>
        {me && (
          <p className="text-lg">
            You finished <span className="font-mono font-bold">#{me.rank}</span> with{' '}
            <span className="font-mono font-bold">{me.score}</span> points
          </p>
        )}
      </div>
      <Leaderboard entries={state.leaderboard} highlightId={state.you?.public_id} title="Final results" />
      <div className="text-center">
        <Link to="/play" className="btn btn-primary">
          Join another game
        </Link>
      </div>
    </section>
  )
}

const GONE_MESSAGES = {
  session_replaced: ['Opened somewhere else', 'This game is now open in another tab or window.'],
  session_not_found: ['Game not found', null], // message depends on the room code, below
  session_ended: ['This game has ended', 'It finished before you connected.'],
  identity_timeout: ['Could not connect', 'Reload the page to try again.'],
}

function GoneScreen({ terminal, roomCode }) {
  const [title, text] = GONE_MESSAGES[terminal] ?? ['Disconnected', 'Reload the page to try again.']
  return (
    <WaitingScreen
      title={title}
      subtitle={text ?? `No game is running with the code ${roomCode}.`}
      spinner={false}
    >
      <Link to="/play" className="btn btn-primary">
        Join a game
      </Link>
    </WaitingScreen>
  )
}
