// The one reducer for every live-session event, host and player alike (CLAUDE.md → centralize
// socket event handling in one useReducer hook).
//
// Actions are either a server message, dispatched as { type: msg.type, data, receivedAt }, or a
// local action whose type starts with "local/". The reducer is pure: anything that depends on the
// clock or on localStorage (receivedAt, saving private_id) is done by the hook before dispatching.
//
// Naming: top-level state keys are camelCase; objects copied from the server (question, result,
// leaderboard and player entries) keep the server's snake_case field names, so they can be stored
// as received without mapping every field.

import { PHASE, terminalReason } from './protocol.js'

export const initialState = {
  connection: 'connecting', // 'connecting' | 'open' | 'reconnecting' | 'closed'
  terminal: null, // why the session is over for this client (see terminalReason), or null

  role: null, // 'host' | 'player', known from the first snapshot
  phase: null, // a PHASE value; null until the first snapshot
  session: null, // { id?, room_code, quiz_title }
  total: 0, // number of questions

  you: null, // player: { public_id, display_name, score }
  hostConnected: false, // player: is the host's connection attached?
  players: [], // host: [{ public_id, display_name, connected }] in join order

  question: null, // { position, text?, options?, time_limit_seconds? } as far as this role may see
  deadline: null, // local ms timestamp when the open question's countdown reaches 0
  durationMs: null, // the open question's full length, for drawing the countdown ring
  correctIndex: null, // host: from preview on; player: at reveal
  counts: null, // per-option answer counts (host while open; everyone at reveal)

  answeredIndex: null, // player: the option they picked for the current question
  answerPending: false, // player: answer sent, not yet accepted or rejected

  result: null, // player at reveal: { selected_index, is_correct, points_gained, score, rank }
  leaderboard: [], // top 10 at reveal, everyone at the end

  notice: null, // last non-terminal error message to show briefly, or null
}

// Fields that belong to one question; cleared whenever a new one starts.
const freshQuestion = {
  deadline: null,
  durationMs: null,
  correctIndex: null,
  counts: null,
  answeredIndex: null,
  answerPending: false,
  result: null,
  leaderboard: [],
}

function deadlineFrom(remainingMs, receivedAt) {
  return remainingMs == null ? null : receivedAt + remainingMs
}

/**
 * session:snapshot rebuilds the whole state: it arrives after every (re)connect and contains
 * everything the screen needs, so nothing from before is trusted. Only the connection status,
 * which is the client's own knowledge, is carried over.
 */
function fromSnapshot(state, data, receivedAt) {
  const q = data.question
  const base = {
    ...initialState,
    connection: state.connection,
    role: data.role,
    phase: data.phase,
    session: data.session,
    total: data.total,
    counts: data.counts ?? null,
    leaderboard: data.leaderboard ?? [],
    deadline: deadlineFrom(q?.remaining_ms, receivedAt),
    // The host knows the full limit; a player reconnecting mid-question only knows what is left.
    durationMs: q?.time_limit_seconds ? q.time_limit_seconds * 1000 : (q?.remaining_ms ?? null),
  }
  const question = q
    ? { position: q.position, text: q.text, options: q.options, time_limit_seconds: q.time_limit_seconds }
    : null

  if (data.role === 'host') {
    return { ...base, players: data.players, question, correctIndex: q?.correct_index ?? null }
  }
  return {
    ...base,
    you: data.you,
    hostConnected: data.host_connected,
    question,
    answeredIndex: data.answered_index ?? null,
    correctIndex: data.correct_index ?? null,
    result: data.result ?? null,
  }
}

function setPlayerConnected(players, publicId, connected) {
  return players.map((p) => (p.public_id === publicId ? { ...p, connected } : p))
}

export function liveReducer(state, action) {
  const { data } = action

  switch (action.type) {
    // ---- local actions ----
    case 'local/connection':
      return { ...state, connection: action.status }

    case 'local/answerSent':
      return { ...state, answeredIndex: action.index, answerPending: true, notice: null }

    case 'local/dismissNotice':
      return { ...state, notice: null }

    // ---- server messages ----
    case 'session:snapshot':
      return fromSnapshot(state, data, action.receivedAt)

    case 'session:joined':
      // The snapshot right after this fills everything in; this just records who we are.
      return { ...state, role: 'player', you: { public_id: data.public_id, display_name: data.display_name, score: 0 } }

    case 'player:joined':
      if (state.players.some((p) => p.public_id === data.public_id)) return state
      return { ...state, players: [...state.players, { ...data, connected: true }] }

    case 'player:left':
      return { ...state, players: setPlayerConnected(state.players, data.public_id, false) }

    case 'player:returned':
      return { ...state, players: setPlayerConnected(state.players, data.public_id, true) }

    case 'host:status':
      return { ...state, hostConnected: data.connected }

    case 'question:preview': // host
      return {
        ...state,
        ...freshQuestion,
        phase: PHASE.PREVIEW,
        total: data.total,
        question: { position: data.position, text: data.text, options: data.options, time_limit_seconds: data.time_limit_seconds },
        correctIndex: data.correct_index,
      }

    case 'question:get_ready': // players
      return { ...state, ...freshQuestion, phase: PHASE.PREVIEW, total: data.total, question: { position: data.position } }

    case 'question:open':
      return {
        ...state,
        ...freshQuestion,
        phase: PHASE.OPEN,
        total: data.total,
        question: { ...state.question, position: data.position, text: data.text, options: data.options },
        deadline: deadlineFrom(data.remaining_ms, action.receivedAt),
        durationMs: data.remaining_ms, // equals the full time limit when a question opens
        correctIndex: data.correct_index ?? null, // only the host's copy has it
        counts: state.role === 'host' ? data.options.map(() => 0) : null,
      }

    case 'answer:accepted':
      return { ...state, answerPending: false }

    case 'answer:counts':
      return { ...state, counts: data.counts }

    case 'question:reveal':
      return {
        ...state,
        phase: PHASE.REVEAL,
        deadline: null,
        answerPending: false,
        correctIndex: data.correct_index,
        counts: data.counts,
        leaderboard: data.leaderboard,
      }

    case 'question:result':
      return { ...state, result: data, you: state.you && { ...state.you, score: data.score } }

    case 'session:ended':
      return {
        ...state,
        phase: PHASE.ENDED,
        deadline: null,
        answerPending: false,
        leaderboard: data.leaderboard,
        terminal: 'session_ended',
      }

    case 'session:replaced':
      return { ...state, terminal: 'session_replaced' }

    case 'error': {
      const reason = terminalReason(action)
      if (reason) return { ...state, terminal: reason }
      if (data.code === 'answer_rejected') {
        // The answer did not count, so the player may pick again (if time allows).
        return { ...state, answerPending: false, answeredIndex: null, notice: data.message }
      }
      return { ...state, notice: data.message }
    }

    default:
      return state // unknown messages are ignored, so a newer server can't break this client
  }
}
