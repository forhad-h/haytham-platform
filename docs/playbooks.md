# Attack playbooks

Plan 17. A playbook is an ordered chain of steps across ATT&CK tactics (reconnaissance, execution,
discovery, defence evasion, credential access, command and control). Each step either runs an atomic
technique test on a host (Plan 16) or runs a Caldera adversary operation (Plan 15). Playbooks turn the
single tests into a story an exercise can follow and a detection pipeline can score. The catalogue is
embedded (`spec/playbooks.v1.json`); `internal/playbook` loads and runs it.

## Running

A playbook runs step by step and stops at the first failing step, unless that step is
`continueOnFailure`; later steps are then reported as skipped. An atomic step runs through the exec API
(no network, nothing installed). A Caldera step starts an operation with the named adversary and waits
(up to a few minutes) for it to execute an ability, then reports how many ran. A Caldera playbook needs a
scenario with `emulation` and the Caldera server.

## API (instructors)

| Call | Does |
|---|---|
| `GET /v1/playbooks` | the catalogue (playbooks and their steps) |
| `POST /v1/runs/{id}/playbooks` `{"playbook":"linux-recon-sweep"}` | run a playbook; returns each step's tactic, whether it ran, and a one-line summary, and whether the whole chain completed |

The run page gains an **Attack playbooks** panel for instructors while a run is running.
`scripts/e2e-playbooks.sh` runs the reconnaissance sweep and the execute-and-cover-tracks playbook on
`dvwa-busy` in CI.

## Optional advanced frameworks

The roadmap lists Sliver or Metasploit as optional advanced frameworks. They are not bundled: both are
large and some of their payloads need internet egress, which ranges deny. A future step can add a
`framework` step type that drives one of them from a dedicated per-range pod, the same way the Caldera
step drives Caldera; the playbook format already allows new step types.
