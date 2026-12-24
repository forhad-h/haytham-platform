package coverage

import (
	"testing"

	"github.com/forhad-h/haytham-platform/internal/atomics"
	"github.com/forhad-h/haytham-platform/internal/telemetry"
)

func TestComputeMarksPlannedAndExecuted(t *testing.T) {
	cat := &atomics.Catalogue{Techniques: []atomics.Technique{
		{ID: "T1059", Name: "Command and Scripting Interpreter", Tactic: "execution"},
		{ID: "T1082", Name: "System Information Discovery", Tactic: "discovery"},
	}}
	events := []telemetry.Event{
		{MitreTechnique: "T1082", EventType: telemetry.TypeAtomicRun},
		{MitreTechnique: "T1082", EventType: telemetry.TypeAtomicRun},
		{MitreTechnique: "T1105", EventType: telemetry.TypeAtomicRun}, // executed, not planned
		{EventType: telemetry.TypeProcessExec},                        // no technique, ignored
	}
	rep := Compute([]string{"T1059", "T1082"}, events, cat)

	byID := map[string]Technique{}
	for _, tq := range rep.Techniques {
		byID[tq.ID] = tq
	}
	if len(rep.Techniques) != 3 {
		t.Fatalf("techniques = %d, want 3 (T1059, T1082, T1105)", len(rep.Techniques))
	}
	if !byID["T1059"].Planned || byID["T1059"].Executed {
		t.Errorf("T1059 should be planned, not executed: %+v", byID["T1059"])
	}
	if !byID["T1082"].Planned || !byID["T1082"].Executed || byID["T1082"].Count != 2 {
		t.Errorf("T1082 should be planned+executed count 2: %+v", byID["T1082"])
	}
	if byID["T1082"].Name == "" || byID["T1082"].Tactic != "discovery" {
		t.Errorf("T1082 not named from catalogue: %+v", byID["T1082"])
	}
	if byID["T1105"].Planned || !byID["T1105"].Executed {
		t.Errorf("T1105 should be executed, not planned: %+v", byID["T1105"])
	}
	if rep.Planned != 2 || rep.Executed != 2 {
		t.Errorf("summary planned=%d executed=%d, want 2/2", rep.Planned, rep.Executed)
	}
}

func TestNavigatorLayer(t *testing.T) {
	rep := Compute([]string{"T1059"}, []telemetry.Event{{MitreTechnique: "T1082", EventType: telemetry.TypeAtomicRun}}, nil)
	l := NavigatorLayer("run x", rep)
	if l.Domain != "enterprise-attack" || l.Versions["layer"] != "4.5" {
		t.Fatalf("layer metadata wrong: %+v", l.Versions)
	}
	score := map[string]int{}
	for _, lt := range l.Techniques {
		if !lt.Enabled {
			t.Errorf("%s not enabled", lt.TechniqueID)
		}
		score[lt.TechniqueID] = lt.Score
	}
	if score["T1059"] != scorePlanned || score["T1082"] != scoreExecuted {
		t.Fatalf("scores = %v, want T1059=%d T1082=%d", score, scorePlanned, scoreExecuted)
	}
}

func TestComputeWithoutCatalogueKeepsIDs(t *testing.T) {
	rep := Compute([]string{"T1003"}, nil, nil)
	if len(rep.Techniques) != 1 || rep.Techniques[0].ID != "T1003" || rep.Techniques[0].Name != "" {
		t.Fatalf("unexpected: %+v", rep.Techniques)
	}
}
