package scoring

import (
	"encoding/json"
	"sort"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/forhad-h/haytham-platform/internal/scenario"
	"github.com/forhad-h/haytham-platform/internal/store"
	"github.com/forhad-h/haytham-platform/internal/telemetry"
)

func testScenario() scenario.Scenario {
	return scenario.Scenario{
		Slug: "sc", DurationMinutes: 60,
		Objectives: []scenario.Objective{
			{ID: "sqli", Description: "SQL injection", Points: 100},
			{ID: "rce", Description: "Remote code execution", Points: 150},
		},
		Flags: []scenario.Flag{
			{ID: "f-sqli", Objective: "sqli", SHA256: "aa"},
			{ID: "f-rce", Objective: "rce", SHA256: "bb"},
		},
	}
}

func TestObjectiveRule(t *testing.T) {
	sc := testScenario()
	run := store.Run{ID: uuid.New(), FlagsCaptured: []string{"f-sqli"}}
	c := ObjectiveRule{}.Score(Input{Run: run, Scenario: sc})
	if c.MaxPoints != 250 || c.EarnedPoints != 100 {
		t.Fatalf("objective = %d/%d, want 100/250", c.EarnedPoints, c.MaxPoints)
	}
	if done, _ := c.Details["completed"].([]string); len(done) != 1 || done[0] != "sqli" {
		t.Fatalf("completed = %v", c.Details["completed"])
	}
}

func TestDetectionRule(t *testing.T) {
	tp, fp := true, false
	in := Input{Detections: []Detection{
		{RuleID: "r1", ScoreValue: 20, IsTruePositive: &tp},
		{RuleID: "r2", ScoreValue: 20, IsTruePositive: &fp},
		{RuleID: "r3", ScoreValue: 10}, // pending
	}}
	c := DetectionRule{}.Score(in)
	// +20 (tp) -20 (fp) +10 (pending) = 10; max = 50
	if c.EarnedPoints != 10 || c.MaxPoints != 50 {
		t.Fatalf("detection = %d/%d, want 10/50", c.EarnedPoints, c.MaxPoints)
	}
	if c.Details["true_positives"] != 1 || c.Details["false_positives"] != 1 || c.Details["pending"] != 1 {
		t.Fatalf("detection details = %v", c.Details)
	}
}

func TestSpeedRule(t *testing.T) {
	sc := testScenario()
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	run := store.Run{ID: uuid.New(), CreatedAt: start, StartedAt: &start, FlagsCaptured: []string{"f-sqli"}}

	// No capture event: speed falls back to Now == start, so full bonus.
	full := SpeedRule{}.Score(Input{Run: run, Scenario: sc, Now: start})
	if full.EarnedPoints != SpeedBonus {
		t.Fatalf("instant capture bonus = %d, want %d", full.EarnedPoints, SpeedBonus)
	}

	// Capture halfway through the hour: ~half the bonus.
	half := SpeedRule{}.Score(Input{Run: run, Scenario: sc, Events: []telemetry.Event{
		{EventType: telemetry.TypeFlagCapture, TS: start.Add(30 * time.Minute)},
	}})
	if half.EarnedPoints < 45 || half.EarnedPoints > 55 {
		t.Fatalf("half-time bonus = %d, want ~50", half.EarnedPoints)
	}

	// No objective captured: no bonus.
	none := SpeedRule{}.Score(Input{Run: store.Run{CreatedAt: start}, Scenario: sc, Now: start})
	if none.EarnedPoints != 0 {
		t.Fatalf("no-capture bonus = %d, want 0", none.EarnedPoints)
	}
}

func TestCleanupRule(t *testing.T) {
	ev := func(cleaned bool) telemetry.Event {
		b, _ := json.Marshal(map[string]any{"cleaned_up": cleaned})
		return telemetry.Event{EventType: telemetry.TypeAtomicRun, Payload: b}
	}
	c := CleanupRule{}.Score(Input{Events: []telemetry.Event{ev(true), ev(true), ev(false), ev(false)}})
	if c.EarnedPoints != CleanupPoints/2 {
		t.Fatalf("cleanup = %d, want %d", c.EarnedPoints, CleanupPoints/2)
	}
}

func TestEngineTotalsAndClamp(t *testing.T) {
	sc := testScenario()
	run := store.Run{ID: uuid.New(), FlagsCaptured: []string{"f-sqli", "f-rce"}}
	fp := false
	res := Default().Score(Input{Run: run, Scenario: sc, Now: time.Now(),
		Detections: []Detection{{RuleID: "r", ScoreValue: 1000, IsTruePositive: &fp}}})
	// Objectives 250, speed up to 100, cleanup 0, detection -1000 -> clamped to >= 0.
	if res.Score < 0 {
		t.Fatalf("score not clamped: %d", res.Score)
	}
	types := map[string]bool{}
	for _, c := range res.Components {
		types[c.Type] = true
	}
	for _, want := range []string{ComponentObjective, ComponentDetection, ComponentSpeed, ComponentCleanup} {
		if !types[want] {
			t.Errorf("missing component %q", want)
		}
	}
}

// TestScoringLatency is the Plan 20 load test: p95 scoring latency under 500 ms for a 200-host event load.
func TestScoringLatency(t *testing.T) {
	sc := testScenario()
	run := store.Run{ID: uuid.New(), CreatedAt: time.Now().Add(-10 * time.Minute), FlagsCaptured: []string{"f-sqli"}}
	var events []telemetry.Event
	for h := 0; h < 200; h++ {
		for e := 0; e < 5; e++ {
			events = append(events, telemetry.Event{EventType: telemetry.TypeProcessExec, TS: run.CreatedAt.Add(time.Duration(e) * time.Second)})
		}
	}
	events = append(events, telemetry.Event{EventType: telemetry.TypeFlagCapture, TS: run.CreatedAt.Add(time.Minute)})
	eng := Default()
	in := Input{Run: run, Scenario: sc, Events: events}

	const iters = 500
	ds := make([]time.Duration, iters)
	for i := 0; i < iters; i++ {
		start := time.Now()
		eng.Score(in)
		ds[i] = time.Since(start)
	}
	sort.Slice(ds, func(i, j int) bool { return ds[i] < ds[j] })
	p95 := ds[int(float64(iters)*0.95)]
	if p95 > 500*time.Millisecond {
		t.Fatalf("p95 scoring latency %v exceeds 500ms with %d events", p95, len(events))
	}
	t.Logf("p95 scoring latency %v over %d events", p95, len(events))
}
