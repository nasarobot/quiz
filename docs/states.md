# States and Rules

Two kinds of state exist:
- **Stored states** (`sessions.status`, `session_questions.status`) — coarse, persisted in
  Postgres, describe what happened.
- **Hub phase** — finer, in memory only, describes what is on screen right now. The frontend
  reducer switches views on this phase.

## Session status (stored)
```
waiting ──host: start──► active ──host: end / last question done──► ended
   └──────────────── host: end, or host timeout ───────────────────────┘
```
| Status | Meaning |
|---|---|
| `waiting` | Created; players can join; quiz not started. |
| `active` | Host has started the quiz. Players can still join late. |
| `ended` | Finished. No joins, no WebSocket activity. Room code becomes reusable. |

- **End is allowed at any point.** Questions never played stay `pending`. If a question is open,
  it is completed first, so the answers already given still count.
- **Host timeout:** if the host has been disconnected for 10 minutes, the hub ends the session.
- `started_at` / `ended_at` are set on the corresponding transitions.

## Session question status (stored)
```
pending ──host: publish──► active ──timer expires──► completed ──host, via REST, after session ended──► invalidated
   └────────────────────── host: invalidate (during preview) ───────────────────────────────────────► invalidated
```
| Status | Meaning |
|---|---|
| `pending` | Not yet shown to players (includes the host-only preview). |
| `active` | Published; players can answer until the time limit. `started_at` is set. |
| `completed` | Time ran out; correct answer and leaderboard revealed. `ended_at` is set. |
| `invalidated` | Excluded from scoring. Either skipped during preview (no answers) or invalidated after the session ended (answers kept, scores recalculated). |

- A question can **not** be invalidated while it is `active`.
- Post-session invalidation is allowed only for `completed` questions of `ended` sessions.
- **Interrupted question:** if the server stops while a question is open, the session is ended on
  the next connection (`architecture.md` → Lifecycle) and that question stays `active`. That is
  the crash marker: its answers may be saved, but it was never revealed or scored, and it never
  counts towards scores. The results page shows it as "Interrupted, not scored".

## Hub phase (in memory)
| Phase | Stored session / current question | Host sees | Players see |
|---|---|---|---|
| `lobby` | `waiting` / — | Connected players, Start button | "Waiting for host to start" |
| `preview` | `active` / `pending` | Question + correct answer, Publish / Invalidate | "Get ready…" |
| `open` | `active` / `active` | Question, countdown, live per-option answer counts | Question, options, countdown |
| `reveal` | `active` / `completed` | Correct option, per-option counts, top-10 leaderboard, Next / End | Correct option, per-option counts, own result and rank, top-10 leaderboard |
| `ended` | `ended` / — | Full final leaderboard | Full final leaderboard |

Transitions:
```
lobby ──start──► preview ──publish──► open ──timer──► reveal ──next──► preview (next question)
                   │                                    │
                   └─invalidate─► preview (next question) or ended if none left
                                                        └─next on last question / end─► ended
any phase ──host end / host timeout──► ended
```

When the host is disconnected, players additionally see a "Waiting for host" indicator in any
phase where the next step needs the host (`lobby`, `preview`, `reveal`). An `open` question keeps
counting down and moves to `reveal` normally.

## Participant rules
- **Joining** is allowed while the session is `waiting` or `active`. A late joiner starts at 0
  points and receives the same state snapshot as a reconnecting player.
- **Connection status** is tracked only in the hub's memory, updated on connect and disconnect.
  It is not stored in the database.
- Display names need not be unique.

## Answer rules
- Accepted only in phase `open`, for the current question.
- Accepted only if `answered_at <= started_at + time_limit_seconds` (server clock).
- One answer per participant per question; it cannot be changed. Duplicates are ignored.
- The question closes only when the timer expires, not early when everyone has answered.
- Players get "answer received" immediately; correctness and points are shown at `reveal`.

## Leaderboard rules
- At every `reveal`, everyone receives the same top-10 leaderboard and per-option answer counts.
  Each player additionally receives their own result, score and rank.
- At `ended`, everyone receives the full leaderboard (all participants).
- Ties share a rank (standard competition ranking: 1, 2, 2, 4), with no secondary ordering
  within a tie (see `scoring.md`).
- Scores are kept in the hub's memory; the ranked leaderboard is computed once per reveal (and
  at end) and reused for every message and snapshot until the next one. No database reads.
- The host's player list shows names and connection status; scores are shown through the
  leaderboard.
