// Run with: npm test (node's built-in test runner; no test library needed).
import { test } from 'node:test'
import assert from 'node:assert/strict'
import { liveReducer, initialState } from './liveReducer.js'

// Feeds server messages through the reducer the way useLiveSession dispatches them.
function play(state, ...messages) {
  return messages.reduce(
    (s, [type, data, receivedAt = 1_000]) => liveReducer(s, { type, data, receivedAt }),
    state,
  )
}

const hostLobby = {
  role: 'host',
  session: { id: 's1', room_code: 'K7QX2M', quiz_title: 'Capitals' },
  phase: 'lobby',
  total: 2,
  players: [{ public_id: 'a', display_name: 'Ann', connected: true }],
}

const playerLobby = {
  role: 'player',
  you: { public_id: 'a', display_name: 'Ann', score: 0 },
  session: { room_code: 'K7QX2M', quiz_title: 'Capitals' },
  phase: 'lobby',
  total: 2,
  host_connected: true,
}

const open = { position: 0, total: 2, text: 'Capital of Japan?', options: ['Osaka', 'Tokyo', 'Kyoto'], remaining_ms: 20_000 }

test('snapshot replaces earlier state but keeps the connection status', () => {
  const before = { ...initialState, connection: 'open', notice: 'old', answeredIndex: 2, players: [{ public_id: 'x' }] }
  const s = play(before, ['session:snapshot', hostLobby])
  assert.equal(s.connection, 'open')
  assert.equal(s.role, 'host')
  assert.equal(s.phase, 'lobby')
  assert.deepEqual(s.players, hostLobby.players)
  assert.equal(s.notice, null)
  assert.equal(s.answeredIndex, null)
})

test('player snapshot mid-question restores the deadline and their answer', () => {
  const s = play(initialState, [
    'session:snapshot',
    { ...playerLobby, phase: 'open', question: { position: 0, text: 'Q', options: ['a', 'b'], remaining_ms: 12_400 }, answered_index: 1 },
    5_000,
  ])
  assert.equal(s.deadline, 17_400) // receivedAt + remaining_ms
  assert.equal(s.durationMs, 12_400) // a player only knows what is left
  assert.equal(s.answeredIndex, 1)
  assert.equal(s.correctIndex, null)
})

test('host player list follows joins, leaves and returns', () => {
  let s = play(initialState, ['session:snapshot', hostLobby])
  s = play(s, ['player:joined', { public_id: 'b', display_name: 'Bo' }])
  s = play(s, ['player:joined', { public_id: 'b', display_name: 'Bo' }]) // duplicate ignored
  assert.equal(s.players.length, 2)

  s = play(s, ['player:left', { public_id: 'b' }])
  assert.equal(s.players[1].connected, false)
  s = play(s, ['player:returned', { public_id: 'b' }])
  assert.equal(s.players[1].connected, true)
})

test('player question flow: get ready → open → answer → reveal → result', () => {
  let s = play(initialState, ['session:snapshot', playerLobby])

  s = play(s, ['question:get_ready', { position: 0, total: 2 }])
  assert.equal(s.phase, 'preview')
  assert.deepEqual(s.question, { position: 0 })

  s = play(s, ['question:open', open, 2_000])
  assert.equal(s.phase, 'open')
  assert.equal(s.deadline, 22_000)
  assert.equal(s.durationMs, 20_000)
  assert.equal(s.correctIndex, null) // players' copy has none
  assert.equal(s.counts, null) // players get counts only at reveal

  s = liveReducer(s, { type: 'local/answerSent', index: 1 })
  assert.equal(s.answeredIndex, 1)
  assert.equal(s.answerPending, true)
  s = play(s, ['answer:accepted', { position: 0 }])
  assert.equal(s.answerPending, false)
  assert.equal(s.answeredIndex, 1)

  s = play(s, ['question:reveal', { position: 0, correct_index: 1, counts: [0, 3, 1], leaderboard: [{ public_id: 'a', score: 900, rank: 1 }] }])
  assert.equal(s.phase, 'reveal')
  assert.equal(s.correctIndex, 1)
  assert.equal(s.deadline, null)

  s = play(s, ['question:result', { position: 0, selected_index: 1, is_correct: true, points_gained: 900, score: 900, rank: 1 }])
  assert.equal(s.result.points_gained, 900)
  assert.equal(s.you.score, 900)

  // The next question clears everything that belonged to the last one.
  s = play(s, ['question:get_ready', { position: 1, total: 2 }])
  assert.equal(s.answeredIndex, null)
  assert.equal(s.result, null)
  assert.equal(s.correctIndex, null)
  assert.deepEqual(s.leaderboard, [])
})

test('host sees the answer from preview on and zeroed counts when the question opens', () => {
  let s = play(initialState, ['session:snapshot', hostLobby])
  s = play(s, ['question:preview', { position: 0, total: 2, text: 'Q', options: ['a', 'b', 'c'], correct_index: 2, time_limit_seconds: 20 }])
  assert.equal(s.phase, 'preview')
  assert.equal(s.correctIndex, 2)
  assert.equal(s.question.time_limit_seconds, 20)

  s = play(s, ['question:open', { ...open, correct_index: 2 }])
  assert.deepEqual(s.counts, [0, 0, 0])
  assert.equal(s.correctIndex, 2)
  assert.equal(s.question.time_limit_seconds, 20) // kept from the preview

  s = play(s, ['answer:counts', { position: 0, counts: [1, 0, 2] }])
  assert.deepEqual(s.counts, [1, 0, 2])
})

test('a rejected answer can be retried and shows the reason', () => {
  let s = play(initialState, ['session:snapshot', playerLobby], ['question:open', open])
  s = liveReducer(s, { type: 'local/answerSent', index: 0 })
  s = play(s, ['error', { code: 'answer_rejected', message: 'Time is up' }])
  assert.equal(s.answeredIndex, null)
  assert.equal(s.answerPending, false)
  assert.equal(s.notice, 'Time is up')
  assert.equal(s.terminal, null)

  s = liveReducer(s, { type: 'local/dismissNotice' })
  assert.equal(s.notice, null)
})

test('host status toggles for players', () => {
  let s = play(initialState, ['session:snapshot', playerLobby])
  s = play(s, ['host:status', { connected: false }])
  assert.equal(s.hostConnected, false)
  s = play(s, ['host:status', { connected: true }])
  assert.equal(s.hostConnected, true)
})

test('session:ended keeps the final leaderboard and marks the session over', () => {
  const board = [{ public_id: 'a', display_name: 'Ann', score: 900, rank: 1 }]
  const s = play(initialState, ['session:snapshot', playerLobby], ['session:ended', { leaderboard: board }])
  assert.equal(s.phase, 'ended')
  assert.deepEqual(s.leaderboard, board)
  assert.equal(s.terminal, 'session_ended')
})

test('terminal errors and replacement end the session for this client', () => {
  for (const code of ['unauthorized', 'session_not_found', 'session_ended', 'identity_timeout']) {
    const s = play(initialState, ['error', { code, message: 'x' }])
    assert.equal(s.terminal, code, code)
  }
  assert.equal(play(initialState, ['session:replaced']).terminal, 'session_replaced')

  // Non-terminal errors are only notices.
  const s = play(initialState, ['error', { code: 'invalid_state', message: 'Not now' }])
  assert.equal(s.terminal, null)
  assert.equal(s.notice, 'Not now')
})

test('unknown messages leave the state unchanged', () => {
  const s = play(initialState, ['session:snapshot', playerLobby])
  assert.equal(play(s, ['something:new', { x: 1 }]), s)
})
