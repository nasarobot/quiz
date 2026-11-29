# WebSocket Protocol

All live-session traffic. Phases and rules referenced here are defined in `states.md`; identity
rules in `identity.md`.

## Connection
- **Endpoint:** `GET /ws`, same origin as the page (proxied to the backend; see `rest-api.md`).
- **One connection = one role:** the host, or one player.
- **Envelope:** every message, in both directions, is a JSON text frame:
  ```json
  { "type": "area:event", "data": { } }
  ```
  `data` is omitted when a message has no payload.
- **Positions are 0-based**, as in the REST API: the first question is `position: 0`. Screens
  show `position + 1`.
- **Clients never send timestamps.** All times (`answered_at`, `started_at`, timers) are taken
  on the server. Network latency is treated as negligible.

### First message: identity
The first message must be `host:auth`, `player:join` or `player:rejoin`, within **5 seconds**
of connecting. Otherwise the server sends `error` and closes the connection.

### Reconnecting (client)
The frontend uses the browser's native `WebSocket` with a small hand-written reconnect hook (no
client library). Its rules:
- **Identity on every open.** The client sends its identity message from `onopen` on **every**
  open, not only the first.
- **No offline queue.** Messages the app tries to send while the socket is not open are dropped,
  never replayed later: a stale answer or host command sent ahead of the identity message would
  get the connection closed with `bad_message`.
- **Retry with backoff** after an unexpected close: 0.5 s doubling to a 10 s cap, with random
  jitter, reset after a successful open. An attempt that has not opened within 10 s is abandoned
  and retried.
- **Stop for good** after a terminal message: `session:ended`, `session:replaced`, or an `error`
  with code `unauthorized`, `session_not_found`, `session_ended` or `identity_timeout`. Retrying
  would only get the same answer (or, for `session:replaced`, fight the other tab).
- **Clean up on unmount:** close the socket, cancel any pending retry, and never reconnect
  afterwards.

### How a player's browser chooses join or rejoin
The browser keeps one `localStorage` entry per room code, e.g. key `quiz:player:K7QX2M` with
value `{private_id, public_id}`.
```
entry for this room code exists?
 ├─ no  → show name form → player:join {room_code, display_name}
 │        → session:joined → save entry immediately → session:snapshot
 └─ yes → player:rejoin {room_code, private_id}
          ├─ ok                → session:snapshot (name and score kept)
          ├─ session_not_found → delete entry → show name form (join afresh)
          └─ session_ended     → delete entry → show "This game has ended"
```
How the server answers a rejoin:
1. It looks for the **live** session using the room code (not ended), as for a join. If there is
   one, the hub checks the `private_id` against that session. A stale entry from an older game
   whose room code has since been reused is unknown there, so the reply is `session_not_found`
   and the player joins the new game.
2. Only if **no live session** uses the code does it check whether the `private_id` was a
   participant of a session with that code. If so, that game has ended (and the code is not
   reused yet): `session_ended`. Otherwise `session_not_found`.

So a reused room code always leads to the new game, and a player coming back to a finished game
(for example after a server restart ended it) is told it has ended.
- A second tab in the same browser rejoins as the same player and replaces the first tab's
  connection (`session:replaced`).

### Keep-alive and limits
| Setting | Value |
|---|---|
| Server ping interval | 10 s |
| Pong timeout (connection considered dead) | 20 s |
| Write deadline per message | 10 s |
| Max incoming message size | 4 KB (a larger message closes the connection with close code 1009) |

A closed tab or a reload closes the socket immediately and is detected at once; ping/pong only
matters for silent drops (network loss, sleeping device).

---

## Client → server

| Type | Sender | `data` | Valid when |
|---|---|---|---|
| `host:auth` | host | `{token, session_id}` | First message |
| `player:join` | player | `{room_code, display_name}` | First message; session `waiting` or `active` |
| `player:rejoin` | player | `{room_code, private_id}` | First message; session not `ended` |
| `host:start` | host | — | `lobby` |
| `host:publish` | host | — | `preview` |
| `host:invalidate` | host | — | `preview` |
| `host:next` | host | — | `reveal` |
| `host:end` | host | — | Any phase except `ended` |
| `player:answer` | player | `{position, selected_index}` | `open` |

- `display_name` is trimmed, 1–30 characters, and need not be unique.
- `room_code` is trimmed and upper-cased before lookup, so `k7qx2m` finds `K7QX2M`.
- `host:next` on the last question ends the session. `host:invalidate` on the last question also
  ends the session.
- `player:answer.position` guards against late answers: it must equal the open question's
  position. It is not an identity; the sender is always the participant bound to the connection.
- A message that is valid JSON but not allowed in the current phase gets `error`
  `invalid_state`; nothing changes.

---

## Server → client

| Type | To | When |
|---|---|---|
| `session:joined` | that player | After a successful `player:join` |
| `session:snapshot` | that connection | After every successful identity message |
| `player:joined` | host | A new participant joined (including late joins) |
| `player:left` | host | A participant's connection closed |
| `player:returned` | host | A participant reconnected |
| `host:status` | all players | Host connection dropped or came back |
| `question:preview` | host | Moving to a question (`host:start`, `host:next`, `host:invalidate`) |
| `question:get_ready` | all players | Same moments as `question:preview` |
| `question:open` | everyone | `host:publish` |
| `answer:accepted` | that player | Their answer was recorded |
| `answer:counts` | host | While `open`, at most every 250 ms when counts changed |
| `question:reveal` | everyone | Question timer expired |
| `question:result` | each player | Right after `question:reveal` |
| `session:ended` | everyone | `host:end`, last question done, or host timeout |
| `session:replaced` | the old connection | Same host / player connected again elsewhere; then closed |
| `error` | that connection | See error codes |

### Payloads

**`session:joined`** — the **only** message that ever contains `private_id`.
```json
{ "private_id": "uuid", "public_id": "uuid", "display_name": "Sam" }
```

**`player:joined`**
```json
{ "public_id": "uuid", "display_name": "Sam" }
```

**`player:left`**, **`player:returned`**
```json
{ "public_id": "uuid" }
```

**`host:status`**
```json
{ "connected": false }
```

**`question:preview`** (host)
```json
{ "position": 2, "total": 10, "text": "Capital of Japan?",
  "options": ["Osaka", "Tokyo", "Kyoto", "Nagoya"], "correct_index": 1, "time_limit_seconds": 20 }
```

**`question:get_ready`** (players)
```json
{ "position": 2, "total": 10 }
```

**`question:open`** — players' version; the host's version additionally has `correct_index`.
```json
{ "position": 2, "total": 10, "text": "Capital of Japan?",
  "options": ["Osaka", "Tokyo", "Kyoto", "Nagoya"], "remaining_ms": 20000 }
```
`remaining_ms` equals the question's full time limit. The client counts down from it locally for
display only; the server's timer decides when the question closes.

**`answer:accepted`**
```json
{ "position": 2 }
```

**`answer:counts`** (host) — one count per option; the total answered is the sum.
```json
{ "position": 2, "counts": [3, 5, 0, 1] }
```

**`question:reveal`** — identical for everyone (serialized once).
```json
{
  "position": 2,
  "correct_index": 1,
  "counts": [3, 5, 0, 1],
  "leaderboard": [
    { "public_id": "uuid", "display_name": "Sam", "score": 2840, "rank": 1 }
  ]
}
```
`leaderboard` is the top 10. Ties share a rank (1, 2, 2, 4).

**`question:result`** (each player) — the player's own outcome and standing.
```json
{ "position": 2, "selected_index": 1, "is_correct": true, "points_gained": 870, "score": 2840, "rank": 1 }
```
A player who did not answer gets `selected_index: null`, `is_correct: false`, `points_gained: 0`.

**`session:ended`** — identical for everyone. `leaderboard` contains **all** participants,
ranked. A player finds their own row by `public_id`.
```json
{ "leaderboard": [ { "public_id": "uuid", "display_name": "Sam", "score": 4210, "rank": 1 } ] }
```

**`error`**
```json
{ "code": "invalid_state", "message": "Question is not open" }
```

### `session:snapshot`
Sent after every successful identity message so the client can rebuild its whole state.
Fields not relevant to the current phase are omitted.

Host:
```json
{
  "role": "host",
  "session": { "id": "uuid", "room_code": "K7QX2M", "quiz_title": "World Capitals" },
  "phase": "open",
  "total": 10,
  "players": [ { "public_id": "uuid", "display_name": "Sam", "connected": true } ],
  "question": { "position": 2, "text": "…", "options": ["…"], "correct_index": 1,
                "time_limit_seconds": 20, "remaining_ms": 12400 },
  "counts": [3, 5, 0, 1],
  "leaderboard": [ ]
}
```

Player:
```json
{
  "role": "player",
  "you": { "public_id": "uuid", "display_name": "Sam", "score": 1970 },
  "session": { "room_code": "K7QX2M", "quiz_title": "World Capitals" },
  "phase": "open",
  "total": 10,
  "host_connected": true,
  "question": { "position": 2, "text": "…", "options": ["…"], "remaining_ms": 12400 },
  "answered_index": 1,
  "correct_index": 1,
  "counts": [3, 5, 0, 1],
  "result": { },
  "leaderboard": [ ]
}
```

| Field | Host | Player |
|---|---|---|
| `players` | always (full list, the only time it is sent whole) | — |
| `question` | `preview`, `open`, `reveal` (with `correct_index`) | `open`, `reveal`; in `preview` only `position` |
| `question.remaining_ms` | `open` — computed by the server (time limit − elapsed) | `open` — same |
| `answered_index` | — | `open`, once answered (omitted until then) |
| `counts` | `open` (live), `reveal` | `reveal` |
| `correct_index` | inside `question` | `reveal` |
| `result` | — | `reveal` (same shape as `question:result`) |
| `leaderboard` | `reveal` (top 10), `ended` (all) | `reveal` (top 10), `ended` (all) |
| `host_connected` | — | always |

---

## Error codes
| Code | Meaning | Connection |
|---|---|---|
| `bad_message` | Not valid JSON, not a text frame, unknown `type`, or bad `data` | Kept (closed if it was the first message) |
| `identity_timeout` | No identity message within 5 s | Closed |
| `unauthorized` | Invalid / expired JWT, or not the session's owner | Closed |
| `session_not_found` | Unknown room code / session ID, or `private_id` not in this session | Closed |
| `session_ended` | Session has ended | Closed |
| `invalid_state` | Command not allowed in the current phase | Kept |
| `answer_rejected` | Wrong position, already answered, option out of range, or too late | Kept |
| `server_error` | The server failed (e.g. the database was unreachable) while handling the identity message | Closed |

---

## Example: one question
```
host   → host:publish
       ← question:open {position:2, …, correct_index:1, remaining_ms:20000}      (host)
       ← question:open {position:2, …, remaining_ms:20000}                       (players)
player → player:answer {position:2, selected_index:1}
       ← answer:accepted {position:2}                                            (player)
       ← answer:counts {position:2, counts:[0,1,0,0]}                            (host, ≤ every 250 ms)
(timer expires)
       ← question:reveal {position:2, correct_index:1, counts:[…], leaderboard:[top 10]}   (everyone)
       ← question:result {position:2, selected_index:1, is_correct:true, …}      (each player)
host   → host:next
       ← question:preview {position:3, …}                                        (host)
       ← question:get_ready {position:3, total:10}                               (players)
```

## Constants (in code)
| Name | Value |
|---|---|
| Identity timeout | 5 s |
| Ping interval / pong timeout | 10 s / 20 s |
| Write deadline | 10 s |
| Max message size | 4 KB |
| `answer:counts` throttle | 250 ms |
| Host absence timeout | 10 min |
| Leaderboard size at reveal | 10 |
