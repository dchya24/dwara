CREATE TABLE users(
  id INTEGER PRIMARY KEY,
  username TEXT NOT NULL UNIQUE,
  password_hash TEXT NOT NULL,
  role TEXT NOT NULL CHECK(role IN ('admin','viewer')),
  is_active INTEGER NOT NULL DEFAULT 1,
  created_at TEXT NOT NULL DEFAULT (datetime('now')),
  updated_at TEXT NOT NULL DEFAULT (datetime('now'))
);

CREATE TABLE sessions(
  id INTEGER PRIMARY KEY,
  user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  token_hash TEXT NOT NULL UNIQUE,
  expires_at TEXT NOT NULL,
  created_at TEXT NOT NULL DEFAULT (datetime('now')),
  ip TEXT, ua TEXT
);

CREATE TABLE api_keys(
  id INTEGER PRIMARY KEY,
  user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  name TEXT NOT NULL,
  key_prefix TEXT NOT NULL,
  key_hash TEXT NOT NULL UNIQUE,
  is_active INTEGER NOT NULL DEFAULT 1,
  record_details INTEGER NOT NULL DEFAULT 0,
  created_at TEXT NOT NULL DEFAULT (datetime('now')),
  last_used_at TEXT,
  expires_at TEXT
);
CREATE TABLE api_key_models(
  api_key_id INTEGER NOT NULL REFERENCES api_keys(id) ON DELETE CASCADE,
  model_pattern TEXT NOT NULL,
  PRIMARY KEY(api_key_id, model_pattern)
);

CREATE TABLE providers(
  id INTEGER PRIMARY KEY,
  kind TEXT NOT NULL CHECK(kind IN ('openai','anthropic','antigravity')),
  name TEXT NOT NULL,
  prefix TEXT NOT NULL UNIQUE,
  base_url TEXT NOT NULL DEFAULT '',
  headers_json TEXT NOT NULL DEFAULT '{}',
  is_active INTEGER NOT NULL DEFAULT 1,
  created_at TEXT NOT NULL DEFAULT (datetime('now'))
);

CREATE TABLE connections(
  id INTEGER PRIMARY KEY,
  provider_id INTEGER NOT NULL REFERENCES providers(id) ON DELETE CASCADE,
  name TEXT NOT NULL,
  auth_type TEXT NOT NULL CHECK(auth_type IN ('apikey','oauth')),
  secret_enc BLOB,
  priority INTEGER NOT NULL DEFAULT 100,
  is_active INTEGER NOT NULL DEFAULT 1,
  backoff_level INTEGER NOT NULL DEFAULT 0,
  cooldown_until TEXT,
  last_error TEXT, last_error_at TEXT,
  extra_json TEXT NOT NULL DEFAULT '{}',
  created_at TEXT NOT NULL DEFAULT (datetime('now')),
  updated_at TEXT NOT NULL DEFAULT (datetime('now'))
);
CREATE TABLE connection_model_locks(
  connection_id INTEGER NOT NULL REFERENCES connections(id) ON DELETE CASCADE,
  model TEXT NOT NULL,
  locked_until TEXT NOT NULL,
  PRIMARY KEY(connection_id, model)
);

CREATE TABLE models(
  id INTEGER PRIMARY KEY,
  provider_id INTEGER NOT NULL REFERENCES providers(id) ON DELETE CASCADE,
  model_id TEXT NOT NULL,
  display_name TEXT,
  ctx_len INTEGER,
  caps_json TEXT NOT NULL DEFAULT '{}',
  is_custom INTEGER NOT NULL DEFAULT 0,
  UNIQUE(provider_id, model_id)
);
CREATE TABLE aliases(alias TEXT PRIMARY KEY, target TEXT NOT NULL);

CREATE TABLE combos(
  id INTEGER PRIMARY KEY,
  name TEXT NOT NULL UNIQUE,
  strategy TEXT NOT NULL CHECK(strategy IN ('fallback','round-robin')),
  sticky_limit INTEGER NOT NULL DEFAULT 1,
  created_at TEXT NOT NULL DEFAULT (datetime('now'))
);
CREATE TABLE combo_models(
  combo_id INTEGER NOT NULL REFERENCES combos(id) ON DELETE CASCADE,
  position INTEGER NOT NULL,
  target TEXT NOT NULL,
  PRIMARY KEY(combo_id, position)
);

CREATE TABLE settings(key TEXT PRIMARY KEY, value_json TEXT NOT NULL);

CREATE TABLE usage_events(
  id INTEGER PRIMARY KEY,
  ts TEXT NOT NULL DEFAULT (datetime('now')),
  api_key_id INTEGER, user_id INTEGER, provider_id INTEGER, connection_id INTEGER,
  model TEXT NOT NULL, endpoint TEXT NOT NULL, client_format TEXT NOT NULL,
  status INTEGER NOT NULL, latency_ms INTEGER, ttfb_ms INTEGER,
  in_tokens INTEGER NOT NULL DEFAULT 0, out_tokens INTEGER NOT NULL DEFAULT 0,
  cache_read_tokens INTEGER NOT NULL DEFAULT 0, cache_write_tokens INTEGER NOT NULL DEFAULT 0,
  reasoning_tokens INTEGER NOT NULL DEFAULT 0,
  cost_micros INTEGER NOT NULL DEFAULT 0,
  error_text TEXT
);
CREATE INDEX idx_usage_ts ON usage_events(ts);
CREATE INDEX idx_usage_key_ts ON usage_events(api_key_id, ts);

CREATE TABLE usage_daily(
  day TEXT NOT NULL, api_key_id INTEGER NOT NULL DEFAULT 0, provider_id INTEGER NOT NULL DEFAULT 0,
  model TEXT NOT NULL,
  requests INTEGER NOT NULL DEFAULT 0,
  in_tokens INTEGER NOT NULL DEFAULT 0, out_tokens INTEGER NOT NULL DEFAULT 0,
  cost_micros INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY(day, api_key_id, provider_id, model)
);

CREATE TABLE request_details(
  usage_id INTEGER PRIMARY KEY REFERENCES usage_events(id) ON DELETE CASCADE,
  req_body BLOB, resp_body BLOB
);

CREATE TABLE pricing(
  model TEXT PRIMARY KEY,
  in_per_mtok_micros INTEGER NOT NULL DEFAULT 0,
  out_per_mtok_micros INTEGER NOT NULL DEFAULT 0,
  cache_read_per_mtok_micros INTEGER NOT NULL DEFAULT 0,
  cache_write_per_mtok_micros INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE antigravity_quota(
  connection_id INTEGER NOT NULL REFERENCES connections(id) ON DELETE CASCADE,
  model_group TEXT NOT NULL,
  remaining_fraction REAL,
  reset_at TEXT,
  polled_at TEXT NOT NULL,
  PRIMARY KEY(connection_id, model_group)
);
