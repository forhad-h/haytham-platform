-- Plan 20: real-time scoring. Detections (what a blue team caught) and the scoring components the
-- engine writes per run (README section 8). runs.score and runs.flags_captured already exist (0001).
CREATE TABLE IF NOT EXISTS detections (
  id             UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  run_id         UUID REFERENCES runs(id) ON DELETE CASCADE,
  event_id       UUID,
  rule_id        TEXT NOT NULL,
  rule_name      TEXT NOT NULL,
  detected_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  is_true_positive BOOLEAN,
  score_value    INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS detections_run ON detections (run_id, detected_at DESC);

CREATE TABLE IF NOT EXISTS scoring_components (
  id             UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  run_id         UUID REFERENCES runs(id) ON DELETE CASCADE,
  component_type TEXT NOT NULL,          -- 'objective', 'detection', 'speed', 'cleanup'
  description    TEXT,
  max_points     INTEGER NOT NULL,
  earned_points  INTEGER NOT NULL DEFAULT 0,
  details        JSONB NOT NULL DEFAULT '{}'::jsonb,
  updated_at     TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  UNIQUE (run_id, component_type)
);
