package identity

import (
	"errors"
	"testing"

	"github.com/forhad-h/haytham-platform/internal/store"
)

func TestClaimsRole(t *testing.T) {
	cases := []struct {
		name  string
		roles []string
		want  store.Role
		err   error
	}{
		{"instructor", []string{"instructor"}, store.RoleInstructor, nil},
		{"trainee", []string{"trainee"}, store.RoleTrainee, nil},
		{"instructor wins over trainee", []string{"trainee", "instructor"}, store.RoleInstructor, nil},
		{"haytham role among realm roles", []string{"offline_access", "trainee", "uma_authorization"}, store.RoleTrainee, nil},
		{"no haytham role", []string{"offline_access"}, "", ErrNoRole},
		{"no roles at all", nil, "", ErrNoRole},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := Claims{Roles: c.roles}.Role()
			if !errors.Is(err, c.err) {
				t.Fatalf("err = %v, want %v", err, c.err)
			}
			if got != c.want {
				t.Fatalf("role = %q, want %q", got, c.want)
			}
		})
	}
}
