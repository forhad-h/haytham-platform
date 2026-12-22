# Running Ibn al-Haytham locally

You need Go (see `go.mod`), Node 22, Docker, [kind](https://kind.sigs.k8s.io/), kubectl and Helm.

## 1. Cluster

```sh
make kind-up            # kind cluster "haytham-dev" with Cilium and the access gateway on port 80
```

Port 80 on 127.0.0.1 must be free: the gateway serves each run at `http://<run>.range.localhost/`.

## 2. Orchestrator and dashboard

```sh
make web-install
make run-web            # builds web/out, then serves API + dashboard on http://127.0.0.1:8080
```

Ranges are isolated with Kubernetes NetworkPolicies unless you pass `--policy-engine cilium` (as CI does),
which uses CiliumNetworkPolicies and lets scenarios allow named internet hosts. To watch flows, including
the drops between teams: `kubectl -n kube-system exec ds/cilium -c cilium-agent -- hubble observe --verdict DROPPED`.

Runs are kept in memory unless `DATABASE_URL` points at Postgres:

```sh
DATABASE_URL=postgres://postgres:postgres@localhost:5432/haytham?sslmode=disable make run-web
```

To work on the UI with hot reload, run `make run-web-dev` (API with CORS for port 3000) in one shell and
`make web-dev` in another, then open http://localhost:3000.

Runs live in the orchestrator process by default. For the durable lifecycle (survives restarts, pause and
resume), install the [Temporal CLI](https://docs.temporal.io/cli), run `make temporal-up` in one shell and
`make run-web-temporal` in another.

With authentication off every visitor is an instructor. To sign in through Keycloak instead:

```sh
make keycloak-up        # dev realm "haytham" on :8180; users instructor1, trainee1, trainee2
make run-web-oidc       # passwords equal the usernames
```

## 3. Try a run

1. Open http://127.0.0.1:8080, create a team under **Teams** (add `trainee1` to it if you use Keycloak),
   choose it under **Launch for team**, then press **Launch** on DVWA.
2. The run appears under **Runs** as `pending` and turns `running` once DVWA and its database are ready
   (the first launch pulls images, so allow a few minutes).
3. Open the run: its **Access** card links `http://<run>.range.localhost/`, which reaches DVWA through
   the gateway. Browsers resolve `*.localhost` to your machine; for curl use
   `curl --resolve <run>.range.localhost:80:127.0.0.1 http://<run>.range.localhost/`.
4. Open **Trainee** and pick the team to see what its trainees see, or sign in as `trainee1`.
5. **Tear down** removes the run's namespace; the run turns `completed`.

The same flow is checked automatically: `make web-e2e` drives the dashboard against a mocked API, and the
`Range e2e on kind` CI job drives the real API against a kind cluster (`scripts/e2e-kind.sh`).

## VM hosts (optional)

Scenarios with `kind: vm` hosts need KubeVirt: `make kubevirt-install` (it uses software emulation when your
kind node has no `/dev/kvm`, which is slow but works). Then launch **VM host demo (CirrOS)**; the run page
shows **Console: target**, and the attacker box reaches the VM with `nc -zv target 22`.
