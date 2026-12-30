# Haytham observability assets

Ibn al-Haytham does not run its own Prometheus/Grafana/Tempo. It points its OTLP
trace exporter at the shared OpenTelemetry Collector and uses the shared OpenObserve
stack from [`bayt-al-hikma`](https://github.com/forhad-h/bayt-al-hikma)
(`infra/observability/`, first built in al-Idrisi Plan 07). This folder holds only
Haytham's own dashboard and alert definitions; the Collector, OpenObserve and the
importer scripts live in bayt-al-hikma, so there is nothing to duplicate here.

Haytham is a Go service and does not import the `bayt-al-hikma` npm package; it reuses
the shared stack and the importer scripts, which are plain config and Node tools.

## Dashboards

`dashboards/haytham-overview.json` is an OpenObserve dashboard export: orchestrator
API requests, p95 latency and errors from its SERVER spans, plus Postgres warnings and
the latest database log lines. Import it with bayt-al-hikma's importer, pointed at this
folder:

```bash
node node_modules/bayt-al-hikma/infra/observability/dashboards.mjs \
  infra/observability/dashboards --verify
```

The span panels need Haytham's traces in OpenObserve, so run the orchestrator with
`--otlp-endpoint` at the shared Collector (see `docs/observability.md`). The log panels
need the `haytham-postgres` container's logs forwarded to the Collector with Docker's
fluentd driver and the tag `haytham-postgres`.

## Alerts

`alerts/*.json` are one OpenObserve alert each (the body of `POST /api/v2/{org}/alerts`),
imported with bayt-al-hikma's `alerts.mjs`:

```bash
OBS_ALERT_DESTINATION=haytham-alerts \
  node node_modules/bayt-al-hikma/infra/observability/alerts.mjs infra/observability/alerts --fire
```

- `haytham-api-errors` — 5xx on ten or more requests in five minutes.
- `haytham-api-slow` — p95 request time over one second for five minutes.
- `haytham-postgres-errors` — five or more Postgres error/fatal log lines in five minutes.

`make obs-validate` checks that every file here parses and carries the fields the
importers read (dashboard `title`/`tabs`/`panels`/`queries`, alert
`name`/`stream_type`/`query_condition.sql`). Importing with `--verify`/`--fire` against a
running OpenObserve is the full check and is an operator step.
