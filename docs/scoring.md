# Scoring

Kahoot-style speed bonus. All values are constants in Go code; nothing about scoring is stored
in or read from the database.

## Formula
```
correct answer:      points = MaxPoints − (SpeedRange × elapsed_ms) / limit_ms
wrong or no answer:  points = 0
```
| Constant | Value |
|---|---|
| `MaxPoints` | 1000 |
| `SpeedRange` | 500 (so the minimum for a correct answer is 500) |

- `elapsed_ms = answered_at − started_at`, both server times: `started_at` is set when the
  question is published, `answered_at` when readPump receives the answer. Clamped to `>= 0`.
- `limit_ms = time_limit_seconds × 1000`. Answers after the limit are rejected, so
  `elapsed_ms <= limit_ms` always holds.
- A correct answer earns **500 to 1000** points, scaled linearly by the fraction of the time
  limit used. Speed is relative to the question's own limit, so a 5 s and a 120 s question are
  both worth up to 1000.
- **Integer arithmetic only.** Go integer division rounds down, so results are deterministic.
  Largest intermediate value: `500 × 120000 = 60,000,000`, well within `int`.

```go
const (
    MaxPoints  = 1000
    SpeedRange = 500
)

func points(correct bool, elapsedMs, limitMs int64) int {
    if !correct {
        return 0
    }
    if elapsedMs < 0 {
        elapsedMs = 0
    }
    return int(MaxPoints - (SpeedRange*elapsedMs)/limitMs)
}
```

### Example (time limit 20 s)
| Answered after | Points |
|---|---|
| 0 s | 1000 |
| 5 s | 875 |
| 10 s | 750 |
| 15 s | 625 |
| 20 s | 500 |

## When points are calculated
1. **On answer acceptance** — the hub validates the answer, determines correctness, computes
   points, and stores them in the current-question answer cache and in the copy sent to the DB
   writer (`answers.points`, `answers.is_correct`).
2. The player is told only `answer:accepted`; correctness and points are revealed in
   `question:result`.
3. **At reveal** — the hub adds each answer's points to the participant's in-memory score, ranks
   the leaderboard once, and writes all scores to `participants.score` in one statement
   (`schema.md` → Score handling).

## Ranking
- Sorted by score, highest first.
- Ties share a rank (standard competition ranking: 1, 2, 2, 4).
- **No secondary ordering within a tie.** Players with equal scores may appear in any order, and
  that order may differ between reveals.
- The top-10 leaderboard is the first 10 entries of the ranked list. If a tie straddles the
  cut-off, some tied players are outside the 10; they still see their correct rank in
  `question:result`.

## Invalidated questions
- **Invalidated during preview:** never published, so no answers and no points.
- **Invalidated after the session ends:** that question's `answers.points` are excluded when
  `participants.score` is recalculated (`schema.md` → Score handling). Answer rows are kept.

## Not included
Streak bonuses, per-question point weights, partial credit, and any grace period for network
latency (latency is treated as negligible).
