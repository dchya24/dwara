package store

import (
	"context"
	"database/sql"
	"time"
)

type Quota struct {
	ConnID     int64     `json:"connection_id"`
	Connection string    `json:"connection"`
	Group      string    `json:"model_group"`
	Remaining  float64   `json:"remaining_fraction"`
	ResetAt    time.Time `json:"reset_at"`
	PolledAt   time.Time `json:"polled_at"`
}

// ReplaceQuota swaps the quota snapshot of one connection.
func (s *Store) ReplaceQuota(ctx context.Context, connID int64, rows []Quota) error {
	return s.Tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM antigravity_quota WHERE connection_id=?`, connID); err != nil {
			return err
		}
		for _, q := range rows {
			if _, err := tx.ExecContext(ctx, `INSERT OR REPLACE INTO antigravity_quota VALUES(?,?,?,?,?)`,
				connID, q.Group, q.Remaining, nullTime(q.ResetAt), FmtTime(time.Now())); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *Store) ListQuota(ctx context.Context) ([]Quota, error) {
	return queryAll(ctx, s.DB, func(r scanner) (q Quota, err error) {
		var reset, polled sql.NullString
		err = r.Scan(&q.ConnID, &q.Connection, &q.Group, &q.Remaining, &reset, &polled)
		q.ResetAt, q.PolledAt = parseTime(reset), parseTime(polled)
		return
	}, `SELECT q.connection_id,c.name,q.model_group,q.remaining_fraction,q.reset_at,q.polled_at FROM antigravity_quota q
 JOIN connections c ON c.id=q.connection_id ORDER BY c.name,q.model_group`)
}
