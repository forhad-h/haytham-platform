# Range telemetry (Plan 18)

The telemetry pipeline collects events from a running range into an event store, so Phase 4 detection
(Plan 19) and scoring (Plan 20) have a stream to work against. Adversary activity is tagged
`is_attacker`, so the blue-team view can separate the attack from the background noise.

## Event model

Events follow the `events` table in README §8:

| Column | Meaning |
|---|---|
| `run_id` | the run the event belongs to |
| `ts` | when it happened |
| `source_type` | `host`, `network`, `detection`, `user_action` |
| `source_id` | hostname, IP or the adversary engine |
| `event_type` | `process_exec`, `network_conn`, `listen`, `atomic_run`, `playbook_run`, … |
| `severity`, `mitre_technique` | filled where the source knows them |
| `payload` | event-specific JSON |
| `is_attacker` | the event came from the adversary |
| `is_detected` | a detection matched it (Plan 19) |

On TimescaleDB the table is a hypertable partitioned on `ts`; on plain PostgreSQL (dev and CI) it is an
ordinary table, so the orchestrator runs against either (`db/migrations/0004_events.sql`).

## Pipeline

```
collectors ──▶ Sink ──▶ event store ──▶ GET /v1/runs/{id}/events
                 │
                 └─(Tee)─▶ al-Idrisi Kafka / Ibn Majid streaming (deployment choice)
```

- **`Sink`** (`internal/telemetry`) is the write interface collectors call. Haytham ships a PostgreSQL
  store and an in-memory ring buffer (used when no database is configured). `telemetry.Tee(a, b)` fans
  events out to several sinks, which is where a deployment plugs in al-Idrisi's Kafka ingestion or Ibn
  Majid's streaming — the collectors do not change.
- **`Querier`** is the read interface the API uses; both stores implement it.

## Collectors

Ranges have no internet and the targets carry only a shell, so Haytham does not install osquery, Falco or
Suricata agents. Instead:

- **Adversary engine.** Every atomic test (Plan 16) and playbook (Plan 17) run emits an event carrying
  its ATT&CK technique, tagged `is_attacker` when it ran from the attacker box. This is the `is_attacker`
  tagging "from the adversary engine".
- **Host collector.** `POST /v1/runs/{id}/collect` execs into a range container and records its running
  processes (`process_exec`) and listening sockets (`listen`), reading what `ps`/`ss` or `/proc` expose.

A future network collector can read Cilium Hubble flow logs
(`/var/run/cilium/hubble/events.log`, exported from Plan 06) as `network_conn` events; the `Sink` and
schema already accommodate them.

## API

| Endpoint | Who | Purpose |
|---|---|---|
| `GET /v1/runs/{id}/events` | run's team | list events, newest first |
| `POST /v1/runs/{id}/collect` | instructor | snapshot hosts into the store |

`GET /v1/runs/{id}/events` accepts `type`, `host`, `attacker` (`true`/`false`), `since` (RFC 3339) and
`limit` query parameters. The run page's **Range telemetry** panel polls it and offers a one-click host
snapshot.

## Reuse

Platform-wide monitoring (the orchestrator's own health) is Plan 14, separate from range telemetry. The
shared event contracts and streaming live in `bayt-al-hikma`; Haytham keeps its collectors behind the
`Sink` interface so it can switch to al-Idrisi's Kafka ingestion or Ibn Majid's streaming without
rewriting them.
