package store

import (
	"context"
	"encoding/json"
	"time"
)

// Repository is everything the rest of the program needs from storage. Store is
// the SQLite implementation; another database only has to satisfy this.
type Repository interface {
	ActiveAdmins(ctx context.Context, except int64) (n int, err error)
	AddModel(ctx context.Context, m Model) error
	AddModels(ctx context.Context, providerID int64, ids []string) (int, error)
	Aggregate(ctx context.Context, f UsageFilter, group string) ([]UsageTotals, error)
	AliasTarget(ctx context.Context, alias string) (string, error)
	Close() error
	ComboByName(ctx context.Context, name string) (Combo, error)
	CreateKey(ctx context.Context, k *APIKey, hash string) error
	CreateSession(ctx context.Context, userID int64, tokenHash, ip, ua string, expires time.Time) error
	DeleteAlias(ctx context.Context, alias string) error
	DeleteCombo(ctx context.Context, id int64) error
	DeleteConnection(ctx context.Context, id int64) error
	DeleteKey(ctx context.Context, id int64) error
	DeleteModel(ctx context.Context, id int64) error
	DeleteModels(ctx context.Context, ids []int64) (int, error)
	DeletePrice(ctx context.Context, model string) error
	DeleteProvider(ctx context.Context, id int64) error
	DeleteSession(ctx context.Context, tokenHash string) error
	DeleteUser(ctx context.Context, id int64) error
	DeleteUserSessions(ctx context.Context, userID int64, keepHash string) error
	Detail(ctx context.Context, id int64) (UsageEvent, error)
	GetConnection(ctx context.Context, id int64) (Connection, error)
	GetKey(ctx context.Context, id int64) (APIKey, error)
	GetProvider(ctx context.Context, id int64) (Provider, error)
	GetUser(ctx context.Context, id int64) (User, error)
	History(ctx context.Context, f UsageFilter, limit, offset int) ([]UsageEvent, error)
	InsertUsage(ctx context.Context, events []UsageEvent) error
	KeyByHash(ctx context.Context, hash string) (APIKey, error)
	ListAliases(ctx context.Context) ([]Alias, error)
	ListCombos(ctx context.Context) ([]Combo, error)
	ListConnections(ctx context.Context, providerID int64) ([]Connection, error)
	ListKeys(ctx context.Context, userID int64) ([]APIKey, error)
	ListModels(ctx context.Context) ([]Model, error)
	ListPrices(ctx context.Context) ([]Price, error)
	ListProviders(ctx context.Context) ([]Provider, error)
	ListQuota(ctx context.Context) ([]Quota, error)
	ListUsers(ctx context.Context) ([]User, error)
	LockModel(ctx context.Context, connID int64, model string, until time.Time) error
	LockedConnections(ctx context.Context, model string) (map[int64]time.Time, error)
	Ping(ctx context.Context) error
	ProviderByPrefix(ctx context.Context, prefix string) (Provider, error)
	Prune(ctx context.Context, details, events time.Time) error
	ReplaceQuota(ctx context.Context, connID int64, rows []Quota) error
	ReplaceSynced(ctx context.Context, providerID int64, ids []string) error
	ResetCooldown(ctx context.Context, connID int64) error
	SaveCombo(ctx context.Context, c *Combo) error
	SaveConnection(ctx context.Context, c *Connection) error
	SaveConnectionSecret(ctx context.Context, id int64, secret []byte, extra json.RawMessage) error
	SaveConnectionState(ctx context.Context, id int64, level int, until time.Time, lastErr string) error
	SaveProvider(ctx context.Context, p *Provider) error
	SaveUser(ctx context.Context, u *User) error
	SessionUser(ctx context.Context, tokenHash string) (User, error)
	SetAlias(ctx context.Context, a Alias) error
	SetKeyModels(ctx context.Context, id int64, patterns []string) error
	SetPrice(ctx context.Context, p Price) error
	SetSetting(ctx context.Context, key, value string) error
	Setting(ctx context.Context, key string) (string, error)
	SystemUserID(ctx context.Context) (int64, error)
	TouchKey(ctx context.Context, id int64) error
	UpdateKey(ctx context.Context, k APIKey) error
	UserByName(ctx context.Context, name string) (User, error)
}

var _ Repository = (*Store)(nil)
