# Atomic technique tests

Plan 16. Beside the Caldera adversary (Plan 15), an instructor can run single, named ATT&CK technique
tests on a range host, to produce one specific behaviour for a detection or scoring exercise. The tests
are an embedded, ATT&CK-aligned catalogue inspired by [Atomic Red Team](https://github.com/redcanaryco/atomic-red-team);
each is a small POSIX-shell test that changes little and cleans up after itself.

## How it runs

Tests run through the Kubernetes exec API inside the chosen host's container, so nothing is installed in
the target and the range needs no internet. A test may carry a `check` (run after the command to confirm
the effect), a `cleanup`, and `expectFailure` (for a test whose command should fail, such as an outbound
download from an isolated range). The catalogue is `spec/atomics.v1.json`; `internal/atomics` loads and
runs it.

## API (instructors)

| Call | Does |
|---|---|
| `GET /v1/atomics` | the whole catalogue (techniques and tests) |
| `GET /v1/runs/{id}/atomics` | the catalogue plus which tests the run's scenario suggests (by its `mitreTechniques`) and which hosts are eligible |
| `POST /v1/runs/{id}/atomics` `{"host":"dvwa","atomic":"t1082-system-info"}` | run a test on a host; returns its exit code, combined output, and whether it ran as expected |

Tests run only on the scenario's container hosts and the attacker box (not VM hosts, the Caldera server
or traffic generators). The run page shows an **Atomic tests** panel for instructors while a run is
running. `scripts/e2e-atomics.sh` runs a discovery test, a file-deletion test and the egress test against
`dvwa-busy` in CI. Playbooks that chain these (Plan 17) build on this catalogue.
