# Flow: Disconnect and Reconnect

Server restarts are out of scope: a live session lives in its hub's memory and does not survive
a server restart.

## State snapshot
Whenever a connection is (re)attached to a hub, the hub sends that connection a
`session:snapshot`, so the frontend reducer can rebuild the screen from scratch. The snapshot is
built entirely from the hub's in-memory caches. Exact fields are in `../ws-protocol.md`; in
summary:

| Content | Host | Player |
|---|---|---|
| Hub phase | ✓ | ✓ |
| Current question | ✓ `preview` / `open` / `reveal` | ✓ `open` / `reveal` (position only in `preview`) |
| Remaining time (`remaining_ms`, computed by the server) | ✓ `open` | ✓ `open` |
| Correct option | ✓ `preview` / `open` / `reveal` | ✓ `reveal` only |
| Own answer to the current question | — | ✓ `open` / `reveal` |
| Per-option counts | ✓ `open` / `reveal` | ✓ `reveal` |
| Full player list with connection status | ✓ (the only time it is sent whole) | — |
| Leaderboard | ✓ top 10 in `reveal`, all in `ended` | ✓ top 10 in `reveal`, all in `ended` |
| Own score, result and rank | — | ✓ |
| Host connected? | — | ✓ |

## Player disconnects
1. readPump notices the closed socket and sends `unregister` to the hub. A closed tab or reload
   is noticed immediately; a silent network drop within the 20 s pong timeout.
2. Hub marks the participant disconnected (in memory only) and sends the host
   `player:left`. Score and answers are kept. The connection's readPump and writePump exit.
3. The session continues for everyone else. A question the player didn't answer in time simply
   scores 0 for them.

## Player reconnects (refresh or network drop)
1. The client's reconnect hook reopens the socket automatically with backoff (or the page
   reloads). See `../ws-protocol.md` → Reconnecting.
2. The client sends **rejoin** with the room code and the `private_id` from `localStorage`.
3. Hub finds the participant, attaches the new connection (with a fresh readPump/writePump
   pair), marks it connected, sends the host `player:returned`, and sends the player the
   snapshot. If the old connection's `unregister` arrives late, it is ignored (see
   `../concurrency.md` → Reconnect race).
4. If the session has ended (`session_ended`) or the `private_id` is unknown
   (`session_not_found`), the client clears its entry and shows the join screen. The final
   leaderboard is shown only to players who received `session:ended` while connected; it is not
   sent again on a later reconnect.

## Host disconnects
1. Hub notes that no host connection is attached and broadcasts **host disconnected**.
2. Hub starts the 10-minute host timeout.
3. The session keeps running:
   - `open` question → keeps counting down → moves to `reveal` normally.
   - `lobby`, `preview`, `reveal` → waits, because the next step needs the host. Players see
     "Waiting for host".

## Host reconnects or reloads
1. The host live view's URL contains the session ID (e.g. `/host/sessions/:id`), and the JWT
   is in `localStorage`, so a reload knows where to reconnect.
2. The client sends the JWT + session ID as its first message.
3. Hub verifies ownership, stops the timeout, broadcasts **host connected**, sends the snapshot.
4. If the host opens the dashboard instead, sessions that are `waiting` or `active` show a
   **Rejoin** link to the live view.

## Edge cases
| Case | Behaviour |
|---|---|
| Host opens a second tab | The new host connection replaces the old one; the old connection is closed. Prevents two tabs both pressing Next. |
| Host absent for 10 minutes | Hub ends the session (`ended`); everyone gets the final leaderboard. |
| Player opens a second tab with the same `private_id` | The new connection replaces the old one (same rule as the host). |
| Message sent to a hub that has just ended | Fails fast via the hub's `done` channel; client is told the session ended. |
