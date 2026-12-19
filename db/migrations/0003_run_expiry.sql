-- Plan 05: when a run's range is torn down automatically (started_at + its duration).
ALTER TABLE runs ADD COLUMN expires_at TIMESTAMPTZ;
