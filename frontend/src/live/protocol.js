// Constants and small pure helpers for the live WebSocket protocol (docs/ws-protocol.md).
// Kept free of React and the DOM so node:test can test them directly.

export const PHASE = {
  LOBBY: 'lobby',
  PREVIEW: 'preview',
  OPEN: 'open',
  REVEAL: 'reveal',
  ENDED: 'ended',
}

// Error codes after which the client must stop reconnecting: retrying would get the same answer
// (docs/ws-protocol.md → Reconnecting).
const TERMINAL_ERROR_CODES = new Set([
  'unauthorized',
  'session_not_found',
  'session_ended',
  'identity_timeout',
])

/**
 * The reason a server message means "stop for good", or null if it doesn't.
 * Returns the error code, or 'session_ended' / 'session_replaced' for those two messages.
 */
export function terminalReason(msg) {
  if (msg.type === 'session:ended') return 'session_ended'
  if (msg.type === 'session:replaced') return 'session_replaced'
  if (msg.type === 'error' && TERMINAL_ERROR_CODES.has(msg.data?.code)) return msg.data.code
  return null
}

// Reconnect backoff: 0.5 s doubling to a 10 s cap. Connection attempts that have not opened
// within CONNECT_TIMEOUT_MS are abandoned and retried.
export const BASE_DELAY_MS = 500
export const MAX_DELAY_MS = 10_000
export const CONNECT_TIMEOUT_MS = 10_000

/** The delay after `delay`: doubled, capped. */
export function nextDelay(delay) {
  return Math.min(delay * 2, MAX_DELAY_MS)
}

/**
 * Adds random jitter (50–100 % of the delay), so a room of players who all dropped at once
 * (say, the server restarted) doesn't reconnect in the same millisecond.
 */
export function withJitter(delay, random = Math.random) {
  return Math.round(delay * (0.5 + random() / 2))
}

/** ws:// or wss:// URL for /ws on the page's own origin (same origin via the proxy). */
export function socketUrl(location = window.location) {
  const scheme = location.protocol === 'https:' ? 'wss' : 'ws'
  return `${scheme}://${location.host}/ws`
}
