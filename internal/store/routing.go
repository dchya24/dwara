package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

type Combo struct {
	ID          int64    `json:"id"`
	Name        string   `json:"name"`
	Strategy    string   `json:"strategy"`
	StickyLimit int      `json:"sticky_limit"`
	Models      []string `json:"models"`
}

type Alias struct {
	Alias  string `json:"alias"`
	Target string `json:"target"`
}

func (s *Store) AliasTarget(ctx context.Context, alias string) (string, error) {
	var t string
	err := s.DB.QueryRowContext(ctx, `SELECT target FROM aliases WHERE alias=?`, alias).Scan(&t)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	return t, err
}

func (s *Store) ListAliases(ctx context.Context) ([]Alias, error) {
	return queryAll(ctx, s.DB, func(r scanner) (a Alias, err error) { err = r.Scan(&a.Alias, &a.Target); return },
		`SELECT alias,target FROM aliases ORDER BY alias`)
}

func (s *Store) SetAlias(ctx context.Context, a Alias) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO aliases VALUES(?,?) ON CONFLICT(alias) DO UPDATE SET target=excluded.target`, a.Alias, a.Target)
	return err
}

func (s *Store) DeleteAlias(ctx context.Context, alias string) error {
	return affected(s.DB.ExecContext(ctx, `DELETE FROM aliases WHERE alias=?`, alias))
}

const comboCols = `id,name,strategy,sticky_limit`

func scanCombo(r scanner) (c Combo, err error) {
	err = r.Scan(&c.ID, &c.Name, &c.Strategy, &c.StickyLimit)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return
}

func (s *Store) comboModels(ctx context.Context, id int64) ([]string, error) {
	return queryAll(ctx, s.DB, func(r scanner) (m string, err error) { err = r.Scan(&m); return },
		`SELECT target FROM combo_models WHERE combo_id=? ORDER BY position`, id)
}

func (s *Store) ComboByName(ctx context.Context, name string) (Combo, error) {
	c, err := scanCombo(s.DB.QueryRowContext(ctx, `SELECT `+comboCols+` FROM combos WHERE name=?`, name))
	if err != nil {
		return c, err
	}
	c.Models, err = s.comboModels(ctx, c.ID)
	return c, err
}

func (s *Store) ListCombos(ctx context.Context) ([]Combo, error) {
	cs, err := queryAll(ctx, s.DB, scanCombo, `SELECT `+comboCols+` FROM combos ORDER BY name`)
	if err != nil {
		return nil, err
	}
	for i := range cs {
		if cs[i].Models, err = s.comboModels(ctx, cs[i].ID); err != nil {
			return nil, err
		}
	}
	return cs, nil
}

func (s *Store) SaveCombo(ctx context.Context, c *Combo) error {
	return s.Tx(ctx, func(tx *sql.Tx) error {
		if c.ID == 0 {
			res, err := tx.ExecContext(ctx, `INSERT INTO combos(name,strategy,sticky_limit) VALUES(?,?,?)`, c.Name, c.Strategy, c.StickyLimit)
			if err != nil {
				return err
			}
			c.ID, _ = res.LastInsertId()
		} else if err := affected(tx.ExecContext(ctx, `UPDATE combos SET name=?,strategy=?,sticky_limit=? WHERE id=?`, c.Name, c.Strategy, c.StickyLimit, c.ID)); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM combo_models WHERE combo_id=?`, c.ID); err != nil {
			return err
		}
		for i, m := range c.Models {
			if _, err := tx.ExecContext(ctx, `INSERT INTO combo_models VALUES(?,?,?)`, c.ID, i, m); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *Store) DeleteCombo(ctx context.Context, id int64) error {
	return affected(s.DB.ExecContext(ctx, `DELETE FROM combos WHERE id=?`, id))
}

// ---- model locks ----

func (s *Store) LockModel(ctx context.Context, connID int64, model string, until time.Time) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO connection_model_locks VALUES(?,?,?)
 ON CONFLICT(connection_id,model) DO UPDATE SET locked_until=excluded.locked_until`, connID, model, FmtTime(until))
	return err
}

// LockedConnections returns ids of connections locked for model right now.
func (s *Store) LockedConnections(ctx context.Context, model string) (map[int64]time.Time, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT connection_id,locked_until FROM connection_model_locks WHERE model=? AND locked_until>?`, model, FmtTime(time.Now()))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]time.Time{}
	for rows.Next() {
		var id int64
		var t sql.NullString
		if err := rows.Scan(&id, &t); err != nil {
			return nil, err
		}
		out[id] = parseTime(t)
	}
	return out, rows.Err()
}

// ResetCooldown clears cooldown, backoff, last error and model locks.
func (s *Store) ResetCooldown(ctx context.Context, connID int64) error {
	if err := s.SaveConnectionState(ctx, connID, 0, time.Time{}, ""); err != nil {
		return err
	}
	_, err := s.DB.ExecContext(ctx, `DELETE FROM connection_model_locks WHERE connection_id=?`, connID)
	return err
}

// ---- catalogue ----

type Model struct {
	ID          int64  `json:"id"`
	ProviderID  int64  `json:"provider_id"`
	ModelID     string `json:"model_id"`
	DisplayName string `json:"display_name"`
	CtxLen      int    `json:"ctx_len"`
	Custom      bool   `json:"is_custom"`
}

func (s *Store) ListModels(ctx context.Context) ([]Model, error) {
	return queryAll(ctx, s.DB, func(r scanner) (m Model, err error) {
		err = r.Scan(&m.ID, &m.ProviderID, &m.ModelID, &m.DisplayName, &m.CtxLen, &m.Custom)
		return
	}, `SELECT id,provider_id,model_id,coalesce(display_name,''),coalesce(ctx_len,0),is_custom FROM models ORDER BY provider_id,model_id`)
}

// AddModel inserts a model; synced entries never overwrite custom ones.
func (s *Store) AddModel(ctx context.Context, m Model) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO models(provider_id,model_id,display_name,ctx_len,is_custom) VALUES(?,?,?,?,?)
 ON CONFLICT(provider_id,model_id) DO UPDATE SET display_name=excluded.display_name, ctx_len=excluded.ctx_len, is_custom=max(is_custom,excluded.is_custom)`,
		m.ProviderID, m.ModelID, m.DisplayName, m.CtxLen, m.Custom)
	return err
}

// ReplaceSynced drops non-custom models of a provider before a sync.
func (s *Store) ReplaceSynced(ctx context.Context, providerID int64, ids []string) error {
	if _, err := s.DB.ExecContext(ctx, `DELETE FROM models WHERE provider_id=? AND is_custom=0`, providerID); err != nil {
		return err
	}
	for _, id := range ids {
		if err := s.AddModel(ctx, Model{ProviderID: providerID, ModelID: id}); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) AddModels(ctx context.Context, providerID int64, ids []string) (int, error) {
	n := 0
	err := s.Tx(ctx, func(tx *sql.Tx) error {
		for _, id := range ids {
			if _, err := tx.ExecContext(ctx, `INSERT INTO models(provider_id,model_id,display_name,ctx_len,is_custom) VALUES(?,?,'',0,1)
 ON CONFLICT(provider_id,model_id) DO UPDATE SET is_custom=1`, providerID, id); err != nil {
				return err
			}
			n++
		}
		return nil
	})
	return n, err
}

func (s *Store) DeleteModel(ctx context.Context, id int64) error {
	return affected(s.DB.ExecContext(ctx, `DELETE FROM models WHERE id=?`, id))
}

func (s *Store) DeleteModels(ctx context.Context, ids []int64) (int, error) {
	var total int64
	err := s.Tx(ctx, func(tx *sql.Tx) error {
		for _, id := range ids {
			res, err := tx.ExecContext(ctx, `DELETE FROM models WHERE id=?`, id)
			if err != nil {
				return err
			}
			if n, _ := res.RowsAffected(); n > 0 {
				total += n
			}
		}
		return nil
	})
	return int(total), err
}
