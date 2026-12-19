package store

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
)

// ErrConflict is returned when a unique name is already taken.
var ErrConflict = errors.New("already exists")

// Role is what a user may do. Values match the users.role column and the Keycloak realm roles.
type Role string

// Roles.
const (
	RoleInstructor Role = "instructor"
	RoleTrainee    Role = "trainee"
)

// User is a person who signs in through the identity provider.
type User struct {
	ID          uuid.UUID `json:"id"`
	Subject     string    `json:"-"` // OIDC subject; empty until the user's first login
	Username    string    `json:"username"`
	Email       string    `json:"email,omitempty"`
	DisplayName string    `json:"display_name,omitempty"`
	Role        Role      `json:"role,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
}

// Team is a group of trainees that runs are launched for.
type Team struct {
	ID        uuid.UUID `json:"id"`
	Name      string    `json:"name"`
	CreatedAt time.Time `json:"created_at"`
	Members   []User    `json:"members"`
}

// Identity persists users, teams and membership.
type Identity interface {
	// UpsertUser records a login: it updates the user with u.Subject, else claims the not-yet-logged-in
	// user with u.Username, else creates one.
	UpsertUser(ctx context.Context, u User) (User, error)
	// EnsureUser returns the user with username, creating a placeholder that has never logged in.
	EnsureUser(ctx context.Context, username string) (User, error)
	ListUsers(ctx context.Context) ([]User, error)

	CreateTeam(ctx context.Context, name string) (Team, error)
	GetTeam(ctx context.Context, id uuid.UUID) (Team, error)
	ListTeams(ctx context.Context) ([]Team, error)
	AddTeamMember(ctx context.Context, team, user uuid.UUID) error
	RemoveTeamMember(ctx context.Context, team, user uuid.UUID) error
	// UserTeams lists the teams user belongs to.
	UserTeams(ctx context.Context, user uuid.UUID) ([]uuid.UUID, error)
}
