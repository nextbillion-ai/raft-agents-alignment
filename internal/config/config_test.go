package config

import (
	"path/filepath"
	"testing"
)

func TestLoadDerivesFieldsFromPublicURLAndDataDir(t *testing.T) {
	t.Setenv("PUBLIC_URL", "https://host.example.com/okr/")
	t.Setenv("DATA_DIR", "/var/lib/alignment")
	t.Setenv("APP_NAME", "Acme Alignment")
	t.Setenv("LISTEN_ADDR", ":9000")
	t.Setenv("RAFT_CLIENT_ID", "acme-alignment")
	t.Setenv("RAFT_CLIENT_SECRET", "top-secret")

	cfg := Load()
	if cfg.PublicBaseURL != "https://host.example.com/okr" {
		t.Fatalf("PublicBaseURL = %q", cfg.PublicBaseURL)
	}
	if cfg.BasePath != "/okr" {
		t.Fatalf("BasePath = %q, want /okr", cfg.BasePath)
	}
	if !cfg.CookieSecure {
		t.Fatalf("expected CookieSecure=true for https PUBLIC_URL")
	}
	if cfg.DBPath != filepath.Join("/var/lib/alignment", "alignment.db") {
		t.Fatalf("DBPath = %q", cfg.DBPath)
	}
	if cfg.BackupDir != filepath.Join("/var/lib/alignment", "backups") {
		t.Fatalf("BackupDir = %q", cfg.BackupDir)
	}
	if cfg.RedirectURL() != "https://host.example.com/okr/auth/callback" {
		t.Fatalf("RedirectURL = %q", cfg.RedirectURL())
	}
}

func TestLoadRootDomainPublicURL(t *testing.T) {
	t.Setenv("PUBLIC_URL", "https://alignment.example.com")
	t.Setenv("DATA_DIR", "")
	t.Setenv("APP_NAME", "")
	t.Setenv("LISTEN_ADDR", "")

	cfg := Load()
	if cfg.BasePath != "" {
		t.Fatalf("BasePath = %q, want empty", cfg.BasePath)
	}
	if cfg.AppName != "Agent Alignment" {
		t.Fatalf("AppName = %q", cfg.AppName)
	}
	if cfg.DBPath != filepath.Join("./data", "alignment.db") {
		t.Fatalf("DBPath = %q", cfg.DBPath)
	}
}
