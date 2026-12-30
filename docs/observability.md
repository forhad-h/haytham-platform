# Platform observability (Plan 14)

This is the orchestrator's own health — provisioning latency, active runs, request errors — separate
from the range telemetry of [Plan 18](telemetry.md), which is about what happens inside ranges.

## Metrics

The orchestrator exposes Prometheus metrics at `GET /metrics` on the API port. They come from
OpenTelemetry instruments via the Prometheus exporter, so the same instruments can also be pushed to a
collector (below).

| Metric | Type | Meaning |
|---|---|---|
| `haytham_runs_active` | gauge | runs currently pending, running or paused |
| `http_server_request_duration_seconds` | histogram | API request latency by route and status |
| `http_server_request_body_size`, … | — | other `otelhttp` server metrics |

HTTP request metrics and spans come from `otelhttp`, which wraps the API handler; `/metrics` itself is
served outside that wrapper so scrapes are not traced. The `obs` package also provides a
`haytham_provision_duration` histogram (`Provider.ProvisionTimer`), tagged by `outcome` (ok/error). The
in-process run lifecycle records it: the orchestrator's Manager calls an optional `ProvisionObserver` at the
start of each range provisioning and stops the timer when the range is ready or provisioning fails. Threading
the Temporal run path records it too: the workflow brackets provisioning with its own deterministic clock and
calls a best-effort `RecordProvision` activity (ok/error) when the range is ready or provisioning fails, so
the histogram is populated on both the in-process and Temporal paths.

## Traces

Set `--otlp-endpoint` (or `OTEL_EXPORTER_OTLP_ENDPOINT`) to an OTLP/gRPC collector and the orchestrator
exports request traces to it. Add `--otlp-insecure` for a dev collector without TLS. With no endpoint,
tracing stays off and only `/metrics` is served.

## Reuse al-Idrisi's stack

Do not stand up a second Prometheus/Grafana/Tempo deployment for Haytham. When al-Idrisi's observability
stack (its Plan 07: OpenTelemetry Collector + OpenObserve) is reachable, point `--otlp-endpoint` at that
Collector and scrape `/metrics` into the shared Prometheus. The shared Collector + OpenObserve stack and the
dashboard/alert importer scripts live in `bayt-al-hikma` (`infra/observability/`).

Haytham's own OpenObserve dashboard and alert definitions are in [`infra/observability/`](../infra/observability/):
`dashboards/haytham-overview.json` (API requests, p95 latency and errors from SERVER spans, plus Postgres logs)
and `alerts/*.json` (API errors, slow API, Postgres errors). Import them with bayt-al-hikma's `dashboards.mjs`
and `alerts.mjs` rather than building a second importer; see that folder's README. `make obs-validate` checks
the definitions parse and carry the fields the importers read.

## Example

```
haytham-orchestrator serve \
  --otlp-endpoint otel-collector.observability:4317 --otlp-insecure
```

```
curl -s localhost:8080/metrics | grep haytham_
```
