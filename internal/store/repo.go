package store

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// TimeFmt is the single timestamp format stored in the database (UTC).
const TimeFmt = "2006-01-02 15:04:05"

var ErrNotFound = errors.New("not found")

func FmtTime(t time.Time) string { return t.UTC().Format(TimeFmt) }

func parseTime(s sql.NullString) time.Time {
	if !s.Valid || s.String == "" {
		return time.Time{}
	}
	t, _ := time.Parse(TimeFmt, s.String)
	return t
}

func nullTime(t time.Time) any {
	if t.IsZero() {
		return nil
	}
	return FmtTime(t)
}

func affected(res sql.Result, err error) error {
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// ---- providers ----

type Provider struct {
	ID      int64             `json:"id"`
	Kind    string            `json:"kind"`
	Name    string            `json:"name"`
	Prefix  string            `json:"prefix"`
	BaseURL string            `json:"base_url"`
	Headers map[string]string `json:"headers"`
	Active  bool              `json:"is_active"`
}

const providerCols = `id,kind,name,prefix,base_url,headers_json,is_active`

type scanner interface{ Scan(...any) error }

const sealedPrefix = "enc:"

func (s *Store) sealHeaders(h map[string]string) string {
	if len(h) == 0 {
		return "{}"
	}
	b, _ := json.Marshal(h)
	if s.sealer == nil {
		return string(b)
	}
	return sealedPrefix + base64.StdEncoding.EncodeToString(s.sealer.Seal(b))
}

func (s *Store) openHeaders(v string) (h map[string]string, err error) {
	b := []byte(v)
	if rest, ok := strings.CutPrefix(v, sealedPrefix); ok {
		if s.sealer == nil {
			return nil, errors.New("provider headers are encrypted and no key is set")
		}
		raw, err := base64.StdEncoding.DecodeString(rest)
		if err != nil {
			return nil, err
		}
		if b, err = s.sealer.Open(raw); err != nil {
			return nil, fmt.Errorf("decrypt provider headers: %w", err)
		}
	}
	return h, json.Unmarshal(b, &h)
}

func (s *Store) scanProvider(r scanner) (Provider, error) {
	var p Provider
	var h string
	err := r.Scan(&p.ID, &p.Kind, &p.Name, &p.Prefix, &p.BaseURL, &h, &p.Active)
	if errors.Is(err, sql.ErrNoRows) {
		return p, ErrNotFound
	}
	if err == nil {
		p.Headers, err = s.openHeaders(h)
	}
	return p, err
}

func (s *Store) ListProviders(ctx context.Context) ([]Provider, error) {
	return queryAll(ctx, s.DB, s.scanProvider, `SELECT `+providerCols+` FROM providers ORDER BY id`)
}

func (s *Store) GetProvider(ctx context.Context, id int64) (Provider, error) {
	return s.scanProvider(s.DB.QueryRowContext(ctx, `SELECT `+providerCols+` FROM providers WHERE id=?`, id))
}

func (s *Store) ProviderByPrefix(ctx context.Context, prefix string) (Provider, error) {
	return s.scanProvider(s.DB.QueryRowContext(ctx, `SELECT `+providerCols+` FROM providers WHERE prefix=?`, prefix))
}

func (s *Store) SaveProvider(ctx context.Context, p *Provider) error {
	h := s.sealHeaders(p.Headers)
	if p.ID == 0 {
		res, err := s.DB.ExecContext(ctx, `INSERT INTO providers(kind,name,prefix,base_url,headers_json,is_active) VALUES(?,?,?,?,?,?)`,
			p.Kind, p.Name, p.Prefix, p.BaseURL, h, p.Active)
		if err != nil {
			return err
		}
		p.ID, err = res.LastInsertId()
		return err
	}
	return affected(s.DB.ExecContext(ctx, `UPDATE providers SET kind=?,name=?,prefix=?,base_url=?,headers_json=?,is_active=? WHERE id=?`,
		p.Kind, p.Name, p.Prefix, p.BaseURL, h, p.Active, p.ID))
}

func (s *Store) DeleteProvider(ctx context.Context, id int64) error {
	return affected(s.DB.ExecContext(ctx, `DELETE FROM providers WHERE id=?`, id))
}

// ---- connections ----

type Connection struct {
	ID            int64           `json:"id"`
	ProviderID    int64           `json:"provider_id"`
	Name          string          `json:"name"`
	AuthType      string          `json:"auth_type"`
	SecretEnc     []byte          `json:"-"`
	Priority      int             `json:"priority"`
	Active        bool            `json:"is_active"`
	BackoffLevel  int             `json:"backoff_level"`
	CooldownUntil time.Time       `json:"cooldown_until"`
	LastError     string          `json:"last_error"`
	LastErrorAt   time.Time       `json:"last_error_at"`
	Extra         json.RawMessage `json:"extra"`
}

const connCols = `id,provider_id,name,auth_type,secret_enc,priority,is_active,backoff_level,cooldown_until,last_error,last_error_at,extra_json`

func scanConn(r scanner) (Connection, error) {
	var c Connection
	var cd, le, lea sql.NullString
	var extra string
	err := r.Scan(&c.ID, &c.ProviderID, &c.Name, &c.AuthType, &c.SecretEnc, &c.Priority, &c.Active, &c.BackoffLevel, &cd, &le, &lea, &extra)
	if errors.Is(err, sql.ErrNoRows) {
		return c, ErrNotFound
	}
	c.CooldownUntil, c.LastError, c.LastErrorAt = parseTime(cd), le.String, parseTime(lea)
	c.Extra = json.RawMessage(extra)
	return c, err
}

// ListConnections returns connections of a provider (0 = all), best priority first.
func (s *Store) ListConnections(ctx context.Context, providerID int64) ([]Connection, error) {
	return queryAll(ctx, s.DB, scanConn, `SELECT `+connCols+` FROM connections WHERE (?=0 OR provider_id=?) ORDER BY priority,id`, providerID, providerID)
}

func (s *Store) GetConnection(ctx context.Context, id int64) (Connection, error) {
	return scanConn(s.DB.QueryRowContext(ctx, `SELECT `+connCols+` FROM connections WHERE id=?`, id))
}

func (s *Store) SaveConnection(ctx context.Context, c *Connection) error {
	extra := string(c.Extra)
	if extra == "" {
		extra = "{}"
	}
	if c.ID == 0 {
		res, err := s.DB.ExecContext(ctx, `INSERT INTO connections(provider_id,name,auth_type,secret_enc,priority,is_active,extra_json) VALUES(?,?,?,?,?,?,?)`,
			c.ProviderID, c.Name, c.AuthType, c.SecretEnc, c.Priority, c.Active, extra)
		if err != nil {
			return err
		}
		c.ID, err = res.LastInsertId()
		return err
	}
	return affected(s.DB.ExecContext(ctx, `UPDATE connections SET name=?,auth_type=?,secret_enc=?,priority=?,is_active=?,extra_json=?,updated_at=datetime('now') WHERE id=?`,
		c.Name, c.AuthType, c.SecretEnc, c.Priority, c.Active, extra, c.ID))
}

// SaveConnectionSecret updates only the secret and extra data (token refresh).
func (s *Store) SaveConnectionSecret(ctx context.Context, id int64, secret []byte, extra json.RawMessage) error {
	return affected(s.DB.ExecContext(ctx, `UPDATE connections SET secret_enc=?,extra_json=?,updated_at=datetime('now') WHERE id=?`, secret, string(extra), id))
}

func (s *Store) SaveConnectionState(ctx context.Context, id int64, level int, until time.Time, lastErr string) error {
	var at any
	if lastErr != "" {
		at = FmtTime(time.Now())
	}
	_, err := s.DB.ExecContext(ctx, `UPDATE connections SET backoff_level=?,cooldown_until=?,last_error=?,last_error_at=? WHERE id=?`,
		level, nullTime(until), lastErr, at, id)
	return err
}

func (s *Store) DeleteConnection(ctx context.Context, id int64) error {
	return affected(s.DB.ExecContext(ctx, `DELETE FROM connections WHERE id=?`, id))
}

// ---- API keys ----

type APIKey struct {
	ID            int64     `json:"id"`
	UserID        int64     `json:"user_id"`
	Name          string    `json:"name"`
	Prefix        string    `json:"key_prefix"`
	Active        bool      `json:"is_active"`
	RecordDetails bool      `json:"record_details"`
	CreatedAt     time.Time `json:"created_at"`
	LastUsedAt    time.Time `json:"last_used_at"`
	ExpiresAt     time.Time `json:"expires_at"`
	Models        []string  `json:"models"` // empty = all models
	Ceiling       []string  `json:"-"`      // owner's admin-set limit (viewers)
}

const keyCols = `k.id,k.user_id,k.name,k.key_prefix,k.is_active,k.record_details,k.created_at,k.last_used_at,k.expires_at,
 (SELECT group_concat(model_pattern,char(10)) FROM api_key_models m WHERE m.api_key_id=k.id),
 (SELECT CASE WHEN role='viewer' THEN model_ceiling ELSE '' END FROM users o WHERE o.id=k.user_id)`

func scanKey(r scanner) (APIKey, error) {
	var k APIKey
	var cr, lu, ex, models, ceiling sql.NullString
	err := r.Scan(&k.ID, &k.UserID, &k.Name, &k.Prefix, &k.Active, &k.RecordDetails, &cr, &lu, &ex, &models, &ceiling)
	if errors.Is(err, sql.ErrNoRows) {
		return k, ErrNotFound
	}
	k.CreatedAt, k.LastUsedAt, k.ExpiresAt = parseTime(cr), parseTime(lu), parseTime(ex)
	k.Models = []string{}
	if models.String != "" {
		k.Models = strings.Split(models.String, "\n")
	}
	if ceiling.String != "" {
		k.Ceiling = strings.Split(ceiling.String, "\n")
	}
	return k, err
}

// KeyByHash returns an active, unexpired key whose owner is active.
func (s *Store) KeyByHash(ctx context.Context, hash string) (APIKey, error) {
	return scanKey(s.DB.QueryRowContext(ctx, `SELECT `+keyCols+` FROM api_keys k JOIN users u ON u.id=k.user_id
 WHERE k.key_hash=? AND k.is_active=1 AND u.is_active=1 AND (k.expires_at IS NULL OR k.expires_at>datetime('now'))`, hash))
}

// ListKeys returns keys of one user (0 = all).
func (s *Store) ListKeys(ctx context.Context, userID int64) ([]APIKey, error) {
	return queryAll(ctx, s.DB, scanKey, `SELECT `+keyCols+` FROM api_keys k WHERE (?=0 OR k.user_id=?) ORDER BY k.id`, userID, userID)
}

func (s *Store) GetKey(ctx context.Context, id int64) (APIKey, error) {
	return scanKey(s.DB.QueryRowContext(ctx, `SELECT `+keyCols+` FROM api_keys k WHERE k.id=?`, id))
}

func (s *Store) CreateKey(ctx context.Context, k *APIKey, hash string) error {
	res, err := s.DB.ExecContext(ctx, `INSERT INTO api_keys(user_id,name,key_prefix,key_hash,is_active,record_details,expires_at) VALUES(?,?,?,?,1,?,?)`,
		k.UserID, k.Name, k.Prefix, hash, k.RecordDetails, nullTime(k.ExpiresAt))
	if err != nil {
		return err
	}
	k.ID, _ = res.LastInsertId()
	k.Active = true
	return s.SetKeyModels(ctx, k.ID, k.Models)
}

func (s *Store) UpdateKey(ctx context.Context, k APIKey) error {
	if err := affected(s.DB.ExecContext(ctx, `UPDATE api_keys SET name=?,is_active=?,record_details=?,expires_at=? WHERE id=?`,
		k.Name, k.Active, k.RecordDetails, nullTime(k.ExpiresAt), k.ID)); err != nil {
		return err
	}
	return s.SetKeyModels(ctx, k.ID, k.Models)
}

func (s *Store) SetKeyModels(ctx context.Context, id int64, patterns []string) error {
	return s.Tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM api_key_models WHERE api_key_id=?`, id); err != nil {
			return err
		}
		for _, p := range patterns {
			if p = strings.TrimSpace(p); p == "" {
				continue
			}
			if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO api_key_models VALUES(?,?)`, id, p); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *Store) TouchKey(ctx context.Context, id int64) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE api_keys SET last_used_at=datetime('now') WHERE id=?`, id)
	return err
}

func (s *Store) DeleteKey(ctx context.Context, id int64) error {
	return affected(s.DB.ExecContext(ctx, `DELETE FROM api_keys WHERE id=?`, id))
}

// ---- helpers ----

func (s *Store) Tx(ctx context.Context, fn func(*sql.Tx) error) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if err := fn(tx); err != nil {
		tx.Rollback()
		return err
	}
	return tx.Commit()
}

func queryAll[T any](ctx context.Context, db *sql.DB, scan func(scanner) (T, error), q string, args ...any) ([]T, error) {
	rows, err := db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []T{}
	for rows.Next() {
		v, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// SystemUserID returns the built-in owner used before real accounts exist.
func (s *Store) SystemUserID(ctx context.Context) (int64, error) {
	var id int64
	err := s.DB.QueryRowContext(ctx, `SELECT id FROM users WHERE role='admin' ORDER BY id LIMIT 1`).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		res, err := s.DB.ExecContext(ctx, `INSERT INTO users(username,password_hash,role) VALUES('admin','!','admin')`)
		if err != nil {
			return 0, err
		}
		return res.LastInsertId()
	}
	return id, err
}
