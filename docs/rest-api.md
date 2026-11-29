# REST API

REST handles host auth, quiz authoring, session creation and session history. Everything that
happens during a live session goes over the WebSocket (`ws-protocol.md`). Players use no REST
endpoints.

## Conventions
- **Router:** Go standard library `net/http` (`http.ServeMux` with method + path patterns, e.g.
  `mux.HandleFunc("GET /api/quizzes/{id}", h)`; read params with `r.PathValue("id")`).
- **Base path:** `/api`. The WebSocket endpoint is `/ws`.
- **Same origin, no CORS.** In development, Vite's dev-server proxy forwards `/api` and `/ws` from
  `:5173` to the backend on `:8080`. In production, the frontend's web server proxies the same
  paths. The backend has no CORS handling.
- **JSON** request and response bodies, `Content-Type: application/json`.
  - Field names are `snake_case`, matching database columns.
  - IDs are UUID strings.
  - Timestamps are RFC 3339 in UTC (e.g. `2026-11-28T10:15:00Z`); `null` when not set.
  - Unknown request fields are ignored.
  - Request bodies are limited to 1 MB.
- **No pagination.**

## Authentication
- Every endpoint requires `Authorization: Bearer <jwt>` **except** `POST /api/auth/signup`,
  `POST /api/auth/login` and `GET /api/health`.
- One middleware in `internal/auth` verifies the token and puts the user ID in the request
  context. Handlers read it from there.
- **Ownership:** a host can only access their own quizzes and sessions. Anything owned by
  another host returns `404 not_found`, so IDs cannot be probed.

### JWT
| | |
|---|---|
| Library | `github.com/golang-jwt/jwt/v5` |
| Algorithm | HS256 |
| Secret | `JWT_SECRET` environment variable (at least 32 random bytes) |
| Claims | `sub` = `users.id`, `iat`, `exp` |
| Lifetime | 7 days. No refresh token. |
| Storage (frontend) | `localStorage` |
| Logout | Client deletes the token. No endpoint. |

On any `401`, the frontend clears the token and redirects to login.

## Errors
Every error response has this shape:
```json
{
  "error": {
    "code": "validation_failed",
    "message": "Invalid input",
    "fields": { "title": "required", "questions[2].options": "must have 2 to 4 items" }
  }
}
```
`fields` is present only for `validation_failed`.

| Status | `code` | When |
|---|---|---|
| 400 | `bad_request` | Body is not valid JSON or exceeds the size limit |
| 401 | `unauthorized` | Missing, invalid or expired token |
| 401 | `invalid_credentials` | Login with wrong email or password (same response for both) |
| 404 | `not_found` | Resource does not exist or belongs to another host |
| 409 | `email_taken` | Signup with an existing email |
| 409 | `invalid_state` | Action not allowed in the current session/question state |
| 422 | `validation_failed` | Input failed validation; see `fields` |
| 500 | `internal` | Unexpected server error. Details are logged, never returned. |

---

## Health

### `GET /api/health` — public
`200`
```json
{ "status": "ok" }
```

---

## Auth

### `POST /api/auth/signup` — public
Request
```json
{ "email": "host@example.com", "password": "correct horse battery" }
```
`201`
```json
{ "token": "<jwt>", "user": { "id": "uuid", "email": "host@example.com" } }
```
Validation
- `email`: trimmed and lowercased; contains `@`; at most 254 characters.
- `password`: 8 to 72 **bytes**. bcrypt ignores everything after 72 bytes, so longer passwords
  are rejected rather than silently truncated.

Errors: `409 email_taken`, `422 validation_failed`.

### `POST /api/auth/login` — public
Request and `200` response: same shapes as signup.
Errors: `401 invalid_credentials`, `422 validation_failed`.

### `GET /api/auth/me`
Used by the frontend on page load to check a stored token.
`200`
```json
{ "id": "uuid", "email": "host@example.com" }
```

---

## Quizzes
A quiz is always saved **whole**: title plus the complete, ordered list of questions, in one
request. The server replaces all of the quiz's questions in one transaction (delete old rows,
insert new ones, `position` = array index). This is safe because sessions use their own copies
of questions (see `schema.md` → Snapshot rule), so nothing else references question IDs.

### Quiz object
```json
{
  "id": "uuid",
  "title": "World Capitals",
  "questions": [
    {
      "id": "uuid",
      "position": 0,
      "text": "Capital of Japan?",
      "options": ["Osaka", "Tokyo", "Kyoto", "Nagoya"],
      "correct_index": 1,
      "time_limit_seconds": 20
    }
  ],
  "created_at": "2026-11-28T10:00:00Z",
  "updated_at": "2026-11-28T10:05:00Z"
}
```
Question IDs change on every save; clients must not rely on them across saves.

### Quiz input (body of `POST` and `PUT`)
```json
{
  "title": "World Capitals",
  "questions": [
    { "text": "Capital of Japan?", "options": ["Osaka", "Tokyo", "Kyoto", "Nagoya"],
      "correct_index": 1, "time_limit_seconds": 20 }
  ]
}
```
Validation (all strings trimmed first)
| Field | Rule |
|---|---|
| `title` | 1–200 characters |
| `questions` | Array, 0–100 items (may be empty while drafting) |
| `questions[i].text` | 1–500 characters |
| `questions[i].options` | 2–4 items, each 1–200 characters |
| `questions[i].correct_index` | `0 <= correct_index < len(options)` |
| `questions[i].time_limit_seconds` | 5–120; defaults to 20 if omitted |

Field error keys use the form `questions[2].options`; a problem with one option's text uses
`questions[2].options[1]`.

### `GET /api/quizzes`
The host's quizzes, most recently updated first.
`200`
```json
[
  {
    "id": "uuid",
    "title": "World Capitals",
    "question_count": 10,
    "session_count": 2,
    "last_played_at": "2026-11-20T18:00:00Z",
    "updated_at": "2026-11-28T10:05:00Z"
  }
]
```
`session_count = 0` / `last_played_at = null` means the quiz has not been played yet. Both count
only sessions that were started; a session created but never started doesn't count.

### `POST /api/quizzes`
Body: quiz input. `201`: quiz object.
Errors: `422 validation_failed`.

### `GET /api/quizzes/{id}`
`200`: quiz object. Errors: `404`.

### `PUT /api/quizzes/{id}`
Body: quiz input. Replaces the title and all questions. `200`: quiz object.
Allowed at any time, including while a session of this quiz is live; only sessions created
afterwards see the changes.
Errors: `404`, `422 validation_failed`.

### `DELETE /api/quizzes/{id}`
`204`, no body. Past sessions of the quiz remain (their `quiz_id` becomes `null`).
Errors: `404`.

---

## Sessions

### `POST /api/quizzes/{id}/sessions`
Creates a session in `waiting` with a new room code and copies the quiz's questions into it
(one transaction). The live hub is created later, when the first WebSocket connects.
`201`
```json
{ "id": "uuid", "room_code": "K7QX2M", "status": "waiting" }
```
Errors: `404`, `422 validation_failed` (quiz has no questions).

### `GET /api/sessions`
The host's sessions, newest first. Sessions in `waiting` or `active` are shown on the dashboard
with a **Rejoin** link to the live view.
`200`
```json
[
  {
    "id": "uuid",
    "quiz_title": "World Capitals",
    "room_code": "K7QX2M",
    "status": "ended",
    "participant_count": 14,
    "created_at": "2026-11-20T17:40:00Z",
    "started_at": "2026-11-20T17:45:00Z",
    "ended_at": "2026-11-20T18:00:00Z"
  }
]
```

### `GET /api/sessions/{id}`
Session details and results.
`200`
```json
{
  "id": "uuid",
  "quiz_id": "uuid or null",
  "quiz_title": "World Capitals",
  "room_code": "K7QX2M",
  "status": "ended",
  "created_at": "2026-11-20T17:40:00Z",
  "started_at": "2026-11-20T17:45:00Z",
  "ended_at": "2026-11-20T18:00:00Z",
  "questions": [
    {
      "id": "uuid",
      "position": 0,
      "text": "Capital of Japan?",
      "options": ["Osaka", "Tokyo", "Kyoto", "Nagoya"],
      "correct_index": 1,
      "time_limit_seconds": 20,
      "status": "completed",
      "answer_count": 13,
      "correct_count": 9
    }
  ],
  "leaderboard": [
    { "public_id": "uuid", "display_name": "Sam", "score": 4210, "rank": 1 }
  ]
}
```
- `leaderboard` contains all participants, ranked by score; ties share a rank (1, 2, 2, 4).
- `private_id` is never included.
- For a live session, scores reflect the last completed question.

Errors: `404`.

### `POST /api/sessions/{id}/questions/{question_id}/invalidate`
Marks a completed question of an ended session as `invalidated` and recalculates every
participant's score from the answers to the remaining `completed` questions (one transaction;
answers are kept; an interrupted question, left `active`, never counts).
`200`: the updated session, same shape as `GET /api/sessions/{id}`.
Errors: `404`, `409 invalid_state` (session not `ended`, or question not `completed`).

---

## Endpoint summary
| Method | Path | Auth |
|---|---|---|
| GET | `/api/health` | public |
| POST | `/api/auth/signup` | public |
| POST | `/api/auth/login` | public |
| GET | `/api/auth/me` | JWT |
| GET | `/api/quizzes` | JWT |
| POST | `/api/quizzes` | JWT |
| GET | `/api/quizzes/{id}` | JWT |
| PUT | `/api/quizzes/{id}` | JWT |
| DELETE | `/api/quizzes/{id}` | JWT |
| POST | `/api/quizzes/{id}/sessions` | JWT |
| GET | `/api/sessions` | JWT |
| GET | `/api/sessions/{id}` | JWT |
| POST | `/api/sessions/{id}/questions/{question_id}/invalidate` | JWT |
