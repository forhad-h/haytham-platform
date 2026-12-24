// Package coverage reports a run's ATT&CK technique coverage (Plan 22): which techniques the scenario
// plans and which the adversary has actually executed, drawn from range events (Plan 18). It renders a
// coverage view for the dashboard heatmap and exports a MITRE ATT&CK Navigator layer.
package coverage

import (
	"sort"

	"github.com/forhad-h/haytham-platform/internal/atomics"
	"github.com/forhad-h/haytham-platform/internal/telemetry"
)

// Technique is one ATT&CK technique and whether the run plans and has executed it.
type Technique struct {
	ID       string `json:"id"`
	Name     string `json:"name,omitempty"`
	Tactic   string `json:"tactic,omitempty"`
	Planned  bool   `json:"planned"`
	Executed bool   `json:"executed"`
	Count    int    `json:"count"`
}

// Report is a run's coverage: its techniques and a summary.
type Report struct {
	Techniques []Technique `json:"techniques"`
	Planned    int         `json:"planned"`
	Executed   int         `json:"executed"`
}

// Compute builds the coverage report. scenarioTechniques are the techniques the scenario plans; events
// supply what actually ran (any event carrying a mitre_technique). The catalogue, when non-nil, names
// techniques and their tactics.
func Compute(scenarioTechniques []string, events []telemetry.Event, cat *atomics.Catalogue) Report {
	names := map[string]atomics.Technique{}
	if cat != nil {
		for _, t := range cat.Techniques {
			names[t.ID] = t
		}
	}
	tech := map[string]*Technique{}
	get := func(id string) *Technique {
		t, ok := tech[id]
		if !ok {
			t = &Technique{ID: id}
			if m, ok := names[id]; ok {
				t.Name, t.Tactic = m.Name, m.Tactic
			}
			tech[id] = t
		}
		return t
	}
	for _, id := range scenarioTechniques {
		get(id).Planned = true
	}
	for _, e := range events {
		if e.MitreTechnique == "" {
			continue
		}
		t := get(e.MitreTechnique)
		t.Executed = true
		t.Count++
	}

	rep := Report{Techniques: make([]Technique, 0, len(tech))}
	for _, t := range tech {
		rep.Techniques = append(rep.Techniques, *t)
		if t.Planned {
			rep.Planned++
		}
		if t.Executed {
			rep.Executed++
		}
	}
	sort.Slice(rep.Techniques, func(i, j int) bool { return rep.Techniques[i].ID < rep.Techniques[j].ID })
	return rep
}

// Layer is a MITRE ATT&CK Navigator layer (schema 4.5), enough of it to import.
type Layer struct {
	Name        string            `json:"name"`
	Versions    map[string]string `json:"versions"`
	Domain      string            `json:"domain"`
	Description string            `json:"description"`
	Techniques  []LayerTechnique  `json:"techniques"`
	Gradient    LayerGradient     `json:"gradient"`
	LegendItems []LegendItem      `json:"legendItems"`
}

// LayerTechnique is one technique's entry in a Navigator layer.
type LayerTechnique struct {
	TechniqueID string `json:"techniqueID"`
	Score       int    `json:"score"`
	Comment     string `json:"comment,omitempty"`
	Enabled     bool   `json:"enabled"`
}

// LayerGradient is the Navigator colour gradient.
type LayerGradient struct {
	Colors   []string `json:"colors"`
	MinValue int      `json:"minValue"`
	MaxValue int      `json:"maxValue"`
}

// LegendItem labels a score band.
type LegendItem struct {
	Label string `json:"label"`
	Color string `json:"color"`
}

// Navigator scores.
const (
	scorePlanned  = 1 // in the scenario, not yet executed
	scoreExecuted = 2 // seen in the run's events
)

// NavigatorLayer renders a report as a Navigator layer named for the run.
func NavigatorLayer(name string, rep Report) Layer {
	l := Layer{
		Name:        name,
		Versions:    map[string]string{"attack": "14", "navigator": "4.9.1", "layer": "4.5"},
		Domain:      "enterprise-attack",
		Description: "Haytham range coverage: planned and executed ATT&CK techniques.",
		Gradient:    LayerGradient{Colors: []string{"#ffe766", "#66b1ff", "#8ec843"}, MinValue: 0, MaxValue: scoreExecuted},
		LegendItems: []LegendItem{{Label: "Planned", Color: "#ffe766"}, {Label: "Executed", Color: "#8ec843"}},
	}
	for _, t := range rep.Techniques {
		lt := LayerTechnique{TechniqueID: t.ID, Enabled: true}
		switch {
		case t.Executed:
			lt.Score, lt.Comment = scoreExecuted, "executed"
		case t.Planned:
			lt.Score, lt.Comment = scorePlanned, "planned"
		}
		l.Techniques = append(l.Techniques, lt)
	}
	return l
}
