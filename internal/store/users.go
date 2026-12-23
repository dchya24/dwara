package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
)

type User struct {
	ID           int64    `json:"id"`
	Username     string   `json:"username"`
	PasswordHash string   `json:"-"`
	Role         string   `json:"role"`
	Active       bool     `json:"is_active"`
	ModelCeiling []string `json:"model_ceiling"` // viewers only; empty = all
}

const userCols = `id,username,password_hash,role,is_active,model_ceiling`

func scanUser(r scanner) (u User, err error) {
	var ceil string
	err = r.Scan(&u.ID, &u.Username, &u.PasswordHash, &u.Role, &u.Active, &ceil)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	u.ModelCeiling = []string{}
	if ceil != "" {
		u.ModelCeiling = strings.Split(ceil, "\n")
	}
	return
}

func (s *Store) ListUsers(ctx context.Context) ([]User, error) {
	return queryAll(ctx, s.DB, scanUser, `SELECT `+userCols+` FROM users ORDER BY id`)
}

func (s *Store) GetUser(ctx context.Context, id int64) (User, error) {
	return scanUser(s.DB.QueryRowContext(ctx, `SELECT `+userCols+` FROM users WHERE id=?`, id))
}

func (s *Store) UserByName(ctx context.Context, name string) (User, error) {
	return scanUser(s.DB.QueryRowContext(ctx, `SELECT `+userCols+` FROM users WHERE username=?`, name))
}

func (s *Store) SaveUser(ctx context.Context, u *User) error {
	ceil := strings.Join(u.ModelCeiling, "\n")
	if u.ID == 0 {
		res, err := s.DB.ExecContext(ctx, `INSERT INTO users(username,password_hash,role,is_active,model_ceiling) VALUES(?,?,?,?,?)`,
			u.Username, u.PasswordHash, u.Role, u.Active, ceil)
		if err != nil {
			return err
		}
		u.ID, err = res.LastInsertId()
		return err
	}
	return affected(s.DB.ExecContext(ctx, `UPDATE users SET username=?,password_hash=?,role=?,is_active=?,model_ceiling=?,updated_at=datetime('now') WHERE id=?`,
		u.Username, u.PasswordHash, u.Role, u.Active, ceil, u.ID))
}

// DeleteUser also detaches the user's history: SQLite may hand the id to the
// next account, which must not inherit usage or recorded bodies.
func (s *Store) DeleteUser(ctx context.Context, id int64) error {
	return s.Tx(ctx, func(tx *sql.Tx) error {
		for _, q := range []string{
			`DELETE FROM request_details WHERE usage_id IN (SELECT id FROM usage_events WHERE user_id=?)`,
			`UPDATE usage_events SET user_id=0 WHERE user_id=?`,
			`UPDATE usage_daily SET user_id=0 WHERE user_id=?`,
		} {
			if _, err := tx.ExecContext(ctx, q, id); err != nil {
				return err
			}
		}
		return affected(tx.ExecContext(ctx, `DELETE FROM users WHERE id=?`, id))
	})
}

// ActiveAdmins counts admins other than except that can still sign in.
func (s *Store) ActiveAdmins(ctx context.Context, except int64) (n int, err error) {
	err = s.DB.QueryRowContext(ctx, `SELECT count(*) FROM users WHERE role='admin' AND is_active=1 AND password_hash<>'!' AND id<>?`, except).Scan(&n)
	return
}

func (s *Store) CreateSession(ctx context.Context, userID int64, tokenHash, ip, ua string, expires time.Time) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO sessions(user_id,token_hash,expires_at,ip,ua) VALUES(?,?,?,?,?)`, userID, tokenHash, FmtTime(expires), ip, ua)
	return err
}

// SessionUser returns the active user behind an unexpired session.
func (s *Store) SessionUser(ctx context.Context, tokenHash string) (User, error) {
	return scanUser(s.DB.QueryRowContext(ctx, `SELECT u.id,u.username,u.password_hash,u.role,u.is_active,u.model_ceiling FROM sessions s
 JOIN users u ON u.id=s.user_id WHERE s.token_hash=? AND s.expires_at>? AND u.is_active=1`, tokenHash, FmtTime(time.Now())))
}

func (s *Store) DeleteSession(ctx context.Context, tokenHash string) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM sessions WHERE token_hash=?`, tokenHash)
	return err
}

// DeleteUserSessions signs a user out everywhere except the given session.
func (s *Store) DeleteUserSessions(ctx context.Context, userID int64, keepHash string) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM sessions WHERE user_id=? AND token_hash<>?`, userID, keepHash)
	return err
}
