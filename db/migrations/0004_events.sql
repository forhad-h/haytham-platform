-- Plan 18: range telemetry. Events collected from ranges (README section 8). On a TimescaleDB
-- deployment this becomes a hypertable partitioned on ts; on plain PostgreSQL (dev, CI) it stays an
-- ordinary table, so the orchestrator runs against either.
CREATE TABLE IF NOT EXISTS events (
  id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  run_id          UUID REFERENCES runs(id) ON DELETE CASCADE,
  ts              TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  source_type     TEXT NOT NULL,           -- 'host', 'network', 'detection', 'user_action'
  source_id       TEXT,                    -- hostname, IP, user ID
  event_type      TEXT NOT NULL,           -- 'process_exec', 'network_conn', 'file_write', ...
  severity        TEXT,
  mitre_technique TEXT,                    -- T1071, T1059, ...
  payload         JSONB NOT NULL DEFAULT '{}'::jsonb,
  is_attacker     BOOLEAN NOT NULL DEFAULT false,
  is_detected     BOOLEAN NOT NULL DEFAULT false
);

CREATE INDEX IF NOT EXISTS events_run_ts ON events (run_id, ts DESC);
CREATE INDEX IF NOT EXISTS events_technique ON events (mitre_technique);

DO $$
BEGIN
  IF EXISTS (SELECT 1 FROM pg_available_extensions WHERE name = 'timescaledb') THEN
    CREATE EXTENSION IF NOT EXISTS timescaledb;
    -- migrate_data moves the (empty, fresh) table into a hypertable; ignore if already one.
    PERFORM create_hypertable('events', 'ts', if_not_exists => TRUE, migrate_data => TRUE);
  END IF;
END
$$;
