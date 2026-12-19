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

Runs are kept in memory unless `DATABASE_URL` points at Postgres:

```sh
DATABASE_URL=postgres://postgres:postgres@localhost:5432/haytham?sslmode=disable make run-web
```

To work on the UI with hot reload, run `make run-web-dev` (API with CORS for port 3000) in one shell and
`make web-dev` in another, then open http://localhost:3000.

## 3. Try a run

1. Open http://127.0.0.1:8080, press **New team** to make a team ID, then **Launch** on DVWA.
2. The run appears under **Runs** as `pending` and turns `running` once DVWA and its database are ready
   (the first launch pulls images, so allow a few minutes).
3. Open the run: its **Access** card links `http://<run>.range.localhost/`, which reaches DVWA through
   the gateway. Browsers resolve `*.localhost` to your machine; for curl use
   `curl --resolve <run>.range.localhost:80:127.0.0.1 http://<run>.range.localhost/`.
4. Open **Trainee** and enter the same team ID to see the trainee view of the run and how to reach it.
5. **Tear down** removes the run's namespace; the run turns `completed`.

The same flow is checked automatically: `make web-e2e` drives the dashboard against a mocked API, and the
`Range e2e on kind` CI job drives the real API against a kind cluster (`scripts/e2e-kind.sh`).
