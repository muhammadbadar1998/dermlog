package config_test

import (
	"path/filepath"
	"testing"

	"dermlog/internal/config"
)

func TestConfigDefaultsAndPathOverrides(t *testing.T) {
	dataDir := filepath.Join(t.TempDir(), "data")
	t.Setenv("DATA_DIR", dataDir)
	t.Setenv("DB_PATH", "")
	t.Setenv("UPLOADS_DIR", "")
	t.Setenv("BASE_URL", "http://localhost:8080")
	t.Setenv("DEV_AUTH_ENABLED", "false")
	t.Setenv("SESSION_SECRET", "")

	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("Load defaults failed: %v", err)
	}
	if cfg.DBPath != filepath.Join(dataDir, "dermlog.db") {
		t.Fatalf("expected default DBPath %q, got %q", filepath.Join(dataDir, "dermlog.db"), cfg.DBPath)
	}
	if cfg.UploadsDir != filepath.Join(dataDir, "uploads") {
		t.Fatalf("expected default UploadsDir %q, got %q", filepath.Join(dataDir, "uploads"), cfg.UploadsDir)
	}

	customDB := filepath.Join(t.TempDir(), "custom-db", "app.sqlite")
	customUploads := filepath.Join(t.TempDir(), "gcs-mnt", "uploads")
	t.Setenv("DB_PATH", customDB)
	t.Setenv("UPLOADS_DIR", customUploads)

	cfg2, err := config.Load()
	if err != nil {
		t.Fatalf("Load overrides failed: %v", err)
	}
	if cfg2.DBPath != customDB {
		t.Fatalf("expected override DBPath %q, got %q", customDB, cfg2.DBPath)
	}
	if cfg2.UploadsDir != customUploads {
		t.Fatalf("expected override UploadsDir %q, got %q", customUploads, cfg2.UploadsDir)
	}
}

func TestConfigRejectsDevAuthOnNonLocalhost(t *testing.T) {
	t.Setenv("DATA_DIR", t.TempDir())
	t.Setenv("DB_PATH", "")
	t.Setenv("UPLOADS_DIR", "")
	t.Setenv("BASE_URL", "https://dermlog.run.app")
	t.Setenv("DEV_AUTH_ENABLED", "true")

	if _, err := config.Load(); err == nil {
		t.Fatal("expected error when DEV_AUTH_ENABLED=true on non-localhost BASE_URL")
	}
}
