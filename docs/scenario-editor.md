# Visual scenario editor (Plan 23)

Instructors build a range visually and export it as a scenario file — no YAML by hand. The editor is the
**Author** page in the dashboard (instructors only).

## What it does

- **Details** — slug, name, difficulty, category, duration, description.
- **Networks (segments)** — add named segments, optionally with a CIDR.
- **Topology** — a canvas of draggable host cards. Each host has an image, a kind (container or VM),
  ports (`name:port`) and the networks it sits on. Links between segments are drawn as lines.
- **Links** — the allowed segment-to-segment paths and their ports (the same model as Plan 10).
- **Objectives wizard** — two kinds:
  - *Capture the flag*: adds an objective and a flag. The flag text is hashed to a SHA-256 digest in the
    browser (`crypto.subtle`), so the plaintext never leaves the page.
  - *Detect technique*: adds an objective and the ATT&CK technique to the scenario's `mitreTechniques`.

## Live validation and export

As the draft changes, the editor serialises it to scenario-format-v1 JSON and posts it to
`POST /v1/scenarios/validate` (instructor only). The server runs the **same** parser, JSON-schema check
and validation as a file on disk (`scenario.Parse`) and returns either an error to show or the canonical
YAML. "Download scenario.yaml" saves that YAML, ready to drop into `scenarios/<slug>/` or push as an OCI
artifact with the `haytham` CLI (Plan 09).

## Why server-side validation

The editor never reimplements the scenario rules in TypeScript; it defers to the orchestrator, so an
authored scenario is valid by exactly the rules that provisioning enforces. The endpoint is read-only —
it validates and returns YAML, it does not store anything (persistence and versioning are Plan 24).
