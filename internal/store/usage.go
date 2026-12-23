package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
)

type Price struct {
	Model      string `json:"model"`
	In         int64  `json:"in_per_mtok_micros"`
	Out        int64  `json:"out_per_mtok_micros"`
	CacheRead  int64  `json:"cache_read_per_mtok_micros"`
	CacheWrite int64  `json:"cache_write_per_mtok_micros"`
}

func scanPrice(r scanner) (p Price, err error) {
	err = r.Scan(&p.Model, &p.In, &p.Out, &p.CacheRead, &p.CacheWrite)
	return
}

func (s *Store) ListPrices(ctx context.Context) ([]Price, error) {
	return queryAll(ctx, s.DB, scanPrice, `SELECT * FROM pricing ORDER BY model`)
}

func (s *Store) SetPrice(ctx context.Context, p Price) error {
	_, err := s.DB.ExecContext(ctx, `INSERT OR REPLACE INTO pricing VALUES(?,?,?,?,?)`, p.Model, p.In, p.Out, p.CacheRead, p.CacheWrite)
	return err
}

func (s *Store) DeletePrice(ctx context.Context, model string) error {
	return affected(s.DB.ExecContext(ctx, `DELETE FROM pricing WHERE model=?`, model))
}

type UsageEvent struct {
	ID         int64  `json:"id"`
	Time       string `json:"ts"`
	KeyID      int64  `json:"api_key_id"`
	UserID     int64  `json:"user_id"`
	ProviderID int64  `json:"provider_id"`
	ConnID     int64  `json:"connection_id"`
	Model      string `json:"model"`
	Endpoint   string `json:"endpoint"`
	Format     string `json:"client_format"`
	Status     int    `json:"status"`
	LatencyMS  int64  `json:"latency_ms"`
	TTFBMS     int64  `json:"ttfb_ms"`
	In         int    `json:"in_tokens"`
	Out        int    `json:"out_tokens"`
	CacheRead  int    `json:"cache_read_tokens"`
	CacheWrite int    `json:"cache_write_tokens"`
	Reasoning  int    `json:"reasoning_tokens"`
	Cost       int64  `json:"cost_micros"`
	Error      string `json:"error_text"`
	ReqBody    []byte `json:"-"`
	RespBody   []byte `json:"-"`
}

const eventCols = `id,ts,coalesce(api_key_id,0),coalesce(user_id,0),coalesce(provider_id,0),coalesce(connection_id,0),model,endpoint,client_format,status,
 coalesce(latency_ms,0),coalesce(ttfb_ms,0),in_tokens,out_tokens,cache_read_tokens,cache_write_tokens,reasoning_tokens,cost_micros,coalesce(error_text,'')`

func scanEvent(r scanner) (e UsageEvent, err error) {
	err = r.Scan(&e.ID, &e.Time, &e.KeyID, &e.UserID, &e.ProviderID, &e.ConnID, &e.Model, &e.Endpoint, &e.Format, &e.Status,
		&e.LatencyMS, &e.TTFBMS, &e.In, &e.Out, &e.CacheRead, &e.CacheWrite, &e.Reasoning, &e.Cost, &e.Error)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return
}

// InsertUsage writes a batch of events and their daily aggregates.
func (s *Store) InsertUsage(ctx context.Context, events []UsageEvent) error {
	return s.Tx(ctx, func(tx *sql.Tx) error {
		for _, e := range events {
			res, err := tx.ExecContext(ctx, `INSERT INTO usage_events(ts,api_key_id,user_id,provider_id,connection_id,model,endpoint,client_format,status,
 latency_ms,ttfb_ms,in_tokens,out_tokens,cache_read_tokens,cache_write_tokens,reasoning_tokens,cost_micros,error_text) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
				e.Time, e.KeyID, e.UserID, e.ProviderID, e.ConnID, e.Model, e.Endpoint, e.Format, e.Status,
				e.LatencyMS, e.TTFBMS, e.In, e.Out, e.CacheRead, e.CacheWrite, e.Reasoning, e.Cost, e.Error)
			if err != nil {
				return err
			}
			if len(e.ReqBody) > 0 || len(e.RespBody) > 0 {
				id, _ := res.LastInsertId()
				if _, err := tx.ExecContext(ctx, `INSERT INTO request_details VALUES(?,?,?)`, id, e.ReqBody, e.RespBody); err != nil {
					return err
				}
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO usage_daily(day,api_key_id,provider_id,model,requests,in_tokens,out_tokens,cost_micros,user_id,errors,latency_ms_sum)
 VALUES(?,?,?,?,1,?,?,?,?,?,?)
 ON CONFLICT(day,api_key_id,provider_id,model) DO UPDATE SET requests=requests+1,
 errors=errors+excluded.errors, latency_ms_sum=latency_ms_sum+excluded.latency_ms_sum,
 in_tokens=in_tokens+excluded.in_tokens, out_tokens=out_tokens+excluded.out_tokens, cost_micros=cost_micros+excluded.cost_micros`,
				e.Time[:10], e.KeyID, e.ProviderID, e.Model, e.In+e.CacheRead+e.CacheWrite, e.Out, e.Cost,
				e.UserID, e.Status >= 400, e.LatencyMS); err != nil {
				return err
			}
		}
		return nil
	})
}

// UsageFilter narrows usage queries; zero values mean "any".
type UsageFilter struct {
	UserID, KeyID, ProviderID int64
	Model                     string
	Since                     time.Time
	// Daily reads the per-day totals, which outlive event retention. They
	// count cached tokens inside In and have day granularity only.
	Daily bool
}

func (f UsageFilter) where() (string, []any) {
	return `WHERE (?=0 OR user_id=?) AND (?=0 OR api_key_id=?) AND (?=0 OR provider_id=?) AND (?='' OR model=?) AND ts>=?`,
		[]any{f.UserID, f.UserID, f.KeyID, f.KeyID, f.ProviderID, f.ProviderID, f.Model, f.Model, FmtTime(f.Since)}
}

type UsageTotals struct {
	Group      string  `json:"group"`
	Requests   int64   `json:"requests"`
	Errors     int64   `json:"errors"`
	In         int64   `json:"in_tokens"`
	Out        int64   `json:"out_tokens"`
	CacheRead  int64   `json:"cache_read_tokens"`
	CacheWrite int64   `json:"cache_write_tokens"`
	Cost       int64   `json:"cost_micros"`
	AvgLatency float64 `json:"avg_latency_ms"`
}

// Groupings accepted by Aggregate (values are fixed SQL, never user input).
var usageGroups = map[string]string{"": "''", "day": "substr(ts,1,10)", "hour": "substr(ts,1,13)", "model": "model", "key": "coalesce(api_key_id,0)"}

func (s *Store) Aggregate(ctx context.Context, f UsageFilter, group string) ([]UsageTotals, error) {
	expr, ok := usageGroups[group]
	if !ok {
		return nil, errors.New("unknown grouping")
	}
	where, args := f.where()
	cols := `count(*),coalesce(sum(status>=400),0),coalesce(sum(in_tokens),0),coalesce(sum(out_tokens),0),
 coalesce(sum(cache_read_tokens),0),coalesce(sum(cache_write_tokens),0),coalesce(sum(cost_micros),0),coalesce(avg(latency_ms),0)
 FROM usage_events `
	if f.Daily {
		if group == "hour" {
			return nil, errors.New("daily totals have no hours")
		}
		if group == "day" {
			expr = "day"
		}
		cols = `coalesce(sum(requests),0),coalesce(sum(errors),0),coalesce(sum(in_tokens),0),coalesce(sum(out_tokens),0),
 0,0,coalesce(sum(cost_micros),0),coalesce(sum(latency_ms_sum)*1.0/nullif(sum(requests),0),0)
 FROM usage_daily `
		args[len(args)-1] = f.Since.UTC().Format(time.DateOnly)
		where = strings.Replace(where, "ts>=?", "day>=?", 1)
	}
	return queryAll(ctx, s.DB, func(r scanner) (t UsageTotals, err error) {
		err = r.Scan(&t.Group, &t.Requests, &t.Errors, &t.In, &t.Out, &t.CacheRead, &t.CacheWrite, &t.Cost, &t.AvgLatency)
		return
	}, `SELECT CAST(`+expr+` AS TEXT) g,`+cols+where+` GROUP BY g HAVING count(*)>0 ORDER BY g`, args...)
}

func (s *Store) History(ctx context.Context, f UsageFilter, limit, offset int) ([]UsageEvent, error) {
	where, args := f.where()
	return queryAll(ctx, s.DB, scanEvent, `SELECT `+eventCols+` FROM usage_events `+where+` ORDER BY id DESC LIMIT ? OFFSET ?`, append(args, limit, offset)...)
}

// Detail returns one event and its (compressed) bodies if recorded.
func (s *Store) Detail(ctx context.Context, id int64) (UsageEvent, error) {
	e, err := scanEvent(s.DB.QueryRowContext(ctx, `SELECT `+eventCols+` FROM usage_events WHERE id=?`, id))
	if err != nil {
		return e, err
	}
	err = s.DB.QueryRowContext(ctx, `SELECT req_body,resp_body FROM request_details WHERE usage_id=?`, id).Scan(&e.ReqBody, &e.RespBody)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return e, err
}

// Prune deletes details and events older than the cutoffs; daily totals stay.
func (s *Store) Prune(ctx context.Context, details, events time.Time) error {
	if _, err := s.DB.ExecContext(ctx, `DELETE FROM request_details WHERE usage_id IN (SELECT id FROM usage_events WHERE ts<?)`, FmtTime(details)); err != nil {
		return err
	}
	if _, err := s.DB.ExecContext(ctx, `DELETE FROM usage_events WHERE ts<?`, FmtTime(events)); err != nil {
		return err
	}
	now := FmtTime(time.Now())
	if _, err := s.DB.ExecContext(ctx, `DELETE FROM sessions WHERE expires_at<?`, now); err != nil {
		return err
	}
	_, err := s.DB.ExecContext(ctx, `DELETE FROM connection_model_locks WHERE locked_until<?`, now)
	return err
}

// ---- settings ----

func (s *Store) Setting(ctx context.Context, key string) (string, error) {
	var v string
	err := s.DB.QueryRowContext(ctx, `SELECT value_json FROM settings WHERE key=?`, key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	return v, err
}

func (s *Store) SetSetting(ctx context.Context, key, value string) error {
	_, err := s.DB.ExecContext(ctx, `INSERT OR REPLACE INTO settings VALUES(?,?)`, key, value)
	return err
}
