# Flow: Live Session

End-to-end flow of one session. States and phases are defined in `../states.md`.

## Host
| # | Host action | Session | Current question | Hub phase | Players see |
|---|---|---|---|---|---|
| 1 | Clicks **Create session** on a quiz (REST) | `waiting` | all `pending` | — (hub created on first connection) | — |
| 2 | Opens the live view; sees room code and players as they join, leave and return | `waiting` | | `lobby` | "Waiting for host to start" |
| 3 | Clicks **Start quiz**; sees question 1 privately, with the correct answer | `active` | `pending` | `preview` | "Get ready…" |
| 4a | Clicks **Publish** | | `active`, `started_at` = now | `open` | Question, options, countdown |
| 4b | …or clicks **Invalidate** (question skipped, never shown) | | `invalidated` | `preview` of next question, or `ended` if none left | "Get ready…" |
| 5 | Watches live per-option answer counts | | | `open` | Submit an answer; get "answer received" |
| 6 | (Timer expires) Sees correct option, per-option counts, top-10 leaderboard | | `completed` | `reveal` | Correct option, per-option counts, own result and rank, top-10 leaderboard |
| 7 | Clicks **Next question** → back to step 4 | | next question `pending` | `preview` | "Get ready…" |
| 8 | On the last question, **Next** becomes **End session**; **End** is also available at any step | `ended` | unplayed stay `pending` | `ended` | Full final leaderboard |

## Player
| # | Player action | Result |
|---|---|---|
| 1 | Enters room code + display name | Participant created; client stores `private_id` in `localStorage` (see `../ws-protocol.md` for join vs rejoin) |
| 2 | Waits | Lobby screen, or the current phase's screen if joining late |
| 3 | Sees a published question and picks an option | Server timestamps it on receipt; "answer received" |
| 4 | Timer expires | Correct option, per-option counts, whether they were right, points gained, own rank, top-10 leaderboard |
| 5 | Session ends | Full final leaderboard |

A late joiner starts at 0 points and is placed straight into the current phase.

## After the session (REST)
- The dashboard lists past sessions (newest first) with their final results.
- The host can invalidate any `completed` question of an `ended` session; scores are
  recalculated from the remaining answers.
