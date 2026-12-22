package api

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/forhad-h/haytham-platform/internal/identity"
	"github.com/forhad-h/haytham-platform/internal/store"
)

// Auth configures how requests are authenticated.
type Auth struct {
	// Verifier checks bearer tokens. Nil means no authentication: every caller is a development
	// instructor (the behaviour before Plan 04, for local work and the kind e2e).
	Verifier identity.Verifier
	// Issuer and ClientID are published at /v1/config so the dashboard can start an OIDC login.
	Issuer   string
	ClientID string
}

// Principal is the caller of a request.
type Principal struct {
	User  store.User  `json:"user"`
	Role  store.Role  `json:"role"`
	Teams []uuid.UUID `json:"team_ids"`
	Dev   bool        `json:"dev,omitempty"` // authentication is off
}

// Instructor reports whether the caller may manage teams and runs.
func (p Principal) Instructor() bool { return p.Role == store.RoleInstructor }

// CanSeeTeam reports whether the caller may see runs of team.
func (p Principal) CanSeeTeam(team uuid.UUID) bool {
	return p.Instructor() || slices.Contains(p.Teams, team)
}

type principalKey struct{}

func principalFrom(ctx context.Context) Principal {
	p, _ := ctx.Value(principalKey{}).(Principal)
	return p
}

var devPrincipal = Principal{User: store.User{Username: "dev"}, Role: store.RoleInstructor, Dev: true}

// authenticated wraps h so it only runs for a caller with a Haytham role.
func (s *Server) authenticated(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.opts.Auth.Verifier == nil {
			h(w, r.WithContext(context.WithValue(r.Context(), principalKey{}, devPrincipal)))
			return
		}
		raw, ok := bearer(r)
		if !ok {
			unauthorized(w, "authentication required")
			return
		}
		p, err := s.principal(r.Context(), raw)
		switch {
		case errors.Is(err, identity.ErrNoRole):
			writeError(w, http.StatusForbidden, err.Error())
		case errors.Is(err, errBadToken):
			unauthorized(w, "invalid or expired token")
		case err != nil:
			s.internalError(w, err)
		default:
			h(w, r.WithContext(context.WithValue(r.Context(), principalKey{}, p)))
		}
	}
}

// instructor wraps h so only instructors reach it.
func (s *Server) instructor(h http.HandlerFunc) http.HandlerFunc {
	return s.authenticated(func(w http.ResponseWriter, r *http.Request) {
		if !principalFrom(r.Context()).Instructor() {
			writeError(w, http.StatusForbidden, "instructor role required")
			return
		}
		h(w, r)
	})
}

var errBadToken = errors.New("bad token")

func (s *Server) principal(ctx context.Context, raw string) (Principal, error) {
	claims, err := s.opts.Auth.Verifier.Verify(ctx, raw)
	if err != nil {
		s.log.Info("token rejected", "err", err)
		return Principal{}, errBadToken
	}
	role, err := claims.Role()
	if err != nil {
		return Principal{}, err
	}
	u, err := s.ident.UpsertUser(ctx, store.User{
		Subject: claims.Subject, Username: claims.Username, Email: claims.Email, DisplayName: claims.Name, Role: role,
	})
	if err != nil {
		return Principal{}, err
	}
	teams, err := s.ident.UserTeams(ctx, u.ID)
	if err != nil {
		return Principal{}, err
	}
	if teams == nil {
		teams = []uuid.UUID{}
	}
	return Principal{User: u, Role: role, Teams: teams}, nil
}

// bearerProtocol prefixes a token passed as a WebSocket subprotocol, because browsers cannot set an
// Authorization header on a WebSocket. Tokens never go in URLs, where logs would keep them.
const bearerProtocol = "bearer."

func bearer(r *http.Request) (string, bool) {
	h := r.Header.Get("Authorization")
	if len(h) > 7 && strings.EqualFold(h[:7], "bearer ") {
		return strings.TrimSpace(h[7:]), true
	}
	for _, line := range r.Header.Values("Sec-WebSocket-Protocol") {
		for _, p := range strings.Split(line, ",") {
			if p = strings.TrimSpace(p); strings.HasPrefix(p, bearerProtocol) {
				return strings.TrimPrefix(p, bearerProtocol), true
			}
		}
	}
	return "", false
}

func unauthorized(w http.ResponseWriter, msg string) {
	w.Header().Set("WWW-Authenticate", `Bearer realm="haytham"`)
	writeError(w, http.StatusUnauthorized, msg)
}

func (s *Server) handleConfig(w http.ResponseWriter, _ *http.Request) {
	if s.opts.Auth.Verifier == nil {
		writeJSON(w, http.StatusOK, map[string]string{"auth": "none"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{
		"auth": "oidc", "issuer": s.opts.Auth.Issuer, "client_id": s.opts.Auth.ClientID,
	})
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, principalFrom(r.Context()))
}
