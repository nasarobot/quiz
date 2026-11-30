# Architecture

## Components
```
 Browser (React)                         Go server                              Supabase
┌──────────────────┐   REST (JSON)   ┌──────────────────────────────┐
│ Host dashboard   │ ──────────────► │ net/http handlers            │
│ (quiz CRUD)      │                 │  auth · quiz ·               │ ─────┐
└──────────────────┘                 │  session (create / history)  │      │
┌──────────────────┐   WebSocket     ├──────────────────────────────┤      ▼
│ Host live view   │ ◄─────────────► │ Registry ─► Hub per session  │ ─► PostgreSQL
│ Player screens   │                 │             │                │      ▲
└──────────────────┘                 │             ▼                │      │
                                     │        DB-writer goroutine   │ ─────┘
                                     └──────────────────────────────┘
```

## Two layers, two jobs
| | REST | WebSocket |
|---|---|---|
| Used for | Auth, quiz CRUD (whole quiz saved at once), creating a session, session history, post-session invalidation | Everything that happens live in a session, including moving between questions |
| Talks to | Postgres directly, via the feature's service | The session's hub |
| Auth | Host JWT in `Authorization: Bearer` header | Host JWT or player `private_id` in the first message (see `identity.md`) |
| Spec | `rest-api.md` | `ws-protocol.md` |

REST handlers never touch a hub's in-memory state, and WebSocket handlers never do CRUD.

## Routing and same origin
- Routing uses the Go standard library `http.ServeMux` (method + path patterns). No router
  dependency.
- The browser only ever talks to one origin. Vite's dev proxy (development) or the frontend web
  server (production) forwards `/api` and `/ws` to the backend, so the backend has no CORS
  handling and gorilla/websocket's default same-origin check passes.
- Single-service hosting (Render): the root `Dockerfile` builds one image in which the Go server
  also serves the built frontend (`STATIC_DIR`; `httpx.SPA` sends unknown paths to `index.html`,
  except `/api/` which stays a JSON 404). Same origin again, with no separate web server.

## Backend packages (feature-sliced)
| Package | Responsibility |
|---|---|
| `internal/auth` | Signup, login, JWT issue/verify, REST middleware |
| `internal/quiz` | Quiz CRUD; saving a quiz replaces all its questions in one transaction |
| `internal/question` | Question model and validation rules, used by `internal/quiz` (no endpoints of its own) |
| `internal/session` | REST: create session, list/get history, post-session invalidate. Live: registry, hub, client pumps |
| `internal/dbwriter` | The single answer-writing goroutine |
| `internal/db` | Postgres connection pool (`pgxpool`) |

Within a feature: `handler.go` (parse request → call service → write response), `service.go`
(logic and SQL), `model.go` (structs).

## Database connection
- Driver: `github.com/jackc/pgx/v5`. One `*pgxpool.Pool` is created at startup in `main.go` and
  passed to every service that needs it. There is no global database variable.
- The pool is safe for concurrent use: any goroutine may call it. Each call borrows a connection
  and returns it when done; if all connections are busy, the call waits for one to free up (or
  until its `context` deadline).
- Limits (Supabase free tier, shared): **max 10 connections**, idle connections closed after
  5 minutes, connections recycled after 30 minutes, health-checked every minute. Constants in
  `internal/db`.
- Connects through Supabase's session pooler URL (`DATABASE_URL`). pgx's default prepared-
  statement cache works in session mode.
- Every query takes a `context.Context`: the request's context for REST (cancelled if the client
  goes away), with a timeout for hub and DB-writer calls.
- The Supabase Data API is disabled; nothing talks to Supabase except this pool.

## Lifecycle of a live session
1. **Create (REST).** Host creates a session from a quiz: one transaction inserts the
   `sessions` row (`waiting`, new room code) and copies the questions into
   `session_questions`. No hub exists yet.
2. **First WebSocket connection.** The connection goroutine loads the session from Postgres (by
   session ID for the host, by room code for players) and asks the registry for its hub. If there
   is none, it loads the session's questions (still outside the registry) and asks the registry
   to create the hub with them. If two connections race to create it, the registry keeps the
   first hub and returns it to both.
   - **Server restart:** a live session lives only in its hub, so it does not survive a restart.
     If a hub would be created for a session that is already `active`, the connection goroutine
     marks the session `ended` instead and replies `session_ended`.
3. **Live.** All session state changes go through the hub (see `concurrency.md`).
4. **End.** The hub writes `ended`, broadcasts the final leaderboard, closes connections, tells
   the registry to remove it, and exits.

The hub's lifetime is tied to the session, not to the host's connection: it keeps running while
the host is away, until the host returns or the 10-minute host timeout ends the session.

## Database write paths
| What | Who writes | When | Why this path |
|---|---|---|---|
| Users | REST service | Signup | Plain CRUD |
| Quiz + all its questions | REST service | Each save (one transaction: update quiz, delete old questions, insert new) | Whole-quiz save |
| Session + question copies | REST service | Session creation | One transaction |
| Participant row | The joining player's connection goroutine | On `player:join`, **before** registering with the hub | Answers reference it, and players who never answer still appear in results. Doing it outside the hub means joins never stall a live session |
| Session / question status, timestamps | Hub | Start, publish, invalidate, complete, end | A few writes per question; blocking the hub for a few hundred ms is acceptable because answers are timestamped by readPump on receipt, not by the hub |
| Participant scores | Hub | End of each question (one statement for all) | See `schema.md` → Score handling |
| Answers | DB writer | Batched | High volume; see below |
| Post-session invalidation + score recalculation | REST service | On request | One transaction |

All writes use retry with backoff on transient errors. The hub sends its messages first and
writes to the database after, so a slow write never delays what people see; a failed write is
logged and the live session carries on from memory.

## Answer write path
```
readPump ──(answer + server timestamp)──► hub ──(validated, scored answer)──► dbwriter.answers ──► batch INSERT
```
- The hub validates, scores and updates in-memory totals immediately, so players and host see
  results without waiting for the database.
- The DB writer collects answers from **all** sessions and flushes when the batch reaches
  100 answers or every 500 ms, whichever comes first (constants in code).
- Inserts use `ON CONFLICT DO NOTHING`, so retrying a batch is safe.
- A batch that still fails after the retry limit is logged and dropped. Scores stay correct
  because `participants.score` is written separately by the hub.

## Retry with backoff
Transient failures (network blips, connection resets) are retried: 5 attempts, starting at
100 ms and doubling each time, capped at 2 s. Non-transient errors (constraint violations,
bad SQL) are not retried. Values are constants in code.

## Host absence
- The hub tracks whether a host connection is attached.
- On host disconnect it broadcasts `host disconnected` and starts a 10-minute timer; on host
  reconnect it stops the timer and broadcasts `host connected`.
- The same timer also starts when a hub is created without a host (a player connected first),
  so a session whose host never connects still ends.
- If the timer fires, the hub ends the session.
- See `flows/disconnect-reconnect.md`.
