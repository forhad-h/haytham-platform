// Package api implements the orchestrator's HTTP API.
package api

import (
	"encoding/json"
	"log/slog"
	"net/http"

	"github.com/forhad-h/haytham-platform/internal/version"
)

// Server is the orchestrator HTTP API.
type Server struct {
	log *slog.Logger
	mux *http.ServeMux
}

// New builds a Server with all routes registered.
func New(log *slog.Logger) *Server {
	s := &Server{log: log, mux: http.NewServeMux()}
	s.mux.HandleFunc("GET /healthz", s.handleHealth)
	return s
}

// ServeHTTP implements http.Handler.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mux.ServeHTTP(w, r)
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{
		"status":  "ok",
		"version": version.String(),
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
