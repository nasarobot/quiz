// The live-session WebSocket: native WebSocket plus a small reconnect loop
// (docs/ws-protocol.md → Reconnecting). No client library.
//
// - Sends the identity message (from getIdentity) on every open, so a reconnect re-authenticates.
// - No offline queue: send() returns false and drops the message while the socket isn't open.
// - Retries after an unexpected close with backoff and jitter; gives up on an attempt that hasn't
//   opened within CONNECT_TIMEOUT_MS.
// - Stops for good after a terminal message (session ended, replaced, unauthorized, …).
// - On unmount, closes the socket and cancels any pending retry; never reconnects afterwards.

import { useCallback, useEffect, useRef } from 'react'
import {
  BASE_DELAY_MS,
  CONNECT_TIMEOUT_MS,
  nextDelay,
  socketUrl,
  terminalReason,
  withJitter,
} from './protocol.js'

/**
 * @param {object}   opts
 * @param {() => object} opts.getIdentity  returns the first message to send on each open
 * @param {(msg: object) => void} opts.onMessage  called with every parsed server message
 * @param {(status: string) => void} opts.onStatus  'connecting' | 'open' | 'reconnecting' | 'closed'
 * @param {boolean} [opts.enabled=true]  false → don't connect (e.g. the player hasn't entered a name)
 * @returns {{ send: (msg: object) => boolean }}
 */
export function useSocket({ getIdentity, onMessage, onStatus, enabled = true }) {
  const socketRef = useRef(null)

  // The callbacks change on every render of the caller. Keeping the latest ones in a ref lets the
  // socket's event handlers call them without the effect below reconnecting each time.
  const handlersRef = useRef({ getIdentity, onMessage, onStatus })
  useEffect(() => {
    handlersRef.current = { getIdentity, onMessage, onStatus }
  })

  useEffect(() => {
    if (!enabled) return undefined

    // Per effect run. `disposed`: this run was cleaned up (unmount, or StrictMode's dev-only
    // mount → unmount → mount), so its socket must not touch state or reconnect. `finished`: a
    // terminal message arrived, so the session is over and no retry should happen.
    let disposed = false
    let finished = false
    let delay = BASE_DELAY_MS
    let retryTimer = null
    let openTimer = null

    function connect() {
      const ws = new WebSocket(socketUrl())
      socketRef.current = ws

      // A socket that hasn't opened in time is closed; onclose then schedules the retry.
      openTimer = setTimeout(() => ws.close(), CONNECT_TIMEOUT_MS)

      ws.onopen = () => {
        if (disposed) return
        clearTimeout(openTimer)
        handlersRef.current.onStatus('open')
        ws.send(JSON.stringify(handlersRef.current.getIdentity()))
      }

      ws.onmessage = (event) => {
        if (disposed) return
        let msg
        try {
          msg = JSON.parse(event.data)
        } catch {
          return // not JSON: ignore rather than crash
        }
        // A snapshot means the server accepted us. Only then is the backoff reset, so a server
        // that accepts the socket but closes it straight away is not hammered every 0.5 s.
        if (msg.type === 'session:snapshot') delay = BASE_DELAY_MS
        if (terminalReason(msg)) finished = true // the server closes the socket next
        handlersRef.current.onMessage(msg)
      }

      ws.onclose = () => {
        clearTimeout(openTimer)
        if (socketRef.current === ws) socketRef.current = null
        if (disposed) return
        if (finished) {
          handlersRef.current.onStatus('closed')
          return
        }
        handlersRef.current.onStatus('reconnecting')
        retryTimer = setTimeout(connect, withJitter(delay))
        delay = nextDelay(delay)
      }
      // onerror is always followed by onclose, which does the work, so it needs no handler.
    }

    connect()

    return () => {
      disposed = true
      clearTimeout(retryTimer)
      clearTimeout(openTimer)
      socketRef.current?.close()
      socketRef.current = null
    }
  }, [enabled])

  // Stable identity, so components can pass it down without re-rendering children.
  const send = useCallback((msg) => {
    const ws = socketRef.current
    if (!ws || ws.readyState !== WebSocket.OPEN) return false // dropped, never queued
    ws.send(JSON.stringify(msg))
    return true
  }, [])

  return { send }
}
