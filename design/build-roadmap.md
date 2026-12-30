# Ibn al-Haytham — Build Roadmap

This file turns the six phases in the [README](../README.md#9-implementation-roadmap-16-week-mvp-after-al-idrisi-and-ibn-majid)
into numbered, pull-request-sized plans. Each plan lists its scope, what it delivers, and the checks that
must pass before it is merged. Plans are ordered so that a working vertical slice (launch DVWA for one team,
isolated, then tear it down) exists after Plan 01, and every later plan extends something that already runs.

## Ground rules

- **Stands on its own.** The README assumes the streaming and observability foundations of
  [al-Idrisi](https://github.com/forhad-h/idrisi-platform) and [Ibn Majid](https://github.com/forhad-h/majid-platform)
  are already running. They are not yet, so Haytham ships its own minimal versions and marks the points where it
  can later reuse theirs (see [Reuse points](#reuse-points)).
- **One plan, one PR** (a large plan may split into a, b, … PRs). A plan is done when CI is green and its
  acceptance checks pass.
- **kind first, cloud later.** Every plan must run on a laptop kind cluster. Pieces that need nested
  virtualisation or kernel features kind lacks (KubeVirt VMs, OVS) say so and gate their e2e tests behind a flag.
- **Isolation is a test, not a promise.** Any plan that touches networking adds or extends the cross-team
  isolation tests.
- **Decisions are written down** in `design/adr/` when a plan departs from the README stack.

## Status

| Plan | Title | Phase | Status |
|---|---|---|---|
| 00 | Monorepo scaffold, tooling, CI | 1 | done |
| 01 | First range slice: per-team DVWA on kind | 1 | done |
| 02 | Web dashboard v0 (launch, watch, tear down) | 1 | done |
| 03 | Range access gateway | 1 | done |
| 04 | Identity: Keycloak, users, teams, roles | 1 | done |
| 05 | Durable run lifecycle on Temporal | 1 | done |
| 06 | Cilium policies, flow visibility and isolation suite | 1 | done |
| 07 | In-browser terminal (xterm.js) | 1 | done |
| 08 | KubeVirt VM hosts and noVNC console | 1 | done |
| 09 | Scenario format v1 and OCI packaging | 2 | done |
| 10 | Multi-host topologies (Juice Shop + API + DB) | 2 | done |
| 11 | Routed segments: VyOS / Open vSwitch | 2 | planned |
| 12 | Background traffic generator | 2 | done |
| 13 | Fast cold start and scale benchmark | 2 | 13a done (warm pools: 13b) |
| 14 | Platform observability | x | done |
| 15 | Caldera adversary emulation | 3 | done |
| 16 | Atomic Red Team and technique selection | 3 | done |
| 17 | Adversary playbooks and attack chains | 3 | done |
| 18 | Range telemetry pipeline | 4 | done |
| 19 | Host and network IDS (Wazuh, Suricata, Sigma) | 4 | planned |
| 20 | Real-time scoring engine | 4 | done |
| 21 | ML behavioural anomaly detection | 4 | planned |
| 22 | Detection review UI and ATT&CK coverage | 4 | 22a (coverage) done; 22b (review UI) waits on Plan 19 |
| 23 | Visual scenario editor and objective wizard | 5 | done |
| 24 | Scenario versioning, import/export, marketplace | 5 | 24a (versioning+export) done; 24b (registry, marketplace) needs accounts |
| 25 | Session recording, replay and annotations | 6 | planned |
| 26 | Live view and after-action reports | 6 | planned |
| 27 | Platform hardening and supply chain | x | planned |

---

## Phase 1 — Platform skeleton

### Plan 00 — Monorepo scaffold, tooling, CI

**Scope.** Directory layout, build tooling, linting and CI for the languages the platform uses first.

**Deliverables.**
- Layout: `cmd/` and `internal/` (Go module `github.com/forhad-h/haytham-platform`), `web/` (Next.js 14 +
  TypeScript), `db/migrations/`, `deploy/` (kind config now, Helm later), `scenarios/`, `design/`.
- `Makefile` as the single entry point: `make lint`, `make test`, `make build`, `make web-*`, `make kind-up`.
- Go: `golangci-lint` config, `go test -race`, a version-stamped orchestrator binary with `/healthz`.
- Web: ESLint, `tsc --noEmit`, `next build`.
- GitHub Actions CI running the Go and web jobs on every PR and on `main`.
- Python (FastAPI) is **not** scaffolded yet: the first Python service is the ML scorer in Plan 21, and its
  tooling (uv, ruff, pytest) arrives with it rather than as an empty placeholder.

**Acceptance.** `make lint test build` and `make web-lint web-typecheck web-build` pass locally and in CI.

### Plan 01 — First range slice: per-team DVWA on kind

**Scope.** The smallest end-to-end range: an API call launches DVWA for one team inside its own isolated
namespace, and another call removes it.

**Deliverables.**
- Migrations for `scenarios` and `runs` (README §8), with a small embedded migrator. `events`, `detections`
  and `scoring_components` wait for Plan 18–20, together with TimescaleDB.
- Scenario definition for DVWA in `scenarios/dvwa/` (hosts, images, ports, objectives, ATT&CK IDs).
- Go orchestrator (`haytham-orchestrator serve`) with a REST API: list scenarios, create run, get run,
  delete run. Provisioning runs in a goroutine for now (Temporal replaces it in Plan 05).
- Per run: a namespace labelled with run, team and scenario; ResourceQuota and LimitRange; Pod Security
  `baseline` and the RuntimeDefault seccomp profile; NetworkPolicies that deny all ingress and egress by default, then allow traffic inside the
  namespace and DNS; workloads without service-account tokens.
- Run store: in-memory for dev, Postgres when `DATABASE_URL` is set.
- Cilium as the cluster CNI (`make kind-up`), because kind's default CNI did not enforce the egress rules.
- CI job that creates a kind cluster, launches DVWA through the API, checks it answers from inside its own
  namespace, checks a pod in another namespace cannot reach it, then tears the run down.

**Acceptance.** Unit tests (fake Kubernetes client), Postgres store tests against a real Postgres, and the kind
e2e job all pass. Deleting a run removes its namespace.

**Not in this plan.** Cilium-specific policies (CiliumNetworkPolicy, L7, Hubble), KubeVirt, Temporal, auth, a UI, and running the orchestrator inside the
cluster (it runs beside the cluster with a kubeconfig; in-cluster RBAC comes with the Helm chart in Plan 03).

### Plan 02 — Web dashboard v0

**Scope.** A first instructor and trainee view on top of the Plan 01 API.

**Deliverables.** Scenario list; launch run for a team; run status with live polling; tear down; trainee page
showing their run and how to reach it. shadcn/ui + Tailwind. The Go API serves the UI directly; the README's
Node.js + Fastify layer is added only if a backend-for-frontend becomes necessary (ADR).

**Acceptance.** Playwright smoke test against a mocked API in CI; manual run against kind documented.

**As built.** Next.js static export (`output: "export"`) served by `haytham-orchestrator serve --web-dir`, so
the UI and API share one origin and no Node server runs in production. Pages: instructor dashboard (`/`),
run detail (`/run/?id=`), trainee view (`/trainee/?team=`). Until Plan 04 a team is identified by its UUID.
`GET /v1/runs?team_id=` filters by team. Manual steps: [docs/running-locally.md](../docs/running-locally.md).

### Plan 03 — Range access gateway

**Scope.** Trainees reach the services in their range from the browser without `kubectl port-forward`.

**Deliverables.** A `haytham-access` namespace with an ingress controller; per-run routes
(`<run>.range.localhost`) created by the orchestrator; NetworkPolicy allowing ingress to a run only from the
gateway; the route goes away at teardown.

**Acceptance.** kind e2e reaches DVWA through the gateway; a second team's route cannot reach the first
team's namespace.

**As built.** The gateway is Traefik v3 (`deploy/access/gateway.yaml`, `make access-install`) watching only
Ingresses of class `haytham-access`; ingress-nginx was retired upstream, so it was not used. On kind it is a
NodePort that `deploy/kind/cluster.yaml` maps to host port 80. Scenario ports opt in with `expose: true`.
Each run gets an Ingress with `<run>.range.localhost` for its first exposed port and
`<host>-<port>.<run>.range.localhost` for every exposed port, and one NetworkPolicy per exposed host that
admits only the gateway pods on that host's exposed ports. Runs report these URLs in `access` and the
dashboard links them. The orchestrator Helm chart (`deploy/helm/haytham`, linted in CI) carries the in-cluster
RBAC and puts the dashboard on `haytham.localhost`. The kind e2e checks both teams through the gateway, that
the gateway reaches DVWA but not the unexposed database, that a range cannot use the gateway, and that a
route disappears with its run.

### Plan 04 — Identity: Keycloak, users, teams, roles

**Deliverables.** Keycloak in dev (Helm or compose); OIDC login in the web app; `users`, `teams`,
`team_members` tables; instructor and trainee roles enforced in the API; trainees see only their team's runs.

**Acceptance.** API tests for each role; e2e login flow against a dev Keycloak.

**As built.** Dev Keycloak in `deploy/keycloak` (`make keycloak-up`, port 8180) with realm `haytham`, realm
roles `instructor` and `trainee`, a public PKCE client `haytham-web` whose tokens carry the `haytham-api`
audience, and seeded users `instructor1`, `trainee1`, `trainee2` (password = username). `serve --auth oidc`
verifies bearer tokens against the issuer; `--auth none` (the default, for local work and the kind e2e) makes
every caller a development instructor. Migration 0002 adds `users`, `teams`, `team_members` and a foreign key
from `runs.team_id`. Instructors create teams, add members by username (a user added before their first login
is claimed by it) and launch or tear down runs; trainees see only their teams and those teams' runs, and get
404 for anyone else's. Runs can only be launched for an existing team. The dashboard signs in with
oidc-client-ts and shows a teams panel. CI: Go role tests, Playwright mocks for both roles, and an "Identity
e2e" job that runs Keycloak, checks every role rule through the API with real tokens, then signs in through
the browser as an instructor and a trainee.

### Plan 05 — Durable run lifecycle on Temporal

**Deliverables.** Temporal dev server; workflows for provision, teardown, expiry (TTL from
`duration_minutes`) and pause/resume (scale to zero); orchestrator becomes a Temporal client and worker;
run status driven by workflow state.

**Acceptance.** Killing the orchestrator mid-provision and restarting it completes the run; expired runs are torn
down automatically.

**As built.** `internal/runflow`: one workflow per run (`run-<id>`) that provisions, waits for readiness
(heartbeating, so a dead worker is noticed in 20 s and the wait resumes on the next one), marks the run
running with `expires_at`, then waits for a teardown, pause or resume signal or the expiry timer. Activities
are idempotent and write every status change to the store (migration 0003 adds `runs.expires_at`). Pause
scales every host to zero and keeps namespace, routes and policies; resume scales back and waits for
readiness. `serve --temporal-address` turns it on; without it the in-process lifecycle still runs, now with
expiry but without pause/resume (501), for local work. Launch takes an optional `duration_minutes` (1-1440).
Workflow tests use Temporal's test environment (teardown, expiry, pause/resume, teardown while provisioning,
failure). The kind CI job runs a Temporal dev server, and `scripts/e2e-temporal.sh` kills the orchestrator
with SIGKILL while a run is pending and checks it still comes up after a restart, pauses and resumes a run,
and lets a one-minute run expire.

### Plan 06 — Cilium policies, flow visibility and isolation suite

Cilium is already the CNI from Plan 01 (kind's default CNI let range pods reach the internet despite a
default-deny egress policy, so it is not a usable fallback).

**Deliverables.** CiliumNetworkPolicy equivalents of the Plan 01 policies (including L7 and FQDN rules where
scenarios need them); an isolation test suite that probes every pair of team namespaces and the platform
namespaces; Hubble enabled with flow export for later telemetry.

**Acceptance.** Isolation suite green; Hubble shows dropped cross-team flows.

**As built.** `serve --policy-engine cilium` (the Helm default and the kind CI setting) isolates each range
with CiliumNetworkPolicies instead of NetworkPolicies: same-namespace traffic, DNS to kube-dns through Cilium's
DNS proxy, the gateway on exposed ports only, and a scenario's `egress:` list as `toFQDNs` rules (the only
egress a range gets to the internet; the Kubernetes engine refuses such scenarios). `--policy-engine
kubernetes` stays for clusters without Cilium. L7 HTTP rules are left until a scenario needs them; the DNS
proxy is the L7 piece in use. Hubble and Hubble Relay are on in `deploy/cilium/values-kind.yaml`, with flows
exported as JSON lines to `/var/run/cilium/hubble/events.log` on each node for Plan 18 to collect.
`scripts/isolation-suite.sh` (kind CI) launches three ranges and checks every range reaches itself, no
ordered pair of ranges can talk, no range reaches the Kubernetes API or the gateway, kube-system and an
unrelated namespace cannot reach a range, and Hubble recorded the dropped cross-team flows.

### Plan 07 — In-browser terminal

**Deliverables.** xterm.js terminal in the trainee page attached to an attacker box (Kali-style container) in
the run's namespace, over a WebSocket proxied by the orchestrator using the Kubernetes exec API; per-session
audit log.

**Acceptance.** e2e opens a terminal and runs `curl` against DVWA from the attacker box.

**As built.** Every range gets an `attacker` Deployment (`--attacker-image`, default `nicolaka/netshoot`,
which has curl, nmap, netcat and friends; a Kali image can be swapped in) that is an ordinary range pod, so it
reaches its own hosts and nothing else. `GET /v1/runs/{id}/terminal` upgrades to a WebSocket
(subprotocol `haytham.terminal.v1`; a token rides along as a `bearer.<token>` subprotocol because browsers
cannot set headers on WebSockets) and bridges it to the Kubernetes exec API (WebSocket with SPDY fallback),
with resize messages. Trainees can open it for their team's runs, instructors for any. Each session is a
JSON-lines audit log (`--audit-dir`): who, when, which pod, every keystroke and the byte counts; instructors
read it at `/v1/runs/{id}/sessions[/{session}]`. The dashboard's run and trainee pages link an xterm.js page.
Checks: Go tests with a fake shell (auth, resize, echo, audit), a Playwright test with a mocked WebSocket,
and in the kind e2e a Go client (`test/e2e/termcheck`) that curls DVWA from the attacker box (200), fails to
reach the other team's DVWA, and finds the typed command in the audit log.

### Plan 08 — KubeVirt VM hosts and noVNC console

**Deliverables.** KubeVirt install (software emulation on kind, KVM in cloud); scenario hosts of kind `vm`
(containerDisk images such as Metasploitable); noVNC console through the gateway.

**Acceptance.** A VM host boots and is reachable from the attacker box. Needs a runner with `/dev/kvm` or
long timeouts under emulation; the e2e job is gated behind a label until such a runner exists.

**As built.** Scenario hosts take `kind: vm`; their `image` is a containerDisk. The provisioner creates a
KubeVirt VirtualMachine (masquerade networking, memory from `memoryLimit`) whose pod carries the same labels
as a container host, so the host's Service, the range policies and the gateway apply unchanged. Readiness waits
for the VMI's Ready condition; pause and resume set `runStrategy` to Halted and Always. The console is proxied by
the orchestrator rather than the gateway: `GET /v1/runs/{id}/hosts/{host}/vnc` (subprotocol `haytham.vnc.v1`)
dials KubeVirt's VNC subresource with the orchestrator's credentials, so it shares the terminal's auth and
audit log; the dashboard shows it with noVNC. `make kubevirt-install` installs KubeVirt v1.5 (newer releases mount
containerDisks as image volumes, which kind's containerd does not serve) and turns on software emulation when
the kind node has no `/dev/kvm`. `scenarios/vm-demo` boots CirrOS.
Unit tests cover the VM objects, readiness, pause and the console proxy. The `VM hosts e2e (KubeVirt)` CI job
(on the `kubevirt-e2e` PR label or by hand) boots the VM, reaches its SSH port from the attacker box and reads
the RFB banner through the console proxy.

---

## Phase 2 — Multi-host scenarios

### Plan 09 — Scenario format v1 and OCI packaging

**Deliverables.** Versioned scenario schema (hosts, networks/subnets, links, objectives, flags) with JSON
Schema validation; `haytham scenario push/pull` storing scenarios as OCI artifacts (ORAS) in any registry;
`network_topology` and `objectives` columns filled from it.

**Acceptance.** Repo scenarios validate against the schema; a scenario pushed to a registry pulls back byte for
byte with the same digest; hostile artifacts (wrong type, path traversal, links, invalid scenario) are refused
without writing anything (`scripts/e2e-scenario-oci.sh` in CI against `registry:2`).

**Built.** `spec/scenario.v1.schema.json` (apiVersion `haytham.dev/v1`; adds networks with CIDRs, host
membership, links between segments, attacker placement and SHA-256 flags), `cmd/haytham` CLI
(`scenario validate|push|pull|hash-flag|schema`), `internal/scenariopkg` (oras-go). Format reference:
[docs/scenario-format.md](../docs/scenario-format.md). Segment enforcement is Plan 10.

### Plan 10 — Multi-host topologies

**Deliverables.** Juice Shop + vulnerable REST API (DVRestaurant) + database scenario; subnets mapped to
labelled pod groups with policy between segments (DMZ → app → data).

**Acceptance.** e2e confirms the allowed paths work and the forbidden ones are blocked.

**Built.** `scenarios/juice-shop-segments` (Juice Shop in `dmz`, VAmPI in `app`, PostgreSQL in `data`,
attacker box in an `internet` segment linked to the shop's web port only; a link admits every pod on its
source segment, so an attacker inside the DMZ would skip the pivot). Pods get a `segment.haytham.io/<net>` label per segment; `segment-<net>` and
`link-<from>-to-<to>-{egress,ingress}` policies replace `allow-same-namespace` for segmented scenarios, for
both policy engines. `scripts/e2e-segments.sh` (CI, Cilium engine) probes every segment pair and the
attacker box. Departure: VAmPI stands in for Damn Vulnerable RESTaurant, which publishes no container image;
swapping it in later only changes the scenario file.

### Plan 11 — Routed segments: VyOS / Open vSwitch

**Deliverables.** Multus for secondary networks, OVS bridges, VyOS router VMs so scenarios can teach routing,
firewalling and pivoting. Depends on Plan 08.

### Plan 12 — Background traffic generator

**Deliverables.** A Go traffic agent driven by a Markov chain of user actions (browse, log in, search, upload)
with per-scenario profiles; `tc` for latency/jitter/loss; optional `tcpreplay` of pcaps.

**Acceptance.** Traffic is visible in the target's logs at the configured rate; generator pods respect quotas.

**Built.** `traffic:` profiles in the scenario format, `internal/traffic` + `cmd/haytham-traffic` (image
`Dockerfile.traffic`, orchestrator `--traffic-image`), one `traffic-<name>` Deployment per profile with limits,
non-root, segment labels; `scenarios/dvwa-busy`; `scripts/e2e-traffic.sh` measures the rate in DVWA's
access log and checks quota and pause. Departure: latency, jitter and loss are simulated by the agent on
its own requests instead of `tc netem`, and `tcpreplay` is left out, because both need `NET_ADMIN`/`NET_RAW`,
which the ranges' Pod Security "baseline" level forbids. Node-level shaping can come with Plan 11's OVS
bridges.

### Plan 13 — Fast cold start and scale benchmark

**Deliverables.** Image pre-pull DaemonSet, warm pools of idle hosts, parallel provisioning; a benchmark
command that reports time-to-ready for N hosts.

**Acceptance.** 50 hosts ready in under 10 minutes on a 3-node kind cluster; cloud target of 200 hosts in under
10 minutes documented with the measured number.

**Built (13a).** Parallel host creation and a faster API client, the image pre-pull DaemonSet (`--prepull`),
`haytham-orchestrator bench`, `deploy/kind/cluster-bench.yaml` and the "Scale benchmark" CI job; numbers in
[docs/scale.md](../docs/scale.md). **13b:** warm pools of idle hosts.

### Plan 14 — Platform observability (cross-cutting)

**Deliverables.** OpenTelemetry in the orchestrator (traces, metrics, logs); Prometheus + Grafana + Loki +
Tempo dashboards for provisioning latency, active runs and errors. This is the platform's own health, separate
from range telemetry. Reuse point: if al-Idrisi's observability stack is running by then, point the OTLP
exporter at it instead of deploying a second copy.

**Built.** OpenTelemetry in the orchestrator (`internal/obs`): a Prometheus `/metrics` endpoint (active
runs and `otelhttp` request latency/errors), and an OTLP/gRPC trace exporter enabled by `--otlp-endpoint`
(`OTEL_EXPORTER_OTLP_ENDPOINT`). Point it at al-Idrisi's OpenTelemetry Collector rather than deploying a
second stack. Reference: [docs/observability.md](../docs/observability.md). A provisioning-duration
histogram instrument is provided but not yet threaded through the run lifecycle (follow-up); Grafana/Loki/
Tempo dashboards are deployment config, out of this repo.

**Follow-up (done).** The provisioning-duration histogram (`haytham.provision.duration`, tagged by outcome)
is now threaded through the in-process run lifecycle: the Manager calls an optional `ProvisionObserver` at
the start of each range provisioning and records the elapsed time with ok/error when the range becomes ready
or fails. The orchestrator wires it from the obs provider. The Temporal run path records it too: the workflow
brackets provisioning with its own deterministic clock and calls a best-effort `RecordProvision` activity
(ok/error) when the range becomes ready or provisioning fails, so the histogram is populated on both paths.

**Follow-up (done).** Haytham's OpenObserve dashboard and alert definitions live in `infra/observability/`
(`dashboards/haytham-overview.json`, `alerts/*.json`) and are imported into the shared OpenObserve with
`bayt-al-hikma`'s `dashboards.mjs`/`alerts.mjs` rather than a second importer. `make obs-validate` (a CI step)
checks they parse and carry the fields the importers read. See [docs/observability.md](../docs/observability.md).

---

## Phase 3 — Adversary emulation

### Plan 15 — Caldera adversary emulation

**Deliverables.** Caldera deployed per run (or shared with per-run operations); Sandcat agents injected into
target hosts; orchestrator API to start an operation against a run.

**Built.** `emulation:` in the scenario format; a Caldera server per run (`--caldera-image`) with per-run keys
and policies that admit only agent hosts; Sandcat install and the Caldera API over the exec API
(`internal/emulation`); `/v1/runs/{id}/emulation/*` endpoints; `scripts/e2e-caldera.sh` runs Discovery against
`dvwa-busy` in CI. Reference: [docs/adversary-emulation.md](../docs/adversary-emulation.md).

### Plan 16 — Atomic Red Team and technique selection

**Deliverables.** Atomic Red Team runner inside targets; technique catalogue from ATT&CK; API and UI to pick
techniques for a scenario; `mitre_techniques` populated.

**Built.** An embedded ATT&CK-aligned catalogue (`spec/atomics.v1.json`, `internal/atomics`), a runner
that execs a test inside a range host, `/v1/atomics` and `/v1/runs/{id}/atomics` (list, suggested by the
scenario's techniques, and run), and an Atomic tests panel on the run page. `scripts/e2e-atomics.sh` runs
discovery, file-deletion and the blocked-egress test on `dvwa-busy`. Reference:
[docs/atomic-tests.md](../docs/atomic-tests.md). Departure: the catalogue is a curated Linux subset
embedded in the orchestrator (run over exec), not the full Invoke-Atomic runner, because ranges have no
internet and targets have only a shell.

### Plan 17 — Adversary playbooks and attack chains

**Deliverables.** Playbook format for recon → exploit → lateral movement → exfil chains; Sliver or Metasploit
as an optional advanced framework.

**Built.** An embedded playbook catalogue (`spec/playbooks.v1.json`, `internal/playbook`) chaining atomic
(Plan 16) and Caldera (Plan 15) steps across tactics, a runner that stops at the first failing step unless
it is `continueOnFailure`, `GET /v1/playbooks` and `POST /v1/runs/{id}/playbooks`, and an Attack playbooks
panel on the run page. `scripts/e2e-playbooks.sh` runs the reconnaissance sweep on `dvwa-busy`. Reference:
[docs/playbooks.md](../docs/playbooks.md). Departure: Sliver/Metasploit are left as a future `framework`
step type (large images, need egress); the format already allows new step types.

---

## Phase 4 — Detection and scoring

### Plan 18 — Range telemetry pipeline

**Deliverables.** `events` hypertable (TimescaleDB) and indexes from README §8; collectors (osquery, Falco,
Hubble/Suricata eve.json) → Kafka (Redpanda in dev) → event store; `is_attacker` tagging from the adversary
engine. Reuse point: this is where al-Idrisi's Kafka ingestion and Ibn Majid's streaming are meant to plug in.
Haytham ships its own minimal pipeline behind a `Sink` interface so it can switch to theirs without changing
collectors.

**Built.** The `events` table and indexes (`db/migrations/0004_events.sql`), a hypertable on TimescaleDB
and a plain table on PostgreSQL (dev, CI). `internal/telemetry` defines the `Event`, a `Sink` write
interface and a `Querier` read interface with two stores — a PostgreSQL event store and an in-memory ring
buffer — plus `Tee` to fan out to al-Idrisi's Kafka ingestion or Ibn Majid's streaming without touching
collectors. Collectors: the adversary engine (atomic and playbook runs) emits events tagged `is_attacker`
by host role, and a `HostCollector` snapshots a container's processes and listening sockets over the exec
API (no agent, no internet). `GET /v1/runs/{id}/events` (filter by type, host, attacker, since) and
`POST /v1/runs/{id}/collect`, with a Range telemetry panel on the run page. `scripts/e2e-telemetry.sh`
collects a snapshot and checks attacker tagging on `dvwa-busy`. Reference:
[docs/telemetry.md](../docs/telemetry.md). Departures: osquery/Falco/Suricata agents are replaced by an
exec-based host collector (targets carry only a shell); Kafka/Redpanda is the `Sink` swap point rather
than a dev dependency; Hubble flow logs remain a documented future network source.

### Plan 19 — Host and network IDS

**Deliverables.** Wazuh manager + agents, Suricata per run, Sigma rule import and conversion; `detections`
table filled from alerts.

### Plan 20 — Real-time scoring engine

**Deliverables.** Go rules engine reading events and detections, writing `scoring_components` and
`runs.score`; objectives and flags; a load test.

**Acceptance.** p95 scoring latency under 500 ms during a 200-host simulated event load.

**Built.** A pure rules engine (`internal/scoring`) over a run's events (Plan 18) and detections, writing
`scoring_components` and `runs.score` (migration `0005_scoring.sql`): `objective` (captured flags),
`detection` (true/false positives from the `detections` table), `speed` (early first capture) and
`cleanup` (atomic tests whose cleanup ran). Flags are SHA-256 digests in `scenario.yaml`; `POST
/v1/runs/{id}/flags` hashes a submission, records it on the run, emits a `flag_capture` event and
recomputes; `GET /v1/runs/{id}/score` returns the live score, components and objective completion. A
Score panel on the run page lets trainees submit flags. `TestScoringLatency` is the load test (p95 well
under 500 ms at 200 hosts); `scripts/e2e-scoring.sh` captures a flag on `dvwa-busy`. Reference:
[docs/scoring.md](../docs/scoring.md). The `detection` component scores zero until the Plan 19 IDS fills
`detections`, with no engine change needed.

### Plan 21 — ML behavioural anomaly detection

**Deliverables.** First Python service (FastAPI + scikit-learn) scoring event windows; trained on
CICIDS2017 / NSL-KDD and on background-traffic captures from Plan 12; Python tooling (uv, ruff, pytest) added
to CI.

### Plan 22 — Detection review UI and ATT&CK coverage

**Deliverables.** False-positive flagging UI that updates `is_true_positive`; ATT&CK Navigator layer export and
an in-app coverage heatmap.

**Built (22a — coverage).** `internal/coverage` computes a run's planned techniques (from the scenario)
and executed techniques (from range events carrying a `mitre_technique`), named via the atomics
catalogue. `GET /v1/runs/{id}/coverage` returns the techniques and a summary; `GET
/v1/runs/{id}/coverage/navigator` exports a MITRE ATT&CK Navigator layer (schema 4.5). The run page shows
a coverage heatmap grouped by tactic with a layer download. `scripts/e2e-coverage.sh` checks planned →
executed on `dvwa-busy`. Reference: [docs/attack-coverage.md](../docs/attack-coverage.md). The
false-positive review UI (22b) waits on the Plan 19 IDS to produce detections.

---

## Phase 5 — Instructor UX and marketplace

### Plan 23 — Visual scenario editor and objective wizard

**Deliverables.** Drag-and-drop topology canvas producing scenario format v1; objective wizard ("capture the
flag", "detect technique T…"); no YAML needed.

**Built.** The **Author** page: a topology canvas of draggable hosts, network/link/objective wizards, and
a capture-the-flag wizard that hashes flags to SHA-256 in the browser. It serialises to
scenario-format-v1 and validates live via `POST /v1/scenarios/validate`, which runs the same
`scenario.Parse` as a file on disk and returns canonical YAML to download. Reference:
[docs/scenario-editor.md](../docs/scenario-editor.md). Persistence/versioning is Plan 24.

### Plan 24 — Scenario versioning, import/export, marketplace

**Deliverables.** Scenario versions, OCI import/export, a public catalogue with browse, rate and share.

**Built (24a — versioning and export).** Each scenario carries a content version (the digest of its
canonical YAML). `GET /v1/scenarios` includes it; `GET /v1/scenarios/{slug}` returns the full scenario
with its canonical YAML; `GET /v1/scenarios/{slug}/export` downloads `scenario.yaml`. The dashboard shows
a version badge and an Export button per scenario. Reference:
[docs/scenario-catalogue.md](../docs/scenario-catalogue.md). OCI push/pull already exists in the `haytham`
CLI (Plan 09); runtime registry import/export and the marketplace with browse/rate/share (24b) are
deferred — they need registry credentials and per-user accounts.

---

## Phase 6 — Live streaming and replay

### Plan 25 — Session recording, replay and annotations ✅

**Deliverables.** Terminal and console session recording, event timeline replay (ClickHouse or OpenObserve),
instructor annotations on the timeline.

**Built.** Terminal sessions now record output bytes alongside input and resize (the audit log, capped at 4 MiB
per session so a runaway process can't fill the disk); console (VNC) stays metadata-only. Instructors replay a
session in the browser with an xterm player (play/pause, speed, scrubber) and pin notes to timeline offsets.
`POST /v1/runs/{id}/sessions/{session}/annotations` stores notes in a sidecar log; `GET …/sessions/{session}`
returns events and annotations together. Web: `SessionsPanel` on the run page plus the `SessionReplay` player.
See [docs/session-replay.md](../docs/session-replay.md). Live WebRTC view and after-action PDFs stay Plan 26.

### Plan 26 — Live view and after-action reports

**Deliverables.** WebRTC live view of trainee sessions; after-action report PDF with charts; whiteboard and
course-of-action tools.

**Built (26a).** The after-action report: `GET /v1/runs/{id}/report` (instructor) aggregates the run's
metadata and duration, final score and components, ATT&CK coverage (planned vs executed), an activity
summary (event counts by type and attacker role, with the activity window), captured flags and the list of
recorded sessions. Each section is included only when its subsystem is configured, so the report degrades
gracefully. The dashboard shows an **After-action report** panel on the run page and prints to PDF through the
browser's own print dialog, so no server-side PDF toolchain is needed; `?format=md` also serves the report as
a downloadable Markdown document. See
[docs/after-action-report.md](../docs/after-action-report.md). Still open as 26b (needs a browser/media
stack and live sessions): WebRTC live view and the whiteboard / course-of-action tools.

---

## Cross-cutting

### Plan 27 — Platform hardening and supply chain

**Deliverables.** Trivy and Grype scans in CI, Sigstore signing of images and scenario artifacts, OPA/Gatekeeper
policies for range namespaces (no privileged pods, no host mounts, image allow-list), Falco on the platform
namespaces, Vault for secrets.

**Built (27a).** The image allow-list is enforced in process (`internal/policy`): the scenario format already
has no fields for privileged pods or host mounts, so the rule left to guard is container images.
`--image-allow` (repeatable registry/repository prefixes) rejects a run whose scenario names an image off the
list before it ever provisions, and the authoring validate endpoint reports allow-list denials plus
unpinned/`:latest` warnings so authors see them in the editor. CI gains a report-only Trivy filesystem scan
(vuln, misconfig, secret) that uploads a SARIF report without blocking the merge. See
[docs/hardening.md](../docs/hardening.md). Still open as 27b (needs a real cluster or a signing/registry
account): OPA/Gatekeeper admission policies, Sigstore signing, Falco, Vault, and failing CI on HIGH/CRITICAL.

## Reuse points

| Haytham need | Own minimal version (when) | Can later reuse |
|---|---|---|
| Event streaming | Redpanda/Kafka in dev (Plan 18) | Ibn Majid streaming |
| Ingestion and storage | Collectors → Postgres/TimescaleDB (Plan 18) | al-Idrisi Kafka ingestion; H3 + PostGIS for geo-tagged range assets if geographic scenarios appear |
| Platform observability | OTel + Prometheus/Grafana (Plan 14) | al-Idrisi observability stack |

## Running environments

- **Local / CI:** kind with Cilium (from Plan 01) and Hubble (from Plan 06); KubeVirt only under software emulation.
- **Cloud:** EKS (or any conformant cluster with nested virtualisation or bare-metal nodes) for KubeVirt and
  scale tests. Terraform and Cluster API arrive when the first cloud environment is needed, not before.
