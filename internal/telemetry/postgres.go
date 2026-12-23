package telemetry

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// PostgresSink stores events in the events table and serves queries from it. It satisfies Sink and
// Querier. The events table is created by the embedded migrations (0004_events.sql).
type PostgresSink struct {
	pool *pgxpool.Pool
}

// NewPostgresSink wraps a pgx pool whose schema already has the events table.
func NewPostgresSink(pool *pgxpool.Pool) *PostgresSink { return &PostgresSink{pool: pool} }

// Emit implements Sink: one batched INSERT.
func (p *PostgresSink) Emit(ctx context.Context, events ...Event) error {
	if len(events) == 0 {
		return nil
	}
	batch := &pgx.Batch{}
	for _, e := range events {
		e = prepare(e)
		batch.Queue(
			`INSERT INTO events (id, run_id, ts, source_type, source_id, event_type, severity, mitre_technique, payload, is_attacker, is_detected)
			 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`,
			e.ID, nullUUID(e.RunID), e.TS, e.SourceType, nullStr(e.SourceID), e.EventType,
			nullStr(e.Severity), nullStr(e.MitreTechnique), e.Payload, e.IsAttacker, e.IsDetected)
	}
	br := p.pool.SendBatch(ctx, batch)
	defer func() { _ = br.Close() }()
	for range events {
		if _, err := br.Exec(); err != nil {
			return fmt.Errorf("insert event: %w", err)
		}
	}
	return nil
}

// Query implements Querier, newest first.
func (p *PostgresSink) Query(ctx context.Context, f Filter) ([]Event, error) {
	var (
		conds []string
		args  []any
	)
	add := func(cond string, v any) {
		args = append(args, v)
		conds = append(conds, fmt.Sprintf(cond, len(args)))
	}
	if f.RunID != uuid.Nil {
		add("run_id = $%d", f.RunID)
	}
	if f.Host != "" {
		add("source_id = $%d", f.Host)
	}
	if f.EventType != "" {
		add("event_type = $%d", f.EventType)
	}
	if f.Attacker != nil {
		add("is_attacker = $%d", *f.Attacker)
	}
	if !f.Since.IsZero() {
		add("ts >= $%d", f.Since)
	}
	q := `SELECT id, run_id, ts, source_type, COALESCE(source_id,''), event_type,
		COALESCE(severity,''), COALESCE(mitre_technique,''), payload, is_attacker, is_detected FROM events`
	if len(conds) > 0 {
		q += " WHERE " + strings.Join(conds, " AND ")
	}
	args = append(args, f.limit())
	q += fmt.Sprintf(" ORDER BY ts DESC LIMIT $%d", len(args))

	rows, err := p.pool.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Event
	for rows.Next() {
		var e Event
		if err := rows.Scan(&e.ID, &e.RunID, &e.TS, &e.SourceType, &e.SourceID, &e.EventType,
			&e.Severity, &e.MitreTechnique, &e.Payload, &e.IsAttacker, &e.IsDetected); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func nullStr(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func nullUUID(u [16]byte) any {
	var zero [16]byte
	if u == zero {
		return nil
	}
	return u
}
