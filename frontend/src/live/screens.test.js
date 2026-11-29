import { test } from 'node:test'
import assert from 'node:assert/strict'
import { initialState } from './liveReducer.js'
import {
  canAnswer,
  hostAwayDuringQuestion,
  hostCommands,
  hostScreen,
  isReconnecting,
  playerScreen,
  questionLabel,
  waitingForHost,
} from './screens.js'

const state = (over) => ({ ...initialState, connection: 'open', hostConnected: true, ...over })

test('player screens follow the phase', () => {
  assert.equal(playerScreen(state({})), 'connecting')
  assert.equal(playerScreen(state({ phase: 'lobby' })), 'lobby')
  assert.equal(playerScreen(state({ phase: 'preview' })), 'get_ready')
  assert.equal(playerScreen(state({ phase: 'open' })), 'question')
  assert.equal(playerScreen(state({ phase: 'open', answeredIndex: 2 })), 'answered')
  assert.equal(playerScreen(state({ phase: 'reveal' })), 'reveal') // with the "Waiting for next question" footer
  assert.equal(playerScreen(state({ phase: 'ended', terminal: 'session_ended' })), 'ended')
})

test('a terminal reason without a final leaderboard is "gone"', () => {
  assert.equal(playerScreen(state({ phase: 'reveal', terminal: 'session_replaced' })), 'gone')
  assert.equal(playerScreen(state({ terminal: 'session_not_found' })), 'gone')
  assert.equal(playerScreen(state({ terminal: 'session_ended' })), 'gone') // ended before we joined
  assert.equal(hostScreen(state({ terminal: 'unauthorized' })), 'gone')
})

test('host screens follow the phase', () => {
  assert.equal(hostScreen(state({})), 'connecting')
  for (const phase of ['lobby', 'preview', 'open', 'reveal']) {
    assert.equal(hostScreen(state({ phase })), phase)
  }
  assert.equal(hostScreen(state({ phase: 'ended', terminal: 'session_ended' })), 'ended')
})

test('waiting for the host only where the next step needs them', () => {
  for (const phase of ['lobby', 'preview', 'reveal']) {
    assert.equal(waitingForHost(state({ phase, hostConnected: false })), true, phase)
    assert.equal(waitingForHost(state({ phase })), false, `${phase}, host here`)
  }
  assert.equal(waitingForHost(state({ phase: 'open', hostConnected: false })), false)
  assert.equal(hostAwayDuringQuestion(state({ phase: 'open', hostConnected: false })), true)
  assert.equal(hostAwayDuringQuestion(state({ phase: 'open' })), false)
})

test('reconnecting banner only while retrying', () => {
  assert.equal(isReconnecting(state({ connection: 'reconnecting' })), true)
  assert.equal(isReconnecting(state({ connection: 'reconnecting', terminal: 'session_replaced' })), false)
  assert.equal(isReconnecting(state({})), false)
})

test('canAnswer needs an open question, a live socket, time left and no answer yet', () => {
  const open = state({ phase: 'open', deadline: 10_000 })
  assert.equal(canAnswer(open, 5_000), true)
  assert.equal(canAnswer(open, 10_000), false) // time is up
  assert.equal(canAnswer({ ...open, answeredIndex: 1 }, 5_000), false)
  assert.equal(canAnswer({ ...open, answerPending: true }, 5_000), false)
  assert.equal(canAnswer({ ...open, connection: 'reconnecting' }, 5_000), false)
  assert.equal(canAnswer(state({ phase: 'reveal', deadline: 10_000 }), 5_000), false)
})

test('host commands per phase, with End instead of Next on the last question', () => {
  assert.deepEqual(hostCommands(state({ phase: 'lobby' })), ['host:start', 'host:end'])
  assert.deepEqual(hostCommands(state({ phase: 'preview' })), ['host:publish', 'host:invalidate', 'host:end'])
  assert.deepEqual(hostCommands(state({ phase: 'open' })), ['host:end'])
  assert.deepEqual(hostCommands(state({ phase: 'reveal', total: 3, question: { position: 1 } })), ['host:next', 'host:end'])
  assert.deepEqual(hostCommands(state({ phase: 'reveal', total: 3, question: { position: 2 } })), ['host:end'])
  assert.deepEqual(hostCommands(state({ phase: 'lobby', connection: 'reconnecting' })), [])
})

test('question label is 1-based', () => {
  assert.equal(questionLabel(state({ total: 10, question: { position: 2 } })), 'Question 3 of 10')
})
