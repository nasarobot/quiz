// The live-session state for one page: the reducer plus the socket. Pages use this hook and read
// state; they never handle socket messages themselves.

import { useCallback, useReducer } from 'react'
import { liveReducer, initialState } from './liveReducer.js'
import { useSocket } from './useSocket.js'

/**
 * @param {object} opts
 * @param {() => object} opts.getIdentity  first message for each (re)connect
 * @param {(msg: object) => void} [opts.onMessage]  side effects per message (e.g. localStorage),
 *   called before the message is dispatched
 * @param {boolean} [opts.enabled=true]
 */
export function useLiveSession({ getIdentity, onMessage, enabled = true }) {
  const [state, dispatch] = useReducer(liveReducer, initialState)

  const { send } = useSocket({
    enabled,
    getIdentity,
    onStatus: (status) => dispatch({ type: 'local/connection', status }),
    onMessage: (msg) => {
      onMessage?.(msg)
      // receivedAt is stamped here, not in the reducer, so the reducer stays pure.
      dispatch({ type: msg.type, data: msg.data, receivedAt: Date.now() })
    },
  })

  /** Player: answer the open question. */
  const answer = useCallback(
    (position, selectedIndex) => {
      if (send({ type: 'player:answer', data: { position, selected_index: selectedIndex } })) {
        dispatch({ type: 'local/answerSent', index: selectedIndex })
      }
    },
    [send],
  )

  /** Host: send a command such as 'host:start'. */
  const command = useCallback((type) => send({ type }), [send])

  const dismissNotice = useCallback(() => dispatch({ type: 'local/dismissNotice' }), [])

  return { state, answer, command, dismissNotice }
}
