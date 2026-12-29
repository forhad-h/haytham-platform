# After-action report

When a range run ends, an instructor needs one page that says what happened: how the team scored, which
ATT&CK techniques they actually exercised, how much activity the range saw, and which sessions were recorded
for replay. `GET /v1/runs/{id}/report` assembles that page. This is the first slice of Plan 26.

## Endpoint

`GET /v1/runs/{id}/report` (instructor-only) returns an `afterActionReport`:

- **run** — scenario slug and name, difficulty, category, status, team, created/started/ended times and the
  run's duration in seconds.
- **score** (when scoring is configured) — the final score, its components (objective, detection, speed,
  cleanup), and the objectives with their completed flags.
- **coverage** (when coverage is configured) — the ATT&CK report: each technique with planned/executed, and
  the planned/executed totals.
- **events** (when telemetry is configured) — a summary of range events: the total, how many came from
  attackers, counts by event type, and the first/last event times. `truncated` is set when the run has more
  events than one query returns.
- **sessions** (when the terminal audit is configured) — the recorded terminal sessions, newest first, for
  replay (Plan 25).

A section is omitted when its subsystem is not configured, so the report works on a minimal deployment and
grows richer as scoring, coverage, telemetry and session recording are enabled. All of the underlying data is
the same the dashboard already shows live; the report just gathers it into one document at the end.

Add `?format=md` to get the same report as a standalone Markdown document (served as a `.md` attachment) an
instructor can archive or share without the browser's print dialog.

## Dashboard

The run page shows an **After-action report** panel (instructor-only). It renders the summary, the score
breakdown, the coverage headline, the activity counts and the recorded-session list, with a **Print / PDF**
button that opens the browser's print dialog. Printing to PDF this way needs no server-side PDF toolchain, and
the panel's controls are hidden in print.

## Not yet (26b)

WebRTC live view of trainee sessions and the whiteboard / course-of-action tools need a browser/media stack
and live sessions to drive them, so they are deferred to Plan 26b.
