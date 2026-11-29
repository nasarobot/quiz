import { Link } from 'react-router'

const dateFormat = new Intl.DateTimeFormat(undefined, { dateStyle: 'medium', timeStyle: 'short' })

/** Finished sessions, newest first, each linking to its results page. Renders nothing if none. */
export default function PastSessions({ sessions }) {
  if (sessions.length === 0) return null
  return (
    <section className="mt-10">
      <h2 className="text-2xl font-bold mb-3">Past sessions</h2>
      <div className="overflow-x-auto">
        <table className="table table-zebra bg-base-200 rounded-box">
          <thead>
            <tr>
              <th>Quiz</th>
              <th>Played</th>
              <th className="text-right">Players</th>
              <th />
            </tr>
          </thead>
          <tbody>
            {sessions.map((s) => (
              <tr key={s.id}>
                <td className="font-semibold">{s.quiz_title}</td>
                <td className="text-base-content/70">
                  {/* A session ended from the lobby never started; show when it was created. */}
                  {dateFormat.format(new Date(s.started_at ?? s.created_at))}
                  {s.started_at == null && <span className="badge badge-ghost badge-sm ml-2">not started</span>}
                </td>
                <td className="text-right font-mono">{s.participant_count}</td>
                <td className="text-right">
                  <Link to={`/sessions/${s.id}`} className="btn btn-sm btn-ghost">
                    Results
                  </Link>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </section>
  )
}
