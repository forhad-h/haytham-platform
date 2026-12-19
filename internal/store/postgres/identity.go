package postgres

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/forhad-h/haytham-platform/internal/store"
)

const userColumns = `u.id, COALESCE(u.keycloak_id, ''), u.username, COALESCE(u.email, ''),
	COALESCE(u.display_name, ''), COALESCE(u.role, ''), u.created_at`

func scanUser(row pgx.Row) (store.User, error) {
	var u store.User
	var role string
	err := row.Scan(&u.ID, &u.Subject, &u.Username, &u.Email, &u.DisplayName, &role, &u.CreatedAt)
	u.Role = store.Role(role)
	return u, err
}

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

// UpsertUser implements store.Identity.
func (s *Store) UpsertUser(ctx context.Context, u store.User) (store.User, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return store.User{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	args := []any{u.Subject, u.Username, u.Email, u.DisplayName, nullRole(u.Role)}
	set := `username = $2, email = NULLIF($3, ''), display_name = NULLIF($4, ''), role = $5, last_login_at = NOW()`
	out, err := scanUser(tx.QueryRow(ctx, `UPDATE users u SET `+set+` WHERE keycloak_id = $1 RETURNING `+userColumns, args...))
	if errors.Is(err, pgx.ErrNoRows) {
		out, err = scanUser(tx.QueryRow(ctx, `UPDATE users u SET keycloak_id = $1, `+set+`
			WHERE username = $2 AND keycloak_id IS NULL RETURNING `+userColumns, args...))
	}
	if errors.Is(err, pgx.ErrNoRows) {
		out, err = scanUser(tx.QueryRow(ctx, `INSERT INTO users AS u (keycloak_id, username, email, display_name, role, last_login_at)
			VALUES ($1, $2, NULLIF($3, ''), NULLIF($4, ''), $5, NOW()) RETURNING `+userColumns, args...))
	}
	if isUniqueViolation(err) {
		return store.User{}, store.ErrConflict
	}
	if err != nil {
		return store.User{}, err
	}
	return out, tx.Commit(ctx)
}

func nullRole(r store.Role) any {
	if r == "" {
		return nil
	}
	return string(r)
}

// EnsureUser implements store.Identity.
func (s *Store) EnsureUser(ctx context.Context, username string) (store.User, error) {
	_, err := s.pool.Exec(ctx, `INSERT INTO users (username) VALUES ($1) ON CONFLICT (username) DO NOTHING`, username)
	if err != nil {
		return store.User{}, err
	}
	return scanUser(s.pool.QueryRow(ctx, `SELECT `+userColumns+` FROM users u WHERE username = $1`, username))
}

// ListUsers implements store.Identity.
func (s *Store) ListUsers(ctx context.Context) ([]store.User, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+userColumns+` FROM users u ORDER BY username`)
	if err != nil {
		return nil, err
	}
	return collectUsers(rows)
}

func collectUsers(rows pgx.Rows) ([]store.User, error) {
	defer rows.Close()
	out := []store.User{}
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

// CreateTeam implements store.Identity.
func (s *Store) CreateTeam(ctx context.Context, name string) (store.Team, error) {
	t := store.Team{Name: name, Members: []store.User{}}
	err := s.pool.QueryRow(ctx, `INSERT INTO teams (name) VALUES ($1) RETURNING id, created_at`, name).Scan(&t.ID, &t.CreatedAt)
	if isUniqueViolation(err) {
		return store.Team{}, store.ErrConflict
	}
	return t, err
}

func (s *Store) members(ctx context.Context, team uuid.UUID) ([]store.User, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+userColumns+` FROM users u
		JOIN team_members m ON m.user_id = u.id WHERE m.team_id = $1 ORDER BY u.username`, team)
	if err != nil {
		return nil, err
	}
	return collectUsers(rows)
}

// GetTeam implements store.Identity.
func (s *Store) GetTeam(ctx context.Context, id uuid.UUID) (store.Team, error) {
	var t store.Team
	err := s.pool.QueryRow(ctx, `SELECT id, name, created_at FROM teams WHERE id = $1`, id).Scan(&t.ID, &t.Name, &t.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return store.Team{}, store.ErrNotFound
	}
	if err != nil {
		return store.Team{}, err
	}
	t.Members, err = s.members(ctx, id)
	return t, err
}

// ListTeams implements store.Identity.
func (s *Store) ListTeams(ctx context.Context) ([]store.Team, error) {
	rows, err := s.pool.Query(ctx, `SELECT id, name, created_at FROM teams ORDER BY name`)
	if err != nil {
		return nil, err
	}
	var out []store.Team
	for rows.Next() {
		var t store.Team
		if err := rows.Scan(&t.ID, &t.Name, &t.CreatedAt); err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, t)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range out {
		if out[i].Members, err = s.members(ctx, out[i].ID); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// AddTeamMember implements store.Identity.
func (s *Store) AddTeamMember(ctx context.Context, team, user uuid.UUID) error {
	_, err := s.pool.Exec(ctx, `INSERT INTO team_members (team_id, user_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`, team, user)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23503" { // foreign key: no such team or user
		return store.ErrNotFound
	}
	return err
}

// RemoveTeamMember implements store.Identity.
func (s *Store) RemoveTeamMember(ctx context.Context, team, user uuid.UUID) error {
	tag, err := s.pool.Exec(ctx, `DELETE FROM team_members WHERE team_id = $1 AND user_id = $2`, team, user)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return store.ErrNotFound
	}
	return nil
}

// UserTeams implements store.Identity.
func (s *Store) UserTeams(ctx context.Context, user uuid.UUID) ([]uuid.UUID, error) {
	rows, err := s.pool.Query(ctx, `SELECT team_id FROM team_members WHERE user_id = $1`, user)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
}
