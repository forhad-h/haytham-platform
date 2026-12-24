# Session recording and replay

Every interactive terminal a trainee or instructor opens on a range host is recorded to the run's audit log, so
an instructor can replay exactly what happened and annotate it for an after-action review. This is Plan 25.

## What is recorded

The terminal audit (`internal/terminal/audit.go`) writes one JSON-lines file per session,
`<run>_<session>.jsonl`, under the orchestrator's audit directory. Each line is an `Event`:

- `start` — user, role and target pod, with the wall-clock time.
- `input` — the bytes the user typed (already recorded before Plan 25).
- `output` — the bytes the host wrote back. **New in Plan 25**: output is now stored, not just counted, so the
  session can be reconstructed. Storage is capped at `OutputCap` (4 MiB) per session; past the cap, bytes are
  still counted toward `bytes_out` but no longer stored, which keeps a noisy or hostile process from filling the
  disk. The `end` event always reports the true total byte counts.
- `resize` — terminal dimensions.
- `end` — reason plus total bytes in/out.

Console (VNC) sessions remain metadata-only: the framebuffer is binary and large, so `console.go` keeps counting
bytes without storing frames. Framebuffer replay is left to the WebRTC live-view work in Plan 26.

## Annotations

Instructors pin notes to a point on the session timeline. An annotation carries an `at_ms` offset (milliseconds
from the first event), the note text, the author's username and a server-stamped id and creation time. Notes live
in a sidecar `<run>_<session>.notes.jsonl` so replay and annotation never contend for the same file, and
`Annotations` returns them sorted by timeline position.

## API

All session endpoints are instructor-only.

| Method | Path | Purpose |
|---|---|---|
| `GET` | `/v1/runs/{id}/sessions` | List recorded sessions for a run. |
| `GET` | `/v1/runs/{id}/sessions/{session}` | Events **and** annotations for one session. |
| `POST` | `/v1/runs/{id}/sessions/{session}/annotations` | Add a note: `{"at_ms": <offset>, "text": "<note>"}`. Returns the stored annotation. Unknown session → 404. |

## Web

The run page shows a **Session replay** panel (`web/components/sessions-panel.tsx`) to instructors. Expanding a
session opens the player (`web/components/session-replay.tsx`), built on xterm.js:

- Output events are scheduled on a timeline; play/pause, 1×–8× speed, and a scrubber that seeks (re-rendering
  from the start when seeking backwards).
- Annotations show as markers on the timeline and as a list; clicking one seeks to it.
- An instructor can add a note at the current playhead without leaving the player.
