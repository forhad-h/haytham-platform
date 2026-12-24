package api

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"

	"sigs.k8s.io/yaml"

	"github.com/forhad-h/haytham-platform/internal/scenario"
)

// registerCatalogue adds scenario catalogue read, versioning and export (Plan 24). A scenario's version
// is the digest of its canonical YAML, so identical content always has the same version and any edit
// changes it. Export returns that canonical YAML, ready to drop into scenarios/<slug>/ or push as an OCI
// artifact with the `haytham` CLI.
func (s *Server) registerCatalogue() {
	s.mux.HandleFunc("GET /v1/scenarios/{slug}", s.authenticated(s.handleGetScenario))
	s.mux.HandleFunc("GET /v1/scenarios/{slug}/export", s.authenticated(s.handleExportScenario))
}

// canonicalScenario marshals a scenario to canonical YAML and derives its content version (a short
// digest). It returns empty values if marshalling fails.
func canonicalScenario(sc scenario.Scenario) (yamlText string, version string) {
	b, err := yaml.Marshal(sc)
	if err != nil {
		return "", ""
	}
	sum := sha256.Sum256(b)
	return string(b), hex.EncodeToString(sum[:])[:12]
}

func (s *Server) findScenario(slug string) (scenario.Scenario, bool) {
	for _, c := range s.runs.Scenarios() {
		if c.Slug == slug {
			return c, true
		}
	}
	return scenario.Scenario{}, false
}

type scenarioDetail struct {
	scenarioView
	Flags       []scenario.Flag    `json:"flags,omitempty"`
	Links       []scenario.Link    `json:"links,omitempty"`
	NetworkDefs []scenario.Network `json:"network_defs,omitempty"`
	YAML        string             `json:"yaml"`
}

func (s *Server) handleGetScenario(w http.ResponseWriter, r *http.Request) {
	sc, ok := s.findScenario(r.PathValue("slug"))
	if !ok {
		writeError(w, http.StatusNotFound, "scenario not found")
		return
	}
	y, _ := canonicalScenario(sc)
	writeJSON(w, http.StatusOK, scenarioDetail{
		scenarioView: viewOf(sc),
		Flags:        sc.Flags,
		Links:        sc.Links,
		NetworkDefs:  sc.Networks,
		YAML:         y,
	})
}

func (s *Server) handleExportScenario(w http.ResponseWriter, r *http.Request) {
	sc, ok := s.findScenario(r.PathValue("slug"))
	if !ok {
		writeError(w, http.StatusNotFound, "scenario not found")
		return
	}
	y, _ := canonicalScenario(sc)
	w.Header().Set("Content-Type", "application/yaml")
	w.Header().Set("Content-Disposition", `attachment; filename="`+sc.Slug+`.yaml"`)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(y))
}
