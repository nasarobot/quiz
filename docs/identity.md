# Identity and Authentication

## Hosts
- Email + password, hashed with bcrypt. No third-party OAuth.
- On signup/login the server issues a JWT (`github.com/golang-jwt/jwt/v5`) whose subject is
  `users.id`. Stateless: no session table.
- The frontend stores the JWT in `localStorage`, so it survives a page reload.
- **REST:** sent as `Authorization: Bearer <jwt>`; verified by middleware in `internal/auth`.
- **WebSocket:** browsers cannot set headers on a WebSocket, so the JWT is sent in the **first
  message** after connecting. The hub accepts host commands only from the connection whose JWT
  user is the session's `user_id`.

## Players
Players have no account. Each participant has two identifiers:

| | `private_id` | `public_id` |
|---|---|---|
| Purpose | Proves "I am this participant" on reconnect | Identifies the participant to others |
| Who sees it | Only that player (returned once, in the reply to their own join) | Everyone (leaderboards, player lists) |
| Stored client-side | `localStorage` | not needed |
| Format | Random UUID (`gen_random_uuid()`), not hashed | UUID |

## The connection is the identity
Identity is checked **once per WebSocket connection**, in the first message:

| First message | Server does |
|---|---|
| Host: JWT + session ID | Verifies JWT, checks the user owns the session, attaches as host |
| Player join: room code + display name | Creates a participant, replies with `private_id` + `public_id` |
| Player rejoin: room code + `private_id` | Looks up the participant in that session, reattaches it |

After that, every message on the connection is attributed to the identity bound to it. Answer
messages carry **no participant ID at all**. Consequences:
- Knowing another player's `public_id` (e.g. from a leaderboard) gives no ability to act as
  them — IDs inside messages are never trusted.
- The only way to impersonate a player is to hold their `private_id`, which the server sends
  only to that player.

## Rules
- Never include `private_id` in any broadcast, leaderboard, player list, or REST response other
  than the join reply to that player.
- Never put `private_id` or the JWT in a URL (query strings end up in logs). Send them in the
  first WebSocket message.
- Use `wss://` / `https://` outside local development.
- Accepted risk: script injection (XSS) on the page could read `localStorage`. Out of scope for
  this project.
