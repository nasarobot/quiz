# Realtime Multiplayer Quiz Platform

A live quiz game in the style of Kahoot. A host writes a quiz, starts a session and gets a room
code; players join from their phones with the code and a name, answer each question against
the clock, and see a leaderboard after every question. Faster correct answers score more.

- **Backend:** Go, `gorilla/websocket`, PostgreSQL (Supabase) via `pgx`
- **Frontend:** React (Vite), Tailwind CSS + DaisyUI

## Features

**Host**
- Sign up / log in (email + password, JWT).
- Create, edit and delete quizzes: multiple-choice questions with 2–4 options and a time limit.
- Start a session and run it live: see players join and leave, preview each question privately,
  publish it, watch answer counts come in, reveal, move on, end at any time.
- Skip a question during its preview; after the session, invalidate a question that turned out
  to be wrong. Scores are recalculated and the answers are kept.
- Review past sessions with their final leaderboard and per-question results.

**Player**
- Join with a room code and a display name, no account.
- See the question and a countdown, answer, then get the correct answer, points gained, rank
  and the top 10.
- Refresh the page or lose the connection and come back as the same player, score intact.

## Architecture

### Components
```mermaid
flowchart LR
    subgraph Browser
        Dash["Host dashboard<br/>(quiz CRUD, results)"]
        Live["Host live view<br/>Player screens"]
    end
    Proxy["nginx (production)<br/>Vite dev proxy (development)"]
    subgraph Server["Go server"]
        REST["REST handlers<br/>net/http ServeMux"]
        WS["/ws connection goroutines"]
        Reg["Registry"]
        Hubs["Hub per live session"]
        Writer["DB writer"]
    end
    PG[("PostgreSQL<br/>Supabase")]

    Dash -- "REST /api (JWT)" --> Proxy
    Live -- "WebSocket /ws" --> Proxy
    Proxy --> REST
    Proxy --> WS
    REST --> PG
    WS -- "load session, insert participant" --> PG
    WS -- "get / create hub" --> Reg
    Reg -- starts --> Hubs
    WS -- "register, messages" --> Hubs
    Hubs -- "status and score writes" --> PG
    Hubs -- "scored answers" --> Writer
    Writer -- "batched INSERT" --> PG
```

- **REST is for CRUD only** (auth, quizzes, creating a session, results, post-session
  invalidation). **The WebSocket is for live sessions only.** Neither touches the other's state.
- The browser only ever talks to one origin: nginx (or Vite in development) forwards `/api` and
  `/ws` to the backend, so the backend has no CORS code.

### Goroutines and channels
```mermaid
flowchart TB
    Conn["Connection goroutine<br/>(one per socket; becomes readPump)"]
    WP["writePump<br/>(one per socket)"]
    Reg["Registry<br/>owns map sessionID → hub"]
    Hub["Hub<br/>(one per live session)<br/>owns players, scores, phase, timers"]
    DBW["DB writer<br/>owns the pending batch"]

    Conn -- "registry.requests (unbuffered)<br/>get / create / remove + reply channel" --> Reg
    Conn -- "hub.register (unbuffered)" --> Hub
    Conn -- "hub.inbound (buffer 256)<br/>messages stamped with server time" --> Hub
    Conn -- "hub.unregister (unbuffered)" --> Hub
    Hub -- "client.send (buffer 64)<br/>non-blocking; slow client is dropped" --> WP
    Hub -- "dbwriter.answers (buffer 4096)<br/>answer values, not pointers" --> DBW
```

Every piece of shared state has exactly **one goroutine that owns it**; others send it a message
on a channel. That is why the session code has no `sync.Mutex`. Every send to a hub also selects
on the hub's `done` channel, so nothing blocks forever on a session that has ended.

Details: [`docs/architecture.md`](docs/architecture.md), [`docs/concurrency.md`](docs/concurrency.md).

## Design decisions

- **Hub per session, no locks.** Each live session is one goroutine running a
  `for { select { … } }` loop over registrations, disconnects, messages and timers
  (`time.Timer` channels, never `time.AfterFunc`). Messages that are the same for everyone are
  serialized once and the same bytes go to every client.
- **Two IDs per player.** On join a player gets a random `private_id` (kept in `localStorage`,
  sent only to that player, used to rejoin) and a `public_id` (shown on leaderboards). Identity
  is checked once per connection, in its first message; after that the connection *is* the
  identity, so messages never carry a player ID that could be forged.
  ([`docs/identity.md`](docs/identity.md))
- **Server-timestamped answers, speed bonus.** The readPump stamps each answer the moment it
  arrives. A correct answer is worth `1000 − 500 × elapsed / time_limit` points (integer
  maths): 1000 if instant, 500 at the last moment; wrong answers 0. Ties share a rank
  (1, 2, 2, 4). ([`docs/scoring.md`](docs/scoring.md))
- **One batched answer writer.** Hubs hand every scored answer to a single DB-writer goroutine,
  which inserts answers from all sessions in one statement at 100 answers or every 500 ms,
  retries transient failures with backoff, and flushes on shutdown. `ON CONFLICT DO NOTHING`
  makes a retried batch harmless. Scores never wait for the database: the hub keeps them in
  memory and writes all totals once per question.
- **Reconnects.** After every (re)connect the server sends a full state snapshot, so the client
  rebuilds its screen from scratch. A newer connection for the same player or host replaces the
  older one; a late disconnect from a replaced socket is ignored. The frontend's reconnect hook
  is hand-written: identity on every open, no offline queue, backoff with jitter, and a stop on
  terminal messages. ([`docs/flows/disconnect-reconnect.md`](docs/flows/disconnect-reconnect.md))
- **Host absence.** If the host disconnects, players see "Waiting for the host"; an open question
  still finishes. After 10 minutes without a host the session ends.
- **Question status survives crashes.** Each question in a session is `pending`, `active`,
  `completed` or `invalidated`. If the server stops mid-question, the session is ended on the
  next connection and that question stays `active`: it shows as "Interrupted, not scored", and
  only `completed` questions ever count. ([`docs/states.md`](docs/states.md))
- **One frontend reducer.** Every live message goes through a single `useReducer`; screens
  ("Get ready", "Waiting for next question", "Waiting for the host") are derived from its state,
  not stored.

## Tech stack

| Area | Choice |
|---|---|
| HTTP routing | Go standard library `net/http` `ServeMux` (method + path patterns), no router library |
| WebSocket | `github.com/gorilla/websocket` |
| Database | PostgreSQL on Supabase, `github.com/jackc/pgx/v5` with one shared pool (max 10 connections), session pooler URL |
| Auth | bcrypt passwords (`golang.org/x/crypto/bcrypt`), HS256 JWT (`github.com/golang-jwt/jwt/v5`), no OAuth |
| Frontend | React 19, Vite, `react-router` (declarative), Tailwind CSS 4, DaisyUI 5 (theme `abyss`) |
| Live client | Native `WebSocket` + a hand-written reconnect hook; state in one `useReducer` |
| Tests | Go `testing` (plus the race detector); Node's built-in `node:test` for the frontend logic |
| Fonts | Space Grotesk (headings), Inter (body), JetBrains Mono (numbers) |

## Repository layout
```
backend/
  cmd/server/main.go       entrypoint: config, pool, routes, live sessions, graceful shutdown
  internal/auth/           signup, login, JWT, middleware
  internal/quiz/           quiz CRUD (a quiz is saved whole: title + all questions)
  internal/question/       question model and validation
  internal/session/        REST: create, history, results, invalidate
                           live: registry, hub, client pumps, /ws handler, messages, scoring
  internal/dbwriter/       the batched answer-writer goroutine
  internal/db/             connection pool, retry with backoff
frontend/
  src/live/                socket hook, reducer, screen selectors (with node:test tests)
  src/pages/               login, quizzes, editor, host live view, join, player, results
  nginx.conf               production: serves the build, proxies /api and /ws
docs/                      the contract: architecture, schema, states, REST API, WebSocket protocol
docker-compose.yml         full stack
```

## Setup

Everything runs in Docker; there is no need to install Go or Node.

### 1. Database (Supabase)
1. Create a Supabase project.
2. In the SQL editor, run the `create table` statements from [`docs/schema.md`](docs/schema.md),
   in order (users, quizzes, questions, sessions, session_questions, participants, answers).
3. Copy the **session pooler** connection string (Project → Connect → Session pooler). Use this
   one, not the direct connection (IPv6 only) or the transaction pooler (port 6543).

### 2. Configuration
```bash
cp backend/.env.example backend/.env
```
Set `DATABASE_URL` to the session pooler URL and `JWT_SECRET` to at least 32 random bytes
(`openssl rand -hex 32`). `backend/.env` is gitignored.

### 3. Run the full stack
```bash
docker compose up --build
```
Open http://localhost:3000. Sign up, create a quiz, press **Start session**, and open the
join link (or the home page with the room code) in another browser or on a phone.

### Development mode
Backend with live code (from the repo root):
```bash
docker run --rm -it --user $(id -u):$(id -g) -p 8080:8080 --env-file $(pwd)/backend/.env -v $(pwd)/backend:/app -w /app -v $HOME/.cache/quiz-go/pkg:/go/pkg -v $HOME/.cache/quiz-go/build:/tmp/gocache -e GOCACHE=/tmp/gocache golang:1.27.1-alpine3.24 go run ./cmd/server
```
Frontend dev server with hot reload. Install the packages once, then start Vite:
```bash
docker run --rm -it --user $(id -u):$(id -g) -v $(pwd)/frontend:/app -w /app -v $HOME/.cache/quiz-npm:/tmp/npmcache -e npm_config_cache=/tmp/npmcache node:24.21.0-alpine3.24 npm install
```
```bash
docker run --rm -it --user $(id -u):$(id -g) --network host -v $(pwd)/frontend:/app -w /app -v $HOME/.cache/quiz-npm:/tmp/npmcache -e npm_config_cache=/tmp/npmcache node:24.21.0-alpine3.24 npm run dev
```
Open http://localhost:5173. The Vite dev server proxies `/api` and `/ws` to `localhost:8080`
(set `API_TARGET` to change it). The Node container uses `--network host` so that proxy can
reach the backend.

### Deploying to Render (one service)
The root [`Dockerfile`](Dockerfile) builds a single image: the Go server serves the API, the
WebSocket and the built frontend from one origin.
1. Render → New → Web Service → this repository, runtime **Docker** (root `Dockerfile`).
2. Environment variables: `DATABASE_URL` and `JWT_SECRET` (as in `.env.example`). Render sets
   `PORT` itself.
3. Health check path: `/api/health`.

On the free plan the service sleeps after about 15 minutes without traffic (the next visit takes
30–60 s), and a restart or redeploy ends any live sessions.

### Ports
| Port | What |
|---|---|
| `8080` | Go backend (REST under `/api`, WebSocket at `/ws`) |
| `5173` | Vite dev server (development) |
| `3000` | nginx serving the production build (`docker compose`) |

## Tests
```bash
# Backend unit tests (fake store and fake clients; no database needed)
docker run --rm --user $(id -u):$(id -g) -v $(pwd)/backend:/app -w /app -e GOCACHE=/tmp/gocache -e GOMODCACHE=/tmp/gomod golang:1.27.1-alpine3.24 go test ./...

# Backend with the race detector (needs cgo, so the Debian-based image)
docker run --rm --user $(id -u):$(id -g) -v $(pwd)/backend:/app -w /app -e GOCACHE=/tmp/gocache -e GOMODCACHE=/tmp/gomod -e CGO_ENABLED=1 golang:1.27.1-bookworm go test -race ./...

# Frontend logic tests and lint (after the npm install above)
docker run --rm --user $(id -u):$(id -g) -v $(pwd)/frontend:/app -w /app node:24.21.0-alpine3.24 sh -c "npm test && npm run lint"
```

## Documentation
[`docs/README.md`](docs/README.md) indexes the design documents, which are the contract between
backend and frontend: architecture, concurrency, database schema (with the SQL), states,
identity, REST API, WebSocket protocol, scoring, and the live-session and reconnect flows.

## Known limitations
- **One server instance.** Live sessions are held in the server's memory (no Redis or message
  broker, by design), so they cannot be spread across several servers.
- **A restart ends live sessions.** Sessions that were running are ended when someone next
  connects; players waiting in a lobby that was not started yet have to join again.
- **No OAuth**, by design: email and password only.
