package db

import (
	"database/sql"
	"fmt"
	"time"
)

type migration struct {
	version int
	name    string
	sql     string
}

var migrations = []migration{
	{
		version: 1,
		name:    "initial_schema",
		sql: `
CREATE TABLE IF NOT EXISTS users (
	id TEXT PRIMARY KEY,
	google_sub TEXT UNIQUE,
	email TEXT NOT NULL UNIQUE,
	name TEXT NOT NULL DEFAULT '',
	avatar_url TEXT NOT NULL DEFAULT '',
	role TEXT NOT NULL DEFAULT 'user' CHECK (role IN ('user', 'admin')),
	active INTEGER NOT NULL DEFAULT 1,
	created_at TEXT NOT NULL,
	last_login_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS invites (
	id TEXT PRIMARY KEY,
	email TEXT,
	token_hash TEXT UNIQUE,
	role TEXT NOT NULL DEFAULT 'user' CHECK (role IN ('user', 'admin')),
	note TEXT NOT NULL DEFAULT '',
	invited_by TEXT REFERENCES users(id) ON DELETE SET NULL,
	created_at TEXT NOT NULL,
	expires_at TEXT,
	used_at TEXT,
	used_by TEXT REFERENCES users(id) ON DELETE SET NULL,
	revoked_at TEXT
);
CREATE INDEX IF NOT EXISTS idx_invites_email ON invites(email);
CREATE INDEX IF NOT EXISTS idx_invites_token_hash ON invites(token_hash);

CREATE TABLE IF NOT EXISTS sessions (
	token_hash TEXT PRIMARY KEY,
	user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	created_at TEXT NOT NULL,
	expires_at TEXT NOT NULL,
	user_agent TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_sessions_user_id ON sessions(user_id);
CREATE INDEX IF NOT EXISTS idx_sessions_expires_at ON sessions(expires_at);

CREATE TABLE IF NOT EXISTS entries (
	id TEXT PRIMARY KEY,
	user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	logged_at TEXT NOT NULL,
	local_date TEXT NOT NULL,
	notes TEXT NOT NULL DEFAULT '',
	skin_score INTEGER,
	itch_score INTEGER,
	redness_score INTEGER,
	dryness_score INTEGER,
	moisturizer_count INTEGER NOT NULL DEFAULT 0,
	moisturizer_notes TEXT NOT NULL DEFAULT '',
	sleep_hours REAL,
	sleep_quality INTEGER,
	mood TEXT NOT NULL DEFAULT '',
	medications_json TEXT NOT NULL DEFAULT '[]',
	substances_json TEXT NOT NULL DEFAULT '[]',
	body_areas_json TEXT NOT NULL DEFAULT '[]',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_entries_user_logged_at ON entries(user_id, logged_at DESC);
CREATE INDEX IF NOT EXISTS idx_entries_user_local_date ON entries(user_id, local_date DESC);

CREATE TABLE IF NOT EXISTS switches (
	id TEXT PRIMARY KEY,
	user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	name TEXT NOT NULL,
	description TEXT NOT NULL DEFAULT '',
	category TEXT NOT NULL DEFAULT 'General',
	color TEXT NOT NULL DEFAULT '#2a6f5b',
	keywords_json TEXT NOT NULL DEFAULT '[]',
	archived INTEGER NOT NULL DEFAULT 0,
	sort_order INTEGER NOT NULL DEFAULT 0,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL,
	UNIQUE(user_id, name)
);
CREATE INDEX IF NOT EXISTS idx_switches_user ON switches(user_id, archived, sort_order);

CREATE TABLE IF NOT EXISTS entry_switches (
	entry_id TEXT NOT NULL REFERENCES entries(id) ON DELETE CASCADE,
	switch_id TEXT NOT NULL REFERENCES switches(id) ON DELETE CASCADE,
	state INTEGER NOT NULL CHECK (state IN (0, 1)),
	source TEXT NOT NULL DEFAULT 'manual',
	updated_at TEXT NOT NULL,
	PRIMARY KEY (entry_id, switch_id)
);
CREATE INDEX IF NOT EXISTS idx_entry_switches_switch_state ON entry_switches(switch_id, state);

CREATE TABLE IF NOT EXISTS photos (
	id TEXT PRIMARY KEY,
	entry_id TEXT NOT NULL REFERENCES entries(id) ON DELETE CASCADE,
	user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	filename TEXT NOT NULL,
	stored_path TEXT NOT NULL,
	mime_type TEXT NOT NULL,
	size_bytes INTEGER NOT NULL,
	caption TEXT NOT NULL DEFAULT '',
	body_area TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_photos_entry_id ON photos(entry_id);
CREATE INDEX IF NOT EXISTS idx_photos_user_id ON photos(user_id);
`,
	},
	{
		version: 2,
		name:    "add_entry_source",
		sql: `
ALTER TABLE entries ADD COLUMN source TEXT NOT NULL DEFAULT 'manual';
CREATE INDEX IF NOT EXISTS idx_entries_user_source ON entries(user_id, source);
`,
	},
	{
		version: 3,
		name:    "add_mcp_oauth_and_tokens",
		sql: `
CREATE TABLE IF NOT EXISTS oauth_clients (
	client_id TEXT PRIMARY KEY,
	client_name TEXT NOT NULL DEFAULT '',
	redirect_uris_json TEXT NOT NULL DEFAULT '[]',
	grant_types_json TEXT NOT NULL DEFAULT '[]',
	created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS oauth_codes (
	code_hash TEXT PRIMARY KEY,
	client_id TEXT NOT NULL REFERENCES oauth_clients(client_id) ON DELETE CASCADE,
	user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	redirect_uri TEXT NOT NULL,
	scope TEXT NOT NULL DEFAULT '',
	code_challenge TEXT NOT NULL,
	code_challenge_method TEXT NOT NULL,
	resource TEXT NOT NULL DEFAULT '',
	expires_at TEXT NOT NULL,
	used_at TEXT
);
CREATE INDEX IF NOT EXISTS idx_oauth_codes_expires_at ON oauth_codes(expires_at);

CREATE TABLE IF NOT EXISTS api_tokens (
	id TEXT PRIMARY KEY,
	user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	name TEXT NOT NULL,
	token_hash TEXT NOT NULL UNIQUE,
	refresh_hash TEXT UNIQUE,
	client_id TEXT REFERENCES oauth_clients(client_id) ON DELETE SET NULL,
	scope TEXT NOT NULL DEFAULT 'read write',
	token_type TEXT NOT NULL CHECK (token_type IN ('personal', 'oauth')),
	created_at TEXT NOT NULL,
	last_used_at TEXT,
	expires_at TEXT,
	revoked_at TEXT
);
CREATE INDEX IF NOT EXISTS idx_api_tokens_user_revoked ON api_tokens(user_id, revoked_at);
CREATE INDEX IF NOT EXISTS idx_api_tokens_token_hash ON api_tokens(token_hash);
CREATE INDEX IF NOT EXISTS idx_api_tokens_refresh_hash ON api_tokens(refresh_hash);
`,
	},
	{
		version: 4,
		name:    "add_weather_fields",
		sql: `
ALTER TABLE users ADD COLUMN weather_city TEXT NOT NULL DEFAULT '';
ALTER TABLE users ADD COLUMN weather_lat REAL;
ALTER TABLE users ADD COLUMN weather_lon REAL;

ALTER TABLE entries ADD COLUMN weather_temp_c REAL;
ALTER TABLE entries ADD COLUMN weather_humidity INTEGER;
ALTER TABLE entries ADD COLUMN weather_summary TEXT NOT NULL DEFAULT '';
`,
	},
	{
		version: 5,
		name:    "health_and_reversed_skin_scale",
		sql: `
UPDATE entries SET skin_score = 11 - skin_score WHERE skin_score BETWEEN 1 AND 10;

ALTER TABLE entries ADD COLUMN resting_hr INTEGER;
ALTER TABLE entries ADD COLUMN hrv_ms REAL;
ALTER TABLE entries ADD COLUMN cycle_phase TEXT NOT NULL DEFAULT '';

CREATE TABLE IF NOT EXISTS health_connections (
	user_id TEXT PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
	provider TEXT NOT NULL DEFAULT 'google_health',
	encrypted_tokens TEXT NOT NULL,
	scopes TEXT NOT NULL DEFAULT '',
	connected_at TEXT NOT NULL,
	last_synced_at TEXT,
	updated_at TEXT NOT NULL
);
`,
	},
	{
		version: 6,
		name:    "add_hidden_suggestions",
		sql: `
CREATE TABLE IF NOT EXISTS hidden_suggestions (
	user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	kind TEXT NOT NULL CHECK (kind IN ('body_area', 'medication', 'substance', 'moisturizer', 'trigger')),
	value_lower TEXT NOT NULL,
	created_at TEXT NOT NULL,
	PRIMARY KEY (user_id, kind, value_lower)
);
CREATE INDEX IF NOT EXISTS idx_hidden_suggestions_user ON hidden_suggestions(user_id, kind);
`,
	},
	{
		version: 7,
		name:    "add_user_theme",
		sql: `
ALTER TABLE users ADD COLUMN theme TEXT NOT NULL DEFAULT 'light';
`,
	},
	{
		version: 8,
		name:    "add_air_quality_itch_wakeup_and_experiments",
		sql: `
ALTER TABLE entries ADD COLUMN weather_aqi INTEGER;
ALTER TABLE entries ADD COLUMN weather_pollen_level TEXT NOT NULL DEFAULT '';
ALTER TABLE entries ADD COLUMN weather_pollen_max REAL;
ALTER TABLE entries ADD COLUMN woke_up_itching INTEGER;

CREATE TABLE IF NOT EXISTS routine_changes (
	id TEXT PRIMARY KEY,
	user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	title TEXT NOT NULL,
	category TEXT NOT NULL DEFAULT 'Routine',
	started_on TEXT NOT NULL,
	ended_on TEXT NOT NULL DEFAULT '',
	notes TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_routine_changes_user_date ON routine_changes(user_id, started_on DESC);
`,
	},
	{
		version: 9,
		name:    "add_mood_hidden_suggestions",
		sql: `
CREATE TABLE hidden_suggestions_new (
	user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	kind TEXT NOT NULL CHECK (kind IN ('body_area', 'medication', 'substance', 'moisturizer', 'trigger', 'mood')),
	value_lower TEXT NOT NULL,
	created_at TEXT NOT NULL,
	PRIMARY KEY (user_id, kind, value_lower)
);
INSERT INTO hidden_suggestions_new (user_id, kind, value_lower, created_at)
SELECT user_id, kind, value_lower, created_at FROM hidden_suggestions;
DROP TABLE hidden_suggestions;
ALTER TABLE hidden_suggestions_new RENAME TO hidden_suggestions;
CREATE INDEX IF NOT EXISTS idx_hidden_suggestions_user ON hidden_suggestions(user_id, kind);
`,
	},
}

func migrate(sqlDB *sql.DB) error {
	if _, err := sqlDB.Exec(`
		CREATE TABLE IF NOT EXISTS schema_migrations (
			version INTEGER PRIMARY KEY,
			name TEXT NOT NULL,
			applied_at TEXT NOT NULL
		);
	`); err != nil {
		return fmt.Errorf("ensure schema_migrations table: %w", err)
	}

	applied := make(map[int]bool)
	rows, err := sqlDB.Query(`SELECT version FROM schema_migrations`)
	if err != nil {
		return fmt.Errorf("query schema_migrations: %w", err)
	}
	for rows.Next() {
		var v int
		if err := rows.Scan(&v); err != nil {
			_ = rows.Close()
			return fmt.Errorf("scan migration version: %w", err)
		}
		applied[v] = true
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return err
	}
	_ = rows.Close()

	for _, m := range migrations {
		if applied[m.version] {
			continue
		}
		tx, err := sqlDB.Begin()
		if err != nil {
			return fmt.Errorf("begin migration %d: %w", m.version, err)
		}
		if _, err := tx.Exec(m.sql); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("exec migration %d (%s): %w", m.version, m.name, err)
		}
		if _, err := tx.Exec(
			`INSERT INTO schema_migrations (version, name, applied_at) VALUES (?, ?, ?)`,
			m.version, m.name, time.Now().UTC().Format(time.RFC3339Nano),
		); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("record migration %d: %w", m.version, err)
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("commit migration %d: %w", m.version, err)
		}
	}
	return nil
}
