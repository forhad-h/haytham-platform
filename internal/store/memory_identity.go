package store

import (
	"context"
	"sort"
	"time"

	"github.com/google/uuid"
)

// UpsertUser implements Identity.
func (m *Memory) UpsertUser(_ context.Context, u User) (User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var match *User
	for _, x := range m.users {
		if x.Subject != "" && x.Subject == u.Subject {
			match = &x
			break
		}
	}
	if match == nil {
		for _, x := range m.users {
			if x.Subject == "" && x.Username == u.Username {
				match = &x
				break
			}
		}
	}
	if match == nil {
		for _, x := range m.users {
			if x.Username == u.Username {
				return User{}, ErrConflict // the username belongs to another subject
			}
		}
		u.ID, u.CreatedAt = uuid.New(), time.Now().UTC()
		m.users[u.ID] = u
		return u, nil
	}
	u.ID, u.CreatedAt = match.ID, match.CreatedAt
	m.users[u.ID] = u
	return u, nil
}

// EnsureUser implements Identity.
func (m *Memory) EnsureUser(_ context.Context, username string) (User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, x := range m.users {
		if x.Username == username {
			return x, nil
		}
	}
	u := User{ID: uuid.New(), Username: username, CreatedAt: time.Now().UTC()}
	m.users[u.ID] = u
	return u, nil
}

// ListUsers implements Identity, sorted by username.
func (m *Memory) ListUsers(context.Context) ([]User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]User, 0, len(m.users))
	for _, u := range m.users {
		out = append(out, u)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Username < out[j].Username })
	return out, nil
}

// CreateTeam implements Identity.
func (m *Memory) CreateTeam(_ context.Context, name string) (Team, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, t := range m.teams {
		if t.Name == name {
			return Team{}, ErrConflict
		}
	}
	t := Team{ID: uuid.New(), Name: name, CreatedAt: time.Now().UTC(), Members: []User{}}
	m.teams[t.ID] = t
	m.members[t.ID] = map[uuid.UUID]bool{}
	return t, nil
}

func (m *Memory) teamLocked(id uuid.UUID) (Team, bool) {
	t, ok := m.teams[id]
	if !ok {
		return Team{}, false
	}
	t.Members = []User{}
	for uid := range m.members[id] {
		t.Members = append(t.Members, m.users[uid])
	}
	sort.Slice(t.Members, func(i, j int) bool { return t.Members[i].Username < t.Members[j].Username })
	return t, true
}

// GetTeam implements Identity.
func (m *Memory) GetTeam(_ context.Context, id uuid.UUID) (Team, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	t, ok := m.teamLocked(id)
	if !ok {
		return Team{}, ErrNotFound
	}
	return t, nil
}

// ListTeams implements Identity, sorted by name.
func (m *Memory) ListTeams(context.Context) ([]Team, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Team, 0, len(m.teams))
	for id := range m.teams {
		t, _ := m.teamLocked(id)
		out = append(out, t)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// AddTeamMember implements Identity. Adding an existing member is a no-op.
func (m *Memory) AddTeamMember(_ context.Context, team, user uuid.UUID) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.teams[team]; !ok {
		return ErrNotFound
	}
	if _, ok := m.users[user]; !ok {
		return ErrNotFound
	}
	m.members[team][user] = true
	return nil
}

// RemoveTeamMember implements Identity.
func (m *Memory) RemoveTeamMember(_ context.Context, team, user uuid.UUID) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.members[team][user] {
		return ErrNotFound
	}
	delete(m.members[team], user)
	return nil
}

// UserTeams implements Identity.
func (m *Memory) UserTeams(_ context.Context, user uuid.UUID) ([]uuid.UUID, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []uuid.UUID
	for team, users := range m.members {
		if users[user] {
			out = append(out, team)
		}
	}
	return out, nil
}
