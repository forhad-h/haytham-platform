# Adversary emulation with Caldera

Plan 15. A scenario with an `emulation` section gets its own [MITRE Caldera](https://github.com/mitre/caldera)
server when the orchestrator runs with `--caldera-image` (CI uses `ghcr.io/mitre/caldera:5.2.0`):

```yaml
emulation:
  agents: [dvwa]            # container hosts that get a Sandcat agent (need sh and curl or wget)
  adversaries: [Discovery]  # suggested adversaries, shown by the API
```

## What runs where

- A `caldera` Deployment and Service in the range's namespace. An init container writes the server's
  config from the image's own, with API keys and passwords generated for this run (Secret `caldera-keys`),
  only the `access`, `sandcat`, `stockpile` and `response` plugins, and agents that beacon every 3 to 6
  seconds.
- Policies (`allow-caldera-agents-*`, NetworkPolicy or CiliumNetworkPolicy) let only the agent hosts reach
  port 8888. The attacker box, other hosts and other ranges cannot reach Caldera.
- Agents are installed through the Kubernetes exec API: the orchestrator runs a short script in each agent
  host that downloads Sandcat from the range's Caldera and starts it detached. API calls also go through
  exec, as a few lines of Python against `localhost` inside the Caldera container. The orchestrator needs no
  network path into the range.

## API (instructors)

| Call | Does |
|---|---|
| `POST /v1/runs/{id}/emulation/agents` | install agents into the scenario's agent hosts |
| `GET /v1/runs/{id}/emulation/agents` | agents that have checked in |
| `GET /v1/runs/{id}/emulation/adversaries` | the server's adversaries and the scenario's suggestions |
| `POST /v1/runs/{id}/emulation/operations` `{"adversary": "Discovery"}` | start an operation (atomic planner, basic facts, group red) |
| `GET /v1/runs/{id}/emulation/operations` | operations with their link counts: succeeded, failed, pending |

`scripts/e2e-caldera.sh` runs the whole path on kind against `dvwa-busy`. Atomic Red Team (Plan 16) and
playbooks (Plan 17) build on this.
