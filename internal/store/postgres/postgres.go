// Package postgres implements store.Store on PostgreSQL and applies the embedded migrations.
package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"sort"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/forhad-h/haytham-platform/db"
	"github.com/forhad-h/haytham-platform/internal/scenario"
	"github.com/forhad-h/haytham-platform/internal/store"
)

// migrationLock is an arbitrary constant for pg_advisory_xact_lock, so concurrent orchestrators
// do not apply migrations twice.
const migrationLock = 0x6861797468616d // "haytham"

// Store is a store.Store backed by a pgx pool.
type Store struct {
	pool *pgxpool.Pool
}

// Open connects to Postgres, applies pending migrations and returns a Store.
func Open(ctx context.Context, url string) (*Store, error) {
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		return nil, err
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping postgres: %w", err)
	}
	if err := Migrate(ctx, pool); err != nil {
		pool.Close()
		return nil, err
	}
	return &Store{pool: pool}, nil
}

// Close releases the pool.
func (s *Store) Close() { s.pool.Close() }

// Pool exposes the connection pool so other stores backed by the same database (for example the
// telemetry event store) can share it.
func (s *Store) Pool() *pgxpool.Pool { return s.pool }

// Migrate applies every migration in db.Migrations that has not been applied yet.
func Migrate(ctx context.Context, pool *pgxpool.Pool) error {
	names, err := fs.Glob(db.Migrations, "migrations/*.sql")
	if err != nil {
		return err
	}
	sort.Strings(names)

	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, migrationLock); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
		version TEXT PRIMARY KEY,
		applied_at TIMESTAMPTZ NOT NULL DEFAULT NOW())`); err != nil {
		return err
	}
	for _, name := range names {
		version := strings.TrimSuffix(strings.TrimPrefix(name, "migrations/"), ".sql")
		var exists bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM schema_migrations WHERE version = $1)`, version).Scan(&exists); err != nil {
			return err
		}
		if exists {
			continue
		}
		sqlText, err := fs.ReadFile(db.Migrations, name)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, string(sqlText)); err != nil {
			return fmt.Errorf("migration %s: %w", version, err)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO schema_migrations (version) VALUES ($1)`, version); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

// SyncScenario implements store.Store. The row is keyed by slug; its version goes up when the
// definition changes.
func (s *Store) SyncScenario(ctx context.Context, sc scenario.Scenario) (uuid.UUID, error) {
	objectives, err := json.Marshal(sc.Objectives)
	if err != nil {
		return uuid.Nil, err
	}
	techniques := sc.MitreTechniques
	if techniques == nil {
		techniques = []string{}
	}
	var id uuid.UUID
	err = s.pool.QueryRow(ctx, `
		INSERT INTO scenarios (slug, name, description, difficulty, category, duration_minutes,
		                       objectives, network_topology, mitre_techniques)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		ON CONFLICT (slug) DO UPDATE SET
		  name = EXCLUDED.name,
		  description = EXCLUDED.description,
		  difficulty = EXCLUDED.difficulty,
		  category = EXCLUDED.category,
		  duration_minutes = EXCLUDED.duration_minutes,
		  objectives = EXCLUDED.objectives,
		  network_topology = EXCLUDED.network_topology,
		  mitre_techniques = EXCLUDED.mitre_techniques,
		  version = scenarios.version + 1,
		  updated_at = NOW()
		WHERE (scenarios.name, scenarios.description, scenarios.difficulty, scenarios.category,
		       scenarios.duration_minutes, scenarios.objectives, scenarios.network_topology,
		       scenarios.mitre_techniques)
		      IS DISTINCT FROM
		      (EXCLUDED.name, EXCLUDED.description, EXCLUDED.difficulty, EXCLUDED.category,
		       EXCLUDED.duration_minutes, EXCLUDED.objectives, EXCLUDED.network_topology,
		       EXCLUDED.mitre_techniques)
		RETURNING id`,
		sc.Slug, sc.Name, sc.Description, sc.Difficulty, sc.Category, sc.DurationMinutes,
		objectives, sc.Topology(), techniques).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		// Unchanged definition: the conditional update touched nothing, so read the existing ID.
		err = s.pool.QueryRow(ctx, `SELECT id FROM scenarios WHERE slug = $1`, sc.Slug).Scan(&id)
	}
	return id, err
}

const runColumns = `r.id, r.scenario_id, s.slug, r.team_id, r.status, COALESCE(r.status_reason, ''),
	r.created_at, r.started_at, r.ended_at, r.expires_at, COALESCE(r.score, 0), COALESCE(r.cluster_namespace, ''),
	COALESCE(r.flags_captured, '{}')`

func scanRun(row pgx.Row) (store.Run, error) {
	var r store.Run
	var status string
	err := row.Scan(&r.ID, &r.ScenarioID, &r.ScenarioSlug, &r.TeamID, &status, &r.StatusReason,
		&r.CreatedAt, &r.StartedAt, &r.EndedAt, &r.ExpiresAt, &r.Score, &r.Namespace, &r.FlagsCaptured)
	r.Status = store.Status(status)
	return r, err
}

// CreateRun implements store.Store.
func (s *Store) CreateRun(ctx context.Context, r store.Run) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO runs (id, scenario_id, team_id, status, status_reason, created_at, started_at,
		                  ended_at, score, cluster_namespace, expires_at, flags_captured)
		VALUES ($1, $2, $3, $4, NULLIF($5, ''), $6, $7, $8, $9, NULLIF($10, ''), $11, $12)`,
		r.ID, r.ScenarioID, r.TeamID, string(r.Status), r.StatusReason, r.CreatedAt, r.StartedAt,
		r.EndedAt, r.Score, r.Namespace, r.ExpiresAt, r.FlagsCaptured)
	return err
}

// GetRun implements store.Store.
func (s *Store) GetRun(ctx context.Context, id uuid.UUID) (store.Run, error) {
	r, err := scanRun(s.pool.QueryRow(ctx,
		`SELECT `+runColumns+` FROM runs r JOIN scenarios s ON s.id = r.scenario_id WHERE r.id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return store.Run{}, store.ErrNotFound
	}
	return r, err
}

// ListRuns implements store.Store, newest first.
func (s *Store) ListRuns(ctx context.Context) ([]store.Run, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT `+runColumns+` FROM runs r JOIN scenarios s ON s.id = r.scenario_id ORDER BY r.created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []store.Run
	for rows.Next() {
		r, err := scanRun(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// UpdateRun implements store.Store.
func (s *Store) UpdateRun(ctx context.Context, r store.Run) error {
	tag, err := s.pool.Exec(ctx, `
		UPDATE runs SET status = $2, status_reason = NULLIF($3, ''), started_at = $4, ended_at = $5,
		                score = $6, cluster_namespace = NULLIF($7, ''), expires_at = $8, flags_captured = $9
		WHERE id = $1`,
		r.ID, string(r.Status), r.StatusReason, r.StartedAt, r.EndedAt, r.Score, r.Namespace, r.ExpiresAt, r.FlagsCaptured)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return store.ErrNotFound
	}
	return nil
}
