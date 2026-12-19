package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strings"

	"github.com/google/uuid"

	"github.com/forhad-h/haytham-platform/internal/store"
)

var (
	teamName = regexp.MustCompile(`^[\pL\pN][\pL\pN _.-]{0,62}$`)
	userName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.@+-]{0,254}$`)
)

func (s *Server) handleListTeams(w http.ResponseWriter, r *http.Request) {
	p := principalFrom(r.Context())
	teams, err := s.ident.ListTeams(r.Context())
	if err != nil {
		s.internalError(w, err)
		return
	}
	out := make([]store.Team, 0, len(teams))
	for _, t := range teams {
		if p.CanSeeTeam(t.ID) {
			out = append(out, t)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"teams": out})
}

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body: "+err.Error())
		return false
	}
	return true
}

func (s *Server) handleCreateTeam(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name string `json:"name"`
	}
	if !decode(w, r, &req) {
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	if !teamName.MatchString(req.Name) {
		writeError(w, http.StatusUnprocessableEntity, "team name must be 1-63 letters, digits, spaces, '.', '_' or '-'")
		return
	}
	t, err := s.ident.CreateTeam(r.Context(), req.Name)
	switch {
	case errors.Is(err, store.ErrConflict):
		writeError(w, http.StatusConflict, "a team with that name already exists")
	case err != nil:
		s.internalError(w, err)
	default:
		w.Header().Set("Location", "/v1/teams/"+t.ID.String())
		writeJSON(w, http.StatusCreated, t)
	}
}

func (s *Server) handleGetTeam(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "id")
	if !ok {
		return
	}
	if !principalFrom(r.Context()).CanSeeTeam(id) {
		writeError(w, http.StatusNotFound, "team not found")
		return
	}
	t, err := s.ident.GetTeam(r.Context(), id)
	switch {
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, "team not found")
	case err != nil:
		s.internalError(w, err)
	default:
		writeJSON(w, http.StatusOK, t)
	}
}

// handleAddMember adds a user by username. Users who have not logged in yet are created as placeholders
// and claimed by their first login.
func (s *Server) handleAddMember(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "id")
	if !ok {
		return
	}
	var req struct {
		Username string `json:"username"`
	}
	if !decode(w, r, &req) {
		return
	}
	req.Username = strings.TrimSpace(req.Username)
	if !userName.MatchString(req.Username) {
		writeError(w, http.StatusUnprocessableEntity, "invalid username")
		return
	}
	if _, err := s.ident.GetTeam(r.Context(), id); err != nil {
		s.teamError(w, err)
		return
	}
	u, err := s.ident.EnsureUser(r.Context(), req.Username)
	if err != nil {
		s.internalError(w, err)
		return
	}
	if err := s.ident.AddTeamMember(r.Context(), id, u.ID); err != nil {
		s.teamError(w, err)
		return
	}
	t, err := s.ident.GetTeam(r.Context(), id)
	if err != nil {
		s.internalError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, t)
}

func (s *Server) handleRemoveMember(w http.ResponseWriter, r *http.Request) {
	team, ok := pathUUID(w, r, "id")
	if !ok {
		return
	}
	user, ok := pathUUID(w, r, "user")
	if !ok {
		return
	}
	if err := s.ident.RemoveTeamMember(r.Context(), team, user); err != nil {
		s.teamError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleListUsers(w http.ResponseWriter, r *http.Request) {
	users, err := s.ident.ListUsers(r.Context())
	if err != nil {
		s.internalError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"users": users})
}

func (s *Server) teamError(w http.ResponseWriter, err error) {
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "team or member not found")
		return
	}
	s.internalError(w, err)
}

func pathUUID(w http.ResponseWriter, r *http.Request, name string) (uuid.UUID, bool) {
	id, err := uuid.Parse(r.PathValue(name))
	if err != nil {
		writeError(w, http.StatusBadRequest, name+" must be a UUID")
		return uuid.Nil, false
	}
	return id, true
}
