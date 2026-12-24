package api

import (
	"io"
	"net/http"

	"sigs.k8s.io/yaml"

	"github.com/forhad-h/haytham-platform/internal/scenario"
)

// registerAuthoring adds the scenario authoring endpoints (Plan 23). The visual editor posts a scenario
// as JSON; the server validates it with the same rules as a file on disk and returns canonical YAML to
// download, so an instructor never writes YAML by hand.
func (s *Server) registerAuthoring() {
	s.mux.HandleFunc("POST /v1/scenarios/validate", s.instructor(s.handleValidateScenario))
}

func (s *Server) handleValidateScenario(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil {
		writeError(w, http.StatusBadRequest, "could not read request body")
		return
	}
	// The editor sends JSON; convert to YAML and validate exactly as scenario.Parse does for a file.
	y, err := yaml.JSONToYAML(body)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"valid": false, "error": "not valid JSON: " + err.Error()})
		return
	}
	sc, err := scenario.Parse(y)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"valid": false, "error": err.Error()})
		return
	}
	canonical, err := yaml.Marshal(sc)
	if err != nil {
		s.internalError(w, err)
		return
	}
	// Report image-policy findings (allow-list denials and unpinned-image warnings) so the author sees
	// them in the editor before a run is ever created (Plan 27).
	findings := s.opts.ImagePolicy.Evaluate(sc)
	writeJSON(w, http.StatusOK, map[string]any{
		"valid": true, "yaml": string(canonical), "slug": sc.Slug, "policy": findings,
	})
}
