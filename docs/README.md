# Docs

These documents are the contract between backend and frontend work. Code must match them; if
code needs to deviate, update the relevant document in the same change.

| Document | Covers |
|---|---|
| [architecture.md](architecture.md) | Components, REST vs WebSocket, packages, session lifecycle, database write paths |
| [concurrency.md](concurrency.md) | Goroutines, channels, state ownership, no-lock rules and pitfalls |
| [schema.md](schema.md) | Tables, SQL to create them in Supabase, indexes, score handling |
| [states.md](states.md) | Session and question statuses, hub phases, answer / join / leaderboard rules |
| [identity.md](identity.md) | Host JWT, player `private_id` / `public_id`, per-connection identity |
| [rest-api.md](rest-api.md) | Endpoints, request/response shapes, validation, error format, JWT |
| [ws-protocol.md](ws-protocol.md) | Message types, payloads, valid phases, snapshot, join vs rejoin, error codes, constants |
| [scoring.md](scoring.md) | Speed-bonus formula, when points are calculated, ranking and ties |
| [flows/live-session.md](flows/live-session.md) | Host and player steps through one session |
| [flows/disconnect-reconnect.md](flows/disconnect-reconnect.md) | Snapshots, player and host disconnect / reconnect, edge cases |

## Reading order
- **Backend REST work:** `architecture.md` → `schema.md` → `identity.md` → `rest-api.md`
- **Backend live-session work:** `architecture.md` → `concurrency.md` → `states.md` →
  `ws-protocol.md` → `scoring.md` → flows
- **Frontend work:** `states.md` → flows → `rest-api.md` → `ws-protocol.md`
