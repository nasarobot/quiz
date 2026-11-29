import { test } from 'node:test'
import assert from 'node:assert/strict'
import { BASE_DELAY_MS, MAX_DELAY_MS, nextDelay, socketUrl, terminalReason, withJitter } from './protocol.js'
import { clearPlayer, loadPlayer, savePlayer } from './playerStorage.js'

test('terminal messages', () => {
  assert.equal(terminalReason({ type: 'session:ended', data: {} }), 'session_ended')
  assert.equal(terminalReason({ type: 'session:replaced' }), 'session_replaced')
  assert.equal(terminalReason({ type: 'error', data: { code: 'unauthorized' } }), 'unauthorized')
  assert.equal(terminalReason({ type: 'error', data: { code: 'identity_timeout' } }), 'identity_timeout')
  // Worth retrying, or just a notice:
  assert.equal(terminalReason({ type: 'error', data: { code: 'server_error' } }), null)
  assert.equal(terminalReason({ type: 'error', data: { code: 'answer_rejected' } }), null)
  assert.equal(terminalReason({ type: 'question:open', data: {} }), null)
})

test('backoff doubles up to the cap', () => {
  const delays = [BASE_DELAY_MS]
  while (delays.length < 8) delays.push(nextDelay(delays.at(-1)))
  assert.deepEqual(delays, [500, 1000, 2000, 4000, 8000, 10_000, 10_000, 10_000])
  assert.equal(nextDelay(MAX_DELAY_MS), MAX_DELAY_MS)
})

test('jitter stays between half and all of the delay', () => {
  assert.equal(withJitter(1000, () => 0), 500)
  assert.equal(withJitter(1000, () => 0.999999), 1000)
})

test('socket URL follows the page origin and scheme', () => {
  assert.equal(socketUrl({ protocol: 'http:', host: 'localhost:5173' }), 'ws://localhost:5173/ws')
  assert.equal(socketUrl({ protocol: 'https:', host: 'quiz.example.com' }), 'wss://quiz.example.com/ws')
})

test('player storage is per room code, any case', () => {
  const store = new Map()
  const storage = {
    getItem: (k) => store.get(k) ?? null,
    setItem: (k, v) => store.set(k, v),
    removeItem: (k) => store.delete(k),
  }

  assert.equal(loadPlayer('K7QX2M', storage), null)
  savePlayer('k7qx2m', { private_id: 'priv', public_id: 'pub', extra: 'ignored' }, storage)
  assert.deepEqual(loadPlayer('K7QX2M', storage), { private_id: 'priv', public_id: 'pub' })
  assert.equal(loadPlayer('ABCDEF', storage), null)

  store.set('quiz:player:BROKEN', '{not json')
  assert.equal(loadPlayer('BROKEN', storage), null)

  clearPlayer('K7QX2M', storage)
  assert.equal(loadPlayer('K7QX2M', storage), null)
})
