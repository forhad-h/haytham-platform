# Real-time scoring (Plan 20)

The scoring engine turns a run's range events (Plan 18) and blue-team detections into a live score. It
is a set of pure rules over a snapshot of the run, so it is deterministic and fast enough to run on
every event or on demand (p95 under 500 ms for a 200-host event load; see `TestScoringLatency`).

## Components

`runs.score` is the sum of four scoring components (`scoring_components`):

| Component | Earns points for |
|---|---|
| `objective` | each scenario objective whose flag has been captured |
| `detection` | blue-team detections — true positives add, false positives subtract |
| `speed` | capturing the first objective early in the scenario's window |
| `cleanup` | the share of atomic tests whose cleanup ran (the attacker covering tracks) |

Each component reports `earned_points`, `max_points` and a `details` object. The engine lives in
`internal/scoring`; adding a rule is one `Rule` implementation.

## Flags and objectives

A scenario's objectives are scored by capturing flags. A flag is stored only as a SHA-256 digest
(`scenario.yaml`'s `flags:`), so the plaintext never lives in the repo or the database. A trainee
submits a candidate; the orchestrator hashes it, matches it to a flag, records the flag on the run
(`runs.flags_captured`), emits a `flag_capture` event, and recomputes the score.

## API

| Endpoint | Who | Purpose |
|---|---|---|
| `GET /v1/runs/{id}/score` | run's team | current score, components and objective completion |
| `POST /v1/runs/{id}/flags` | run's team | submit a flag `{ "flag": "..." }` |

`POST /flags` returns `{captured, objective, already, score}`; a wrong flag is `captured: false`, not an
error. The run page shows a **Score** panel with the components, objectives and a flag box.

## Detections

The `detection` component reads the `detections` table. Until the host/network IDS (Plan 19) fills it,
that table is empty and the component scores zero; the engine already handles true positives, false
positives and not-yet-adjudicated detections, so it needs no change when detections start arriving.

## Reuse

Scoring is Haytham-specific (its objectives, flags and ATT&CK alignment), so it stays in this repo. The
events it reads come through the Plan 18 `Sink`, which can be teed to al-Idrisi's or Ibn Majid's
streaming; scoring would then read the same events from wherever they land.
