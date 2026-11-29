# Concurrency Model

**Rule: every piece of shared application state has exactly one owning goroutine. Other
goroutines never touch it directly; they send the owner a message on a channel.** This is why
the session code needs no `sync.Mutex`.

(Libraries such as the Postgres pool and Go channels themselves lock internally. The rule is
about this application's own state.)

## Who owns what
| State | Owner | Usual alternative avoided |
|---|---|---|
| Map of session ID → hub | Registry goroutine | `map` + `sync.Mutex` |
| A session's participants, scores, phase, current question, in-memory caches (below) | That session's hub goroutine | Mutex on a session struct |
| Writing to one WebSocket connection | That connection's writePump | Mutex around `conn.WriteMessage` (gorilla allows one writer at a time) |
| Question timer and host-absence timer | Hub (via `time.Timer` channels in its `select`) | `time.AfterFunc`, whose callback runs on another goroutine |
| Pending answer batch | DB-writer goroutine | Mutex on a slice |

Host commands (start, publish, invalidate, next, end) arrive over the WebSocket and are applied
by the hub. The REST layer never modifies a live session.

## Goroutines
```
 HTTP request ──► [net/http handler]      one per request (created by the stdlib)
                        │ get-or-create hub
                        ▼
                  [Registry]  ×1          owns map[sessionID]*Hub
                        │ starts / removes
                        ▼
 ┌──────────────── [Hub]  ×1 per live session ───────────────────┐
 │ owns participants, scores, phase, timers                      │
 │   ▲ register / unregister / inbound        │ client.send      │
 │   │                                        ▼                  │
 │ [readPump] ×1 per connection      [writePump] ×1 per conn.    │
 └───────────────────────────────────────────────────────────────┘
                        │ answers (buffered)
                        ▼
                  [DB writer]  ×1         owns the batch buffer
```

| Goroutine | Count | Job |
|---|---|---|
| net/http handler | per request | REST requests. For `/ws` it is the **connection goroutine**: upgrades the connection, reads the first (identity) message, does that identity's database work (verify host ownership, look up the room code, insert a joining player's participant row), finds the hub, starts writePump, registers with the hub, then **becomes the readPump** |
| Registry | 1 | Get, create and remove hubs. Map operations only: the connection goroutine loads the session and its questions from Postgres *before* asking to create, so the registry never blocks on the database |
| Hub | 1 per live session | Single `for { select { ... } }` loop handling one event at a time. Rejoin is checked against an in-memory `private_id → participant` map, with no database lookup |
| readPump | 1 per connection (the connection goroutine, after registering) | Reads messages, stamps answers with server time on receipt, forwards to the hub |
| writePump | 1 per connection | Drains the connection's send channel to the socket; sends keep-alive pings |
| DB writer | 1 | Collects answers from all hubs; flushes on size or ticker; retries with backoff |

## Channels
| Channel | Direction | Buffered | Notes |
|---|---|---|---|
| `registry.requests` | handler → registry | no | `get`, `create` (with the loaded session data) or `remove`. Each request carries its own reply channel (request/response over channels) |
| `hub.register` | handler → hub | no | A connection whose identity has been checked. The hub replies only through that client's `send` channel (`session:joined`, snapshot, or `error` then close), never on a separate reply channel |
| `hub.unregister` | readPump → hub | no | Sent when the socket closes |
| `hub.inbound` | readPump → hub | 256 | Answers and host commands, tagged with the sending connection; the hub maps that connection to the host or a participant |
| `client.send` | hub → writePump | yes | If full, the hub drops that client instead of blocking the whole session. Closed by whoever owns the client: the hub once a registration has been delivered to it (accepted or rejected), otherwise the connection goroutine. Closing it tells writePump to send a close frame and exit |
| `dbwriter.answers` | hub → DB writer | yes, generous | Scored answers |
| `time.Timer.C` / `time.Ticker.C` | runtime → hub / DB writer | built in | Question timer, host timeout, 250 ms answer-counts ticker (running only while a question is open), DB flush ticker |
| `done` (or `context.Context`) | closer → everyone | — | **Closed** to signal shutdown |

## Shutdown
On Ctrl+C / `docker stop`, `main` stops things in an order where each step only stops what
nothing still needs:
1. The HTTP server stops accepting requests and waits for in-flight REST requests. (Upgraded
   WebSocket connections are not HTTP requests any more, so it does not wait for them.)
2. The registry's context is cancelled. The registry stops taking requests (closes `done`), every
   hub closes its connections and exits, and the registry waits for each hub's `done` before
   closing its own "stopped" channel. A hub ending at that moment calls `Remove`, which returns
   at once because the registry's `done` is already closed.
3. Once no hub can submit an answer, the DB writer is stopped and flushes what it holds.
4. The database pool is closed.

Sessions are not ended in the database at shutdown; the server-restart rule
(`architecture.md` → Lifecycle) ends them when someone next connects.

## Hub in-memory caches
The hub keeps everything a live session needs in memory, so no live-session event reads from
Postgres or recomputes from scratch:

| Cache | Contents | Updated | Used for |
|---|---|---|---|
| Participants | `public_id` → name, score, attached connection, connected flag | Join, leave, return, end of each question | Player list, rejoin lookup, scores |
| Current-question answers | `map[public_id]answer` (selected index, correct, points, server time) | Each accepted answer; **cleared when the next question's preview starts** | Duplicate rejection, `question:result`, `answered_index` in snapshots |
| Current-question counts | `[]int`, one per option | Each accepted answer | `answer:counts`, `question:reveal` |
| Ranked leaderboard | Participants sorted by score with ranks | **Once per reveal** (and at end) | `question:reveal`, `question:result` ranks, snapshots in `reveal` / `ended` |

Each accepted answer is also sent, as a copy, to the DB writer. The DB writer only writes; nothing
in a live session reads answers back from the database.

These caches do not weaken the no-locking rule: they are ordinary maps and slices that only the
hub goroutine ever reads or writes.

## Passing data between goroutines
Sending a value on a channel does not copy what a pointer, map or slice points to. If the hub
sent its answers map to another goroutine, two goroutines would share it and the no-locking rule
would be broken. So:
- **Send copies, not references.** The DB writer receives an answer **struct value** (a copy),
  never a pointer into the hub's map.
- **Serialize once, then never modify.** A message that is the same for everyone
  (`question:reveal`, `session:ended`, players' `question:open`) is turned into JSON bytes once
  by the hub, and the same `[]byte` is put on every client's send channel. This is safe because
  nobody writes to those bytes after creation — shared read-only data needs no lock.
- **Per-recipient messages** (`question:result`, snapshots) are serialized separately for each
  connection.

## Reconnect race
A fast reload can deliver the **new** connection's `register` to the hub before the **old**
connection's `unregister`. If the hub blindly marked the participant disconnected on that late
`unregister`, a player who is back would be shown as gone.

Rule: on `unregister`, the hub compares the leaving connection with the one currently attached
to that participant (pointer comparison). If they differ, the old connection was already
replaced, so the hub only cleans up that old connection and changes nothing else.

On `register` for a participant (or host) who already has an attached connection, the hub sends
`session:replaced` to the old connection, closes it, and attaches the new one.

When a connection arrives, the hub tells everyone else first (`player:joined`,
`player:returned`, `host:status`) and only then sends the new connection its own messages. If
those sends fail and the connection is dropped, the "left" message then correctly follows the
"arrived" one.

## Pitfalls this design must avoid
- **Sending to a goroutine that has exited blocks forever.** Every send to a hub is a `select`
  that also listens on the hub's `done` channel, so a send to an ended session fails fast
  instead of hanging.
- **Blocking the hub on a slow client.** The hub never waits on a socket: it does a
  non-blocking send to `client.send` and drops the client if the buffer is full.
- **Timer callbacks touching hub state.** Use `time.NewTimer` and select on its channel inside
  the hub loop, never `time.AfterFunc`.
- **Two writers on one socket.** Only writePump writes, including pings and the close frame.
- **Closing a channel twice panics.** Only the owner closes its channels, exactly once.
- **Sharing a map or slice through a channel.** Send copies or never-modified bytes (see
  "Passing data between goroutines").
- **An answer losing the race with the timer.** When the question timer and a queued answer are
  both ready, `select` picks either. Before revealing, the hub handles the messages already
  queued on `inbound`; each answer is still checked against its own receive time.
- **A late `unregister` after a reconnect.** Compare connections before marking anyone
  disconnected (see "Reconnect race").

## Hub loop (shape)
```go
for {
    select {
    case c := <-h.register:      // attach player/host connection, send snapshot
    case c := <-h.unregister:    // if still the attached conn: mark disconnected; maybe start host timeout
    case msg := <-h.inbound:     // answer or host command
    case <-h.countsTicker.C:     // if counts changed since last send: answer:counts to host
    case <-h.questionTimer.C:    // open → reveal
    case <-h.hostTimeout.C:      // end session
    case <-h.done:               // shutdown
        return
    }
}
```
Because only this loop reads or writes the session's state, each case can update it freely
without locks.
