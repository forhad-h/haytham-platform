// Package identity verifies the bearer tokens Keycloak issues and maps them to Haytham roles.
package identity

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"

	"github.com/forhad-h/haytham-platform/internal/store"
)

// ErrNoRole is returned for a valid token whose user has neither Haytham realm role.
var ErrNoRole = errors.New("user has no haytham role (instructor or trainee)")

// Claims are the parts of an access token the API uses.
type Claims struct {
	Subject  string
	Username string
	Email    string
	Name     string
	Roles    []string
}

// Role picks the user's Haytham role from their realm roles. Instructor wins over trainee.
func (c Claims) Role() (store.Role, error) {
	switch {
	case slices.Contains(c.Roles, string(store.RoleInstructor)):
		return store.RoleInstructor, nil
	case slices.Contains(c.Roles, string(store.RoleTrainee)):
		return store.RoleTrainee, nil
	default:
		return "", ErrNoRole
	}
}

// Verifier checks a raw bearer token and returns its claims.
type Verifier interface {
	Verify(ctx context.Context, raw string) (Claims, error)
}

// OIDC verifies Keycloak access tokens against the issuer's published keys.
type OIDC struct {
	verifier *oidc.IDTokenVerifier
}

// NewOIDC discovers the issuer, retrying for up to wait so the orchestrator can start alongside
// Keycloak. Tokens must carry audience in their aud claim (the realm adds it with an audience mapper).
func NewOIDC(ctx context.Context, issuer, audience string, wait time.Duration, log *slog.Logger) (*OIDC, error) {
	deadline := time.Now().Add(wait)
	for {
		p, err := oidc.NewProvider(ctx, issuer)
		if err == nil {
			return &OIDC{verifier: p.Verifier(&oidc.Config{ClientID: audience})}, nil
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("discover OIDC issuer %s: %w", issuer, err)
		}
		log.Warn("waiting for OIDC issuer", "issuer", issuer, "err", err)
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(3 * time.Second):
		}
	}
}

// Verify implements Verifier.
func (o *OIDC) Verify(ctx context.Context, raw string) (Claims, error) {
	tok, err := o.verifier.Verify(ctx, raw)
	if err != nil {
		return Claims{}, err
	}
	var c struct {
		Username    string `json:"preferred_username"`
		Email       string `json:"email"`
		Name        string `json:"name"`
		RealmAccess struct {
			Roles []string `json:"roles"`
		} `json:"realm_access"`
	}
	if err := tok.Claims(&c); err != nil {
		return Claims{}, err
	}
	if c.Username == "" {
		c.Username = tok.Subject
	}
	return Claims{Subject: tok.Subject, Username: c.Username, Email: c.Email, Name: c.Name, Roles: c.RealmAccess.Roles}, nil
}
