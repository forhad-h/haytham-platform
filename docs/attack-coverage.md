# ATT&CK coverage (Plan 22)

Coverage shows which MITRE ATT&CK techniques a run plans and which the adversary has actually executed,
so an instructor can see at a glance where a scenario exercises the matrix. It is drawn from the
scenario's declared techniques and the run's range events (Plan 18); it needs no external data.

## What counts

- **Planned** — a technique listed in the scenario's `mitreTechniques`.
- **Executed** — a technique that appears on a range event (an atomic test, a playbook step or a Caldera
  operation carries its `mitre_technique`). `count` is how many such events were seen.

Technique names and tactics come from the embedded atomics catalogue (Plan 16); an unknown ID is shown as
itself.

## API

| Endpoint | Purpose |
|---|---|
| `GET /v1/runs/{id}/coverage` | techniques with planned/executed/count and a planned/executed summary |
| `GET /v1/runs/{id}/coverage/navigator` | a MITRE ATT&CK Navigator layer (schema 4.5) to download |

The run page's **ATT&CK coverage** panel renders a heatmap grouped by tactic (amber = planned, green =
executed) and a "Download Navigator layer" button. Open the downloaded file at the ATT&CK Navigator to
overlay Haytham's coverage on the matrix.

## Scope

This is the coverage half of Plan 22. The false-positive review UI that adjudicates detections
(`is_true_positive`) waits on the Plan 19 host/network IDS to produce detections; the scoring engine's
detection component (Plan 20) already consumes them when they exist.
