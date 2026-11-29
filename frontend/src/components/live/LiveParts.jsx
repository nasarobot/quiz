// Small presentational pieces shared by the host and player live pages. Each takes plain props
// derived from the live reducer's state; none of them talks to the socket.

import { useEffect } from 'react'

/** Full-height centred message with an optional spinner: lobby, "Get ready", connecting… */
export function WaitingScreen({ title, subtitle, children, spinner = true }) {
  return (
    <div className="hero min-h-[50vh]">
      <div className="hero-content text-center flex-col gap-4">
        <h1 className="text-4xl font-bold">{title}</h1>
        {subtitle && <p className="text-lg text-base-content/70">{subtitle}</p>}
        {spinner && <span className="loading loading-dots loading-lg text-primary" />}
        {children}
      </div>
    </div>
  )
}

/** Sticky "Reconnecting…" banner shown while the socket is retrying. */
export function ReconnectingBanner({ show }) {
  if (!show) return null
  return (
    <div role="status" className="alert alert-warning sticky top-0 z-10 rounded-none justify-center">
      <span className="loading loading-spinner loading-sm" />
      <span>Connection lost. Reconnecting…</span>
    </div>
  )
}

/** A brief toast for non-fatal errors ("Time is up"). Dismisses itself after a few seconds. */
export function Notice({ message, onDismiss }) {
  useEffect(() => {
    if (!message) return undefined
    const id = setTimeout(onDismiss, 3500)
    return () => clearTimeout(id)
  }, [message, onDismiss])

  if (!message) return null
  return (
    <div className="toast toast-center toast-bottom z-20">
      <div role="alert" className="alert alert-error">
        <span>{message}</span>
      </div>
    </div>
  )
}

/**
 * Time left on the open question as a ring plus seconds. `deadline` is a local ms timestamp and
 * `totalMs` the question's full time limit; `now` comes from useNow.
 */
export function Countdown({ deadline, totalMs, now }) {
  // Clamped to the question's length: `now` can be a moment stale right after a question opens
  // (see useNow), which must not show more time than the question has.
  const leftMs = Math.min(Math.max(0, deadline - now), totalMs ?? Infinity)
  const seconds = Math.ceil(leftMs / 1000)
  const percent = totalMs > 0 ? Math.round((leftMs / totalMs) * 100) : 0
  const urgent = seconds <= 5
  return (
    <div
      className={`radial-progress font-mono text-2xl ${urgent ? 'text-error' : 'text-primary'}`}
      style={{ '--value': percent, '--size': '5rem', '--thickness': '0.5rem' }}
      role="progressbar"
      aria-valuenow={seconds}
      aria-label="Seconds left"
    >
      {seconds}
    </div>
  )
}

/**
 * The answer options as large buttons.
 * - Before reveal: `selected` is highlighted; `onPick` is called when enabled.
 * - At reveal (correctIndex set): the correct option is green, a wrong pick red.
 */
export function OptionGrid({ options, selected, correctIndex, disabled, onPick }) {
  const revealed = correctIndex != null
  return (
    <div className="grid gap-3 sm:grid-cols-2">
      {options.map((text, i) => {
        let style = 'btn-outline'
        if (revealed && i === correctIndex) style = 'btn-success'
        else if (revealed && i === selected) style = 'btn-error'
        else if (i === selected) style = 'btn-primary'
        return (
          <button
            key={i}
            type="button"
            // Highlighted options stay un-"disabled" so DaisyUI doesn't grey out their colour;
            // pointer-events-none makes them unclickable all the same.
            className={`btn btn-lg h-auto min-h-16 py-3 justify-start text-left normal-case ${style} ${disabled ? 'pointer-events-none' : ''}`}
            disabled={disabled && i !== selected && !(revealed && i === correctIndex)}
            onClick={() => !disabled && onPick?.(i)}
            aria-pressed={i === selected}
          >
            <span className="font-mono opacity-60">{String.fromCharCode(65 + i)}</span>
            <span className="flex-1">{text}</span>
            {i === selected && !revealed && <span className="badge badge-sm">Your answer</span>}
          </button>
        )
      })}
    </div>
  )
}

/** One bar per option with its answer count; the correct option is marked once known. */
export function CountsBars({ options, counts, correctIndex }) {
  if (!counts) return null
  const max = Math.max(1, ...counts)
  return (
    <ul className="space-y-2">
      {options.map((text, i) => (
        <li key={i}>
          <div className="flex justify-between text-sm">
            <span className={i === correctIndex ? 'text-success font-semibold' : ''}>
              {String.fromCharCode(65 + i)}. {text}
            </span>
            <span className="font-mono">{counts[i] ?? 0}</span>
          </div>
          <progress
            className={`progress w-full ${i === correctIndex ? 'progress-success' : 'progress-primary'}`}
            value={counts[i] ?? 0}
            max={max}
          />
        </li>
      ))}
    </ul>
  )
}

/** Ranked table. `highlightId` marks one row (the player's own). */
export function Leaderboard({ entries, highlightId, title = 'Leaderboard' }) {
  return (
    <div>
      <h2 className="text-xl font-bold mb-2">{title}</h2>
      {entries.length === 0 ? (
        <p className="text-base-content/60">No players.</p>
      ) : (
        <div className="overflow-x-auto">
          <table className="table table-zebra">
            <thead>
              <tr>
                <th className="w-12">#</th>
                <th>Name</th>
                <th className="text-right">Score</th>
              </tr>
            </thead>
            <tbody>
              {entries.map((e) => (
                <tr key={e.public_id} className={e.public_id === highlightId ? 'bg-primary/20 font-semibold' : ''}>
                  <td className="font-mono">{e.rank}</td>
                  <td>{e.display_name}</td>
                  <td className="text-right font-mono">{e.score}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </div>
  )
}
