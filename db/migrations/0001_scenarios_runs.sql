-- Plan 01: scenarios and runs, from README §8.
-- Departures from the README schema:
--   * scenarios.slug: stable key that links a row to scenarios/<slug>/scenario.yaml.
--   * scenarios.updated_at, runs.created_at, runs.status_reason: bookkeeping for the API.
--   * CHECK constraints on the enumerated text columns.
-- events, detections and scoring_components arrive with Plans 18-20, together with TimescaleDB.

CREATE TABLE scenarios (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  slug TEXT NOT NULL UNIQUE,
  name TEXT NOT NULL,
  description TEXT,
  difficulty TEXT NOT NULL CHECK (difficulty IN ('beginner', 'intermediate', 'advanced', 'expert')),
  category TEXT NOT NULL CHECK (category IN ('red-team', 'blue-team', 'purple-team', 'ctf')),
  duration_minutes INTEGER NOT NULL CHECK (duration_minutes > 0),
  objectives JSONB NOT NULL,
  network_topology JSONB NOT NULL,
  mitre_techniques TEXT[],
  author_id UUID,
  is_public BOOLEAN DEFAULT false,
  version INTEGER DEFAULT 1,
  created_at TIMESTAMPTZ DEFAULT NOW(),
  updated_at TIMESTAMPTZ DEFAULT NOW()
);

CREATE TABLE runs (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  scenario_id UUID REFERENCES scenarios(id),
  team_id UUID,
  status TEXT NOT NULL CHECK (status IN ('pending', 'running', 'paused', 'completed', 'failed')),
  status_reason TEXT,
  created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  started_at TIMESTAMPTZ,
  ended_at TIMESTAMPTZ,
  score INTEGER DEFAULT 0,
  flags_captured TEXT[],
  objectives_completed JSONB,
  cluster_namespace TEXT
);

CREATE INDEX runs_team ON runs (team_id);
CREATE INDEX runs_status ON runs (status);
