import { useEffect, useState } from 'react'

// Temporary setup check: shows the theme and fonts, and calls the backend through the proxy.
// Replaced by the real app (routing, login, dashboard) in phase 2.
export default function App() {
  const [health, setHealth] = useState('checking…')

  useEffect(() => {
    fetch('/api/health')
      .then((res) => (res.ok ? res.json() : Promise.reject(new Error(`HTTP ${res.status}`))))
      .then((body) => setHealth(body.status))
      .catch((err) => setHealth(`unreachable (${err.message})`))
  }, [])

  return (
    <main className="min-h-screen grid place-items-center p-6">
      <div className="card bg-base-200 w-full max-w-md shadow-xl">
        <div className="card-body gap-4">
          <h1 className="card-title text-3xl">Quiz setup check</h1>
          <p>Body text in Inter. Headings in Space Grotesk.</p>
          <p className="font-mono text-2xl">K7QX2M · 4210 pts</p>
          <div className="flex items-center gap-2">
            <span>Backend:</span>
            <span className={`badge ${health === 'ok' ? 'badge-success' : 'badge-warning'}`}>
              {health}
            </span>
          </div>
          <div className="card-actions justify-end">
            <button className="btn btn-primary">Primary</button>
            <button className="btn btn-secondary">Secondary</button>
          </div>
        </div>
      </div>
    </main>
  )
}
