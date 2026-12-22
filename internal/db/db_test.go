package db_test

import (
	"context"
	"path/filepath"
	"testing"

	"dermlog/internal/db"
)

func TestOpenMigrateIdempotentAndPragmas(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "test.db")

	d, err := db.Open(path)
	if err != nil {
		t.Fatalf("first Open failed: %v", err)
	}

	if err := d.Ping(context.Background()); err != nil {
		t.Fatalf("Ping failed: %v", err)
	}

	var journalMode string
	if err := d.SQL.QueryRow("PRAGMA journal_mode;").Scan(&journalMode); err != nil {
		t.Fatalf("query journal_mode: %v", err)
	}
	if journalMode != "wal" {
		t.Fatalf("expected WAL journal mode, got %q", journalMode)
	}

	var fk int
	if err := d.SQL.QueryRow("PRAGMA foreign_keys;").Scan(&fk); err != nil {
		t.Fatalf("query foreign_keys: %v", err)
	}
	if fk != 1 {
		t.Fatalf("expected foreign_keys=1, got %d", fk)
	}

	if err := d.Close(); err != nil {
		t.Fatalf("Close failed: %v", err)
	}

	// Re-open to verify migration idempotency.
	d2, err := db.Open(path)
	if err != nil {
		t.Fatalf("second Open failed: %v", err)
	}
	defer d2.Close()

	var count int
	if err := d2.SQL.QueryRow("SELECT COUNT(*) FROM schema_migrations").Scan(&count); err != nil {
		t.Fatalf("query schema_migrations: %v", err)
	}
	if count != 9 {
		t.Fatalf("expected 9 applied migrations, got %d", count)
	}

	// Verify migration 4 & 5 added weather and health columns.
	for _, check := range []struct{ tbl, col string }{
		{"users", "weather_city"},
		{"users", "weather_lat"},
		{"users", "weather_lon"},
		{"users", "theme"},
		{"entries", "weather_temp_c"},
		{"entries", "weather_humidity"},
		{"entries", "weather_summary"},
		{"entries", "resting_hr"},
		{"entries", "hrv_ms"},
		{"entries", "cycle_phase"},
	} {
		var exists int
		if err := d2.SQL.QueryRow("SELECT COUNT(*) FROM pragma_table_info(?) WHERE name = ?", check.tbl, check.col).Scan(&exists); err != nil {
			t.Fatalf("check %s.%s: %v", check.tbl, check.col, err)
		}
		if exists != 1 {
			t.Fatalf("expected column %s.%s to exist", check.tbl, check.col)
		}
	}

	// Verify migration 2 added entries.source defaulting to 'manual'.
	var colCount int
	if err := d2.SQL.QueryRow("SELECT COUNT(*) FROM pragma_table_info('entries') WHERE name = 'source' AND dflt_value = '''manual'''").Scan(&colCount); err != nil {
		t.Fatalf("query entries schema: %v", err)
	}
	if colCount != 1 {
		t.Fatalf("expected entries.source column with default 'manual', got %d", colCount)
	}

	// Verify migration 3, 5 & 6 created OAuth, token, health, and hidden_suggestions tables.
	for _, tbl := range []string{"oauth_clients", "oauth_codes", "api_tokens", "health_connections", "hidden_suggestions"} {
		var exists int
		if err := d2.SQL.QueryRow("SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name=?", tbl).Scan(&exists); err != nil {
			t.Fatalf("check table %s: %v", tbl, err)
		}
		if exists != 1 {
			t.Fatalf("expected table %s to exist", tbl)
		}
	}
}
