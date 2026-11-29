import { useEffect, useState } from 'react'

/**
 * The current time (ms), refreshed every `intervalMs` while `active`. Used for countdowns: the
 * server decides when a question closes, this only keeps the display moving.
 *
 * While inactive the value is not updated, so it can be old by the time `active` turns on. The
 * effect therefore refreshes it straight away (setTimeout 0) rather than waiting for the first
 * interval tick; callers should still not trust the very first render after activation.
 */
export function useNow(active, intervalMs = 250) {
  const [now, setNow] = useState(() => Date.now())

  useEffect(() => {
    if (!active) return undefined
    const tick = () => setNow(Date.now())
    const first = setTimeout(tick, 0)
    const id = setInterval(tick, intervalMs)
    return () => {
      clearTimeout(first)
      clearInterval(id)
    }
  }, [active, intervalMs])

  return now
}
