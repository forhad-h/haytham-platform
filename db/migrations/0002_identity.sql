-- Plan 04: users, teams and team membership.
-- users.keycloak_id is the OIDC subject. It is NULL for a user an instructor added to a team by
-- username before their first login; the first login with that username claims the row.
-- runs.team_id gains a foreign key; NOT VALID keeps runs created before teams existed.

CREATE TABLE users (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  keycloak_id TEXT UNIQUE,
  username TEXT NOT NULL UNIQUE,
  email TEXT,
  display_name TEXT,
  role TEXT CHECK (role IN ('instructor', 'trainee')),
  created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  last_login_at TIMESTAMPTZ
);

CREATE TABLE teams (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  name TEXT NOT NULL UNIQUE,
  created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE team_members (
  team_id UUID NOT NULL REFERENCES teams(id) ON DELETE CASCADE,
  user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  added_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  PRIMARY KEY (team_id, user_id)
);

CREATE INDEX team_members_user ON team_members (user_id);

ALTER TABLE runs ADD CONSTRAINT runs_team_fk FOREIGN KEY (team_id) REFERENCES teams(id) NOT VALID;
