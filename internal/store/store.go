// Package store defines run and scenario persistence and an in-memory implementation.
package store

import (
	"context"
	"errors"
	"maps"
	"slices"
	"sort"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/forhad-h/haytham-platform/internal/scenario"
)

// ErrNotFound is returned when a run does not exist.
var ErrNotFound = errors.New("not found")

// Status is a run's lifecycle state. Values match the runs.status column.
type Status string

// Run statuses.
const (
	StatusPending   Status = "pending"
	StatusRunning   Status = "running"
	StatusPaused    Status = "paused"
	StatusCompleted Status = "completed"
	StatusFailed    Status = "failed"
)

// Run is one team's instance of a scenario.
type Run struct {
	ID           uuid.UUID  `json:"id"`
	ScenarioID   uuid.UUID  `json:"scenario_id"`
	ScenarioSlug string     `json:"scenario"`
	TeamID       uuid.UUID  `json:"team_id"`
	Status       Status     `json:"status"`
	StatusReason string     `json:"status_reason,omitempty"`
	CreatedAt    time.Time  `json:"created_at"`
	StartedAt    *time.Time `json:"started_at,omitempty"`
	EndedAt      *time.Time `json:"ended_at,omitempty"`
	ExpiresAt    *time.Time `json:"expires_at,omitempty"`
	Score        int        `json:"score"`
	// FlagsCaptured holds the IDs of the scenario flags captured so far (Plan 20 scoring).
	FlagsCaptured []string `json:"flags_captured,omitempty"`
	Namespace     string   `json:"cluster_namespace,omitempty"`
	// Access is filled in for running runs from the scenario and gateway settings; it is not stored.
	Access []AccessPoint `json:"access,omitempty"`
}

// AccessPoint is a URL through which trainees reach one exposed service of a run.
type AccessPoint struct {
	Host string `json:"host"`
	Port string `json:"port"`
	URL  string `json:"url"`
}

// Store persists scenarios and runs.
type Store interface {
	// SyncScenario inserts or updates the catalogue row for a scenario and returns its ID.
	SyncScenario(ctx context.Context, sc scenario.Scenario) (uuid.UUID, error)
	CreateRun(ctx context.Context, r Run) error
	GetRun(ctx context.Context, id uuid.UUID) (Run, error)
	ListRuns(ctx context.Context) ([]Run, error)
	UpdateRun(ctx context.Context, r Run) error
	Identity
}

// Memory is a Store kept in process memory, for development and tests.
type Memory struct {
	mu        sync.Mutex
	scenarios map[string]uuid.UUID
	runs      map[uuid.UUID]Run
	users     map[uuid.UUID]User
	teams     map[uuid.UUID]Team
	members   map[uuid.UUID]map[uuid.UUID]bool // team -> users
}

// NewMemory returns an empty in-memory store.
func NewMemory() *Memory {
	return &Memory{
		scenarios: map[string]uuid.UUID{}, runs: map[uuid.UUID]Run{},
		users: map[uuid.UUID]User{}, teams: map[uuid.UUID]Team{}, members: map[uuid.UUID]map[uuid.UUID]bool{},
	}
}

// SyncScenario implements Store.
func (m *Memory) SyncScenario(_ context.Context, sc scenario.Scenario) (uuid.UUID, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if id, ok := m.scenarios[sc.Slug]; ok {
		return id, nil
	}
	id := uuid.New()
	m.scenarios[sc.Slug] = id
	return id, nil
}

// CreateRun implements Store.
func (m *Memory) CreateRun(_ context.Context, r Run) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.runs[r.ID] = r
	return nil
}

// GetRun implements Store.
func (m *Memory) GetRun(_ context.Context, id uuid.UUID) (Run, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r, ok := m.runs[id]
	if !ok {
		return Run{}, ErrNotFound
	}
	return r, nil
}

// ListRuns implements Store, newest first.
func (m *Memory) ListRuns(_ context.Context) ([]Run, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := slices.Collect(maps.Values(m.runs))
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out, nil
}

// UpdateRun implements Store.
func (m *Memory) UpdateRun(_ context.Context, r Run) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.runs[r.ID]; !ok {
		return ErrNotFound
	}
	m.runs[r.ID] = r
	return nil
}
