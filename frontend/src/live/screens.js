// Which screen to show, derived from the reducer's state. Waiting messages such as "Get ready",
// "Waiting for next question" and "Waiting for the host to reconnect" are not stored anywhere:
// they follow from the phase plus the hostConnected and connection flags.

import { PHASE } from './protocol.js'

// Phases in which nothing happens until the host acts (docs/states.md → Hub phase).
const NEEDS_HOST = new Set([PHASE.LOBBY, PHASE.PREVIEW, PHASE.REVEAL])

/**
 * The player's screen:
 * 'connecting' | 'gone' | 'lobby' | 'get_ready' | 'question' | 'answered' | 'reveal' | 'ended'
 *
 * 'gone' means the session is over for this client without a final leaderboard to show
 * (another tab took over, the session is unknown, or it ended before we connected).
 */
export function playerScreen(state) {
  if (state.phase === PHASE.ENDED) return 'ended'
  if (state.terminal) return 'gone'
  switch (state.phase) {
    case PHASE.LOBBY:
      return 'lobby'
    case PHASE.PREVIEW:
      return 'get_ready'
    case PHASE.OPEN:
      return state.answeredIndex == null ? 'question' : 'answered'
    case PHASE.REVEAL:
      return 'reveal'
    default:
      return 'connecting' // no snapshot yet
  }
}

/** The host's screen: 'connecting' | 'gone' | 'lobby' | 'preview' | 'open' | 'reveal' | 'ended'. */
export function hostScreen(state) {
  if (state.phase === PHASE.ENDED) return 'ended'
  if (state.terminal) return 'gone'
  return state.phase ?? 'connecting'
}

/** Player: the host is away and the session is waiting for them. */
export function waitingForHost(state) {
  return !state.hostConnected && NEEDS_HOST.has(state.phase) && !state.terminal
}

/** Player: the host is away, but the open question keeps running (show a small badge). */
export function hostAwayDuringQuestion(state) {
  return !state.hostConnected && state.phase === PHASE.OPEN && !state.terminal
}

/** The socket dropped and the client is trying again. */
export function isReconnecting(state) {
  return state.connection === 'reconnecting' && !state.terminal
}

/** Player: may they pick an option right now? `now` is passed in so this stays pure. */
export function canAnswer(state, now) {
  return (
    state.phase === PHASE.OPEN &&
    state.connection === 'open' &&
    state.answeredIndex == null &&
    !state.answerPending &&
    !state.terminal &&
    state.deadline != null &&
    now < state.deadline
  )
}

/** Host: commands available in the current phase (the server checks again). */
export function hostCommands(state) {
  if (state.connection !== 'open' || state.terminal) return []
  const isLast = state.question?.position === state.total - 1
  switch (state.phase) {
    case PHASE.LOBBY:
      return ['host:start', 'host:end']
    case PHASE.PREVIEW:
      return ['host:publish', 'host:invalidate', 'host:end']
    case PHASE.OPEN:
      return ['host:end']
    case PHASE.REVEAL:
      return isLast ? ['host:end'] : ['host:next', 'host:end']
    default:
      return []
  }
}

/** Display number for a 0-based position: "Question 3 of 10". */
export function questionLabel(state) {
  return `Question ${(state.question?.position ?? 0) + 1} of ${state.total}`
}
