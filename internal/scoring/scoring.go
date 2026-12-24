// Package scoring is the real-time scoring engine (Plan 20). It reads a run's range events (Plan 18)
// and blue-team detections, and turns them into scoring components — objectives captured, detections
// made, speed and cleanup — whose sum is the run's score. The rules are pure functions of their input,
// so scoring is deterministic and fast enough to run on every event or on demand.
package scoring

import (
	"sort"
	"time"

	"github.com/forhad-h/haytham-platform/internal/scenario"
	"github.com/forhad-h/haytham-platform/internal/store"
	"github.com/forhad-h/haytham-platform/internal/telemetry"
)

// Component types (scoring_components.component_type).
const (
	ComponentObjective = "objective"
	ComponentDetection = "detection"
	ComponentSpeed     = "speed"
	ComponentCleanup   = "cleanup"
)

// Component is one scored dimension of a run.
type Component struct {
	Type         string         `json:"type"`
	Description  string         `json:"description"`
	MaxPoints    int            `json:"max_points"`
	EarnedPoints int            `json:"earned_points"`
	Details      map[string]any `json:"details,omitempty"`
}

// Detection is a blue-team detection (the detections table), scored by the detection rule.
type Detection struct {
	RuleID         string `json:"rule_id"`
	RuleName       string `json:"rule_name"`
	IsTruePositive *bool  `json:"is_true_positive,omitempty"`
	ScoreValue     int    `json:"score_value"`
}

// Input is everything a rule may read about a run.
type Input struct {
	Run        store.Run
	Scenario   scenario.Scenario
	Events     []telemetry.Event
	Detections []Detection
	Now        time.Time
}

// Rule turns a run's state into one scoring component.
type Rule interface {
	Score(Input) Component
}

// Result is the engine's output: the components and their total.
type Result struct {
	Score      int         `json:"score"`
	Components []Component `json:"components"`
}

// Engine runs a fixed set of rules.
type Engine struct {
	Rules []Rule
}

// Default returns the standard scoring engine: objectives, detections, speed and cleanup.
func Default() *Engine {
	return &Engine{Rules: []Rule{ObjectiveRule{}, DetectionRule{}, SpeedRule{}, CleanupRule{}}}
}

// Score runs every rule and sums the earned points (never below zero).
func (e *Engine) Score(in Input) Result {
	if in.Now.IsZero() {
		in.Now = time.Now().UTC()
	}
	res := Result{Components: make([]Component, 0, len(e.Rules))}
	for _, r := range e.Rules {
		c := r.Score(in)
		res.Components = append(res.Components, c)
		res.Score += c.EarnedPoints
	}
	if res.Score < 0 {
		res.Score = 0
	}
	return res
}

// capturedObjectives maps the run's captured flag IDs to the objectives they prove.
func capturedObjectives(in Input) map[string]bool {
	captured := map[string]bool{}
	byID := map[string]scenario.Flag{}
	for _, f := range in.Scenario.Flags {
		byID[f.ID] = f
	}
	for _, flagID := range in.Run.FlagsCaptured {
		if f, ok := byID[flagID]; ok && f.Objective != "" {
			captured[f.Objective] = true
		}
	}
	return captured
}

// ObjectiveRule awards each objective's points when its flag has been captured.
type ObjectiveRule struct{}

// Score implements Rule.
func (ObjectiveRule) Score(in Input) Component {
	captured := capturedObjectives(in)
	c := Component{Type: ComponentObjective, Description: "Objectives captured", Details: map[string]any{}}
	var done []string
	for _, o := range in.Scenario.Objectives {
		c.MaxPoints += o.Points
		if captured[o.ID] {
			c.EarnedPoints += o.Points
			done = append(done, o.ID)
		}
	}
	sort.Strings(done)
	c.Details["completed"] = done
	c.Details["total"] = len(in.Scenario.Objectives)
	return c
}

// DetectionRule rewards true-positive detections and penalises false positives. Detections not yet
// adjudicated (is_true_positive null) score their recorded value.
type DetectionRule struct{}

// Score implements Rule.
func (DetectionRule) Score(in Input) Component {
	c := Component{Type: ComponentDetection, Description: "Blue-team detections", Details: map[string]any{}}
	var tp, fp, pending int
	for _, d := range in.Detections {
		c.MaxPoints += abs(d.ScoreValue)
		switch {
		case d.IsTruePositive == nil:
			c.EarnedPoints += d.ScoreValue
			pending++
		case *d.IsTruePositive:
			c.EarnedPoints += d.ScoreValue
			tp++
		default:
			c.EarnedPoints -= d.ScoreValue
			fp++
		}
	}
	c.Details["true_positives"] = tp
	c.Details["false_positives"] = fp
	c.Details["pending"] = pending
	return c
}

// SpeedBonus is the most a run can earn for finishing quickly.
const SpeedBonus = 100

// SpeedRule awards a bonus that decays linearly across the scenario's duration, earned only once at
// least one objective is captured. A run that captures its first objective at the start earns the full
// bonus; one that captures nothing earns zero.
type SpeedRule struct{}

// Score implements Rule.
func (SpeedRule) Score(in Input) Component {
	c := Component{Type: ComponentSpeed, Description: "Speed bonus", MaxPoints: SpeedBonus, Details: map[string]any{}}
	if len(capturedObjectives(in)) == 0 {
		return c
	}
	dur := time.Duration(in.Scenario.DurationMinutes) * time.Minute
	start := in.Run.CreatedAt
	if in.Run.StartedAt != nil {
		start = *in.Run.StartedAt
	}
	first := firstCaptureTime(in)
	if first.IsZero() {
		first = in.Now
	}
	elapsed := first.Sub(start)
	switch {
	case dur <= 0 || elapsed <= 0:
		c.EarnedPoints = SpeedBonus
	case elapsed >= dur:
		c.EarnedPoints = 0
	default:
		c.EarnedPoints = int(float64(SpeedBonus) * (1 - elapsed.Seconds()/dur.Seconds()))
	}
	c.Details["elapsed_seconds"] = int(elapsed.Seconds())
	return c
}

// firstCaptureTime is the timestamp of the earliest flag-capture event, or zero if none is recorded.
func firstCaptureTime(in Input) time.Time {
	var first time.Time
	for _, e := range in.Events {
		if e.EventType != telemetry.TypeFlagCapture {
			continue
		}
		if first.IsZero() || e.TS.Before(first) {
			first = e.TS
		}
	}
	return first
}

// CleanupRule credits the attacker for cleaning up its indicators: the share of atomic tests whose
// cleanup ran, scaled to CleanupPoints.
type CleanupRule struct{}

// CleanupPoints is the most a run can earn for cleanup.
const CleanupPoints = 50

// Score implements Rule.
func (CleanupRule) Score(in Input) Component {
	c := Component{Type: ComponentCleanup, Description: "Indicator cleanup", MaxPoints: CleanupPoints, Details: map[string]any{}}
	var atomics, cleaned int
	for _, e := range in.Events {
		if e.EventType != telemetry.TypeAtomicRun {
			continue
		}
		atomics++
		if cleanedUp(e) {
			cleaned++
		}
	}
	c.Details["atomics"] = atomics
	c.Details["cleaned_up"] = cleaned
	if atomics > 0 {
		c.EarnedPoints = CleanupPoints * cleaned / atomics
	}
	return c
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}
