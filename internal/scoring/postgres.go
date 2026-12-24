package scoring

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ComponentWriter persists a run's scoring components.
type ComponentWriter interface {
	SaveComponents(ctx context.Context, runID uuid.UUID, components []Component) error
}

// DetectionReader reads a run's blue-team detections.
type DetectionReader interface {
	Detections(ctx context.Context, runID uuid.UUID) ([]Detection, error)
}

// PostgresStore persists scoring components and reads detections from the database the scoring_components
// and detections tables live in (migrations 0004/0005). It shares the orchestrator's pgx pool.
type PostgresStore struct {
	pool *pgxpool.Pool
}

// NewPostgresStore wraps a pgx pool.
func NewPostgresStore(pool *pgxpool.Pool) *PostgresStore { return &PostgresStore{pool: pool} }

// SaveComponents upserts the run's components, one row per component_type.
func (p *PostgresStore) SaveComponents(ctx context.Context, runID uuid.UUID, components []Component) error {
	batch := &pgx.Batch{}
	for _, c := range components {
		details, err := json.Marshal(c.Details)
		if err != nil {
			details = []byte(`{}`)
		}
		batch.Queue(`
			INSERT INTO scoring_components (run_id, component_type, description, max_points, earned_points, details, updated_at)
			VALUES ($1,$2,$3,$4,$5,$6,NOW())
			ON CONFLICT (run_id, component_type) DO UPDATE SET
			  description = EXCLUDED.description, max_points = EXCLUDED.max_points,
			  earned_points = EXCLUDED.earned_points, details = EXCLUDED.details, updated_at = NOW()`,
			runID, c.Type, c.Description, c.MaxPoints, c.EarnedPoints, details)
	}
	br := p.pool.SendBatch(ctx, batch)
	defer func() { _ = br.Close() }()
	for range components {
		if _, err := br.Exec(); err != nil {
			return err
		}
	}
	return nil
}

// Detections reads the run's detections.
func (p *PostgresStore) Detections(ctx context.Context, runID uuid.UUID) ([]Detection, error) {
	rows, err := p.pool.Query(ctx,
		`SELECT rule_id, rule_name, is_true_positive, score_value FROM detections WHERE run_id = $1`, runID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Detection
	for rows.Next() {
		var d Detection
		if err := rows.Scan(&d.RuleID, &d.RuleName, &d.IsTruePositive, &d.ScoreValue); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// NopComponentWriter discards components (in-memory / no-database mode).
type NopComponentWriter struct{}

// SaveComponents implements ComponentWriter.
func (NopComponentWriter) SaveComponents(context.Context, uuid.UUID, []Component) error { return nil }

// NoDetections reports no detections (no database, or no IDS yet).
type NoDetections struct{}

// Detections implements DetectionReader.
func (NoDetections) Detections(context.Context, uuid.UUID) ([]Detection, error) { return nil, nil }
